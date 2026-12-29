// Copyright The Linux Foundation and each contributor to LFX.
// SPDX-License-Identifier: MIT

package itx

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"strconv"
	"unicode"
	"unicode/utf8"

	"github.com/linuxfoundation/lfx-v2-meeting-service/internal/domain"
	"github.com/linuxfoundation/lfx-v2-meeting-service/internal/extractproc"
	"github.com/linuxfoundation/lfx-v2-meeting-service/internal/logging"
	"github.com/linuxfoundation/lfx-v2-meeting-service/internal/ratelimit"
	"github.com/linuxfoundation/lfx-v2-meeting-service/internal/textcache"
	"github.com/linuxfoundation/lfx-v2-meeting-service/internal/textextract"
	"github.com/linuxfoundation/lfx-v2-meeting-service/pkg/constants"
	"github.com/linuxfoundation/lfx-v2-meeting-service/pkg/models/itx"
)

// Client-facing messages of the attachment text routes. They name no URL, host,
// storage key or file content.
const (
	msgInvalidMeetingID      = "invalid meeting ID"
	msgNoReadableFile        = "no readable file for this attachment"
	msgAttachmentIsLink      = "this attachment is a link, not a stored file; its text is not read here"
	msgFileNeverUploaded     = "this file was never fully uploaded"
	msgFileTypeNotReadable   = "this file type cannot be read as text"
	msgFileTooLarge          = "this file is too large to read as text"
	msgNoTextExtracted       = "no text could be extracted from this file"
	msgFilePasswordProtected = "this file is password-protected"
	msgFileDamaged           = "this file is damaged or is not the type it claims"
	msgFileTooComplex        = "this file is too complex to read within the service's limits"
	msgFileNoLongerStored    = "this file is no longer stored"
	msgFileRetrievalFailed   = "file could not be retrieved; please retry"
	msgAttachmentTextOff     = "attachment text is not available in this environment"
	attachmentTypeFile       = "file"
	attachmentUploadComplete = "completed"
)

// AttachmentTextWindow is the character window of an attachment text request.
type AttachmentTextWindow struct {
	Offset int
	Limit  int
}

// TextExtractor fetches a file with fetch and extracts its text, bounding the
// files fetched at once (extractproc.Runner in production). fetch writes the file
// to the writer the extractor gives it (a temporary file on local disk).
type TextExtractor interface {
	Extract(ctx context.Context, format textextract.Format, fetch extractproc.FetchFunc) (textextract.Result, error)
}

// AttachmentTextConfig bounds the attachment text routes.
type AttachmentTextConfig struct {
	// MaxFileBytes caps the size of a file read (recorded and streamed).
	MaxFileBytes int64
	// BreakWindow is the tail of a page, in characters, where it ends at a break.
	BreakWindow int
}

// AttachmentTextService returns the text of a meeting or past meeting attachment's
// file, extracted on request and paged in characters.
//
// It is not an ITX proxy for the text: it reads the attachment's metadata from ITX
// (as the attachment get routes do) on every request, gets the file's presigned link
// from ITX (as the download routes do), fetches the file server-side and extracts
// its text in a memory-limited child process. The text is kept in the shared
// in-memory cache, keyed by the file's identity, after the metadata read has decided
// there is a readable file: a deleted, link or not-uploaded attachment never reaches
// the cache, and a replaced file is a new key. Authorization is Heimdall's viewer
// check on the parent meeting at the edge; nothing is checked again here.
type AttachmentTextService struct {
	meetings  domain.ITXMeetingAttachmentClient
	past      domain.ITXPastMeetingAttachmentClient
	fetcher   domain.FileFetcher
	extractor TextExtractor // nil when the routes are off in this environment
	cache     *textcache.Cache
	limiter   *ratelimit.Limiter // per-caller fetch limit; nil sets none
	gate      *ratelimit.Gate    // bound on fetches at once, shared with the transcript route; nil sets none
	cfg       AttachmentTextConfig
}

// NewAttachmentTextService creates an AttachmentTextService. A nil extractor turns
// the routes off: every request answers 503 "attachment text is not available in
// this environment" (the container's limits cannot hold one extraction).
func NewAttachmentTextService(meetings domain.ITXMeetingAttachmentClient, past domain.ITXPastMeetingAttachmentClient,
	fetcher domain.FileFetcher, extractor TextExtractor, cache *textcache.Cache, cfg AttachmentTextConfig) *AttachmentTextService {
	return &AttachmentTextService{meetings: meetings, past: past, fetcher: fetcher, extractor: extractor, cache: cache, cfg: cfg}
}

// WithFetchLimit sets the per-caller limit on requests that fetch a file, shared
// with the transcript route; nil (the default) sets none. It returns s.
func (s *AttachmentTextService) WithFetchLimit(limiter *ratelimit.Limiter) *AttachmentTextService {
	s.limiter = limiter
	return s
}

// WithFetchGate sets the bound on requests that fetch at once, shared with the
// transcript route; nil (the default) sets none. It returns s.
func (s *AttachmentTextService) WithFetchGate(gate *ratelimit.Gate) *AttachmentTextService {
	s.gate = gate
	return s
}

// attachmentFile is what the routes need of either kind of attachment record.
type attachmentFile struct {
	id, name, fileName, contentType string
	fileType, uploadStatus          string
	fileSize                        int64
	updatedAt, fileUploadedAt       string
}

// attachmentSource reads one attachment of one parent: its record and its link.
type attachmentSource struct {
	kind        string // "meeting" or "past_meeting", for logs and the cache key
	parentID    string
	metadata    func(ctx context.Context) (attachmentFile, error)
	downloadURL func(ctx context.Context) (string, error)
}

// GetMeetingAttachmentText returns one page of a meeting attachment's text.
func (s *AttachmentTextService) GetMeetingAttachmentText(ctx context.Context, meetingID, attachmentID string, window AttachmentTextWindow) (*itx.AttachmentTextResponse, error) {
	if !validParentID(meetingID) {
		return nil, domain.NewValidationError(msgInvalidMeetingID)
	}
	src := attachmentSource{
		kind:     "meeting",
		parentID: meetingID,
		metadata: func(ctx context.Context) (attachmentFile, error) {
			a, err := s.meetings.GetMeetingAttachment(ctx, meetingID, attachmentID)
			if err != nil {
				return attachmentFile{}, err
			}
			return attachmentFile{id: a.ID, name: a.Name, fileName: a.FileName, contentType: a.FileContentType,
				fileType: a.Type, uploadStatus: a.FileUploadStatus, fileSize: a.FileSize,
				updatedAt: a.UpdatedAt, fileUploadedAt: a.FileUploadedAt}, nil
		},
		downloadURL: func(ctx context.Context) (string, error) {
			d, err := s.meetings.GetMeetingAttachmentDownloadURL(ctx, meetingID, attachmentID)
			if err != nil {
				return "", err
			}
			return d.DownloadURL, nil
		},
	}
	return s.getText(ctx, src, attachmentID, window)
}

// GetPastMeetingAttachmentText returns one page of a past meeting attachment's text.
func (s *AttachmentTextService) GetPastMeetingAttachmentText(ctx context.Context, meetingAndOccurrenceID, attachmentID string, window AttachmentTextWindow) (*itx.AttachmentTextResponse, error) {
	if !validParentID(meetingAndOccurrenceID) {
		return nil, domain.NewValidationError(msgInvalidPastMeetingID)
	}
	src := attachmentSource{
		kind:     "past_meeting",
		parentID: meetingAndOccurrenceID,
		metadata: func(ctx context.Context) (attachmentFile, error) {
			a, err := s.past.GetPastMeetingAttachment(ctx, meetingAndOccurrenceID, attachmentID)
			if err != nil {
				return attachmentFile{}, err
			}
			return attachmentFile{id: a.ID, name: a.Name, fileName: a.FileName, contentType: a.FileContentType,
				fileType: a.Type, uploadStatus: a.FileUploadStatus, fileSize: a.FileSize,
				updatedAt: a.UpdatedAt, fileUploadedAt: a.FileUploadedAt}, nil
		},
		downloadURL: func(ctx context.Context) (string, error) {
			d, err := s.past.GetPastMeetingAttachmentDownloadURL(ctx, meetingAndOccurrenceID, attachmentID)
			if err != nil {
				return "", err
			}
			return d.DownloadURL, nil
		},
	}
	return s.getText(ctx, src, attachmentID, window)
}

// validParentID applies the transcript and chat routes' identifier rule to a parent
// meeting or past meeting ID: [0-9A-Za-z:_-], 1 to 128 characters.
func validParentID(id string) bool {
	return id != "" && len(id) <= constants.PastMeetingChatMaxIDLength && meetingAndOccurrenceIDPattern.MatchString(id)
}

// getText is the one implementation behind both routes.
//
// Outcomes, in the order they are decided: the routes off in this environment is
// unavailable (503); a window out of range is a validation error (400); no such
// attachment is not found (404), as is an upload not completed, with its own
// message; a link attachment is unprocessable (422): the document lives at its link
// and is not read here; a format that is not readable is unsupported (415), checked
// before the size; a file recorded or streamed over the size cap is unprocessable
// (422); a caller over its fetch limit, on a request the cache does not answer, is
// too many requests (429); a file the storage no longer serves is gone (410); a file
// with no text, a password-protected file, a damaged one, or one too complex for
// the limits is unprocessable (422), each with its own message; ITX, the file host
// or the extraction slots being unavailable is unavailable (503).
func (s *AttachmentTextService) getText(ctx context.Context, src attachmentSource, attachmentID string, window AttachmentTextWindow) (*itx.AttachmentTextResponse, error) {
	if s.extractor == nil {
		return nil, domain.NewUnavailableError(msgAttachmentTextOff)
	}
	if window.Limit < constants.AttachmentTextMinLimit || window.Limit > constants.AttachmentTextMaxLimit {
		return nil, domain.NewValidationError(fmt.Sprintf("limit must be between %d and %d", constants.AttachmentTextMinLimit, constants.AttachmentTextMaxLimit))
	}
	if window.Offset < 0 {
		return nil, domain.NewValidationError("offset must be 0 or greater")
	}
	log := slog.With("attachment_kind", src.kind, "parent_id", src.parentID, "attachment_id", attachmentID)

	// The metadata read runs on every request and decides before the cache.
	file, err := src.metadata(ctx)
	if err != nil {
		if domain.GetErrorType(err) == domain.ErrorTypeNotFound {
			return nil, domain.NewNotFoundError(msgNoReadableFile)
		}
		log.With(logging.ErrKey, err).WarnContext(ctx, "attachment metadata could not be read")
		return nil, domain.NewUnavailableError(msgFileRetrievalFailed)
	}
	if file.fileType != attachmentTypeFile {
		// A link attachment: the document lives at its link, which is never fetched.
		return nil, domain.NewUnprocessableError(msgAttachmentIsLink)
	}
	if file.uploadStatus != attachmentUploadComplete {
		return nil, domain.NewNotFoundError(msgFileNeverUploaded)
	}
	nameForType := file.fileName
	if nameForType == "" {
		nameForType = file.name
	}
	format := textextract.DetectFormat(file.contentType, nameForType)
	if format == textextract.FormatUnknown {
		return nil, domain.NewUnsupportedMediaTypeError(msgFileTypeNotReadable)
	}
	if file.fileSize > s.cfg.MaxFileBytes {
		return nil, domain.NewUnprocessableError(msgFileTooLarge)
	}

	key := attachmentCacheKey(src, attachmentID, file, format)
	// Only a request that will fetch takes a place and counts against the caller's
	// limit: one the cache answers does not. The place is held while it waits for a
	// slot and extracts.
	// Refused while the replica runs as many fetches as it allows: a short wait helps.
	busy := domain.NewUnavailableError(msgFileRetrievalFailed).WithRetryAfter(constants.TextFetchRetryAfterBusy)
	var place *fetchPlace
	if !s.cache.Contains(key) {
		var err error
		if place, err = enterFetch(ctx, s.gate, s.limiter, busy); err != nil {
			return nil, err
		}
		defer place.done()
	}
	value, err := s.cache.GetOrLoad(ctx, key, func(loadCtx context.Context) (any, int64, error) {
		// The load holds the place until it ends, even past this request.
		leave, err := place.forLoad(s.gate, busy)
		if err != nil {
			return nil, 0, err
		}
		defer leave()
		res, err := s.load(loadCtx, src, format)
		if err != nil {
			return nil, 0, err
		}
		return res, int64(len(res.Text)) + 64, nil
	})
	if err != nil {
		mapped := mapTextLoadError(err)
		if errors.Is(err, extractproc.ErrUnavailable) {
			// The extraction cannot run in this deployment: no file is at fault.
			log.With(logging.ErrKey, err).ErrorContext(ctx, "attachment text extraction could not run", "format", string(format))
		} else {
			log.With(logging.ErrKey, err).WarnContext(ctx, "attachment text could not be read", "format", string(format))
		}
		return nil, mapped
	}
	res := value.(textextract.Result)
	return buildAttachmentTextPage(file, attachmentID, res, window, s.cfg.BreakWindow), nil
}

// load gets the presigned link, fetches the file and extracts its text: the work the
// cache saves. The extractor runs the link request and the fetch under its slot and
// gives the fetch a temporary file to write to, so the files on disk are bounded
// and none is held in memory. It runs on a context detached from the request; the
// fetcher and the extractor bound their own time.
func (s *AttachmentTextService) load(ctx context.Context, src attachmentSource, format textextract.Format) (textextract.Result, error) {
	return s.extractor.Extract(ctx, format, func(ctx context.Context, dst io.Writer) error {
		link, err := src.downloadURL(ctx)
		if err != nil {
			// Unwrapped, so that logging it still honors the error's LogMessage.
			return err
		}
		if err := s.fetcher.FetchFile(ctx, link, s.cfg.MaxFileBytes, dst); err != nil {
			// The fetcher's errors carry no URL.
			return fmt.Errorf("fetch: %w", err)
		}
		return nil
	})
}

// mapTextLoadError maps a failed load to the client's error.
func mapTextLoadError(err error) error {
	switch {
	case domain.GetErrorType(err) == domain.ErrorTypeUnavailable && hasRetryAfter(err):
		// The shared bound refused the load (its request had ended and the bound
		// was reached meanwhile): already the busy answer, Retry-After included.
		return err
	case errors.Is(err, domain.ErrFileTooLarge):
		return domain.NewUnprocessableError(msgFileTooLarge)
	case errors.Is(err, textextract.ErrUnsupported):
		return domain.NewUnsupportedMediaTypeError(msgFileTypeNotReadable)
	case errors.Is(err, domain.ErrFileGone):
		// The record says uploaded, but the storage answers not-found or forbidden.
		return domain.NewGoneError(msgFileNoLongerStored)
	case errors.Is(err, textextract.ErrNoText):
		return domain.NewUnprocessableError(msgNoTextExtracted)
	case errors.Is(err, textextract.ErrEncrypted):
		return domain.NewUnprocessableError(msgFilePasswordProtected)
	case errors.Is(err, textextract.ErrDamaged):
		return domain.NewUnprocessableError(msgFileDamaged)
	case errors.Is(err, textextract.ErrTooComplex), errors.Is(err, extractproc.ErrFailed):
		// The archive limits, or the time or memory budget, were spent.
		return domain.NewUnprocessableError(msgFileTooComplex)
	case domain.GetErrorType(err) == domain.ErrorTypeNotFound:
		// Deleted between the metadata read and the link request.
		return domain.NewNotFoundError(msgNoReadableFile)
	case errors.Is(err, extractproc.ErrBusy):
		// No extraction slot came free in time: a short wait helps.
		return domain.NewUnavailableError(msgFileRetrievalFailed).WithRetryAfter(constants.TextFetchRetryAfterBusy)
	default:
		// ITX or the file host unavailable, a timeout, a 5xx, no free extraction
		// slot, the extraction unable to run, or the request ended while waiting.
		return domain.NewUnavailableError(msgFileRetrievalFailed)
	}
}

// hasRetryAfter reports whether err sets a Retry-After.
func hasRetryAfter(err error) bool {
	_, ok := domain.RetryAfterOf(err)
	return ok
}

// attachmentCacheKey identifies the material and its file: a replaced or restored
// file changes updated_at, file_uploaded_at or file_size, so it is a new key.
func attachmentCacheKey(src attachmentSource, attachmentID string, f attachmentFile, format textextract.Format) string {
	return "attachment:" + src.kind + ":" + src.parentID + ":" + attachmentID + "|" +
		f.updatedAt + "|" + f.fileUploadedAt + "|" + strconv.FormatInt(f.fileSize, 10) + "|" + string(format)
}

// buildAttachmentTextPage applies the window to the text. The response copies the
// record's name and media type only: no link, key or uploader.
func buildAttachmentTextPage(f attachmentFile, attachmentID string, res textextract.Result, window AttachmentTextWindow, breakWindow int) *itx.AttachmentTextResponse {
	text, next, total := pageText(res.Text, window.Offset, window.Limit, breakWindow)
	return &itx.AttachmentTextResponse{
		AttachmentID:    attachmentID,
		Name:            f.name,
		FileContentType: f.contentType,
		PageCount:       res.PageCount,
		TotalChars:      total,
		Offset:          window.Offset,
		NextOffset:      next,
		Truncated:       res.Truncated,
		Text:            text,
	}
}

// pageText returns the window of text starting at character offset and holding at
// most limit characters, the offset of the first character not returned (nil when
// the window reaches the end), and the total characters. A window that stops short
// of the end ends after the last line break in its final breakWindow characters,
// else after the last whitespace there, else at the limit. Every non-final window
// holds at least one character, so paging always advances.
func pageText(text string, offset, limit, breakWindow int) (string, *int, int) {
	total := utf8.RuneCountInString(text)
	if offset >= total {
		return "", nil, total
	}
	start := byteIndexOfRune(text, 0, 0, offset)
	if total-offset <= limit {
		return text[start:], nil, total
	}
	end := byteIndexOfRune(text, start, offset, offset+limit)

	// Search the window's tail for a break; cut after it.
	tailChars := breakWindow
	if tailChars > limit {
		tailChars = limit
	}
	tailStart := byteIndexOfRune(text, start, offset, offset+limit-tailChars)
	cut, cutChars := -1, 0
	lastSpace, lastSpaceChars := -1, 0
	chars := offset + limit - tailChars
	for i, r := range text[tailStart:end] {
		chars++
		switch {
		case r == '\n':
			cut, cutChars = tailStart+i+1, chars
		case unicode.IsSpace(r):
			lastSpace, lastSpaceChars = tailStart+i+utf8.RuneLen(r), chars
		}
	}
	if cut < 0 && lastSpace >= 0 {
		cut, cutChars = lastSpace, lastSpaceChars
	}
	if cut < 0 {
		cut, cutChars = end, offset+limit
	}
	next := cutChars
	return text[start:cut], &next, total
}

// byteIndexOfRune returns the byte index of character target in s, scanning from
// byte index from, which is the index of character fromChar.
func byteIndexOfRune(s string, from, fromChar, target int) int {
	n := fromChar
	for i := range s[from:] {
		if n == target {
			return from + i
		}
		n++
	}
	return len(s)
}
