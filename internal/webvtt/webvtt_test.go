// Copyright The Linux Foundation and each contributor to LFX.
// SPDX-License-Identifier: MIT

package webvtt

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func fixture(t *testing.T, name string) []byte {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("testdata", name))
	require.NoError(t, err)
	return data
}

func TestParse(t *testing.T) {
	t.Run("provider layout: speaker prefix, start time without milliseconds, whitespace collapsed", func(t *testing.T) {
		got, err := Parse(fixture(t, "zoom.vtt"), false)
		require.NoError(t, err)
		assert.Equal(t, []Cue{
			{Start: "00:00:01", Speaker: "Alice Example", Text: "Good morning, everyone."},
			{Start: "00:00:04", Speaker: "Alice Example", Text: "Let's start with the agenda."},
			// Only the first ": " separates the speaker; the rest is text, line breaks become spaces.
			{Start: "00:00:09", Speaker: "Bob Fixture", Text: "Agenda: item one, item two."},
			{Start: "00:01:02", Speaker: "Alice Example", Text: "Thanks."},
			// No "Name: " prefix: no speaker.
			{Start: "00:01:06", Speaker: "", Text: "(inaudible)"},
			{Start: "01:02:03", Speaker: "Carol Example", Text: "Spaced out text"},
		}, got)
	})

	t.Run("CRLF line endings", func(t *testing.T) {
		got, err := Parse(fixture(t, "crlf.vtt"), false)
		require.NoError(t, err)
		assert.Equal(t, []Cue{
			{Start: "00:00:01", Speaker: "Alice Example", Text: "line one"},
			{Start: "00:00:03", Speaker: "Bob Fixture", Text: "line two"},
		}, got)
	})

	t.Run("BOM, header text, NOTE and STYLE blocks, cue settings, bad timing, short timestamps, colon-ended text", func(t *testing.T) {
		got, err := Parse(fixture(t, "odd_blocks.vtt"), false)
		require.NoError(t, err)
		assert.Equal(t, []Cue{
			{Start: "00:00:01", Speaker: "Alice Example", Text: "no identifier line"},
			{Start: "00:00:05", Speaker: "Bob Fixture", Text: "short timestamp form"},
			// No ": " separator: the text is kept whole, with no speaker.
			{Start: "00:00:07", Speaker: "", Text: "Alice Example:"},
		}, got)
	})

	t.Run("text ending in a colon is speakerless text, never dropped; a cue with no text is", func(t *testing.T) {
		body := "WEBVTT\n\n" +
			"00:00:01.000 --> 00:00:02.000\nAction items:\n\n" +
			"00:00:03.000 --> 00:00:04.000\nBob Fixture: Action items: one, two\n\n" +
			"00:00:05.000 --> 00:00:06.000\n   \n"
		got, err := Parse([]byte(body), false)
		require.NoError(t, err)
		assert.Equal(t, []Cue{
			{Start: "00:00:01", Speaker: "", Text: "Action items:"},
			{Start: "00:00:03", Speaker: "Bob Fixture", Text: "Action items: one, two"},
		}, got)
	})

	t.Run("NOTE, STYLE and REGION blocks are skipped even with a timing line", func(t *testing.T) {
		body := "WEBVTT\n\n" +
			"NOTE\n00:00:01.000 --> 00:00:02.000\nInternal annotation\n\n" +
			"NOTE\tannotated\n00:00:01.000 --> 00:00:02.000\nAnother annotation\n\n" +
			"STYLE\n00:00:01.000 --> 00:00:02.000\n::cue { color: red }\n\n" +
			"REGION id:r1\n00:00:01.000 --> 00:00:02.000\nwidth:40%\n\n" +
			"NOTES-1\n00:00:03.000 --> 00:00:04.000\nAlice Example: an identifier that only starts like NOTE\n"
		got, err := Parse([]byte(body), false)
		require.NoError(t, err)
		assert.Equal(t, []Cue{
			{Start: "00:00:03", Speaker: "Alice Example", Text: "an identifier that only starts like NOTE"},
		}, got)
	})

	t.Run("a file without the WEBVTT signature is refused", func(t *testing.T) {
		for name, body := range map[string]string{
			"html page":           "<!DOCTYPE html><html><body>Sign in</body></html>",
			"chat log":            "00:00:12\tFrom Alice Example to Everyone:\thello\n",
			"signature glued":     "WEBVTTX\n\n00:00:01.000 --> 00:00:02.000\nA: b\n",
			"signature not first": "\nWEBVTT\n\n00:00:01.000 --> 00:00:02.000\nA: b\n",
			"empty":               "",
		} {
			t.Run(name, func(t *testing.T) {
				_, err := Parse([]byte(body), false)
				assert.ErrorIs(t, err, ErrNotWebVTT)
			})
		}
	})

	t.Run("a file with only the header has no cues", func(t *testing.T) {
		for _, body := range []string{"WEBVTT", "WEBVTT\n", "WEBVTT\tKind: captions\n\n"} {
			got, err := Parse([]byte(body), false)
			require.NoError(t, err)
			assert.NotNil(t, got)
			assert.Empty(t, got)
		}
	})

	t.Run("truncated: the block after the last blank line is dropped", func(t *testing.T) {
		data := fixture(t, "zoom.vtt")
		// Cut inside cue 6's text: cue 6 must not come back with part of its text.
		cut := data[:len(data)-8]
		got, err := Parse(cut, true)
		require.NoError(t, err)
		require.Len(t, got, 5)
		assert.Equal(t, "(inaudible)", got[4].Text)

		// Not truncated, the same bytes keep the partial last cue (the file really ends there).
		got, err = Parse(cut, false)
		require.NoError(t, err)
		require.Len(t, got, 6)
	})

	t.Run("truncated inside the header: no cues, no error", func(t *testing.T) {
		got, err := Parse([]byte("WEBVTT\n1\n00:00:01.0"), true)
		require.NoError(t, err)
		assert.Empty(t, got)
	})
}

func TestParseTimestamp(t *testing.T) {
	for in, want := range map[string]string{
		"00:00:01.120":  "00:00:01",
		"12:34:56.789":  "12:34:56",
		"123:00:00.000": "123:00:00",
		"05:09.999":     "00:05:09",
	} {
		got, ok := parseTimestamp(in)
		assert.True(t, ok, in)
		assert.Equal(t, want, got, in)
	}
	for _, in := range []string{"", "00:00:01", "00:00:01.12", "0:00:01.000", "00:60:00.000", "00:00:60.000", "aa:00:01.000", "00:00:01,000", "1:2:3:4.000"} {
		_, ok := parseTimestamp(in)
		assert.False(t, ok, in)
	}
}

func TestTurns(t *testing.T) {
	t.Run("consecutive cues of one speaker merge; the first start is kept", func(t *testing.T) {
		got := Turns([]Cue{
			{Start: "00:00:01", Speaker: "Alice Example", Text: "Good morning."},
			{Start: "00:00:04", Speaker: "Alice Example", Text: "Agenda first."},
			{Start: "00:00:09", Speaker: "Bob Fixture", Text: "Sure."},
			{Start: "00:01:02", Speaker: "Alice Example", Text: "Thanks."},
			{Start: "00:01:06", Speaker: "", Text: "(inaudible)"},
			{Start: "00:01:07", Speaker: "", Text: "(crosstalk)"},
		}, 40000)
		assert.Equal(t, []Turn{
			{Start: "00:00:01", Speaker: "Alice Example", Text: "Good morning. Agenda first."},
			{Start: "00:00:09", Speaker: "Bob Fixture", Text: "Sure."},
			{Start: "00:01:02", Speaker: "Alice Example", Text: "Thanks."},
			{Start: "00:01:06", Speaker: "", Text: "(inaudible) (crosstalk)"},
		}, got)
	})

	t.Run("a run of one speaker is split before it would reach the cap", func(t *testing.T) {
		ten := "abcdefghij" // 10 characters
		for _, speaker := range []string{"Al", ""} {
			cues := []Cue{
				{Start: "00:00:01", Speaker: speaker, Text: ten},
				{Start: "00:00:02", Speaker: speaker, Text: ten},
				{Start: "00:00:03", Speaker: speaker, Text: ten},
				{Start: "00:00:04", Speaker: speaker, Text: ten},
				{Start: "00:00:05", Speaker: speaker, Text: ten},
			}
			// With "Al": 2+10 = 12, +11 = 23, +11 = 34 reaches 30, so the third cue starts a
			// new turn. Without a speaker: 10, 21, 32: the same split.
			got := Turns(cues, 30)
			assert.Equal(t, []Turn{
				{Start: "00:00:01", Speaker: speaker, Text: ten + " " + ten},
				{Start: "00:00:03", Speaker: speaker, Text: ten + " " + ten},
				{Start: "00:00:05", Speaker: speaker, Text: ten},
			}, got, "speaker %q", speaker)
			for _, turn := range got {
				assert.Less(t, utf8.RuneCountInString(turn.Speaker)+utf8.RuneCountInString(turn.Text), 30)
			}
		}
	})

	t.Run("the cap counts characters, not bytes", func(t *testing.T) {
		e := strings.Repeat("é", 10) // 10 characters, 20 bytes
		got := Turns([]Cue{{Start: "00:00:01", Text: e}, {Start: "00:00:02", Text: e}}, 22)
		require.Len(t, got, 1, "21 characters stay under 22")
	})

	t.Run("a single cue longer than the cap is a turn of its own", func(t *testing.T) {
		long := strings.Repeat("x", 50)
		got := Turns([]Cue{
			{Start: "00:00:01", Speaker: "Al", Text: "short"},
			{Start: "00:00:02", Speaker: "Al", Text: long},
			{Start: "00:00:03", Speaker: "Al", Text: "after"},
		}, 30)
		assert.Equal(t, []Turn{
			{Start: "00:00:01", Speaker: "Al", Text: "short"},
			{Start: "00:00:02", Speaker: "Al", Text: long},
			{Start: "00:00:03", Speaker: "Al", Text: "after"},
		}, got)
	})

	t.Run("no cues is an empty, non-nil list", func(t *testing.T) {
		got := Turns(nil, 40000)
		assert.NotNil(t, got)
		assert.Empty(t, got)
	})
}
