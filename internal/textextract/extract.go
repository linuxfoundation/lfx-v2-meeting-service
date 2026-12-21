// Copyright The Linux Foundation and each contributor to LFX.
// SPDX-License-Identifier: MIT

package textextract

import (
	"errors"
	"fmt"
	"io"
	"strings"
	"unicode"
	"unicode/utf8"
)

// ErrNoText means the file parsed but holds no text: a scanned or image-only
// PDF, an empty document. The errors of this package carry nothing of the file.
var ErrNoText = errors.New("no text could be extracted from the file")

// ErrEncrypted means the file is password-protected: a PDF that does not open
// with the empty password, or an encrypted Office document (which is an OLE
// compound file, not a zip archive).
var ErrEncrypted = errors.New("file is password-protected")

// ErrDamaged means the file does not parse as the format it was read as: it is
// damaged, or it is not the type its record claims.
var ErrDamaged = errors.New("file is damaged or not the type it claims")

// ErrTooComplex means the file is beyond the limits this package reads under: an
// archive with more than Limits.MaxZipEntries entries.
var ErrTooComplex = errors.New("file is too complex to read within the limits")

// ErrUnsupported means the format is not one Extract reads.
var ErrUnsupported = errors.New("file format cannot be read as text")

// Limits bound the work Extract does on one file.
type Limits struct {
	// MaxChars caps the characters (Unicode code points) of the returned text;
	// beyond it the text is cut and Result.Truncated is true.
	MaxChars int
	// MaxZipEntries caps the entries of a .docx or .pptx archive. An archive with
	// more is refused (ErrTooComplex).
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

// Extract returns the text of the size bytes of r, read as format. The PDF and
// archive readers read r at random, so a file on disk is never copied whole into
// memory for them. It returns ErrUnsupported for FormatUnknown, ErrEncrypted,
// ErrDamaged or ErrTooComplex for a file it cannot read, and ErrNoText for one
// that parses but holds no text. A panic in a parser (the PDF library panics on
// some malformed input) is recovered and reported as ErrDamaged.
func Extract(format Format, r io.ReaderAt, size int64, limits Limits) (result Result, err error) {
	defer func() {
		if rec := recover(); rec != nil {
			// The panic value may quote the file: it is dropped.
			result, err = Result{}, fmt.Errorf("%w: parser panicked", ErrDamaged)
		}
	}()

	out := newTextBuffer(limits.MaxChars)
	switch format {
	case FormatPlain:
		data, readErr := io.ReadAll(io.NewSectionReader(r, 0, size))
		if readErr != nil {
			return Result{}, fmt.Errorf("%w: unreadable", ErrDamaged)
		}
		out.WriteString(strings.ToValidUTF8(string(data), "�"))
	case FormatPDF:
		result.PageCount, err = extractPDF(r, size, out)
	case FormatDOCX:
		err = extractDOCX(r, size, limits, out)
	case FormatPPTX:
		result.PageCount, err = extractPPTX(r, size, limits, out)
	default:
		return Result{}, ErrUnsupported
	}
	if err != nil {
		return Result{}, err
	}

	text, cut := capChars(Normalize(out.String()), limits.MaxChars)
	if !out.content && format != FormatPlain {
		// Page or slide markers alone are no text (a scanned PDF).
		return Result{}, ErrNoText
	}
	result.Text = text
	result.Truncated = cut || out.overflow || out.zipCut
	return result, nil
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
	content  bool // text other than whitespace and markers was written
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
	if !t.content && strings.TrimSpace(s) != "" {
		t.content = true
	}
	t.write(s)
}

// marker appends a page or slide marker line, which on its own is no text.
func (t *textBuffer) marker(s string) {
	if t.overflow {
		return
	}
	t.write(s)
}

func (t *textBuffer) write(s string) {
	if t.maxBytes > 0 && t.b.Len()+len(s) > t.maxBytes {
		s = strings.ToValidUTF8(s[:t.maxBytes-t.b.Len()], "")
		t.overflow = true
	}
	t.b.WriteString(s)
}

// full reports whether the bound has been reached, so a reader can stop early.
func (t *textBuffer) full() bool { return t.overflow }

func (t *textBuffer) String() string { return t.b.String() }
