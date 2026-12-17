// Copyright The Linux Foundation and each contributor to LFX.
// SPDX-License-Identifier: MIT

// Package webvtt parses the WebVTT transcript the meeting provider saves next
// to a cloud recording (the TRANSCRIPT recording file) and compacts its cues
// into speaker turns.
//
// The parser has no dependency on the HTTP layer or on any model of this
// service so it can be exercised with fixtures alone. It interprets nothing:
// cue text is data, returned as the provider wrote it apart from the layout's
// own framing (the "Speaker: " prefix, line breaks and runs of whitespace).
package webvtt

import (
	"bytes"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"unicode/utf8"
)

// ErrNotWebVTT means the file does not open with the WEBVTT signature: it is not
// a transcript (an error page or another file served on the link).
var ErrNotWebVTT = errors.New("transcript file is not a WebVTT document")

// Cue is one transcript cue as parsed from the file.
type Cue struct {
	// Start is the cue's start time as HH:MM:SS, elapsed since the recording
	// session started; milliseconds are dropped. It is not a clock time.
	Start string
	// Speaker is the display name before the first ": " of the cue text (the
	// provider's layout), trimmed; empty when the cue has no such prefix.
	Speaker string
	// Text is the cue text after the speaker prefix, trimmed, with every run of
	// whitespace (line breaks included) collapsed to one space.
	Text string
}

// Turn is a run of consecutive cues by one speaker, bounded in length (see Turns).
type Turn struct {
	// Start is the first cue's Start.
	Start string
	// Speaker is the cues' common Speaker; empty for unattributed cues.
	Speaker string
	// Text is the cues' text joined with single spaces.
	Text string
}

// Parse parses a WebVTT transcript. data is the whole file, or its first part
// when the caller cut it at a byte cap; truncated says which. When truncated,
// the block after the last blank line is dropped, since it may be a cue cut
// short, so a cue is never returned with part of its text missing.
//
// The file must open (after an optional UTF-8 byte-order mark) with "WEBVTT",
// alone on its line or followed by a space or a tab; anything else is
// ErrNotWebVTT. Blocks are separated by blank lines. A block whose timing line
// ("start --> end") is missing or whose start time does not parse is not a cue
// and is skipped, as are the header block and NOTE, STYLE and REGION blocks
// (recognised by their first line, whatever follows). A cue with no text is
// skipped too.
func Parse(data []byte, truncated bool) ([]Cue, error) {
	data = bytes.TrimPrefix(data, []byte("\xEF\xBB\xBF"))
	text := strings.ReplaceAll(string(data), "\r\n", "\n")
	text = strings.ReplaceAll(text, "\r", "\n")

	if !hasSignature(text) {
		return nil, ErrNotWebVTT
	}
	if truncated {
		if i := strings.LastIndex(text, "\n\n"); i >= 0 {
			text = text[:i]
		} else {
			// Only the header survived the cut: no complete cue.
			return []Cue{}, nil
		}
	}

	blocks := strings.Split(text, "\n\n")
	cues := make([]Cue, 0, len(blocks))
	// The first block is the header (WEBVTT and any header lines).
	for _, block := range blocks[1:] {
		if cue, ok := parseBlock(block); ok {
			cues = append(cues, cue)
		}
	}
	return cues, nil
}

// hasSignature reports whether text opens with the WebVTT file signature.
func hasSignature(text string) bool {
	const signature = "WEBVTT"
	if !strings.HasPrefix(text, signature) {
		return false
	}
	rest := text[len(signature):]
	return rest == "" || rest[0] == ' ' || rest[0] == '\t' || rest[0] == '\n'
}

// parseBlock parses one blank-line-separated block as a cue: an optional
// identifier line, the timing line, then the text lines.
func parseBlock(block string) (Cue, bool) {
	lines := strings.Split(strings.Trim(block, "\n"), "\n")
	if isMetadataBlock(lines[0]) {
		return Cue{}, false // a comment or a style or region definition, never text
	}
	timing := -1
	for i, line := range lines {
		if i > 1 {
			break // the timing line is the first or the second line of a cue
		}
		if strings.Contains(line, "-->") {
			timing = i
			break
		}
	}
	if timing < 0 {
		return Cue{}, false // header continuation or garbage
	}
	startField, _, _ := strings.Cut(lines[timing], "-->")
	start, ok := parseTimestamp(strings.TrimSpace(startField))
	if !ok {
		return Cue{}, false
	}

	body := collapseSpace(strings.Join(lines[timing+1:], " "))
	speaker, said := splitSpeaker(body)
	if said == "" {
		return Cue{}, false
	}
	return Cue{Start: start, Speaker: speaker, Text: said}, true
}

// isMetadataBlock reports whether a block's first line opens a NOTE, STYLE or
// REGION block: the keyword alone on the line, or followed by a space or a tab.
func isMetadataBlock(first string) bool {
	for _, keyword := range []string{"NOTE", "STYLE", "REGION"} {
		if first == keyword || strings.HasPrefix(first, keyword+" ") || strings.HasPrefix(first, keyword+"\t") {
			return true
		}
	}
	return false
}

// splitSpeaker splits the provider's "Speaker: text" layout at the first ": ".
// Text with no such separator, or with nothing before it, has no speaker and is
// kept whole: text that only ends in a colon ("Action items:") is never taken
// for a speaker with nothing said.
func splitSpeaker(body string) (speaker, text string) {
	name, said, found := strings.Cut(body, ": ")
	name = strings.TrimSpace(name)
	if !found || name == "" {
		return "", body
	}
	return name, strings.TrimSpace(said)
}

// collapseSpace trims s and collapses each run of whitespace to one space.
func collapseSpace(s string) string {
	return strings.Join(strings.Fields(s), " ")
}

// parseTimestamp parses a WebVTT timestamp ("HH:MM:SS.ttt", hours of two or
// more digits, or "MM:SS.ttt") and formats it as HH:MM:SS, dropping the
// milliseconds.
func parseTimestamp(ts string) (string, bool) {
	clock, frac, found := strings.Cut(ts, ".")
	if !found || len(frac) != 3 || !allDigits(frac) {
		return "", false
	}
	parts := strings.Split(clock, ":")
	var hours, minutes, seconds int
	var err error
	switch len(parts) {
	case 3:
		if len(parts[0]) < 2 || !allDigits(parts[0]) {
			return "", false
		}
		if hours, err = strconv.Atoi(parts[0]); err != nil {
			return "", false
		}
		parts = parts[1:]
	case 2:
	default:
		return "", false
	}
	if len(parts[0]) != 2 || len(parts[1]) != 2 || !allDigits(parts[0]) || !allDigits(parts[1]) {
		return "", false
	}
	minutes, _ = strconv.Atoi(parts[0])
	seconds, _ = strconv.Atoi(parts[1])
	if minutes > 59 || seconds > 59 {
		return "", false
	}
	return fmt.Sprintf("%02d:%02d:%02d", hours, minutes, seconds), true
}

func allDigits(s string) bool {
	if s == "" {
		return false
	}
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return true
}

// Turns merges consecutive cues of one speaker into turns, in order. Cues with
// no speaker merge with each other the same way. A run is split at a cue
// boundary before the turn's speaker and text would reach maxChars characters
// (Unicode characters, not bytes): the next piece is a new turn of the same
// speaker, starting at its first cue. A turn therefore stays under maxChars
// unless a single cue alone reaches it. The result is never nil.
func Turns(cues []Cue, maxChars int) []Turn {
	turns := make([]Turn, 0)
	var texts []string
	var current Turn
	chars := 0 // characters of current's speaker and joined text
	flush := func() {
		if len(texts) > 0 {
			current.Text = strings.Join(texts, " ")
			turns = append(turns, current)
		}
		texts = nil
	}
	for _, c := range cues {
		textChars := utf8.RuneCountInString(c.Text)
		if len(texts) > 0 && c.Speaker == current.Speaker && chars+1+textChars < maxChars {
			texts = append(texts, c.Text)
			chars += 1 + textChars // the joining space and the cue's text
			continue
		}
		flush()
		current = Turn{Start: c.Start, Speaker: c.Speaker}
		texts = []string{c.Text}
		chars = utf8.RuneCountInString(c.Speaker) + textChars
	}
	flush()
	return turns
}
