// Copyright The Linux Foundation and each contributor to LFX.
// SPDX-License-Identifier: MIT

package itx

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/linuxfoundation/lfx-v2-meeting-service/internal/domain"
	"github.com/linuxfoundation/lfx-v2-meeting-service/internal/extractproc"
	"github.com/linuxfoundation/lfx-v2-meeting-service/internal/ratelimit"
	"github.com/linuxfoundation/lfx-v2-meeting-service/internal/textcache"
	"github.com/linuxfoundation/lfx-v2-meeting-service/internal/textextract"
	"github.com/linuxfoundation/lfx-v2-meeting-service/pkg/constants"
	"github.com/linuxfoundation/lfx-v2-meeting-service/pkg/models/itx"
)

const (
	textAttachmentID = "00000000-0000-0000-0000-000000000001"
	textMeetingID    = "96365872728"
	textPastID       = "96365872728-1630560600000"
	textLink         = "https://files.example.com/a?X-Amz-Signature=secret-sig"
)

// textMeetingAttachments serves one meeting attachment record and its link.
type textMeetingAttachments struct {
	domain.ITXMeetingAttachmentClient
	record      *itx.MeetingAttachment
	err         error
	linkErr     error
	reads       int
	linkReads   int
	lastParent  string
	lastAttachm string
}

func (f *textMeetingAttachments) GetMeetingAttachment(_ context.Context, meetingID, attachmentID string) (*itx.MeetingAttachment, error) {
	f.reads++
	f.lastParent, f.lastAttachm = meetingID, attachmentID
	if f.err != nil {
		return nil, f.err
	}
	r := *f.record
	return &r, nil
}

func (f *textMeetingAttachments) GetMeetingAttachmentDownloadURL(context.Context, string, string) (*itx.AttachmentDownloadResponse, error) {
	f.linkReads++
	if f.linkErr != nil {
		return nil, f.linkErr
	}
	return &itx.AttachmentDownloadResponse{DownloadURL: textLink}, nil
}

// textPastAttachments serves one past meeting attachment record and its link.
type textPastAttachments struct {
	domain.ITXPastMeetingAttachmentClient
	record     *itx.PastMeetingAttachment
	lastParent string
}

func (f *textPastAttachments) GetPastMeetingAttachment(_ context.Context, id, _ string) (*itx.PastMeetingAttachment, error) {
	f.lastParent = id
	r := *f.record
	return &r, nil
}

func (f *textPastAttachments) GetPastMeetingAttachmentDownloadURL(context.Context, string, string) (*itx.AttachmentDownloadResponse, error) {
	return &itx.AttachmentDownloadResponse{DownloadURL: textLink}, nil
}

type textFetcher struct {
	data     []byte
	err      error
	fetches  int
	lastLink string
	lastMax  int64
}

func (f *textFetcher) FetchFile(_ context.Context, link string, maxBytes int64, dst io.Writer) error {
	f.fetches++
	f.lastLink, f.lastMax = link, maxBytes
	if f.err != nil {
		return f.err
	}
	_, err := dst.Write(f.data)
	return err
}

type textExtractor struct {
	result     textextract.Result
	err        error
	calls      int
	lastFormat textextract.Format
}

func (e *textExtractor) Extract(ctx context.Context, format textextract.Format, fetch extractproc.FetchFunc) (textextract.Result, error) {
	e.calls++
	e.lastFormat = format
	if err := fetch(ctx, io.Discard); err != nil {
		return textextract.Result{}, err
	}
	return e.result, e.err
}

func meetingFileRecord() *itx.MeetingAttachment {
	return &itx.MeetingAttachment{
		ID: textAttachmentID, MeetingID: textMeetingID, Type: "file", Category: "Presentation",
		Name: "Board deck Q4.pdf", FileName: "board-deck.pdf", FileSize: 1234,
		FileURL: "meetings/96365872728/board-deck.pdf", FileUploaded: true, FileUploadStatus: "completed",
		FileContentType: "application/pdf", UpdatedAt: "2026-12-01T10:00:00Z", FileUploadedAt: "2026-12-01T10:00:00Z",
		CreatedBy:      &itx.CreatedUpdatedBy{Username: "alice", Email: "alice@example.com", Name: "Alice Example"},
		FileUploadedBy: &itx.CreatedUpdatedBy{Username: "alice", Email: "alice@example.com", Name: "Alice Example"},
	}
}

type textHarness struct {
	svc       *AttachmentTextService
	meetings  *textMeetingAttachments
	past      *textPastAttachments
	fetcher   *textFetcher
	extractor *textExtractor
}

func newTextHarness() *textHarness {
	h := &textHarness{
		meetings: &textMeetingAttachments{record: meetingFileRecord()},
		past: &textPastAttachments{record: &itx.PastMeetingAttachment{
			ID: textAttachmentID, MeetingAndOccurrenceID: textPastID, Type: "file", Name: "Minutes.docx",
			FileName: "minutes.docx", FileSize: 99, FileUploadStatus: "completed", FileContentType: "application/octet-stream",
			UpdatedAt: "2026-12-02T10:00:00Z",
		}},
		fetcher:   &textFetcher{data: []byte("%PDF-")},
		extractor: &textExtractor{result: textextract.Result{Text: "[page 1]\nAgenda", PageCount: 1}},
	}
	h.svc = NewAttachmentTextService(h.meetings, h.past, h.fetcher, h.extractor,
		textcache.New(32<<20, 10<<20, 15*time.Minute),
		AttachmentTextConfig{MaxFileBytes: constants.AttachmentTextMaxFileBytes, BreakWindow: constants.AttachmentTextBreakWindow})
	return h
}

var defaultTextWindow = AttachmentTextWindow{Offset: 0, Limit: constants.AttachmentTextDefaultLimit}

func TestAttachmentTextService_Get(t *testing.T) {
	ctx := context.Background()

	t.Run("a meeting attachment's text, with the record's name and type and nothing else of it", func(t *testing.T) {
		h := newTextHarness()
		resp, err := h.svc.GetMeetingAttachmentText(ctx, textMeetingID, textAttachmentID, defaultTextWindow)
		require.NoError(t, err)

		assert.Equal(t, &itx.AttachmentTextResponse{
			AttachmentID: textAttachmentID, Name: "Board deck Q4.pdf", FileContentType: "application/pdf",
			PageCount: 1, TotalChars: utf8.RuneCountInString("[page 1]\nAgenda"), Offset: 0, Text: "[page 1]\nAgenda",
		}, resp)
		assert.Equal(t, textextract.FormatPDF, h.extractor.lastFormat)
		assert.Equal(t, textLink, h.fetcher.lastLink, "the file comes from the download route's presigned link")
		assert.Equal(t, constants.AttachmentTextMaxFileBytes, h.fetcher.lastMax)
		assert.Equal(t, textMeetingID, h.meetings.lastParent)

		body, err := json.Marshal(resp)
		require.NoError(t, err)
		for _, absent := range []string{"https", "secret-sig", "board-deck.pdf", "meetings/", "alice", "example.com", "file_url", "uploaded_by"} {
			assert.NotContains(t, string(body), absent, "no link, storage key, file name or uploader in the response")
		}
	})

	t.Run("a past meeting attachment goes through the past meeting client; a generic type is read by the file name", func(t *testing.T) {
		h := newTextHarness()
		_, err := h.svc.GetPastMeetingAttachmentText(ctx, textPastID, textAttachmentID, defaultTextWindow)
		require.NoError(t, err)
		assert.Equal(t, textPastID, h.past.lastParent)
		assert.Equal(t, textextract.FormatDOCX, h.extractor.lastFormat)
		assert.Zero(t, h.meetings.reads)
	})

	t.Run("the cache serves the next request; the metadata read still runs every time", func(t *testing.T) {
		h := newTextHarness()
		for i := 0; i < 3; i++ {
			_, err := h.svc.GetMeetingAttachmentText(ctx, textMeetingID, textAttachmentID, AttachmentTextWindow{Offset: i, Limit: 1000})
			require.NoError(t, err)
		}
		assert.Equal(t, 3, h.meetings.reads)
		assert.Equal(t, 1, h.meetings.linkReads)
		assert.Equal(t, 1, h.fetcher.fetches)
		assert.Equal(t, 1, h.extractor.calls)
	})

	t.Run("a replaced file is a new key: updated_at, file_uploaded_at, file_size or the format changing reads it again", func(t *testing.T) {
		h := newTextHarness()
		_, _ = h.svc.GetMeetingAttachmentText(ctx, textMeetingID, textAttachmentID, defaultTextWindow)
		changes := []func(r *itx.MeetingAttachment){
			func(r *itx.MeetingAttachment) { r.UpdatedAt = "2026-12-03T10:00:00Z" },
			func(r *itx.MeetingAttachment) { r.FileUploadedAt = "2026-12-03T11:00:00Z" },
			func(r *itx.MeetingAttachment) { r.FileSize = 4321 },
			func(r *itx.MeetingAttachment) { r.FileContentType = "text/plain" },
		}
		for i, change := range changes {
			change(h.meetings.record)
			_, err := h.svc.GetMeetingAttachmentText(ctx, textMeetingID, textAttachmentID, defaultTextWindow)
			require.NoError(t, err)
			assert.Equal(t, i+2, h.extractor.calls)
		}
	})

	t.Run("a deleted attachment answers 404 even while its text is cached", func(t *testing.T) {
		h := newTextHarness()
		_, err := h.svc.GetMeetingAttachmentText(ctx, textMeetingID, textAttachmentID, defaultTextWindow)
		require.NoError(t, err)
		h.meetings.err = domain.NewNotFoundError("attachment not found")
		_, err = h.svc.GetMeetingAttachmentText(ctx, textMeetingID, textAttachmentID, defaultTextWindow)
		assertDomainError(t, err, domain.ErrorTypeNotFound, "no readable file for this attachment")
	})

	t.Run("a failed load is not cached", func(t *testing.T) {
		h := newTextHarness()
		h.fetcher.err = errors.New("timeout")
		_, err := h.svc.GetMeetingAttachmentText(ctx, textMeetingID, textAttachmentID, defaultTextWindow)
		assertDomainError(t, err, domain.ErrorTypeUnavailable, "file could not be retrieved; please retry")
		h.fetcher.err = nil
		_, err = h.svc.GetMeetingAttachmentText(ctx, textMeetingID, textAttachmentID, defaultTextWindow)
		require.NoError(t, err)
		assert.Equal(t, 2, h.fetcher.fetches)
	})

	t.Run("errors map to their type and the contract's messages", func(t *testing.T) {
		for _, tc := range []struct {
			name      string
			setup     func(h *textHarness)
			parentID  string
			window    AttachmentTextWindow
			wantType  domain.ErrorType
			wantMsg   string
			wantFetch bool
		}{
			{"invalid meeting id", nil, "963/65", defaultTextWindow, domain.ErrorTypeValidation, "invalid meeting ID", false},
			{"limit below the minimum", nil, textMeetingID, AttachmentTextWindow{Limit: 999}, domain.ErrorTypeValidation, "limit must be between 1000 and 36000", false},
			{"limit above the maximum", nil, textMeetingID, AttachmentTextWindow{Limit: 36001}, domain.ErrorTypeValidation, "limit must be between 1000 and 36000", false},
			{"negative offset", nil, textMeetingID, AttachmentTextWindow{Offset: -1, Limit: 1000}, domain.ErrorTypeValidation, "offset must be 0 or greater", false},
			{"no such attachment", func(h *textHarness) { h.meetings.err = domain.NewNotFoundError("x") }, textMeetingID, defaultTextWindow, domain.ErrorTypeNotFound, "no readable file for this attachment", false},
			{"ITX unavailable", func(h *textHarness) { h.meetings.err = domain.NewUnavailableError("ITX service request failed") }, textMeetingID, defaultTextWindow, domain.ErrorTypeUnavailable, "file could not be retrieved; please retry", false},
			{"ITX internal error", func(h *textHarness) { h.meetings.err = domain.NewInternalError("HTTP 500 error") }, textMeetingID, defaultTextWindow, domain.ErrorTypeUnavailable, "file could not be retrieved; please retry", false},
			{"a link attachment", func(h *textHarness) { h.meetings.record.Type = "link" }, textMeetingID, defaultTextWindow, domain.ErrorTypeUnprocessable, "this attachment is a link, not a stored file; its text is not read here", false},
			{"an upload not completed", func(h *textHarness) { h.meetings.record.FileUploadStatus = "ongoing" }, textMeetingID, defaultTextWindow, domain.ErrorTypeNotFound, "this file was never fully uploaded", false},
			{"a failed upload", func(h *textHarness) { h.meetings.record.FileUploadStatus = "failed" }, textMeetingID, defaultTextWindow, domain.ErrorTypeNotFound, "this file was never fully uploaded", false},
			{"a link attachment never fully uploaded is still a link", func(h *textHarness) {
				h.meetings.record.Type, h.meetings.record.FileUploadStatus = "link", ""
			}, textMeetingID, defaultTextWindow, domain.ErrorTypeUnprocessable, "this attachment is a link, not a stored file; its text is not read here", false},
			{"the storage no longer has a file recorded as uploaded", func(h *textHarness) {
				h.fetcher.err = fmt.Errorf("status: %w: HTTP 403", domain.ErrFileGone)
			}, textMeetingID, defaultTextWindow, domain.ErrorTypeGone, "this file is no longer stored", true},
			{"a password-protected file", func(h *textHarness) { h.extractor.err = textextract.ErrEncrypted }, textMeetingID, defaultTextWindow, domain.ErrorTypeUnprocessable, "this file is password-protected", true},
			{"a damaged file, or one not of its claimed type", func(h *textHarness) { h.extractor.err = textextract.ErrDamaged }, textMeetingID, defaultTextWindow, domain.ErrorTypeUnprocessable, "this file is damaged or is not the type it claims", true},
			{"a file past the archive limits", func(h *textHarness) { h.extractor.err = textextract.ErrTooComplex }, textMeetingID, defaultTextWindow, domain.ErrorTypeUnprocessable, "this file is too complex to read within the service's limits", true},
			{"a type not in the table", func(h *textHarness) { h.meetings.record.FileContentType = "image/png" }, textMeetingID, defaultTextWindow, domain.ErrorTypeUnsupportedMediaType, "this file type cannot be read as text", false},
			{"recorded size over the cap, refused before the download", func(h *textHarness) { h.meetings.record.FileSize = constants.AttachmentTextMaxFileBytes + 1 }, textMeetingID, defaultTextWindow, domain.ErrorTypeUnprocessable, "this file is too large to read as text", false},
			{"streamed size over the cap", func(h *textHarness) { h.fetcher.err = domain.ErrFileTooLarge }, textMeetingID, defaultTextWindow, domain.ErrorTypeUnprocessable, "this file is too large to read as text", true},
			{"file host fails", func(h *textHarness) { h.fetcher.err = errors.New("HTTP 503") }, textMeetingID, defaultTextWindow, domain.ErrorTypeUnavailable, "file could not be retrieved; please retry", true},
			{"no text in the file", func(h *textHarness) { h.extractor.err = textextract.ErrNoText }, textMeetingID, defaultTextWindow, domain.ErrorTypeUnprocessable, "no text could be extracted from this file", true},
			{"extraction killed at its budget or memory limit", func(h *textHarness) { h.extractor.err = extractproc.ErrFailed }, textMeetingID, defaultTextWindow, domain.ErrorTypeUnprocessable, "this file is too complex to read within the service's limits", true},
			{"no extraction slot free", func(h *textHarness) { h.extractor.err = extractproc.ErrBusy }, textMeetingID, defaultTextWindow, domain.ErrorTypeUnavailable, "file could not be retrieved; please retry", true},
			{"the extraction cannot run (a deployment fault, not the file)", func(h *textHarness) { h.extractor.err = extractproc.ErrUnavailable }, textMeetingID, defaultTextWindow, domain.ErrorTypeUnavailable, "file could not be retrieved; please retry", true},
			{"the child calls the format unsupported", func(h *textHarness) { h.extractor.err = textextract.ErrUnsupported }, textMeetingID, defaultTextWindow, domain.ErrorTypeUnsupportedMediaType, "this file type cannot be read as text", true},
			{"deleted before the link was asked for", func(h *textHarness) { h.meetings.linkErr = domain.NewNotFoundError("x") }, textMeetingID, defaultTextWindow, domain.ErrorTypeNotFound, "no readable file for this attachment", false},
			{"link request fails", func(h *textHarness) { h.meetings.linkErr = domain.NewUnavailableError("x") }, textMeetingID, defaultTextWindow, domain.ErrorTypeUnavailable, "file could not be retrieved; please retry", false},
		} {
			t.Run(tc.name, func(t *testing.T) {
				h := newTextHarness()
				if tc.setup != nil {
					tc.setup(h)
				}
				_, err := h.svc.GetMeetingAttachmentText(ctx, tc.parentID, textAttachmentID, tc.window)
				assertDomainError(t, err, tc.wantType, tc.wantMsg)
				assert.Equal(t, tc.wantFetch, h.fetcher.fetches > 0)
				assert.NotContains(t, err.Error(), "secret-sig")
			})
		}
	})

	t.Run("routes off in this environment: 503 before any read", func(t *testing.T) {
		h := newTextHarness()
		svc := NewAttachmentTextService(h.meetings, h.past, h.fetcher, nil, textcache.New(1<<20, 1<<20, time.Minute),
			AttachmentTextConfig{MaxFileBytes: constants.AttachmentTextMaxFileBytes, BreakWindow: constants.AttachmentTextBreakWindow})
		_, err := svc.GetMeetingAttachmentText(ctx, textMeetingID, textAttachmentID, defaultTextWindow)
		assertDomainError(t, err, domain.ErrorTypeUnavailable, "attachment text is not available in this environment")
		_, err = svc.GetPastMeetingAttachmentText(ctx, textPastID, textAttachmentID, defaultTextWindow)
		assertDomainError(t, err, domain.ErrorTypeUnavailable, "attachment text is not available in this environment")
		assert.Zero(t, h.meetings.reads)
		assert.Zero(t, h.fetcher.fetches)
	})

	t.Run("the fetch limit counts only requests that fetch: a cached text is served over it", func(t *testing.T) {
		h := newTextHarness()
		h.svc.WithFetchLimit(ratelimit.New(1, time.Minute))
		alice := context.WithValue(ctx, constants.PrincipalContextID, "alice")
		_, err := h.svc.GetMeetingAttachmentText(alice, textMeetingID, textAttachmentID, defaultTextWindow)
		require.NoError(t, err)
		// Cached: served, and not counted.
		_, err = h.svc.GetMeetingAttachmentText(alice, textMeetingID, textAttachmentID, defaultTextWindow)
		require.NoError(t, err)
		// Another file needs a fetch: over the limit, refused before the link or the fetch.
		h.meetings.record.FileSize = 4321
		_, err = h.svc.GetMeetingAttachmentText(alice, textMeetingID, textAttachmentID, defaultTextWindow)
		assertDomainError(t, err, domain.ErrorTypeTooManyRequests, "too many requests; please try again shortly")
		assert.Equal(t, 1, h.meetings.linkReads)
		assert.Equal(t, 1, h.fetcher.fetches)
		// Another caller has its own budget.
		bob := context.WithValue(ctx, constants.PrincipalContextID, "bob")
		_, err = h.svc.GetMeetingAttachmentText(bob, textMeetingID, textAttachmentID, defaultTextWindow)
		require.NoError(t, err)
		assert.Equal(t, 2, h.fetcher.fetches)
	})

	t.Run("the bound on fetches at once is shared: a full gate is 503 before the link or the fetch, a cached text is still served", func(t *testing.T) {
		h := newTextHarness()
		gate := ratelimit.NewGate(1)
		h.svc.WithFetchGate(gate).WithFetchLimit(ratelimit.New(1, time.Minute))
		alice := context.WithValue(ctx, constants.PrincipalContextID, "alice")
		_, err := h.svc.GetMeetingAttachmentText(alice, textMeetingID, textAttachmentID, defaultTextWindow)
		require.NoError(t, err)

		leave, ok := gate.TryEnter() // a transcript read takes the one place
		require.True(t, ok)
		_, err = h.svc.GetMeetingAttachmentText(alice, textMeetingID, textAttachmentID, defaultTextWindow)
		require.NoError(t, err, "a cached text takes no place")
		h.meetings.record.FileSize = 4321
		bob := context.WithValue(ctx, constants.PrincipalContextID, "bob")
		_, err = h.svc.GetMeetingAttachmentText(bob, textMeetingID, textAttachmentID, defaultTextWindow)
		assertDomainError(t, err, domain.ErrorTypeUnavailable, "file could not be retrieved; please retry")
		wait, ok := domain.RetryAfterOf(err)
		assert.True(t, ok, "a busy replica is worth waiting for")
		assert.Equal(t, constants.TextFetchRetryAfterBusy, wait)
		assert.Equal(t, 1, h.meetings.linkReads)
		assert.Equal(t, 1, h.fetcher.fetches)

		leave()
		_, err = h.svc.GetMeetingAttachmentText(bob, textMeetingID, textAttachmentID, defaultTextWindow)
		require.NoError(t, err, "the refused request spent none of the caller's budget")
		_, ok = gate.TryEnter()
		assert.True(t, ok, "the load gave its place back")
	})

	t.Run("a request answered before the cache (404, 415, 422 by size) is not counted", func(t *testing.T) {
		h := newTextHarness()
		h.svc.WithFetchLimit(ratelimit.New(1, time.Minute))
		h.meetings.record.FileContentType = "image/png"
		_, err := h.svc.GetMeetingAttachmentText(ctx, textMeetingID, textAttachmentID, defaultTextWindow)
		assertDomainError(t, err, domain.ErrorTypeUnsupportedMediaType, "this file type cannot be read as text")
		h.meetings.record.FileContentType = "application/pdf"
		_, err = h.svc.GetMeetingAttachmentText(ctx, textMeetingID, textAttachmentID, defaultTextWindow)
		require.NoError(t, err)
	})

	t.Run("a failed link request logs the error's LogMessage, not the upstream text", func(t *testing.T) {
		var logs bytes.Buffer
		previous := slog.Default()
		slog.SetDefault(slog.New(slog.NewJSONHandler(&logs, nil)))
		t.Cleanup(func() { slog.SetDefault(previous) })

		h := newTextHarness()
		linkErr := domain.NewInternalError("rejected alice@example.com")
		linkErr.LogMessage = "ITX returned HTTP 500 (internal)"
		h.meetings.linkErr = linkErr

		_, err := h.svc.GetMeetingAttachmentText(ctx, textMeetingID, textAttachmentID, defaultTextWindow)
		require.Error(t, err)
		assert.Contains(t, logs.String(), linkErr.LogMessage)
		assert.NotContains(t, logs.String(), "alice@example.com")
	})

	t.Run("an invalid past meeting id is a validation error", func(t *testing.T) {
		h := newTextHarness()
		_, err := h.svc.GetPastMeetingAttachmentText(ctx, "bad id", textAttachmentID, defaultTextWindow)
		assertDomainError(t, err, domain.ErrorTypeValidation, "invalid past meeting ID")
	})
}

func assertDomainError(t *testing.T, err error, wantType domain.ErrorType, wantMsg string) {
	t.Helper()
	require.Error(t, err)
	assert.Equal(t, wantType, domain.GetErrorType(err))
	assert.Equal(t, wantMsg, err.Error(), "the client sees exactly the contract's message")
}

func TestPageText(t *testing.T) {
	t.Run("the whole text when it fits; no next offset", func(t *testing.T) {
		page, next, total := pageText("short text", 0, 1000, 2000)
		assert.Equal(t, "short text", page)
		assert.Nil(t, next)
		assert.Equal(t, 10, total)
	})

	t.Run("past the end is empty with no next offset", func(t *testing.T) {
		page, next, total := pageText("abc", 3, 1000, 2000)
		assert.Equal(t, "", page)
		assert.Nil(t, next)
		assert.Equal(t, 3, total)
	})

	t.Run("a page ends after the last line break in its tail", func(t *testing.T) {
		text := strings.Repeat("a", 900) + "\n" + strings.Repeat("b", 50) + " " + strings.Repeat("c", 200)
		page, next, _ := pageText(text, 0, 1000, 200)
		require.NotNil(t, next)
		assert.Equal(t, strings.Repeat("a", 900)+"\n", page)
		assert.Equal(t, 901, *next)
	})

	t.Run("without a line break, after the last whitespace", func(t *testing.T) {
		text := strings.Repeat("a", 950) + " " + strings.Repeat("c", 200)
		page, next, _ := pageText(text, 0, 1000, 200)
		require.NotNil(t, next)
		assert.Equal(t, strings.Repeat("a", 950)+" ", page)
		assert.Equal(t, 951, *next)
	})

	t.Run("a break before the tail is not used: a hard cut at the limit", func(t *testing.T) {
		text := strings.Repeat("a", 100) + "\n" + strings.Repeat("b", 2000)
		page, next, _ := pageText(text, 0, 1000, 200)
		require.NotNil(t, next)
		assert.Equal(t, 1000, utf8.RuneCountInString(page))
		assert.Equal(t, 1000, *next)
	})

	t.Run("offsets count characters, not bytes", func(t *testing.T) {
		text := strings.Repeat("é", 1500)
		page, next, total := pageText(text, 10, 1000, 200)
		assert.Equal(t, 1500, total)
		assert.Equal(t, strings.Repeat("é", 1000), page)
		require.NotNil(t, next)
		assert.Equal(t, 1010, *next)
	})

	t.Run("pages chained by next_offset rebuild the text, each within the limit", func(t *testing.T) {
		var b strings.Builder
		for i := 0; b.Len() < 200_000; i++ {
			b.WriteString(strings.Repeat("wörd ", i%40))
			if i%7 == 0 {
				b.WriteString("\n")
			}
			b.WriteString(strings.Repeat("x", i%3000))
		}
		text := b.String()
		var rebuilt strings.Builder
		offset, pages := 0, 0
		for {
			page, next, total := pageText(text, offset, 1000, 2000)
			assert.LessOrEqual(t, utf8.RuneCountInString(page), 1000)
			rebuilt.WriteString(page)
			pages++
			if next == nil {
				assert.Equal(t, utf8.RuneCountInString(text), total)
				break
			}
			require.Greater(t, *next, offset, "paging always advances")
			offset = *next
		}
		assert.Equal(t, text, rebuilt.String())
		assert.Greater(t, pages, 100)
	})
}
