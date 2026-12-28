// Copyright The Linux Foundation and each contributor to LFX.
// SPDX-License-Identifier: MIT

package itx

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/linuxfoundation/lfx-v2-meeting-service/internal/domain"
	"github.com/linuxfoundation/lfx-v2-meeting-service/internal/domain/models"
	"github.com/linuxfoundation/lfx-v2-meeting-service/internal/ratelimit"
	"github.com/linuxfoundation/lfx-v2-meeting-service/internal/textcache"
	"github.com/linuxfoundation/lfx-v2-meeting-service/pkg/constants"
	"github.com/linuxfoundation/lfx-v2-meeting-service/pkg/models/itx"
)

// providerStatusError stands in for the fetcher's error on a non-2xx response: it
// exposes the status the way domain.RecordingFileHTTPStatus reads it.
type providerStatusError int

func (e providerStatusError) Error() string {
	return fmt.Sprintf("non-success status: HTTP %d", int(e))
}
func (e providerStatusError) HTTPStatus() int { return int(e) }

const (
	transcriptLinkA = "https://recordings.example.com/a/transcript?token=secret-a"
	transcriptLinkB = "https://recordings.example.com/b/transcript?token=secret-b"
)

// twoSessionTranscriptRecord returns a record whose TRANSCRIPT files are listed newest
// first, beside video, timeline and chat files the route must ignore, and with every
// link, identifier and secret the response must not carry.
func twoSessionTranscriptRecord() *models.RecordingRecord {
	return &models.RecordingRecord{
		MeetingAndOccurrenceID: chatID,
		RecordingAccess:        "meeting_participants",
		RecordingFiles: []models.RecordingFile{
			{FileType: "MP4", DownloadURL: "https://recordings.example.com/a/video?token=v", PlayURL: "https://recordings.example.com/play/a", RecordingStart: sessionAStart, RecordingEnd: sessionAEnd, FileSize: 12345, ID: "file-a-video", MeetingID: "host-meeting-uuid"},
			{FileType: "TRANSCRIPT", DownloadURL: transcriptLinkB, PlayURL: "https://recordings.example.com/play/b-vtt", RecordingStart: sessionBStart, RecordingEnd: sessionBEnd, FileSize: 200, ID: "file-b-vtt"},
			{FileType: "TIMELINE", DownloadURL: "https://recordings.example.com/a/timeline?token=tl", RecordingStart: sessionAStart, RecordingEnd: sessionAEnd, ID: "file-a-timeline"},
			{FileType: "CHAT", DownloadURL: chatLinkA, RecordingStart: sessionAStart, RecordingEnd: sessionAEnd, ID: "file-a-chat"},
			{FileType: "TRANSCRIPT", DownloadURL: transcriptLinkA, PlayURL: "https://recordings.example.com/play/a-vtt", RecordingStart: sessionAStart, RecordingEnd: sessionAEnd, FileSize: 100, ID: "file-a-vtt"},
		},
		Sessions: []models.RecordingSession{
			{UUID: "session-a-uuid", ShareURL: "https://recordings.example.com/share/a?pwd=hunter2", StartTime: sessionAStart, TotalSize: 98765},
		},
	}
}

const vttSessionA = `WEBVTT

1
00:00:01.000 --> 00:00:03.000
Alice Example: Good morning.

2
00:00:03.500 --> 00:00:05.000
Alice Example: Agenda first.

3
00:00:06.000 --> 00:00:08.000
Bob Fixture: Sure.

4
00:01:02.000 --> 00:01:04.000
Alice Example: Thanks, Bob.
`

const vttSessionB = `WEBVTT

1
00:00:02.000 --> 00:00:04.000
Alice Example: We are back.

2
00:00:05.000 --> 00:00:07.000
Carol Example: Hello.
`

func defaultTranscriptWindow() PastMeetingTranscriptWindow {
	return PastMeetingTranscriptWindow{Limit: 500, Offset: 0}
}

func newTranscriptTestService(record *models.RecordingRecord, bodies map[string]string) (*PastMeetingTranscriptService, *fakeRecordingRecordReader, *fakeRecordingFileFetcher) {
	reader := &fakeRecordingRecordReader{record: record}
	fetcher := &fakeRecordingFileFetcher{bodies: bodies}
	return NewPastMeetingTranscriptService(reader, fetcher, 1<<20, 40000), reader, fetcher
}

func twoSessionBodies() map[string]string {
	return map[string]string{transcriptLinkA: vttSessionA, transcriptLinkB: vttSessionB}
}

func TestPastMeetingTranscriptService_GetPastMeetingTranscript(t *testing.T) {
	t.Run("a record over the per-record bound is refused whole, never answered with some of its sessions", func(t *testing.T) {
		alice := context.WithValue(context.Background(), constants.PrincipalContextID, "alice")
		boundOf := int64(len(vttSessionA) + len(vttSessionB) - 1) // one byte short of both files

		// The sizes the record gives are over the bound: refused before any fetch,
		// spending none of the caller's budget.
		record := twoSessionTranscriptRecord()
		for i := range record.RecordingFiles {
			if record.RecordingFiles[i].FileType == "TRANSCRIPT" {
				record.RecordingFiles[i].FileSize = boundOf
			}
		}
		svc, _, fetcher := newTranscriptTestService(record, twoSessionBodies())
		limiter := ratelimit.New(1, time.Minute)
		svc.WithRecordLimit(boundOf).WithFetchLimit(limiter)
		_, err := svc.GetPastMeetingTranscript(alice, chatID, defaultTranscriptWindow())
		require.Error(t, err)
		assert.Equal(t, domain.ErrorTypeUnavailable, domain.GetErrorType(err))
		assert.Equal(t, msgTranscriptFetchFailed, err.Error())
		assert.Empty(t, fetcher.calls)
		assert.True(t, limiter.Allow("alice"), "the refusal spent none of the budget")

		// The record gives no sizes: the fetch enforces the bound on what it reads,
		// and the second file, cut by it, fails the request.
		record = twoSessionTranscriptRecord()
		for i := range record.RecordingFiles {
			record.RecordingFiles[i].FileSize = 0
		}
		svc, _, fetcher = newTranscriptTestService(record, twoSessionBodies())
		svc.WithRecordLimit(boundOf)
		_, err = svc.GetPastMeetingTranscript(alice, chatID, defaultTranscriptWindow())
		require.Error(t, err)
		assert.Equal(t, domain.ErrorTypeUnavailable, domain.GetErrorType(err))
		assert.Equal(t, msgTranscriptFetchFailed, err.Error())
		assert.Len(t, fetcher.calls, 2)

		// So little of the bound is left that the second file's signature does not fit.
		svc, _, _ = newTranscriptTestService(record, twoSessionBodies())
		svc.WithRecordLimit(int64(len(vttSessionA) + 3))
		_, err = svc.GetPastMeetingTranscript(alice, chatID, defaultTranscriptWindow())
		require.Error(t, err)
		assert.Equal(t, msgTranscriptFetchFailed, err.Error())

		// Nothing of it is left at all: the second file is not fetched.
		svc, _, fetcher = newTranscriptTestService(record, twoSessionBodies())
		svc.WithRecordLimit(int64(len(vttSessionA)))
		svc.maxBytes = int64(len(vttSessionA))
		_, err = svc.GetPastMeetingTranscript(alice, chatID, defaultTranscriptWindow())
		require.Error(t, err)
		assert.Equal(t, msgTranscriptFetchFailed, err.Error())
		assert.Len(t, fetcher.calls, 1)

		// Both files fit exactly: the whole transcript.
		svc, _, _ = newTranscriptTestService(record, twoSessionBodies())
		svc.WithRecordLimit(boundOf + 1)
		resp, err := svc.GetPastMeetingTranscript(alice, chatID, defaultTranscriptWindow())
		require.NoError(t, err)
		assert.Len(t, resp.Sessions, 2)
		assert.False(t, resp.Truncated)
	})

	t.Run("a caller over the fetch limit is 429 before any fetch; a request that does not fetch is not counted", func(t *testing.T) {
		svc, _, fetcher := newTranscriptTestService(twoSessionTranscriptRecord(), twoSessionBodies())
		svc.WithFetchLimit(ratelimit.New(1, time.Minute))
		alice := context.WithValue(context.Background(), constants.PrincipalContextID, "alice")
		bob := context.WithValue(context.Background(), constants.PrincipalContextID, "bob")

		// A transcript that does not exist is answered without a fetch: not counted.
		missing, _, _ := newTranscriptTestService(nil, nil)
		missing.records = &fakeRecordingRecordReader{err: domain.ErrRecordingRecordNotFound}
		missing.WithFetchLimit(svc.limiter)
		_, err := missing.GetPastMeetingTranscript(alice, chatID, defaultTranscriptWindow())
		require.Equal(t, domain.ErrorTypeNotFound, domain.GetErrorType(err))

		_, err = svc.GetPastMeetingTranscript(alice, chatID, defaultTranscriptWindow())
		require.NoError(t, err)
		fetched := len(fetcher.calls)

		_, err = svc.GetPastMeetingTranscript(alice, chatID, defaultTranscriptWindow())
		require.Error(t, err)
		assert.Equal(t, domain.ErrorTypeTooManyRequests, domain.GetErrorType(err))
		assert.Equal(t, "too many requests; please try again shortly", err.Error())
		assert.Len(t, fetcher.calls, fetched, "no fetch over the limit")

		_, err = svc.GetPastMeetingTranscript(bob, chatID, defaultTranscriptWindow())
		assert.NoError(t, err, "each caller has its own budget")
	})

	t.Run("with the shared cache: the record is read every time, the files fetched once", func(t *testing.T) {
		svc, reader, fetcher := newTranscriptTestService(twoSessionTranscriptRecord(), twoSessionBodies())
		svc.WithCache(textcache.New(1<<20, 1<<20, time.Minute))

		first, err := svc.GetPastMeetingTranscript(context.Background(), chatID, defaultTranscriptWindow())
		require.NoError(t, err)
		second, err := svc.GetPastMeetingTranscript(context.Background(), chatID, PastMeetingTranscriptWindow{Limit: 2, Offset: 1})
		require.NoError(t, err)
		assert.Len(t, reader.calls, 2, "the record is read on every request")
		assert.Equal(t, []string{transcriptLinkA, transcriptLinkB}, fetcher.calls, "the files are fetched once")
		assert.Equal(t, first.Turns[1:3], second.Turns, "a cached transcript pages the same")
	})

	t.Run("with the shared cache: a tombstone after a cached read is 404", func(t *testing.T) {
		svc, reader, _ := newTranscriptTestService(twoSessionTranscriptRecord(), twoSessionBodies())
		svc.WithCache(textcache.New(1<<20, 1<<20, time.Minute))
		_, err := svc.GetPastMeetingTranscript(context.Background(), chatID, defaultTranscriptWindow())
		require.NoError(t, err)
		reader.record.TranscriptDeletedAt = "2026-12-03T10:00:00Z"
		_, err = svc.GetPastMeetingTranscript(context.Background(), chatID, defaultTranscriptWindow())
		assert.Equal(t, domain.ErrorTypeNotFound, domain.GetErrorType(err))
	})

	t.Run("with the shared cache: a changed set of transcript files is fetched again", func(t *testing.T) {
		svc, reader, fetcher := newTranscriptTestService(twoSessionTranscriptRecord(), twoSessionBodies())
		svc.WithCache(textcache.New(1<<20, 1<<20, time.Minute))
		_, err := svc.GetPastMeetingTranscript(context.Background(), chatID, defaultTranscriptWindow())
		require.NoError(t, err)
		reader.record.RecordingFiles[1].FileSize = 201
		_, err = svc.GetPastMeetingTranscript(context.Background(), chatID, defaultTranscriptWindow())
		require.NoError(t, err)
		assert.Len(t, fetcher.calls, 4)
	})

	t.Run("with the shared cache: a cached transcript is not counted against the fetch limit, and keeps no link", func(t *testing.T) {
		svc, _, fetcher := newTranscriptTestService(twoSessionTranscriptRecord(), twoSessionBodies())
		cache := textcache.New(1<<20, 1<<20, time.Minute)
		svc.WithCache(cache).WithFetchLimit(ratelimit.New(1, time.Minute))
		alice := context.WithValue(context.Background(), constants.PrincipalContextID, "alice")
		for i := 0; i < 3; i++ {
			_, err := svc.GetPastMeetingTranscript(alice, chatID, defaultTranscriptWindow())
			require.NoError(t, err, "request %d", i)
		}
		assert.Len(t, fetcher.calls, 2)

		key := transcriptCacheKey(chatID, selectRecordingFiles(twoSessionTranscriptRecord().RecordingFiles, "TRANSCRIPT"))
		value, err := cache.GetOrLoad(context.Background(), key, func(context.Context) (any, int64, error) {
			t.Fatal("the transcript should be cached")
			return nil, 0, nil
		})
		require.NoError(t, err)
		for _, session := range value.([]transcriptSession) {
			assert.Empty(t, session.file.DownloadURL)
			assert.Empty(t, session.file.PlayURL)
		}
	})

	t.Run("with the shared cache: a request that ends while it waits for the fetch is 503", func(t *testing.T) {
		release := make(chan struct{})
		defer close(release)
		reader := &fakeRecordingRecordReader{record: twoSessionTranscriptRecord()}
		svc := NewPastMeetingTranscriptService(reader, blockingTextFetcher{release: release}, 1<<20, 40000).
			WithCache(textcache.New(1<<20, 1<<20, time.Minute))
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		_, err := svc.GetPastMeetingTranscript(ctx, chatID, defaultTranscriptWindow())
		require.Error(t, err)
		assert.Equal(t, domain.ErrorTypeUnavailable, domain.GetErrorType(err))
	})

	t.Run("with the shared cache: a fetch that outlives its request keeps its place until it ends", func(t *testing.T) {
		release := make(chan struct{})
		reader := &fakeRecordingRecordReader{record: twoSessionTranscriptRecord()}
		gate := ratelimit.NewGate(1)
		svc := NewPastMeetingTranscriptService(reader, blockingTextFetcher{release: release}, 1<<20, 40000).
			WithCache(textcache.New(1<<20, 1<<20, time.Minute)).WithFetchGate(gate)
		ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
		defer cancel()
		_, err := svc.GetPastMeetingTranscript(ctx, chatID, defaultTranscriptWindow())
		require.Error(t, err)

		_, ok := gate.TryEnter()
		assert.False(t, ok, "the fetch goes on after its request and still holds the place")
		close(release)
		assert.Eventually(t, func() bool {
			leave, ok := gate.TryEnter()
			if ok {
				leave()
			}
			return ok
		}, time.Second, 5*time.Millisecond, "the place is given back when the fetch ends")
	})

	t.Run("with the shared cache: a failed fetch is not cached", func(t *testing.T) {
		svc, _, fetcher := newTranscriptTestService(twoSessionTranscriptRecord(), map[string]string{transcriptLinkA: vttSessionA})
		svc.WithCache(textcache.New(1<<20, 1<<20, time.Minute))
		_, err := svc.GetPastMeetingTranscript(context.Background(), chatID, defaultTranscriptWindow())
		require.Error(t, err)
		fetcher.bodies[transcriptLinkB] = vttSessionB
		_, err = svc.GetPastMeetingTranscript(context.Background(), chatID, defaultTranscriptWindow())
		require.NoError(t, err)
	})

	t.Run("a request while the gate is full is 503 before any fetch and does not spend the caller's budget", func(t *testing.T) {
		svc, _, fetcher := newTranscriptTestService(twoSessionTranscriptRecord(), twoSessionBodies())
		gate := ratelimit.NewGate(1)
		svc.WithFetchGate(gate).WithFetchLimit(ratelimit.New(1, time.Minute))
		alice := context.WithValue(context.Background(), constants.PrincipalContextID, "alice")

		leave, ok := gate.TryEnter() // another request is fetching
		require.True(t, ok)
		_, err := svc.GetPastMeetingTranscript(alice, chatID, defaultTranscriptWindow())
		require.Error(t, err)
		assert.Equal(t, domain.ErrorTypeUnavailable, domain.GetErrorType(err))
		assert.Equal(t, "transcript could not be retrieved; please retry", err.Error())
		assert.Empty(t, fetcher.calls, "no fetch while the gate is full")

		leave()
		_, err = svc.GetPastMeetingTranscript(alice, chatID, defaultTranscriptWindow())
		require.NoError(t, err, "the refused request did not spend the caller's one request")
		_, ok = gate.TryEnter()
		assert.True(t, ok, "the request left the gate when it was done")
	})

	t.Run("a request waits for a place that frees within the gate's wait, and is served", func(t *testing.T) {
		svc, _, fetcher := newTranscriptTestService(twoSessionTranscriptRecord(), twoSessionBodies())
		gate := ratelimit.NewWaitingGate(1, 2*time.Second, 2)
		svc.WithFetchGate(gate)

		leave, ok := gate.TryEnter() // another request is fetching
		require.True(t, ok)
		freed := time.AfterFunc(50*time.Millisecond, leave)
		defer freed.Stop()
		_, err := svc.GetPastMeetingTranscript(context.Background(), chatID, defaultTranscriptWindow())
		require.NoError(t, err, "the place freed while the request waited")
		assert.Len(t, fetcher.calls, 2)
		_, ok = gate.TryEnter()
		assert.True(t, ok, "the request left the gate when it was done")
	})

	t.Run("a request still waiting at the end of the gate's wait is 503 with Retry-After, before any fetch and without spending the caller's budget", func(t *testing.T) {
		svc, _, fetcher := newTranscriptTestService(twoSessionTranscriptRecord(), twoSessionBodies())
		gate := ratelimit.NewWaitingGate(1, 50*time.Millisecond, 2)
		svc.WithFetchGate(gate).WithFetchLimit(ratelimit.New(1, time.Minute))
		alice := context.WithValue(context.Background(), constants.PrincipalContextID, "alice")

		leave, ok := gate.TryEnter() // another request is fetching
		require.True(t, ok)
		_, err := svc.GetPastMeetingTranscript(alice, chatID, defaultTranscriptWindow())
		require.Error(t, err)
		assert.Equal(t, domain.ErrorTypeUnavailable, domain.GetErrorType(err))
		assert.Equal(t, "transcript could not be retrieved; please retry", err.Error())
		wait, ok := domain.RetryAfterOf(err)
		require.True(t, ok)
		assert.Equal(t, constants.TextFetchRetryAfterBusy, wait)
		assert.Empty(t, fetcher.calls)

		leave()
		_, err = svc.GetPastMeetingTranscript(alice, chatID, defaultTranscriptWindow())
		require.NoError(t, err, "the refused request did not spend the caller's one request")
	})

	t.Run("with the shared cache: a cached transcript takes no place while the gate is full", func(t *testing.T) {
		svc, _, fetcher := newTranscriptTestService(twoSessionTranscriptRecord(), twoSessionBodies())
		gate := ratelimit.NewGate(1)
		svc.WithCache(textcache.New(1<<20, 1<<20, time.Minute)).WithFetchGate(gate)
		_, err := svc.GetPastMeetingTranscript(context.Background(), chatID, defaultTranscriptWindow())
		require.NoError(t, err)

		leave, ok := gate.TryEnter() // another request is fetching
		require.True(t, ok)
		defer leave()
		_, err = svc.GetPastMeetingTranscript(context.Background(), chatID, defaultTranscriptWindow())
		require.NoError(t, err, "served from the cache")
		assert.Len(t, fetcher.calls, 2, "fetched once, by the first request")
	})

	t.Run("returns the turns of all sessions in recording order", func(t *testing.T) {
		svc, reader, fetcher := newTranscriptTestService(twoSessionTranscriptRecord(), twoSessionBodies())

		resp, err := svc.GetPastMeetingTranscript(context.Background(), chatID, defaultTranscriptWindow())
		require.NoError(t, err)
		assert.Equal(t, []string{chatID}, reader.calls)
		// Only the TRANSCRIPT files are fetched, in session order.
		assert.Equal(t, []string{transcriptLinkA, transcriptLinkB}, fetcher.calls)

		assert.Equal(t, chatID, resp.MeetingAndOccurrenceID)
		assert.Equal(t, 5, resp.TotalTurns)
		assert.Equal(t, 0, resp.Offset)
		assert.Nil(t, resp.NextOffset, "the window reached the end")
		assert.False(t, resp.Truncated)
		assert.Equal(t, []string{"Alice Example", "Bob Fixture", "Carol Example"}, resp.Speakers)

		require.Len(t, resp.Sessions, 2)
		assert.Equal(t, sessionAStart, resp.Sessions[0].RecordingStart)
		assert.Equal(t, sessionAEnd, resp.Sessions[0].RecordingEnd)
		assert.Equal(t, 3, resp.Sessions[0].TurnCount)
		assert.Equal(t, sessionBStart, resp.Sessions[1].RecordingStart)
		assert.Equal(t, 2, resp.Sessions[1].TurnCount)

		require.Len(t, resp.Turns, 5)
		assert.Equal(t, []string{
			"0 00:00:01 Alice Example: Good morning. Agenda first.",
			"0 00:00:06 Bob Fixture: Sure.",
			"0 00:01:02 Alice Example: Thanks, Bob.",
			// The same speaker across a session boundary is a new turn.
			"1 00:00:02 Alice Example: We are back.",
			"1 00:00:05 Carol Example: Hello.",
		}, turnLines(resp.Turns))
	})

	t.Run("limit and offset window the turns over all sessions", func(t *testing.T) {
		svc, _, _ := newTranscriptTestService(twoSessionTranscriptRecord(), twoSessionBodies())

		resp, err := svc.GetPastMeetingTranscript(context.Background(), chatID, PastMeetingTranscriptWindow{Limit: 2, Offset: 0})
		require.NoError(t, err)
		assert.Equal(t, 5, resp.TotalTurns)
		require.NotNil(t, resp.NextOffset)
		assert.Equal(t, 2, *resp.NextOffset)
		assert.Equal(t, []string{"0 00:00:01 Alice Example: Good morning. Agenda first.", "0 00:00:06 Bob Fixture: Sure."}, turnLines(resp.Turns))
		// The speakers and sessions describe the whole transcript, not the page.
		assert.Equal(t, []string{"Alice Example", "Bob Fixture", "Carol Example"}, resp.Speakers)
		require.Len(t, resp.Sessions, 2)

		resp, err = svc.GetPastMeetingTranscript(context.Background(), chatID, PastMeetingTranscriptWindow{Limit: 2, Offset: 2})
		require.NoError(t, err)
		assert.Equal(t, 2, resp.Offset)
		require.NotNil(t, resp.NextOffset)
		assert.Equal(t, 4, *resp.NextOffset)
		assert.Equal(t, []string{"0 00:01:02 Alice Example: Thanks, Bob.", "1 00:00:02 Alice Example: We are back."}, turnLines(resp.Turns))

		resp, err = svc.GetPastMeetingTranscript(context.Background(), chatID, PastMeetingTranscriptWindow{Limit: 2, Offset: 4})
		require.NoError(t, err)
		assert.Nil(t, resp.NextOffset)
		assert.Equal(t, []string{"1 00:00:05 Carol Example: Hello."}, turnLines(resp.Turns))
	})

	t.Run("offset past the end is an empty, non-null window", func(t *testing.T) {
		svc, _, _ := newTranscriptTestService(twoSessionTranscriptRecord(), twoSessionBodies())

		for _, offset := range []int{5, 50} {
			resp, err := svc.GetPastMeetingTranscript(context.Background(), chatID, PastMeetingTranscriptWindow{Limit: 10, Offset: offset})
			require.NoError(t, err)
			assert.Equal(t, 5, resp.TotalTurns)
			assert.Nil(t, resp.NextOffset)
			assert.NotNil(t, resp.Turns)
			assert.Empty(t, resp.Turns)

			out, err := json.Marshal(resp)
			require.NoError(t, err)
			assert.Contains(t, string(out), `"turns":[]`)
			assert.NotContains(t, string(out), "next_offset")
		}
	})

	t.Run("the page stops before the character ceiling and always holds one turn", func(t *testing.T) {
		long := strings.Repeat("é", 30) // 30 characters, 60 bytes: the ceiling counts characters
		body := "WEBVTT\n\n" +
			"00:00:01.000 --> 00:00:02.000\nAl: " + long + "\n\n" +
			"00:00:03.000 --> 00:00:04.000\nBo: " + long + "\n\n" +
			"00:00:05.000 --> 00:00:06.000\nAl: " + long + "\n"
		record := twoSessionTranscriptRecord()
		record.RecordingFiles = record.RecordingFiles[4:] // session A's TRANSCRIPT only
		reader := &fakeRecordingRecordReader{record: record}
		fetcher := &fakeRecordingFileFetcher{bodies: map[string]string{transcriptLinkA: body}}

		// Each turn is 32 characters (speaker 2 + text 30).
		for _, tc := range []struct {
			name      string
			ceiling   int
			offset    int
			wantTurns int
			wantNext  *int
		}{
			{"two turns are 64 characters, under 65", 65, 0, 2, intPtr(2)},
			{"two turns reaching the ceiling exactly do not fit", 64, 0, 1, intPtr(1)},
			{"all three fit under 97", 97, 0, 3, nil},
			{"a single cue larger than the ceiling is returned alone", 10, 0, 1, intPtr(1)},
			{"the ceiling applies from the offset", 65, 1, 2, nil},
		} {
			t.Run(tc.name, func(t *testing.T) {
				svc := NewPastMeetingTranscriptService(reader, fetcher, 1<<20, tc.ceiling)
				resp, err := svc.GetPastMeetingTranscript(context.Background(), chatID, PastMeetingTranscriptWindow{Limit: 500, Offset: tc.offset})
				require.NoError(t, err)
				assert.Equal(t, 3, resp.TotalTurns)
				assert.Len(t, resp.Turns, tc.wantTurns)
				assert.Equal(t, tc.wantNext, resp.NextOffset)
			})
		}
	})

	t.Run("a long run of one speaker or of unlabelled cues pages under the production ceiling", func(t *testing.T) {
		// About fifty minutes of cues, all by one label or by none: without the split
		// this would be one turn of about 160,000 characters on one page.
		for name, prefix := range map[string]string{"unlabelled": "", "one room's audio": "Conference Room: "} {
			t.Run(name, func(t *testing.T) {
				var b strings.Builder
				b.WriteString("WEBVTT\n")
				var want []string
				for i := 0; i < 3000; i++ {
					text := fmt.Sprintf("sentence %04d of the presentation, spoken by the same voice", i)
					want = append(want, text)
					fmt.Fprintf(&b, "\n%02d:%02d:%02d.000 --> %02d:%02d:%02d.500\n%s%s\n", i/3600, i/60%60, i%60, i/3600, i/60%60, i%60, prefix, text)
				}
				record := twoSessionTranscriptRecord()
				record.RecordingFiles = record.RecordingFiles[4:]
				reader := &fakeRecordingRecordReader{record: record}
				fetcher := &fakeRecordingFileFetcher{bodies: map[string]string{transcriptLinkA: b.String()}}
				svc := NewPastMeetingTranscriptService(reader, fetcher, constants.PastMeetingTranscriptMaxBytes, constants.PastMeetingTranscriptMaxPageChars)

				var got []string
				offset, pages := 0, 0
				for {
					resp, err := svc.GetPastMeetingTranscript(context.Background(), chatID, PastMeetingTranscriptWindow{Limit: 2000, Offset: offset})
					require.NoError(t, err)
					require.Greater(t, resp.TotalTurns, 1, "the run is split into several turns")
					pageChars := 0
					for _, turn := range resp.Turns {
						pageChars += utf8.RuneCountInString(turn.Speaker) + utf8.RuneCountInString(turn.Text)
						assert.Equal(t, strings.TrimSuffix(prefix, ": "), turn.Speaker, "each piece repeats the speaker")
						got = append(got, turn.Text)
					}
					assert.Less(t, pageChars, constants.PastMeetingTranscriptMaxPageChars)
					pages++
					if resp.NextOffset == nil {
						break
					}
					offset = *resp.NextOffset
				}
				assert.Greater(t, pages, 1)
				// Every cue's text comes back once, in order, across the pages and turns.
				assert.True(t, strings.Join(got, " ") == strings.Join(want, " "), "the pages hold every cue's text once, in order")
			})
		}
	})

	t.Run("the byte cap marks the response truncated and drops the partial cue", func(t *testing.T) {
		record := twoSessionTranscriptRecord()
		record.RecordingFiles = record.RecordingFiles[4:]
		reader := &fakeRecordingRecordReader{record: record}
		fetcher := &fakeRecordingFileFetcher{bodies: map[string]string{transcriptLinkA: vttSessionA}}
		svc := NewPastMeetingTranscriptService(reader, fetcher, int64(len(vttSessionA)-5), 40000)

		resp, err := svc.GetPastMeetingTranscript(context.Background(), chatID, defaultTranscriptWindow())
		require.NoError(t, err)
		assert.True(t, resp.Truncated)
		assert.Equal(t, 2, resp.TotalTurns)
		assert.Equal(t, []string{"0 00:00:01 Alice Example: Good morning. Agenda first.", "0 00:00:06 Bob Fixture: Sure."}, turnLines(resp.Turns))
	})

	t.Run("a transcript file with no cues is a session with no turns", func(t *testing.T) {
		svc, _, _ := newTranscriptTestService(twoSessionTranscriptRecord(), map[string]string{transcriptLinkA: "WEBVTT\n", transcriptLinkB: vttSessionB})

		resp, err := svc.GetPastMeetingTranscript(context.Background(), chatID, defaultTranscriptWindow())
		require.NoError(t, err)
		require.Len(t, resp.Sessions, 2)
		assert.Equal(t, 0, resp.Sessions[0].TurnCount)
		assert.Equal(t, 2, resp.TotalTurns)
		assert.Equal(t, 1, resp.Turns[0].Session)
	})

	t.Run("the marshalled response carries no link, identifier, size or secret", func(t *testing.T) {
		svc, _, _ := newTranscriptTestService(twoSessionTranscriptRecord(), twoSessionBodies())

		resp, err := svc.GetPastMeetingTranscript(context.Background(), chatID, defaultTranscriptWindow())
		require.NoError(t, err)
		out, err := json.Marshal(resp)
		require.NoError(t, err)
		for _, absent := range []string{
			"http", "example.com", "secret-a", "secret-b", "token", "hunter2", "pwd",
			"file-a-vtt", "file-b-vtt", "session-a-uuid", "host-meeting-uuid", "98765", "12345",
			"download_url", "play_url", "share_url", "password", "file_size", "uuid", "host",
		} {
			assert.NotContains(t, string(out), absent)
		}
	})

	t.Run("not found cases are 404 with one message and fetch nothing", func(t *testing.T) {
		tombstoned := twoSessionTranscriptRecord()
		tombstoned.TranscriptDeletedAt = "2026-10-02T09:00:00Z"
		noTranscript := twoSessionTranscriptRecord()
		noTranscript.RecordingFiles = noTranscript.RecordingFiles[:1]

		for _, tc := range []struct {
			name   string
			reader *fakeRecordingRecordReader
		}{
			{"no record (absent or soft-deleted)", &fakeRecordingRecordReader{err: domain.ErrRecordingRecordNotFound}},
			{"a transcript tombstone, with file entries left", &fakeRecordingRecordReader{record: tombstoned}},
			{"no TRANSCRIPT file", &fakeRecordingRecordReader{record: noTranscript}},
			{"null recording_files", &fakeRecordingRecordReader{record: &models.RecordingRecord{MeetingAndOccurrenceID: chatID}}},
		} {
			t.Run(tc.name, func(t *testing.T) {
				fetcher := &fakeRecordingFileFetcher{bodies: twoSessionBodies()}
				svc := NewPastMeetingTranscriptService(tc.reader, fetcher, 1<<20, 40000)

				_, err := svc.GetPastMeetingTranscript(context.Background(), chatID, defaultTranscriptWindow())
				assert.Equal(t, domain.ErrorTypeNotFound, domain.GetErrorType(err))
				assert.Equal(t, "no transcript for this past meeting", err.Error())
				assert.Empty(t, fetcher.calls)
			})
		}
	})

	t.Run("nil reader is 503 without reading anything", func(t *testing.T) {
		fetcher := &fakeRecordingFileFetcher{}
		svc := NewPastMeetingTranscriptService(nil, fetcher, 1<<20, 40000)

		_, err := svc.GetPastMeetingTranscript(context.Background(), chatID, defaultTranscriptWindow())
		assert.Equal(t, domain.ErrorTypeUnavailable, domain.GetErrorType(err))
		assert.Equal(t, "transcript could not be retrieved; please retry", err.Error())
		assert.Empty(t, fetcher.calls)
	})

	t.Run("a store read failure is passed through as 503", func(t *testing.T) {
		reader := &fakeRecordingRecordReader{err: domain.NewUnavailableError("recording record could not be read")}
		svc := NewPastMeetingTranscriptService(reader, &fakeRecordingFileFetcher{}, 1<<20, 40000)

		_, err := svc.GetPastMeetingTranscript(context.Background(), chatID, defaultTranscriptWindow())
		assert.Equal(t, domain.ErrorTypeUnavailable, domain.GetErrorType(err))
		assert.Equal(t, "recording record could not be read", err.Error())
	})

	t.Run("a record that does not decode is 500 with the transcript route's message", func(t *testing.T) {
		reader := &fakeRecordingRecordReader{err: domain.NewInternalError("saved chat record could not be decoded")}
		svc := NewPastMeetingTranscriptService(reader, &fakeRecordingFileFetcher{}, 1<<20, 40000)

		_, err := svc.GetPastMeetingTranscript(context.Background(), chatID, defaultTranscriptWindow())
		assert.Equal(t, domain.ErrorTypeInternal, domain.GetErrorType(err))
		assert.Equal(t, "transcript record could not be decoded", err.Error())
	})

	t.Run("the provider refusing the link is 410", func(t *testing.T) {
		for _, status := range []int{http.StatusForbidden, http.StatusNotFound, http.StatusGone} {
			t.Run(fmt.Sprint(status), func(t *testing.T) {
				reader := &fakeRecordingRecordReader{record: twoSessionTranscriptRecord()}
				fetcher := &fakeRecordingFileFetcher{err: providerStatusError(status)}
				svc := NewPastMeetingTranscriptService(reader, fetcher, 1<<20, 40000)

				resp, err := svc.GetPastMeetingTranscript(context.Background(), chatID, defaultTranscriptWindow())
				assert.Nil(t, resp)
				assert.Equal(t, domain.ErrorTypeGone, domain.GetErrorType(err))
				assert.Equal(t, "transcript is no longer available from the recording provider", err.Error())
			})
		}
	})

	t.Run("the provider answering the link with an html page is 410", func(t *testing.T) {
		// An expired link answers 200 with an HTML error page; the fetcher reports it
		// as domain.ErrRecordingFileHTML, by label or by content.
		reader := &fakeRecordingRecordReader{record: twoSessionTranscriptRecord()}
		fetcher := &fakeRecordingFileFetcher{err: fmt.Errorf("not served as text: %w", domain.ErrRecordingFileHTML)}
		svc := NewPastMeetingTranscriptService(reader, fetcher, 1<<20, 40000)

		resp, err := svc.GetPastMeetingTranscript(context.Background(), chatID, defaultTranscriptWindow())
		assert.Nil(t, resp)
		assert.Equal(t, domain.ErrorTypeGone, domain.GetErrorType(err))
		assert.Equal(t, "transcript is no longer available from the recording provider", err.Error())
	})

	t.Run("any other fetch failure is 503 and carries no link", func(t *testing.T) {
		for name, fetchErr := range map[string]error{
			"provider 5xx":       providerStatusError(http.StatusBadGateway),
			"provider 429":       providerStatusError(http.StatusTooManyRequests),
			"timeout":            errors.New("recording file fetch timed out"),
			"transport, url too": errors.New("Get \"" + transcriptLinkA + "\": dial tcp: lookup failed"),
		} {
			t.Run(name, func(t *testing.T) {
				reader := &fakeRecordingRecordReader{record: twoSessionTranscriptRecord()}
				fetcher := &fakeRecordingFileFetcher{err: fetchErr}
				svc := NewPastMeetingTranscriptService(reader, fetcher, 1<<20, 40000)

				_, err := svc.GetPastMeetingTranscript(context.Background(), chatID, defaultTranscriptWindow())
				assert.Equal(t, domain.ErrorTypeUnavailable, domain.GetErrorType(err))
				assert.Equal(t, "transcript could not be retrieved; please retry", err.Error())
				assert.NotContains(t, err.Error(), "secret-a")
			})
		}
	})

	t.Run("a file that is not WebVTT is 503", func(t *testing.T) {
		for name, body := range map[string]string{
			"plain text":       "Transcript not available\n",
			"missing header":   "1\n00:00:01.000 --> 00:00:02.000\nAlice Example: hi\n",
			"a saved chat log": "00:00:12\tFrom Alice Example to Everyone:\thello\n",
		} {
			t.Run(name, func(t *testing.T) {
				svc, _, _ := newTranscriptTestService(twoSessionTranscriptRecord(), map[string]string{transcriptLinkA: body, transcriptLinkB: vttSessionB})

				_, err := svc.GetPastMeetingTranscript(context.Background(), chatID, defaultTranscriptWindow())
				assert.Equal(t, domain.ErrorTypeUnavailable, domain.GetErrorType(err))
				assert.Equal(t, "transcript could not be retrieved; please retry", err.Error())
			})
		}
	})

	t.Run("one failing file fails the whole request with no partial transcript", func(t *testing.T) {
		svc, _, fetcher := newTranscriptTestService(twoSessionTranscriptRecord(), map[string]string{transcriptLinkA: vttSessionA})

		resp, err := svc.GetPastMeetingTranscript(context.Background(), chatID, defaultTranscriptWindow())
		assert.Nil(t, resp)
		assert.Equal(t, domain.ErrorTypeUnavailable, domain.GetErrorType(err))
		assert.Equal(t, []string{transcriptLinkA, transcriptLinkB}, fetcher.calls)
	})

	t.Run("invalid requests are 400 with the chat route's messages and read nothing", func(t *testing.T) {
		for _, tc := range []struct {
			name   string
			id     string
			window PastMeetingTranscriptWindow
			msg    string
		}{
			{"empty id", "", defaultTranscriptWindow(), "invalid past meeting ID"},
			{"id with a slash", "123/456", defaultTranscriptWindow(), "invalid past meeting ID"},
			{"id too long", strings.Repeat("1", 129), defaultTranscriptWindow(), "invalid past meeting ID"},
			{"limit 0", chatID, PastMeetingTranscriptWindow{Limit: 0}, "limit must be between 1 and 2000"},
			{"limit 2001", chatID, PastMeetingTranscriptWindow{Limit: 2001}, "limit must be between 1 and 2000"},
			{"negative offset", chatID, PastMeetingTranscriptWindow{Limit: 10, Offset: -1}, "offset must be 0 or greater"},
		} {
			t.Run(tc.name, func(t *testing.T) {
				reader := &fakeRecordingRecordReader{record: twoSessionTranscriptRecord()}
				svc := NewPastMeetingTranscriptService(reader, &fakeRecordingFileFetcher{}, 1<<20, 40000)

				_, err := svc.GetPastMeetingTranscript(context.Background(), tc.id, tc.window)
				assert.Equal(t, domain.ErrorTypeValidation, domain.GetErrorType(err))
				assert.Equal(t, tc.msg, err.Error())
				assert.Empty(t, reader.calls)
			})
		}
	})
}

// turnLines renders turns as "session offset speaker: text" for compact assertions.
func turnLines(turns []itx.PastMeetingTranscriptTurn) []string {
	lines := make([]string, 0, len(turns))
	for _, t := range turns {
		lines = append(lines, fmt.Sprintf("%d %s %s: %s", t.Session, t.Offset, t.Speaker, t.Text))
	}
	return lines
}

func intPtr(i int) *int { return &i }

// blockingTextFetcher holds every fetch until release is closed.
type blockingTextFetcher struct{ release chan struct{} }

func (f blockingTextFetcher) FetchText(context.Context, string, int64) ([]byte, bool, error) {
	<-f.release
	return nil, false, errors.New("released")
}

func (f blockingTextFetcher) StreamText(context.Context, string, int64, func(io.Reader, func() bool) error) error {
	<-f.release
	return errors.New("released")
}
