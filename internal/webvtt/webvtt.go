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
	"bufio"
	"bytes"
	"errors"
	"fmt"
	"io"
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
// ErrNotWebVTT. Lines end at "\n", "\r\n" or a lone "\r". Blocks are separated
// by blank lines. A block whose timing line ("start --> end") is missing or
// whose start time does not parse is not a cue and is skipped, as are the header
// block and NOTE, STYLE and REGION blocks (recognised by their first line,
// whatever follows). A cue with no text is skipped too.
//
// Parse reads data the way ReadTurns reads a body, and collects the cues.
func Parse(data []byte, truncated bool) ([]Cue, error) {
	cues := make([]Cue, 0)
	err := scanCues(bytes.NewReader(data), func() bool { return truncated }, func(c Cue) {
		cues = append(cues, c)
	})
	if err != nil {
		return nil, err
	}
	return cues, nil
}

// ReadTurns reads a WebVTT transcript from r line by line and returns its turns,
// as Turns(Parse(body, truncated), maxChars) would for the whole body, without
// holding the body: each block is parsed when the blank line after it arrives,
// and each cue merged into the turns as it comes. truncated is called once r is
// exhausted and says whether the body was cut at a byte cap; the block after the
// last blank line is then dropped, as Parse drops it. An error from r is returned
// wrapped; a body that is not WebVTT is ErrNotWebVTT.
func ReadTurns(r io.Reader, truncated func() bool, maxChars int) ([]Turn, error) {
	b := newTurnBuilder(maxChars)
	if err := scanCues(r, truncated, b.add); err != nil {
		return nil, err
	}
	return b.finish(), nil
}

// maxLineBytes bounds one line of the body. The callers cap the body itself (the
// transcript route at 5 MiB a file), so no real line comes near it.
const maxLineBytes = 64 << 20

// scanCues reads r line by line and calls emit for each cue, in order. It holds
// the lines of one block at a time.
func scanCues(r io.Reader, truncated func() bool, emit func(Cue)) error {
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 0, 64<<10), maxLineBytes)
	sc.Split(scanLines)

	if !sc.Scan() {
		if err := sc.Err(); err != nil {
			return fmt.Errorf("reading transcript: %w", err)
		}
		return ErrNotWebVTT
	}
	if !hasSignature(bytes.TrimPrefix(sc.Bytes(), []byte("\xEF\xBB\xBF"))) {
		return ErrNotWebVTT
	}

	inHeader := true // the first block is the header (WEBVTT and any header lines)
	var lines []string
	for sc.Scan() {
		line := sc.Bytes()
		if len(line) > 0 {
			if !inHeader {
				lines = append(lines, string(line))
			}
			continue
		}
		// A blank line ends the block.
		inHeader = false
		if len(lines) > 0 {
			if cue, ok := parseBlock(lines); ok {
				emit(cue)
			}
			lines = lines[:0]
		}
	}
	if err := sc.Err(); err != nil {
		return fmt.Errorf("reading transcript: %w", err)
	}
	// The last block has no blank line after it. A body cut at a cap may have cut
	// it short, so it is dropped then.
	if len(lines) > 0 && !truncated() {
		if cue, ok := parseBlock(lines); ok {
			emit(cue)
		}
	}
	return nil
}

// scanLines is a bufio.SplitFunc for lines ended by "\n", "\r\n" or a lone
// "\r"; the terminator is not part of the line. A "\r" at the end of the data
// read so far waits for more data, to tell "\r\n" from a lone "\r".
func scanLines(data []byte, atEOF bool) (advance int, token []byte, err error) {
	if atEOF && len(data) == 0 {
		return 0, nil, nil
	}
	if i := bytes.IndexAny(data, "\r\n"); i >= 0 {
		if data[i] == '\n' {
			return i + 1, data[:i], nil
		}
		if i+1 < len(data) {
			if data[i+1] == '\n' {
				return i + 2, data[:i], nil
			}
			return i + 1, data[:i], nil
		}
		if atEOF {
			return i + 1, data[:i], nil
		}
		return 0, nil, nil // a "\r" last: wait for the next byte
	}
	if atEOF {
		return len(data), data, nil
	}
	return 0, nil, nil
}

// hasSignature reports whether the first line opens with the WebVTT file
// signature: "WEBVTT" alone, or followed by a space or a tab.
func hasSignature(first []byte) bool {
	const signature = "WEBVTT"
	if !bytes.HasPrefix(first, []byte(signature)) {
		return false
	}
	rest := first[len(signature):]
	return len(rest) == 0 || rest[0] == ' ' || rest[0] == '\t'
}

// parseBlock parses the lines of one block as a cue: an optional identifier
// line, the timing line, then the text lines.
func parseBlock(lines []string) (Cue, bool) {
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
	b := newTurnBuilder(maxChars)
	for _, c := range cues {
		b.add(c)
	}
	return b.finish()
}

// turnBuilder merges cues into turns as they come (the rule of Turns). Each turn's
// text is joined once, when the turn ends, and each speaker's name is kept once.
type turnBuilder struct {
	maxChars int
	turns    []Turn
	current  Turn
	texts    []string // the current turn's cue texts, reused from turn to turn
	chars    int      // characters of current's speaker and joined text
	speakers map[string]string
}

func newTurnBuilder(maxChars int) *turnBuilder {
	return &turnBuilder{maxChars: maxChars, turns: make([]Turn, 0), speakers: map[string]string{}}
}

func (b *turnBuilder) add(c Cue) {
	textChars := utf8.RuneCountInString(c.Text)
	if len(b.texts) > 0 && c.Speaker == b.current.Speaker && b.chars+1+textChars < b.maxChars {
		b.texts = append(b.texts, c.Text)
		b.chars += 1 + textChars // the joining space and the cue's text
		return
	}
	b.flush()
	b.current = Turn{Start: c.Start, Speaker: b.speaker(c.Speaker)}
	b.texts = append(b.texts, c.Text)
	b.chars = utf8.RuneCountInString(c.Speaker) + textChars
}

// speaker returns one shared copy of a speaker's name, so a turn does not keep
// alive the cue line its name was cut from.
func (b *turnBuilder) speaker(name string) string {
	if kept, ok := b.speakers[name]; ok {
		return kept
	}
	kept := strings.Clone(name)
	b.speakers[kept] = kept
	return kept
}

func (b *turnBuilder) flush() {
	if len(b.texts) > 0 {
		b.current.Text = strings.Join(b.texts, " ")
		b.turns = append(b.turns, b.current)
	}
	clear(b.texts)
	b.texts = b.texts[:0]
}

func (b *turnBuilder) finish() []Turn {
	b.flush()
	return b.turns
}
