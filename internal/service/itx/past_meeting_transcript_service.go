// Copyright The Linux Foundation and each contributor to LFX.
// SPDX-License-Identifier: MIT

package itx

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/linuxfoundation/lfx-v2-meeting-service/internal/domain"
	"github.com/linuxfoundation/lfx-v2-meeting-service/internal/domain/models"
	"github.com/linuxfoundation/lfx-v2-meeting-service/internal/logging"
	"github.com/linuxfoundation/lfx-v2-meeting-service/internal/ratelimit"
	"github.com/linuxfoundation/lfx-v2-meeting-service/internal/textcache"
	"github.com/linuxfoundation/lfx-v2-meeting-service/internal/webvtt"
	"github.com/linuxfoundation/lfx-v2-meeting-service/pkg/constants"
	"github.com/linuxfoundation/lfx-v2-meeting-service/pkg/models/itx"
)

// Client-facing messages of the transcript route. They name no URL, host or file.
const (
	msgNoTranscript              = "no transcript for this past meeting"
	msgTranscriptGone            = "transcript is no longer available from the recording provider"
	msgTranscriptFetchFailed     = "transcript could not be retrieved; please retry"
	msgTranscriptRecordUndecoded = "transcript record could not be decoded"
)

// errOverRecordLimit means a record's transcript files together are over the
// per-record bound.
var errOverRecordLimit = errors.New("transcript files exceed the per-record bound")

// PastMeetingTranscriptWindow is the turn window of a transcript request, over the
// turns of all sessions in order.
type PastMeetingTranscriptWindow struct {
	Limit  int
	Offset int
}

// transcriptSession is one TRANSCRIPT file, fetched and compacted into turns.
type transcriptSession struct {
	file      models.RecordingFile
	turns     []webvtt.Turn
	truncated bool
}

// PastMeetingTranscriptService serves the transcript saved with a past meeting's
// recording, compacted into speaker turns.
//
// Like the saved-chat route it is not an ITX proxy: the recording record (read from
// the v1-objects KV bucket) names the TRANSCRIPT files, the service fetches them from
// the provider for the authorized caller and returns them parsed and paged. The
// parsed turns are kept in the shared in-memory text cache (WithCache), keyed by the
// record's transcript files, after the record read on each request has decided
// there is a transcript; nothing is stored or indexed. Authorization is Heimdall's transcript_viewer check
// on v1_past_meeting:{id} at the edge; the route parameter is the record key itself,
// so there is no child object to re-check here.
type PastMeetingTranscriptService struct {
	records        domain.RecordingRecordReader // nil when NATS is not configured
	fetcher        domain.RecordingFileStreamer
	maxBytes       int64
	maxRecordBytes int64 // all the record's files together; 0 sets no bound
	maxPageChars   int
	limiter        *ratelimit.Limiter // per-caller fetch limit; nil sets none
	gate           *ratelimit.Gate    // bound on fetches at once, across callers; nil sets none
	cache          *textcache.Cache   // shared text cache; nil caches nothing
}

// NewPastMeetingTranscriptService creates a PastMeetingTranscriptService. records may
// be nil when NATS is not configured; GetPastMeetingTranscript then answers 503.
// maxBytes caps the bytes read from each TRANSCRIPT file and maxPageChars the
// characters of one page and of one turn (a longer run of one speaker is split) (constants.PastMeetingTranscriptMaxBytes and
// constants.PastMeetingTranscriptMaxPageChars in production; tests pass small values).
func NewPastMeetingTranscriptService(records domain.RecordingRecordReader, fetcher domain.RecordingFileStreamer, maxBytes int64, maxPageChars int) *PastMeetingTranscriptService {
	return &PastMeetingTranscriptService{records: records, fetcher: fetcher, maxBytes: maxBytes, maxPageChars: maxPageChars}
}

// WithRecordLimit caps the bytes read from all of a record's TRANSCRIPT files
// together (constants.PastMeetingTranscriptMaxRecordBytes in production); 0 (the
// default) sets no bound. A record over it is refused whole. It returns s.
func (s *PastMeetingTranscriptService) WithRecordLimit(maxRecordBytes int64) *PastMeetingTranscriptService {
	s.maxRecordBytes = maxRecordBytes
	return s
}

// WithCache keeps the parsed transcript in the shared text cache, keyed by the
// record's transcript files; nil (the default) caches nothing. It returns s.
func (s *PastMeetingTranscriptService) WithCache(cache *textcache.Cache) *PastMeetingTranscriptService {
	s.cache = cache
	return s
}

// WithFetchLimit sets the per-caller limit on requests that fetch the transcript
// files; nil (the default) sets none. It returns s.
func (s *PastMeetingTranscriptService) WithFetchLimit(limiter *ratelimit.Limiter) *PastMeetingTranscriptService {
	s.limiter = limiter
	return s
}

// WithFetchGate sets the bound on requests that fetch and parse files at once,
// across all callers; nil (the default) sets none. It returns s.
func (s *PastMeetingTranscriptService) WithFetchGate(gate *ratelimit.Gate) *PastMeetingTranscriptService {
	s.gate = gate
	return s
}

// GetPastMeetingTranscript returns one page of a past meeting's transcript: the turns
// [offset, offset+limit) over all sessions, cut short so the page's speakers and
// texts stay under maxPageChars characters, never empty while turns remain.
//
// Outcomes: an ID outside [0-9A-Za-z:_-] or a window out of range is a validation
// error (400). No recording record, a soft-deleted one, a transcript tombstone
// (transcript_deleted_at) or no TRANSCRIPT file is not found (404), and the route
// never says whether the past meeting itself exists. A transcript file the provider
// answers 403, 404 or 410 for, or answers with an HTML page, is gone (410). A nil
// reader, a KV read failure, or any other failure to fetch a file as WebVTT is
// unavailable (503), as is a request that would fetch while the service already
// runs as many fetches as its gate allows, and a record that does not decode is internal (500). One failing file fails the whole request, so a
// partial transcript is never returned.
func (s *PastMeetingTranscriptService) GetPastMeetingTranscript(ctx context.Context, pastMeetingID string, window PastMeetingTranscriptWindow) (*itx.PastMeetingTranscriptResponse, error) {
	if err := validateRecordingFileRequest(pastMeetingID, window.Limit, window.Offset, constants.PastMeetingTranscriptMaxLimit); err != nil {
		return nil, err
	}
	if s.records == nil {
		slog.WarnContext(ctx, "past meeting transcript requested but no recording record reader is configured",
			"meeting_and_occurrence_id", pastMeetingID)
		return nil, domain.NewUnavailableError(msgTranscriptFetchFailed)
	}

	sessions, err := s.fetchTranscript(ctx, pastMeetingID)
	if err != nil {
		return nil, err
	}
	return buildTranscriptPage(pastMeetingID, sessions, window, s.maxPageChars), nil
}

// fetchTranscript reads the recording record and fetches and parses every
// TRANSCRIPT file of it, in session order, through the shared cache when one is set.
// The record is read on every request.
func (s *PastMeetingTranscriptService) fetchTranscript(ctx context.Context, pastMeetingID string) ([]transcriptSession, error) {
	record, err := s.records.GetRecordingRecord(ctx, pastMeetingID)
	if err != nil {
		switch {
		case errors.Is(err, domain.ErrRecordingRecordNotFound):
			return nil, domain.NewNotFoundError(msgNoTranscript)
		case domain.GetErrorType(err) == domain.ErrorTypeInternal:
			// The reader's own message names the saved chat; this route has its own.
			// The reader has already logged the failure.
			return nil, domain.NewInternalError(msgTranscriptRecordUndecoded)
		default:
			// Unavailable, classified and logged by the reader.
			return nil, err
		}
	}
	if record.TranscriptDeletedAt != "" {
		// A tombstone: ITX deleted the transcript, whatever file entries remain.
		return nil, domain.NewNotFoundError(msgNoTranscript)
	}

	files := selectRecordingFiles(record.RecordingFiles, constants.RecordingFileTypeTranscript)
	if len(files) == 0 {
		return nil, domain.NewNotFoundError(msgNoTranscript)
	}
	if s.overRecordLimit(files) {
		// Refused before any fetch, from the sizes the record gives; the fetch
		// enforces the bound on what is actually read.
		slog.WarnContext(ctx, "transcript files exceed the per-record bound",
			"meeting_and_occurrence_id", pastMeetingID, "session_count", len(files))
		return nil, domain.NewUnavailableError(msgTranscriptFetchFailed)
	}
	// Refused while the replica runs as many fetches as it allows: a short wait helps.
	busy := domain.NewUnavailableError(msgTranscriptFetchFailed).WithRetryAfter(constants.TextFetchRetryAfterBusy)
	if s.cache == nil {
		place, err := enterFetch(ctx, s.gate, s.limiter, busy)
		if err != nil {
			return nil, err
		}
		defer place.done()
		return s.fetchSessions(ctx, pastMeetingID, files)
	}

	// The record was read above on this request, so a tombstone or a removed file
	// is answered before the cache; the key names the files, so a changed set of
	// files is read again.
	key := transcriptCacheKey(pastMeetingID, files)
	var place *fetchPlace
	if !s.cache.Contains(key) {
		// Only a request that goes on to fetch takes a place and counts against the
		// caller's limit.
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
		sessions, err := s.fetchSessions(loadCtx, pastMeetingID, files)
		if err != nil {
			return nil, 0, err
		}
		return sessions, transcriptSessionsSize(sessions), nil
	})
	if err != nil {
		var domainErr *domain.DomainError
		if !errors.As(err, &domainErr) {
			// The request ended while it waited for the fetch: not the caller's fault.
			return nil, domain.NewUnavailableError(msgTranscriptFetchFailed)
		}
		return nil, err
	}
	return value.([]transcriptSession), nil
}

// fetchSessions fetches and parses every transcript file, in order, reading each
// body as it arrives. The sessions keep no link: the cache holds them.
func (s *PastMeetingTranscriptService) fetchSessions(ctx context.Context, pastMeetingID string, files []models.RecordingFile) ([]transcriptSession, error) {
	sessions := make([]transcriptSession, 0, len(files))
	left := s.maxRecordBytes // what the record's bound leaves; unused when 0
	for i, file := range files {
		limit := s.maxBytes
		byRecord := false // whether the record's bound, not the file's, caps this read
		if s.maxRecordBytes > 0 && left < limit {
			limit, byRecord = left, true
		}
		var turns []webvtt.Turn
		var capped bool
		var read int64
		var err error
		if byRecord && limit <= 0 {
			err = errOverRecordLimit // the earlier files used the whole bound
		} else {
			// Fetched sequentially, each under its own timeout. The fetcher's errors
			// carry no URL, so they are safe to log; the client gets a fixed message.
			err = s.fetcher.StreamText(ctx, file.DownloadURL, limit, func(body io.Reader, truncated func() bool) error {
				counted := &countingReader{r: body}
				var err error
				if turns, err = webvtt.ReadTurns(counted, truncated, s.maxPageChars); err != nil {
					if byRecord && errors.Is(err, webvtt.ErrNotWebVTT) {
						// Too little of the bound left to read even the signature: read
						// on to learn whether the bound cut the file.
						if _, drainErr := io.Copy(io.Discard, counted); drainErr == nil && truncated() {
							return errOverRecordLimit
						}
					}
					return err
				}
				capped, read = truncated(), counted.n
				if capped && byRecord {
					return errOverRecordLimit
				}
				return nil
			})
		}
		switch {
		case errors.Is(err, errOverRecordLimit):
			// The record's files together are over its bound: refused whole, never
			// answered with part of them.
			slog.WarnContext(ctx, "transcript files exceed the per-record bound",
				"meeting_and_occurrence_id", pastMeetingID, "session_index", i, "session_count", len(files))
			return nil, domain.NewUnavailableError(msgTranscriptFetchFailed)
		case errors.Is(err, webvtt.ErrNotWebVTT):
			// Not a WebVTT document: the error carries nothing of the body.
			slog.With(logging.ErrKey, err).WarnContext(ctx, "transcript file is not WebVTT",
				"meeting_and_occurrence_id", pastMeetingID, "session_index", i, "session_count", len(files))
			return nil, domain.NewUnavailableError(msgTranscriptFetchFailed)
		case err != nil:
			slog.With(logging.ErrKey, err).WarnContext(ctx, "failed to fetch transcript file",
				"meeting_and_occurrence_id", pastMeetingID, "session_index", i, "session_count", len(files))
			if providerNoLongerServes(err) {
				return nil, domain.NewGoneError(msgTranscriptGone)
			}
			return nil, domain.NewUnavailableError(msgTranscriptFetchFailed)
		}
		left -= read
		kept := file
		kept.DownloadURL, kept.PlayURL = "", ""
		sessions = append(sessions, transcriptSession{file: kept, turns: turns, truncated: capped})
	}
	return sessions, nil
}

// overRecordLimit reports whether the sizes the record gives for its transcript
// files, each counted up to the per-file cap, are over the record's bound. A file
// with no recorded size counts nothing here; the fetch bounds what it reads.
func (s *PastMeetingTranscriptService) overRecordLimit(files []models.RecordingFile) bool {
	if s.maxRecordBytes <= 0 {
		return false
	}
	var total int64
	for _, f := range files {
		total += min(max(f.FileSize, 0), s.maxBytes)
	}
	return total > s.maxRecordBytes
}

// countingReader counts the bytes read through it.
type countingReader struct {
	r io.Reader
	n int64
}

func (c *countingReader) Read(p []byte) (int, error) {
	n, err := c.r.Read(p)
	c.n += int64(n)
	return n, err
}

// transcriptCacheKey identifies a past meeting's transcript by its files: their
// ids and sizes, in session order.
func transcriptCacheKey(pastMeetingID string, files []models.RecordingFile) string {
	var b strings.Builder
	b.WriteString("transcript:" + pastMeetingID)
	for _, f := range files {
		b.WriteString("|" + f.ID + ":" + strconv.FormatInt(f.FileSize, 10))
	}
	return b.String()
}

// transcriptSessionsSize estimates the memory the parsed sessions hold, for the
// cache's bound: the text of every turn plus a fixed overhead per turn.
func transcriptSessionsSize(sessions []transcriptSession) int64 {
	var n int64
	for _, s := range sessions {
		for _, t := range s.turns {
			n += int64(len(t.Start)+len(t.Speaker)+len(t.Text)) + 64
		}
		n += 256
	}
	return n
}

// providerNoLongerServes reports whether a fetch error says the link itself no
// longer serves the file, which a retry does not fix: the provider refused it (403,
// 404 or 410), or answered it with an HTML page instead of the file (how the
// provider answers an expired link: a 200 error page). Every other failure (a
// timeout, a connection failure, any other status, another wrong media type) is
// treated as transient.
func providerNoLongerServes(err error) bool {
	if errors.Is(err, domain.ErrRecordingFileHTML) {
		return true
	}
	status, ok := domain.RecordingFileHTTPStatus(err)
	return ok && (status == http.StatusForbidden || status == http.StatusNotFound || status == http.StatusGone)
}

// buildTranscriptPage numbers the turns of all sessions in order and applies the
// window and the page's character bound. The sessions copy only timestamps from the
// file entries: no link, size or identifier.
func buildTranscriptPage(pastMeetingID string, sessions []transcriptSession, window PastMeetingTranscriptWindow, maxPageChars int) *itx.PastMeetingTranscriptResponse {
	resp := &itx.PastMeetingTranscriptResponse{
		MeetingAndOccurrenceID: pastMeetingID,
		Offset:                 window.Offset,
		Speakers:               []string{},
		Sessions:               make([]itx.PastMeetingTranscriptSession, 0, len(sessions)),
		Turns:                  []itx.PastMeetingTranscriptTurn{},
	}

	seen := map[string]bool{}
	pageChars := 0
	index := 0 // position of the current turn over all sessions
	full := false
	for si, session := range sessions {
		resp.Truncated = resp.Truncated || session.truncated
		resp.Sessions = append(resp.Sessions, itx.PastMeetingTranscriptSession{
			RecordingStart: session.file.RecordingStart,
			RecordingEnd:   session.file.RecordingEnd,
			TurnCount:      len(session.turns),
		})
		for _, turn := range session.turns {
			if turn.Speaker != "" && !seen[turn.Speaker] {
				seen[turn.Speaker] = true
				resp.Speakers = append(resp.Speakers, turn.Speaker)
			}
			if index >= window.Offset && !full {
				chars := utf8.RuneCountInString(turn.Speaker) + utf8.RuneCountInString(turn.Text)
				inLimit := len(resp.Turns) < window.Limit
				// The first turn of a page is always returned, whatever its size.
				fits := len(resp.Turns) == 0 || pageChars+chars < maxPageChars
				if inLimit && fits {
					resp.Turns = append(resp.Turns, itx.PastMeetingTranscriptTurn{
						Session: si,
						Offset:  turn.Start,
						Speaker: turn.Speaker,
						Text:    turn.Text,
					})
					pageChars += chars
				} else {
					next := index
					resp.NextOffset = &next
					full = true
				}
			}
			index++
		}
	}
	resp.TotalTurns = index
	return resp
}
