// Copyright The Linux Foundation and each contributor to LFX.
// SPDX-License-Identifier: MIT

package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"strconv"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	goahttp "goa.design/goa/v3/http"
	"goa.design/goa/v3/security"

	genhttp "github.com/linuxfoundation/lfx-v2-meeting-service/gen/http/meeting_service/server"
	meetingsvc "github.com/linuxfoundation/lfx-v2-meeting-service/gen/meeting_service"
	"github.com/linuxfoundation/lfx-v2-meeting-service/internal/domain"
	"github.com/linuxfoundation/lfx-v2-meeting-service/internal/extractproc"
	"github.com/linuxfoundation/lfx-v2-meeting-service/internal/ratelimit"
	itxservice "github.com/linuxfoundation/lfx-v2-meeting-service/internal/service/itx"
	"github.com/linuxfoundation/lfx-v2-meeting-service/internal/textcache"
	"github.com/linuxfoundation/lfx-v2-meeting-service/internal/textextract"
	"github.com/linuxfoundation/lfx-v2-meeting-service/internal/textextract/textextracttest"
	"github.com/linuxfoundation/lfx-v2-meeting-service/pkg/constants"
	"github.com/linuxfoundation/lfx-v2-meeting-service/pkg/models/itx"
)

// TestMain starts this test binary in extraction mode when a test runs it as an
// extraction child, exactly as main does for the service binary.
func TestMain(m *testing.M) {
	if extractproc.IsChild(os.Args) {
		os.Exit(extractproc.ChildMain(os.Args[2:], os.Stdout))
	}
	os.Exit(m.Run())
}

const (
	wireTextAttachmentID = "123e4567-e89b-42d3-a456-426614174001"
	wireTextMeetingPath  = "/itx/meetings/96365872728/attachments/" + wireTextAttachmentID + "/text"
	wireTextPastPath     = "/itx/past_meetings/96365872728-1630560600000/attachments/" + wireTextAttachmentID + "/text"
	wireTextLink         = "https://files.example.com/a?X-Amz-Signature=secret-sig"
)

type wireTextMeetingAttachments struct {
	domain.ITXMeetingAttachmentClient
	record *itx.MeetingAttachment
	err    error
}

func (f wireTextMeetingAttachments) GetMeetingAttachment(context.Context, string, string) (*itx.MeetingAttachment, error) {
	return f.record, f.err
}

func (f wireTextMeetingAttachments) GetMeetingAttachmentDownloadURL(context.Context, string, string) (*itx.AttachmentDownloadResponse, error) {
	return &itx.AttachmentDownloadResponse{DownloadURL: wireTextLink}, nil
}

// wireTextMeetingAttachmentsSwitch serves its records in turn, one per metadata read
// (the last one once the others are used), so that each request names another file.
type wireTextMeetingAttachmentsSwitch struct {
	domain.ITXMeetingAttachmentClient
	records []*itx.MeetingAttachment
	reads   int
}

func (f *wireTextMeetingAttachmentsSwitch) GetMeetingAttachment(context.Context, string, string) (*itx.MeetingAttachment, error) {
	r := f.records[min(f.reads, len(f.records)-1)]
	f.reads++
	return r, nil
}

func (f *wireTextMeetingAttachmentsSwitch) GetMeetingAttachmentDownloadURL(context.Context, string, string) (*itx.AttachmentDownloadResponse, error) {
	return &itx.AttachmentDownloadResponse{DownloadURL: wireTextLink}, nil
}

type wireTextPastAttachments struct {
	domain.ITXPastMeetingAttachmentClient
	record *itx.PastMeetingAttachment
}

func (f wireTextPastAttachments) GetPastMeetingAttachment(context.Context, string, string) (*itx.PastMeetingAttachment, error) {
	return f.record, nil
}

func (f wireTextPastAttachments) GetPastMeetingAttachmentDownloadURL(context.Context, string, string) (*itx.AttachmentDownloadResponse, error) {
	return &itx.AttachmentDownloadResponse{DownloadURL: wireTextLink}, nil
}

type wireTextFetcher struct {
	data []byte
	err  error
}

func (f wireTextFetcher) FetchFile(_ context.Context, _ string, _ int64, dst io.Writer) error {
	if f.err != nil {
		return f.err
	}
	_, err := dst.Write(f.data)
	return err
}

type wireTextExtractor struct {
	result textextract.Result
	err    error
}

func (e wireTextExtractor) Extract(ctx context.Context, _ textextract.Format, fetch extractproc.FetchFunc) (textextract.Result, error) {
	if err := fetch(ctx, io.Discard); err != nil {
		return textextract.Result{}, err
	}
	return e.result, e.err
}

func wireTextRecord() *itx.MeetingAttachment {
	return &itx.MeetingAttachment{
		ID: wireTextAttachmentID, MeetingID: "96365872728", Type: "file", Name: "Board deck Q4.pdf",
		FileName: "board-deck.pdf", FileSize: 1234, FileURL: "meetings/96365872728/board-deck.pdf",
		FileUploadStatus: "completed", FileContentType: "application/pdf", UpdatedAt: "2026-12-01T10:00:00Z",
		FileUploadedBy: &itx.CreatedUpdatedBy{Username: "alice", Email: "alice@example.com"},
	}
}

// newTextWireHandler mounts the generated text handlers of both parents, and the
// meeting attachment download handler beside them, the way server.go does, with the
// JWT check stubbed out to put a principal on the context.
func newTextWireHandler(t *testing.T, meetings domain.ITXMeetingAttachmentClient, fetcher domain.FileFetcher, extractor itxservice.TextExtractor, itxFake *fakeITX) http.Handler {
	t.Helper()
	return newTextWireHandlerWithLimit(t, meetings, fetcher, extractor, itxFake, nil)
}

// newTextWireHandlerWithLimit is newTextWireHandler with a per-caller fetch limit.
func newTextWireHandlerWithLimit(t *testing.T, meetings domain.ITXMeetingAttachmentClient, fetcher domain.FileFetcher, extractor itxservice.TextExtractor, itxFake *fakeITX, limiter *ratelimit.Limiter) http.Handler {
	t.Helper()
	api := newITXTestAPI(t, itxFake)
	api.itxAttachmentTextService = itxservice.NewAttachmentTextService(meetings,
		wireTextPastAttachments{record: &itx.PastMeetingAttachment{ID: wireTextAttachmentID, Type: "file", Name: "Minutes.md",
			FileUploadStatus: "completed", FileContentType: "text/markdown"}},
		fetcher, extractor, textcache.New(1<<20, 1<<20, time.Minute),
		itxservice.AttachmentTextConfig{MaxFileBytes: constants.AttachmentTextMaxFileBytes, BreakWindow: constants.AttachmentTextBreakWindow}).
		WithFetchLimit(limiter)

	mux := goahttp.NewMuxer()
	auth := func(ctx context.Context, _ string, _ *security.JWTScheme) (context.Context, error) {
		return context.WithValue(ctx, constants.PrincipalContextID, "test-user"), nil
	}
	genhttp.MountGetItxMeetingAttachmentTextHandler(mux, genhttp.NewGetItxMeetingAttachmentTextHandler(
		meetingsvc.NewGetItxMeetingAttachmentTextEndpoint(api, auth), mux, goahttp.RequestDecoder, createResponseEncoder(), nil, nil))
	genhttp.MountGetItxPastMeetingAttachmentTextHandler(mux, genhttp.NewGetItxPastMeetingAttachmentTextHandler(
		meetingsvc.NewGetItxPastMeetingAttachmentTextEndpoint(api, auth), mux, goahttp.RequestDecoder, createResponseEncoder(), nil, nil))
	genhttp.MountGetItxMeetingAttachmentDownloadHandler(mux, genhttp.NewGetItxMeetingAttachmentDownloadHandler(
		meetingsvc.NewGetItxMeetingAttachmentDownloadEndpoint(api, auth), mux, goahttp.RequestDecoder, createResponseEncoder(), nil, nil))
	return mux
}

func TestItxAttachmentTextWireBehavior(t *testing.T) {
	okExtractor := wireTextExtractor{result: textextract.Result{Text: "[page 1]\nAgenda", PageCount: 1}}

	t.Run("GET returns the page with the contract's fields and nothing else", func(t *testing.T) {
		h := newTextWireHandler(t, wireTextMeetingAttachments{record: wireTextRecord()}, wireTextFetcher{data: []byte("x")}, okExtractor, &fakeITX{})

		rec := wireRequest(h, http.MethodGet, wireTextMeetingPath+"?offset=0&limit=1000", "", "")

		require.Equal(t, http.StatusOK, rec.Code, "response body: %s", rec.Body.String())
		var body map[string]any
		require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &body))
		assert.Equal(t, map[string]any{
			"attachment_id":     wireTextAttachmentID,
			"name":              "Board deck Q4.pdf",
			"file_content_type": "application/pdf",
			"page_count":        float64(1),
			"total_chars":       float64(15),
			"offset":            float64(0),
			"truncated":         false,
			"text":              "[page 1]\nAgenda",
		}, body, "next_offset is omitted at the end; no link, key or uploader appears")
	})

	t.Run("the past meeting route serves its parent's attachment; page_count is omitted without pages", func(t *testing.T) {
		h := newTextWireHandler(t, wireTextMeetingAttachments{record: wireTextRecord()}, wireTextFetcher{data: []byte("# Minutes")},
			wireTextExtractor{result: textextract.Result{Text: "# Minutes"}}, &fakeITX{})

		rec := wireRequest(h, http.MethodGet, wireTextPastPath, "", "")

		require.Equal(t, http.StatusOK, rec.Code, "response body: %s", rec.Body.String())
		assert.NotContains(t, rec.Body.String(), "page_count")
		assert.Contains(t, rec.Body.String(), `"name":"Minutes.md"`)
	})

	t.Run("past the end returns empty text, not null", func(t *testing.T) {
		h := newTextWireHandler(t, wireTextMeetingAttachments{record: wireTextRecord()}, wireTextFetcher{data: []byte("x")}, okExtractor, &fakeITX{})
		rec := wireRequest(h, http.MethodGet, wireTextMeetingPath+"?offset=500", "", "")
		require.Equal(t, http.StatusOK, rec.Code)
		assert.Contains(t, rec.Body.String(), `"text":""`)
	})

	t.Run("the download route beside it still routes", func(t *testing.T) {
		h := newTextWireHandler(t, wireTextMeetingAttachments{record: wireTextRecord()}, wireTextFetcher{}, okExtractor, &fakeITX{})
		rec := wireRequest(h, http.MethodGet, "/itx/meetings/96365872728/attachments/"+wireTextAttachmentID+"/download", "", "")
		assert.NotEqual(t, http.StatusNotFound, rec.Code, "response body: %s", rec.Body.String())
	})

	t.Run("errors map to their status and the contract's messages", func(t *testing.T) {
		tooBig := wireTextRecord()
		tooBig.FileSize = constants.AttachmentTextMaxFileBytes + 1
		image := wireTextRecord()
		image.FileContentType = "image/png"
		link := wireTextRecord()
		link.Type = "link"
		uploading := wireTextRecord()
		uploading.FileUploadStatus = "ongoing"
		for _, tc := range []struct {
			name      string
			meetings  wireTextMeetingAttachments
			fetcher   wireTextFetcher
			extractor wireTextExtractor
			path      string
			status    int
			message   string
		}{
			{"no such attachment", wireTextMeetingAttachments{err: domain.NewNotFoundError("x")}, wireTextFetcher{}, okExtractor, wireTextMeetingPath,
				http.StatusNotFound, "no readable file for this attachment"},
			{"a link attachment", wireTextMeetingAttachments{record: link}, wireTextFetcher{}, okExtractor, wireTextMeetingPath,
				http.StatusUnprocessableEntity, "this attachment is a link, not a stored file; its text is not read here"},
			{"a type that cannot be read", wireTextMeetingAttachments{record: image}, wireTextFetcher{}, okExtractor, wireTextMeetingPath,
				http.StatusUnsupportedMediaType, "this file type cannot be read as text"},
			{"too large", wireTextMeetingAttachments{record: tooBig}, wireTextFetcher{}, okExtractor, wireTextMeetingPath,
				http.StatusUnprocessableEntity, "this file is too large to read as text"},
			{"no text", wireTextMeetingAttachments{record: wireTextRecord()}, wireTextFetcher{data: []byte("x")}, wireTextExtractor{err: textextract.ErrNoText}, wireTextMeetingPath,
				http.StatusUnprocessableEntity, "no text could be extracted from this file"},
			{"never fully uploaded", wireTextMeetingAttachments{record: uploading}, wireTextFetcher{}, okExtractor, wireTextMeetingPath,
				http.StatusNotFound, "this file was never fully uploaded"},
			{"the storage no longer has the file", wireTextMeetingAttachments{record: wireTextRecord()}, wireTextFetcher{err: fmt.Errorf("status: %w: HTTP 404", domain.ErrFileGone)}, okExtractor, wireTextMeetingPath,
				http.StatusGone, "this file is no longer stored"},
			{"password-protected", wireTextMeetingAttachments{record: wireTextRecord()}, wireTextFetcher{data: []byte("x")}, wireTextExtractor{err: textextract.ErrEncrypted}, wireTextMeetingPath,
				http.StatusUnprocessableEntity, "this file is password-protected"},
			{"damaged", wireTextMeetingAttachments{record: wireTextRecord()}, wireTextFetcher{data: []byte("x")}, wireTextExtractor{err: textextract.ErrDamaged}, wireTextMeetingPath,
				http.StatusUnprocessableEntity, "this file is damaged or is not the type it claims"},
			{"too complex", wireTextMeetingAttachments{record: wireTextRecord()}, wireTextFetcher{data: []byte("x")}, wireTextExtractor{err: textextract.ErrTooComplex}, wireTextMeetingPath,
				http.StatusUnprocessableEntity, "this file is too complex to read within the service's limits"},
			{"file host unavailable", wireTextMeetingAttachments{record: wireTextRecord()}, wireTextFetcher{err: fmt.Errorf("HTTP 503")}, okExtractor, wireTextMeetingPath,
				http.StatusServiceUnavailable, "file could not be retrieved; please retry"},
			{"no extraction slot free in time", wireTextMeetingAttachments{record: wireTextRecord()}, wireTextFetcher{data: []byte("x")}, wireTextExtractor{err: extractproc.ErrBusy}, wireTextMeetingPath,
				http.StatusServiceUnavailable, "file could not be retrieved; please retry"},
			{"invalid meeting id", wireTextMeetingAttachments{record: wireTextRecord()}, wireTextFetcher{}, okExtractor, "/itx/meetings/9636%2F5872728/attachments/" + wireTextAttachmentID + "/text",
				http.StatusBadRequest, "invalid meeting ID"},
		} {
			t.Run(tc.name, func(t *testing.T) {
				h := newTextWireHandler(t, tc.meetings, tc.fetcher, tc.extractor, &fakeITX{})

				rec := wireRequest(h, http.MethodGet, tc.path, "", "")

				require.Equal(t, tc.status, rec.Code, "response body: %s", rec.Body.String())
				var body struct{ Code, Message string }
				require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &body))
				assert.Equal(t, fmt.Sprint(tc.status), body.Code)
				assert.Equal(t, tc.message, body.Message)
				assert.NotContains(t, rec.Body.String(), "secret-sig")
				// Only a busy replica is worth waiting for.
				wantRetryAfter := ""
				if tc.name == "no extraction slot free in time" {
					wantRetryAfter = "5"
				}
				assert.Equal(t, wantRetryAfter, rec.Header().Get("Retry-After"))
			})
		}
	})

	t.Run("over the caller's fetch limit is 429 with the contract's message", func(t *testing.T) {
		replaced := wireTextRecord()
		meetings := &wireTextMeetingAttachmentsSwitch{records: []*itx.MeetingAttachment{wireTextRecord(), replaced}}
		replaced.FileSize = 4321
		h := newTextWireHandlerWithLimit(t, meetings, wireTextFetcher{data: []byte("x")}, okExtractor, &fakeITX{}, ratelimit.New(1, time.Minute))

		rec := wireRequest(h, http.MethodGet, wireTextMeetingPath, "", "")
		require.Equal(t, http.StatusOK, rec.Code, "response body: %s", rec.Body.String())
		rec = wireRequest(h, http.MethodGet, wireTextMeetingPath, "", "")
		require.Equal(t, http.StatusTooManyRequests, rec.Code, "response body: %s", rec.Body.String())
		var body struct{ Code, Message string }
		require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &body))
		assert.Equal(t, "429", body.Code)
		assert.Equal(t, "too many requests; please try again shortly", body.Message)
		retryAfter, err := strconv.Atoi(rec.Header().Get("Retry-After"))
		require.NoError(t, err)
		assert.InDelta(t, 60, retryAfter, 2)
	})

	t.Run("routes off in this environment: 503 with the contract's message on both routes", func(t *testing.T) {
		h := newTextWireHandler(t, wireTextMeetingAttachments{record: wireTextRecord()}, wireTextFetcher{}, nil, &fakeITX{})
		for _, path := range []string{wireTextMeetingPath, wireTextPastPath} {
			rec := wireRequest(h, http.MethodGet, path, "", "")
			require.Equal(t, http.StatusServiceUnavailable, rec.Code, "response body: %s", rec.Body.String())
			var body struct{ Code, Message string }
			require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &body))
			assert.Equal(t, "attachment text is not available in this environment", body.Message)
			assert.Empty(t, rec.Header().Get("Retry-After"), "waiting does not turn the routes on")
		}
	})

	t.Run("a query out of range is refused before the service", func(t *testing.T) {
		h := newTextWireHandler(t, wireTextMeetingAttachments{record: wireTextRecord()}, wireTextFetcher{data: []byte("x")}, okExtractor, &fakeITX{})
		for _, q := range []string{"?limit=999", "?limit=36001", "?offset=-1"} {
			rec := wireRequest(h, http.MethodGet, wireTextMeetingPath+q, "", "")
			assert.Equal(t, http.StatusBadRequest, rec.Code, q)
		}
		rec := wireRequest(h, http.MethodGet, "/itx/meetings/96365872728/attachments/not-a-uuid/text", "", "")
		assert.Equal(t, http.StatusBadRequest, rec.Code)
	})
}

// TestExtractionChildRunsInThisBinary starts this package's test binary, which links
// and initialises everything the service binary does, in extraction mode under the
// production memory limit, and reads a PDF, a .docx and a .pptx through it.
func TestExtractionChildRunsInThisBinary(t *testing.T) {
	exe, err := os.Executable()
	require.NoError(t, err)
	runner, err := extractproc.New(extractproc.Config{
		Executable:       exe,
		MemoryLimitBytes: constants.AttachmentTextExtractMemoryBytes,
		Budget:           constants.AttachmentTextExtractBudget,
		TempDir:          t.TempDir(),
		Limits: textextract.Limits{
			MaxChars:      constants.AttachmentTextMaxChars,
			MaxZipEntries: constants.AttachmentTextMaxZipEntries,
			MaxZipBytes:   constants.AttachmentTextMaxZipBytes,
		},
	})
	require.NoError(t, err)

	for _, tc := range []struct {
		format textextract.Format
		data   []byte
		want   string
	}{
		{textextract.FormatPDF, textextracttest.PDF("Quarterly report"), "Quarterly report"},
		{textextract.FormatDOCX, textextracttest.DOCX(textextracttest.Para("Action items")), "Action items"},
		{textextract.FormatPPTX, textextracttest.PPTX(textextracttest.Slide{Texts: []string{"Roadmap"}, Notes: "Say hello"}), "Notes: Say hello"},
		{textextract.FormatPlain, []byte("plain notes"), "plain notes"},
	} {
		res, err := runner.Extract(context.Background(), tc.format, func(_ context.Context, dst io.Writer) error {
			_, err := dst.Write(tc.data)
			return err
		})
		require.NoError(t, err, tc.format)
		assert.Contains(t, res.Text, tc.want, tc.format)
	}
}
