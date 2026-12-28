// Copyright The Linux Foundation and each contributor to LFX.
// SPDX-License-Identifier: MIT

package service

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	genserver "github.com/linuxfoundation/lfx-v2-meeting-service/gen/http/meeting_service/server"
	"github.com/linuxfoundation/lfx-v2-meeting-service/pkg/models/itx"
)

func TestConvertPastMeetingTranscriptToGoa(t *testing.T) {
	start := time.Date(2026, 10, 1, 15, 0, 0, 0, time.FixedZone("plus2", 2*3600))
	end := time.Date(2026, 10, 1, 16, 2, 11, 0, time.UTC)
	next := 180

	t.Run("maps the page, timestamps as RFC3339 UTC", func(t *testing.T) {
		got := ConvertPastMeetingTranscriptToGoa(&itx.PastMeetingTranscriptResponse{
			MeetingAndOccurrenceID: "96365872728-1630560600000",
			TotalTurns:             412,
			Offset:                 0,
			NextOffset:             &next,
			Truncated:              true,
			Speakers:               []string{"Alice Example", "Bob Fixture"},
			Sessions:               []itx.PastMeetingTranscriptSession{{RecordingStart: start, RecordingEnd: end, TurnCount: 412}},
			Turns:                  []itx.PastMeetingTranscriptTurn{{Session: 0, Offset: "00:12:34", Speaker: "Alice Example", Text: "Let's start with the agenda."}},
		})

		assert.Equal(t, "96365872728-1630560600000", got.MeetingAndOccurrenceID)
		assert.Equal(t, 412, got.TotalTurns)
		assert.Equal(t, 0, got.Offset)
		require.NotNil(t, got.NextOffset)
		assert.Equal(t, 180, *got.NextOffset)
		assert.True(t, got.Truncated)
		assert.Equal(t, []string{"Alice Example", "Bob Fixture"}, got.Speakers)
		require.Len(t, got.Sessions, 1)
		require.NotNil(t, got.Sessions[0].RecordingStart)
		assert.Equal(t, "2026-10-01T13:00:00Z", *got.Sessions[0].RecordingStart)
		require.NotNil(t, got.Sessions[0].RecordingEnd)
		assert.Equal(t, "2026-10-01T16:02:11Z", *got.Sessions[0].RecordingEnd)
		assert.Equal(t, 412, got.Sessions[0].TurnCount)
		require.Len(t, got.Turns, 1)
		assert.Equal(t, 0, got.Turns[0].Session)
		assert.Equal(t, "00:12:34", got.Turns[0].Offset)
		assert.Equal(t, "Alice Example", got.Turns[0].Speaker)
		assert.Equal(t, "Let's start with the agenda.", got.Turns[0].Text)
	})

	t.Run("omits zero timestamps and next_offset at the end; empty lists stay arrays", func(t *testing.T) {
		got := ConvertPastMeetingTranscriptToGoa(&itx.PastMeetingTranscriptResponse{
			MeetingAndOccurrenceID: "96365872728-1630560600000",
			Offset:                 3,
			Sessions:               []itx.PastMeetingTranscriptSession{{}},
		})

		out, err := json.Marshal(genserver.NewGetItxPastMeetingTranscriptResponseBody(got))
		require.NoError(t, err)
		assert.JSONEq(t, `{"meeting_and_occurrence_id":"96365872728-1630560600000","total_turns":0,"offset":3,"truncated":false,"speakers":[],"sessions":[{"turn_count":0}],"turns":[]}`, string(out))
	})

	t.Run("wire body has snake_case keys and only the contract's fields", func(t *testing.T) {
		got := ConvertPastMeetingTranscriptToGoa(&itx.PastMeetingTranscriptResponse{
			MeetingAndOccurrenceID: "96365872728-1630560600000",
			TotalTurns:             2,
			NextOffset:             &next,
			Speakers:               []string{"Alice Example"},
			Sessions:               []itx.PastMeetingTranscriptSession{{RecordingStart: end, RecordingEnd: end, TurnCount: 2}},
			Turns:                  []itx.PastMeetingTranscriptTurn{{Offset: "00:00:01", Speaker: "Alice Example", Text: "hi"}},
		})
		out, err := json.Marshal(genserver.NewGetItxPastMeetingTranscriptResponseBody(got))
		require.NoError(t, err)

		var body map[string]any
		require.NoError(t, json.Unmarshal(out, &body))
		assert.ElementsMatch(t, []string{"meeting_and_occurrence_id", "total_turns", "offset", "next_offset", "truncated", "speakers", "sessions", "turns"}, keysOf(body))
		session := body["sessions"].([]any)[0].(map[string]any)
		assert.ElementsMatch(t, []string{"recording_start", "recording_end", "turn_count"}, keysOf(session))
		turn := body["turns"].([]any)[0].(map[string]any)
		assert.ElementsMatch(t, []string{"session", "offset", "speaker", "text"}, keysOf(turn))

		lower := strings.ToLower(string(out))
		for _, forbidden := range []string{"url", "password", "passcode", "host", "file_size", "uuid", "\"id\""} {
			assert.NotContains(t, lower, forbidden)
		}
	})
}
