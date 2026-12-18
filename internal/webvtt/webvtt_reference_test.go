// Copyright The Linux Foundation and each contributor to LFX.
// SPDX-License-Identifier: MIT

package webvtt

import (
	"bytes"
	"strings"
	"unicode/utf8"
)

// The parser as it was before it read the body line by line: the whole body as
// one string, CRLF replaced, split into blocks. The differential test checks that
// the line-by-line parser gives the same cues and turns.

func refParse(data []byte, truncated bool) ([]Cue, error) {
	data = bytes.TrimPrefix(data, []byte("\xEF\xBB\xBF"))
	text := strings.ReplaceAll(string(data), "\r\n", "\n")
	text = strings.ReplaceAll(text, "\r", "\n")

	if !refHasSignature(text) {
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
		if cue, ok := refParseBlock(block); ok {
			cues = append(cues, cue)
		}
	}
	return cues, nil
}

func refHasSignature(text string) bool {
	const signature = "WEBVTT"
	if !strings.HasPrefix(text, signature) {
		return false
	}
	rest := text[len(signature):]
	return rest == "" || rest[0] == ' ' || rest[0] == '\t' || rest[0] == '\n'
}

func refParseBlock(block string) (Cue, bool) {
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

func refTurns(cues []Cue, maxChars int) []Turn {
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
