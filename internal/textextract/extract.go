// Copyright The Linux Foundation and each contributor to LFX.
// SPDX-License-Identifier: MIT

package textextract

import (
	"errors"
	"fmt"
	"strings"
	"unicode"
	"unicode/utf8"
)

// ErrNoText means the file holds no text this package can read: a scanned PDF,
// an encrypted or damaged file, an empty document. The error carries nothing of
// the file.
var ErrNoText = errors.New("no text could be extracted from the file")

// ErrUnsupported means the format is not one Extract reads.
var ErrUnsupported = errors.New("file format cannot be read as text")

// Limits bound the work Extract does on one file.
type Limits struct {
	// MaxChars caps the characters (Unicode code points) of the returned text;
	// beyond it the text is cut and Result.Truncated is true.
	MaxChars int
	// MaxZipEntries caps the entries of a .docx or .pptx archive. An archive with
	// more is refused (ErrNoText).
	MaxZipEntries int
	// MaxZipBytes caps the bytes decompressed from a .docx or .pptx archive, over
	// all the parts read. Reading stops at the cap and the text read so far is
	// returned, truncated.
	MaxZipBytes int64
}

// Result is the text of one file.
type Result struct {
	// Text is the normalised text (see Normalize), at most Limits.MaxChars characters.
	Text string
	// PageCount is the number of PDF pages or PowerPoint slides; 0 for other formats.
	PageCount int
	// Truncated is true when the text was cut at Limits.MaxChars or a .docx or .pptx
	// archive was cut at Limits.MaxZipBytes.
	Truncated bool
}

// Extract returns the text of data, read as format. It returns ErrUnsupported
// for FormatUnknown and ErrNoText when the file yields no text, including when
// it does not parse. A panic in a parser (the PDF library panics on some
// malformed input) is recovered and reported as ErrNoText.
func Extract(format Format, data []byte, limits Limits) (result Result, err error) {
	defer func() {
		if r := recover(); r != nil {
			// The panic value may quote the file: it is dropped.
			result, err = Result{}, fmt.Errorf("%w: parser panicked", ErrNoText)
		}
	}()

	out := newTextBuffer(limits.MaxChars)
	switch format {
	case FormatPlain:
		out.WriteString(strings.ToValidUTF8(string(data), "�"))
	case FormatPDF:
		result.PageCount, err = extractPDF(data, out)
	case FormatDOCX:
		err = extractDOCX(data, limits, out)
	case FormatPPTX:
		result.PageCount, err = extractPPTX(data, limits, out)
	default:
		return Result{}, ErrUnsupported
	}
	if err != nil {
		return Result{}, err
	}

	text, cut := capChars(Normalize(out.String()), limits.MaxChars)
	if strings.TrimSpace(stripMarkers(text)) == "" && format != FormatPlain {
		// Page or slide markers alone are no text (a scanned PDF).
		return Result{}, ErrNoText
	}
	result.Text = text
	result.Truncated = cut || out.overflow || out.zipCut
	return result, nil
}

// stripMarkers removes the page and slide marker lines Extract adds, to decide
// whether any text was found.
func stripMarkers(text string) string {
	var b strings.Builder
	for _, line := range strings.Split(text, "\n") {
		if isMarker(line) {
			continue
		}
		b.WriteString(line)
		b.WriteByte('\n')
	}
	return b.String()
}

func isMarker(line string) bool {
	for _, prefix := range []string{"[page ", "[slide "} {
		if strings.HasPrefix(line, prefix) && strings.HasSuffix(line, "]") {
			return true
		}
	}
	return false
}

// Normalize trims trailing whitespace from every line, turns CRLF and CR line
// ends into LF, reduces each run of three or more blank lines to one blank
// line, and trims blank lines at the start and the end. Nothing else changes.
func Normalize(s string) string {
	s = strings.ReplaceAll(s, "\r\n", "\n")
	s = strings.ReplaceAll(s, "\r", "\n")
	lines := strings.Split(s, "\n")
	out := make([]string, 0, len(lines))
	blanks := 0
	flushBlanks := func() {
		if blanks >= 3 {
			blanks = 1
		}
		for ; blanks > 0; blanks-- {
			out = append(out, "")
		}
	}
	for _, line := range lines {
		line = strings.TrimRightFunc(line, unicode.IsSpace)
		if line == "" {
			blanks++
			continue
		}
		if len(out) > 0 {
			flushBlanks()
		}
		blanks = 0
		out = append(out, line)
	}
	return strings.Join(out, "\n")
}

// capChars cuts s to at most maxChars characters and reports whether it cut.
func capChars(s string, maxChars int) (string, bool) {
	if maxChars <= 0 || utf8.RuneCountInString(s) <= maxChars {
		return s, false
	}
	n := 0
	for i := range s {
		if n == maxChars {
			return s[:i], true
		}
		n++
	}
	return s, false
}

// textBuffer collects extracted text up to a byte bound derived from the
// character cap, so a file whose text far exceeds the cap does not grow memory
// past it: four bytes per character (the UTF-8 maximum) plus room for the
// whitespace Normalize removes.
type textBuffer struct {
	b        strings.Builder
	maxBytes int
	overflow bool // text was dropped at the bound
	zipCut   bool // an archive was cut at MaxZipBytes
}

func newTextBuffer(maxChars int) *textBuffer {
	maxBytes := 0
	if maxChars > 0 {
		maxBytes = maxChars*4 + 1<<20
	}
	return &textBuffer{maxBytes: maxBytes}
}

// WriteString appends s, or as much of it as the bound allows.
func (t *textBuffer) WriteString(s string) {
	if t.overflow {
		return
	}
	if t.maxBytes > 0 && t.b.Len()+len(s) > t.maxBytes {
		s = strings.ToValidUTF8(s[:t.maxBytes-t.b.Len()], "")
		t.overflow = true
	}
	t.b.WriteString(s)
}

// full reports whether the bound has been reached, so a reader can stop early.
func (t *textBuffer) full() bool { return t.overflow }

func (t *textBuffer) String() string { return t.b.String() }
