// Copyright The Linux Foundation and each contributor to LFX.
// SPDX-License-Identifier: MIT

package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	goahttp "goa.design/goa/v3/http"
	"goa.design/goa/v3/security"

	genhttp "github.com/linuxfoundation/lfx-v2-meeting-service/gen/http/meeting_service/server"
	meetingsvc "github.com/linuxfoundation/lfx-v2-meeting-service/gen/meeting_service"
	"github.com/linuxfoundation/lfx-v2-meeting-service/internal/domain"
	"github.com/linuxfoundation/lfx-v2-meeting-service/internal/domain/models"
	"github.com/linuxfoundation/lfx-v2-meeting-service/internal/ratelimit"
	itxservice "github.com/linuxfoundation/lfx-v2-meeting-service/internal/service/itx"
	"github.com/linuxfoundation/lfx-v2-meeting-service/pkg/constants"
)

const (
	wireTranscriptID   = "96365872728-1630560600000"
	wireTranscriptPath = "/itx/past_meetings/" + wireTranscriptID + "/transcript"
	wireTranscriptLink = "https://recordings.example.com/t?token=secret-t"
)

// transcriptRecords serves one recording record, or an error.
type transcriptRecords struct {
	record *models.RecordingRecord
	err    error
}

func (r transcriptRecords) GetRecordingRecord(context.Context, string) (*models.RecordingRecord, error) {
	return r.record, r.err
}

// transcriptFetcher serves one body, or fails with an error.
type transcriptFetcher struct {
	body string
	err  error
}

func (f transcriptFetcher) FetchText(context.Context, string, int64) ([]byte, bool, error) {
	if f.err != nil {
		return nil, false, f.err
	}
	return []byte(f.body), false, nil
}

func (f transcriptFetcher) StreamText(_ context.Context, _ string, _ int64, read func(io.Reader, func() bool) error) error {
	if f.err != nil {
		return f.err
	}
	return read(strings.NewReader(f.body), func() bool { return false })
}

// wireProviderStatus stands in for the fetcher's error on a non-2xx response.
type wireProviderStatus int

func (e wireProviderStatus) Error() string   { return fmt.Sprintf("HTTP %d", int(e)) }
func (e wireProviderStatus) HTTPStatus() int { return int(e) }

func wireTranscriptRecord() *models.RecordingRecord {
	return &models.RecordingRecord{
		MeetingAndOccurrenceID: wireTranscriptID,
		RecordingFiles: []models.RecordingFile{{
			FileType:       "TRANSCRIPT",
			DownloadURL:    wireTranscriptLink,
			ID:             "file-vtt",
			RecordingStart: time.Date(2026, 10, 1, 15, 0, 0, 0, time.UTC),
			RecordingEnd:   time.Date(2026, 10, 1, 16, 2, 11, 0, time.UTC),
		}},
	}
}

const wireTranscriptVTT = "WEBVTT\n\n1\n00:12:34.500 --> 00:12:36.000\nA. Person: Let's start\n\n2\n00:12:36.500 --> 00:12:38.000\nA. Person: with the agenda.\n"

// newTranscriptWireHandler mounts the generated GET and DELETE transcript handlers the
// way server.go does, with the JWT check stubbed out to put a principal on the context.
func newTranscriptWireHandler(t *testing.T, records domain.RecordingRecordReader, fetcher domain.RecordingFileStreamer, itx *fakeITX) http.Handler {
	t.Helper()
	return newTranscriptWireHandlerOn(t, records, fetcher, itx, nil)
}

// newTranscriptWireHandlerWithLimit is newTranscriptWireHandler with a fetch limit.
func newTranscriptWireHandlerWithLimit(t *testing.T, records domain.RecordingRecordReader, fetcher domain.RecordingFileStreamer, limiter *ratelimit.Limiter) http.Handler {
	t.Helper()
	return newTranscriptWireHandlerOn(t, records, fetcher, &fakeITX{}, limiter)
}

func newTranscriptWireHandlerOn(t *testing.T, records domain.RecordingRecordReader, fetcher domain.RecordingFileStreamer, itx *fakeITX, limiter *ratelimit.Limiter) http.Handler {
	t.Helper()
	api := newITXTestAPI(t, itx)
	api.itxPastMeetingTranscriptService = itxservice.NewPastMeetingTranscriptService(records, fetcher,
		constants.PastMeetingTranscriptMaxBytes, constants.PastMeetingTranscriptMaxPageChars).WithFetchLimit(limiter)
	return mountTranscriptWireHandler(t, api)
}

// mountTranscriptWireHandler mounts api's transcript route as server.go does.
func mountTranscriptWireHandler(t *testing.T, api *MeetingsAPI) http.Handler {
	t.Helper()

	mux := goahttp.NewMuxer()
	auth := func(ctx context.Context, _ string, _ *security.JWTScheme) (context.Context, error) {
		return context.WithValue(ctx, constants.PrincipalContextID, "test-user"), nil
	}
	genhttp.MountGetItxPastMeetingTranscriptHandler(mux, genhttp.NewGetItxPastMeetingTranscriptHandler(
		meetingsvc.NewGetItxPastMeetingTranscriptEndpoint(api, auth), mux, goahttp.RequestDecoder, createResponseEncoder(), nil, nil))
	genhttp.MountDeleteItxPastMeetingTranscriptHandler(mux, genhttp.NewDeleteItxPastMeetingTranscriptHandler(
		meetingsvc.NewDeleteItxPastMeetingTranscriptEndpoint(api, auth), mux, goahttp.RequestDecoder, createResponseEncoder(), nil, nil))
	return mux
}

func TestItxPastMeetingTranscriptWireBehavior(t *testing.T) {
	t.Run("GET and DELETE both route on /itx/past_meetings/{past_meeting_id}/transcript", func(t *testing.T) {
		itx := &fakeITX{writeStatus: http.StatusNoContent}
		h := newTranscriptWireHandler(t, transcriptRecords{record: wireTranscriptRecord()}, transcriptFetcher{body: wireTranscriptVTT}, itx)

		get := wireRequest(h, http.MethodGet, wireTranscriptPath, "", "")
		require.Equal(t, http.StatusOK, get.Code, "response body: %s", get.Body.String())

		del := wireRequest(h, http.MethodDelete, wireTranscriptPath, "", "")
		require.Equal(t, http.StatusNoContent, del.Code, "response body: %s", del.Body.String())
	})

	t.Run("GET returns the page with the contract's fields and nothing else", func(t *testing.T) {
		h := newTranscriptWireHandler(t, transcriptRecords{record: wireTranscriptRecord()}, transcriptFetcher{body: wireTranscriptVTT}, &fakeITX{})

		rec := wireRequest(h, http.MethodGet, wireTranscriptPath+"?limit=10&offset=0", "", "")

		require.Equal(t, http.StatusOK, rec.Code, "response body: %s", rec.Body.String())
		var body map[string]any
		require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &body))
		assert.Equal(t, map[string]any{
			"meeting_and_occurrence_id": wireTranscriptID,
			"total_turns":               float64(1),
			"offset":                    float64(0),
			"truncated":                 false,
			"speakers":                  []any{"A. Person"},
			"sessions": []any{map[string]any{
				"recording_start": "2026-10-01T15:00:00Z",
				"recording_end":   "2026-10-01T16:02:11Z",
				"turn_count":      float64(1),
			}},
			"turns": []any{map[string]any{
				"session": float64(0),
				"offset":  "00:12:34",
				"speaker": "A. Person",
				"text":    "Let's start with the agenda.",
			}},
		}, body, "next_offset is omitted at the end; no link or file id appears")
	})

	t.Run("GET past the end returns an empty turns array, not null", func(t *testing.T) {
		h := newTranscriptWireHandler(t, transcriptRecords{record: wireTranscriptRecord()}, transcriptFetcher{body: wireTranscriptVTT}, &fakeITX{})

		rec := wireRequest(h, http.MethodGet, wireTranscriptPath+"?offset=5", "", "")

		require.Equal(t, http.StatusOK, rec.Code, "response body: %s", rec.Body.String())
		assert.Contains(t, rec.Body.String(), `"turns":[]`)
	})

	t.Run("GET errors map to their status and the contract's messages", func(t *testing.T) {
		for _, tc := range []struct {
			name    string
			records transcriptRecords
			fetcher transcriptFetcher
			path    string
			status  int
			message string
		}{
			{"provider refuses the link", transcriptRecords{record: wireTranscriptRecord()}, transcriptFetcher{err: wireProviderStatus(http.StatusNotFound)}, wireTranscriptPath,
				http.StatusGone, "transcript is no longer available from the recording provider"},
			{"provider answers an html page (expired link)", transcriptRecords{record: wireTranscriptRecord()}, transcriptFetcher{err: fmt.Errorf("not text: %w", domain.ErrRecordingFileHTML)}, wireTranscriptPath,
				http.StatusGone, "transcript is no longer available from the recording provider"},
			{"provider fails", transcriptRecords{record: wireTranscriptRecord()}, transcriptFetcher{err: errors.New("timeout")}, wireTranscriptPath,
				http.StatusServiceUnavailable, "transcript could not be retrieved; please retry"},
			{"no record", transcriptRecords{err: domain.ErrRecordingRecordNotFound}, transcriptFetcher{}, wireTranscriptPath,
				http.StatusNotFound, "no transcript for this past meeting"},
			{"record does not decode", transcriptRecords{err: domain.NewInternalError("saved chat record could not be decoded")}, transcriptFetcher{}, wireTranscriptPath,
				http.StatusInternalServerError, "transcript record could not be decoded"},
			{"invalid id", transcriptRecords{}, transcriptFetcher{}, "/itx/past_meetings/96365872728%2F1/transcript",
				http.StatusBadRequest, "invalid past meeting ID"},
		} {
			t.Run(tc.name, func(t *testing.T) {
				h := newTranscriptWireHandler(t, tc.records, tc.fetcher, &fakeITX{})

				rec := wireRequest(h, http.MethodGet, tc.path, "", "")

				require.Equal(t, tc.status, rec.Code, "response body: %s", rec.Body.String())
				var body struct{ Code, Message string }
				require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &body))
				assert.Equal(t, fmt.Sprint(tc.status), body.Code)
				assert.Equal(t, tc.message, body.Message)
				assert.NotContains(t, rec.Body.String(), "secret-t")
				// Waiting does not help any of these: no Retry-After.
				assert.Empty(t, rec.Header().Get("Retry-After"))
			})
		}
	})

	t.Run("GET while the replica runs as many fetches as it allows is 503 with a Retry-After", func(t *testing.T) {
		gate := ratelimit.NewGate(1)
		leave, ok := gate.TryEnter()
		require.True(t, ok)
		defer leave()
		api := newITXTestAPI(t, &fakeITX{})
		api.itxPastMeetingTranscriptService = itxservice.NewPastMeetingTranscriptService(transcriptRecords{record: wireTranscriptRecord()},
			transcriptFetcher{body: wireTranscriptVTT}, constants.PastMeetingTranscriptMaxBytes, constants.PastMeetingTranscriptMaxPageChars).WithFetchGate(gate)
		h := mountTranscriptWireHandler(t, api)

		rec := wireRequest(h, http.MethodGet, wireTranscriptPath, "", "")
		require.Equal(t, http.StatusServiceUnavailable, rec.Code, "response body: %s", rec.Body.String())
		assert.Equal(t, "5", rec.Header().Get("Retry-After"))
		var body struct{ Code, Message string }
		require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &body))
		assert.Equal(t, "503", body.Code)
		assert.Equal(t, "transcript could not be retrieved; please retry", body.Message)
	})

	t.Run("GET over the caller's fetch limit is 429 with the contract's message", func(t *testing.T) {
		h := newTranscriptWireHandlerWithLimit(t, transcriptRecords{record: wireTranscriptRecord()}, transcriptFetcher{body: wireTranscriptVTT}, ratelimit.New(1, time.Minute))
		rec := wireRequest(h, http.MethodGet, wireTranscriptPath, "", "")
		require.Equal(t, http.StatusOK, rec.Code, "response body: %s", rec.Body.String())
		rec = wireRequest(h, http.MethodGet, wireTranscriptPath, "", "")
		require.Equal(t, http.StatusTooManyRequests, rec.Code, "response body: %s", rec.Body.String())
		var body struct{ Code, Message string }
		require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &body))
		assert.Equal(t, "429", body.Code)
		assert.Equal(t, "too many requests; please try again shortly", body.Message)
		// The first request leaves the window in a minute, less the test's own time.
		retryAfter, err := strconv.Atoi(rec.Header().Get("Retry-After"))
		require.NoError(t, err)
		assert.InDelta(t, 60, retryAfter, 2)
	})

	t.Run("GET rejects a limit out of range before the service", func(t *testing.T) {
		h := newTranscriptWireHandler(t, transcriptRecords{record: wireTranscriptRecord()}, transcriptFetcher{body: wireTranscriptVTT}, &fakeITX{})

		for _, q := range []string{"?limit=0", "?limit=2001", "?offset=-1"} {
			rec := wireRequest(h, http.MethodGet, wireTranscriptPath+q, "", "")
			assert.Equal(t, http.StatusBadRequest, rec.Code, q)
		}
	})
}
