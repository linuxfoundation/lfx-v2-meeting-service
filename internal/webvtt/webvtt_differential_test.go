// Copyright The Linux Foundation and each contributor to LFX.
// SPDX-License-Identifier: MIT

package webvtt

import (
	"bytes"
	"io"
	"os"
	"path/filepath"
	"testing"
	"testing/iotest"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestReadTurnsMatchesWholeBodyParser checks the line-by-line parser against the
// whole-body parser it replaced (webvtt_reference_test.go): the same error, the
// same cues and the same turns, on every fixture, on the transcript at the cap,
// and on bodies cut at a cap at every byte, read whole, a byte at a time and in
// halves.
func TestReadTurnsMatchesWholeBodyParser(t *testing.T) {
	bodies := map[string][]byte{
		"at cap": transcriptAtCap(capBytes),
	}
	paths, err := filepath.Glob(filepath.Join("testdata", "*.vtt"))
	require.NoError(t, err)
	require.NotEmpty(t, paths)
	for _, p := range paths {
		data, err := os.ReadFile(p) // #nosec G304 -- test fixtures
		require.NoError(t, err)
		bodies[filepath.Base(p)] = data
	}
	for name, body := range map[string]string{
		"empty":                "",
		"signature only":       "WEBVTT",
		"not a signature":      "WEBVTTX\n\n00:00:01.000 --> 00:00:02.000\nA: hi\n",
		"html":                 "<!DOCTYPE html><html></html>",
		"signature with text":  "WEBVTT - title\nKind: captions\n\n00:00:01.000 --> 00:00:02.000\nA: hi\n",
		"lone CR":              "WEBVTT\r\r1\r00:00:01.000 --> 00:00:02.000\rA: one\r\r00:00:03.000 --> 00:00:04.000\rA: two\r",
		"mixed endings":        "\xEF\xBB\xBFWEBVTT\r\n\n\r00:00:01.000 --> 00:00:02.000\r\nA: one\n\r\n\r\r\n00:00:03.000 --> 00:00:04.000\nB: two\r\n",
		"blank runs":           "WEBVTT\n\n\n\n00:00:01.000 --> 00:00:02.000\nA: one\n\n\n\n\n00:00:03.000 --> 00:00:04.000\nA: two\n\n",
		"whitespace lines":     "WEBVTT\n \n00:00:01.000 --> 00:00:02.000\nA: one\n\t\n\n00:00:03.000 --> 00:00:04.000\n \nA: two",
		"cue after header":     "WEBVTT\n00:00:01.000 --> 00:00:02.000\nA: in the header\n\n00:00:03.000 --> 00:00:04.000\nA: kept",
		"metadata and garbage": "WEBVTT\n\nNOTE a: b\n00:00:01.000 --> 00:00:02.000\n\nSTYLE\n::cue {}\n\nid\nx\n00:00:02.000 --> 00:00:03.000\nA: late timing\n\nbad --> 00:00:04.000\nA: bad\n\n00:00:05.000 --> 00:00:06.000\n\n00:00:07.000 --> 00:00:08.000\nAction items:\n",
		"long speaker runs":    "WEBVTT\n\n00:00:01.000 --> 00:00:02.000\nA: aaaa aaaa aaaa\n\n00:00:02.000 --> 00:00:03.000\nA: bbbb bbbb bbbb\n\n00:00:03.000 --> 00:00:04.000\nA: cccc\n\n00:00:04.000 --> 00:00:05.000\nno speaker\n\n00:00:05.000 --> 00:00:06.000\nstill none\n\n00:00:06.000 --> 00:00:07.000\nA: dddd\n",
	} {
		bodies[name] = []byte(body)
	}

	for name, body := range bodies {
		t.Run(name, func(t *testing.T) {
			small := len(body) < 4096
			for _, truncated := range []bool{false, true} {
				assertSameAsReference(t, body, truncated, small)
			}
			if small {
				// Cut at a cap at every byte, as the fetcher cuts a long body.
				for i := range len(body) {
					assertSameAsReference(t, body[:i], true, false)
				}
			} else {
				assertSameAsReference(t, body[:len(body)/2], true, false)
			}
		})
	}
}

// assertSameAsReference compares both parsers on one body, with a small turn
// bound (runs split often) and the route's.
func assertSameAsReference(t *testing.T, body []byte, truncated, byteAtATime bool) {
	t.Helper()
	wantCues, wantErr := refParse(body, truncated)
	gotCues, gotErr := Parse(body, truncated)
	require.Equal(t, wantErr, gotErr, "Parse error, truncated=%v, body %q", truncated, clip(body))
	assert.Equal(t, wantCues, gotCues, "Parse cues, truncated=%v, body %q", truncated, clip(body))

	readers := map[string]func() io.Reader{
		"whole":  func() io.Reader { return bytes.NewReader(body) },
		"halves": func() io.Reader { return iotest.HalfReader(bytes.NewReader(body)) },
	}
	if byteAtATime {
		readers["one byte"] = func() io.Reader { return iotest.OneByteReader(bytes.NewReader(body)) }
	}
	bounds := []int{24, 40000}
	if len(body) > 1<<20 {
		bounds = bounds[1:] // the transcript at the cap: the route's bound only, to keep the race run short
	}
	for _, maxChars := range bounds {
		var want []Turn
		if wantErr == nil {
			want = refTurns(wantCues, maxChars)
		}
		for rname, r := range readers {
			got, err := ReadTurns(r(), func() bool { return truncated }, maxChars)
			require.Equal(t, wantErr, err, "ReadTurns error (%s), truncated=%v, body %q", rname, truncated, clip(body))
			assert.Equal(t, want, got, "ReadTurns turns (%s, %d chars), truncated=%v, body %q", rname, maxChars, truncated, clip(body))
		}
	}
}

// clip keeps failure messages short for the transcript at the cap.
func clip(body []byte) []byte {
	if len(body) > 200 {
		return body[:200]
	}
	return body
}

// TestReadTurnsReadError checks that a failing body is an error, not a short
// transcript.
func TestReadTurnsReadError(t *testing.T) {
	r := io.MultiReader(bytes.NewReader([]byte("WEBVTT\n\n00:00:01.000 --> 00:00:02.000\nA: hi\n\n")), iotest.ErrReader(io.ErrUnexpectedEOF))
	turns, err := ReadTurns(r, func() bool { return false }, 40000)
	require.ErrorIs(t, err, io.ErrUnexpectedEOF)
	assert.Nil(t, turns)
}
