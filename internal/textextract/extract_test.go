// Copyright The Linux Foundation and each contributor to LFX.
// SPDX-License-Identifier: MIT

package textextract

import (
	"bytes"
	"encoding/xml"
	"errors"
	"io"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/linuxfoundation/lfx-v2-meeting-service/internal/textextract/textextracttest"
)

var testLimits = Limits{MaxChars: 2_000_000, MaxZipEntries: 5000, MaxZipBytes: 100 << 20}

func TestDetectFormat(t *testing.T) {
	for _, tc := range []struct {
		contentType, fileName string
		want                  Format
	}{
		{"application/pdf", "deck.bin", FormatPDF},
		{"Application/PDF; name=x", "", FormatPDF},
		{"text/plain; charset=utf-8", "notes.txt", FormatPlain},
		{"text/markdown", "README", FormatPlain},
		{"text/csv", "rows.csv", FormatPlain},
		{"application/vnd.openxmlformats-officedocument.wordprocessingml.document", "", FormatDOCX},
		{"application/vnd.openxmlformats-officedocument.presentationml.presentation", "", FormatPPTX},
		{"application/octet-stream", "Board Deck.PDF", FormatPDF},
		{"", "minutes.md", FormatPlain},
		{"binary/octet-stream", "slides.pptx", FormatPPTX},
		{"application/octet-stream", "sheet.xlsx", FormatUnknown},
		{"text/html", "page.txt", FormatUnknown},
		{"application/msword", "old.docx", FormatUnknown},
		{"image/png", "scan.pdf", FormatUnknown},
		{"", "", FormatUnknown},
	} {
		assert.Equal(t, tc.want, DetectFormat(tc.contentType, tc.fileName), "%q %q", tc.contentType, tc.fileName)
	}
}

func TestNormalize(t *testing.T) {
	t.Run("trims line ends, keeps up to two blank lines, reduces three or more to one", func(t *testing.T) {
		in := "\n\nA  \r\nB\t\n\nC\n\n\nD\n\n\n\n\nE \n\n"
		assert.Equal(t, "A\nB\n\nC\n\n\nD\n\nE", Normalize(in))
	})
	t.Run("leaves inner whitespace as written", func(t *testing.T) {
		assert.Equal(t, "a  b\tc", Normalize("a  b\tc"))
	})
}

func TestExtract(t *testing.T) {
	t.Run("plain text as written, invalid UTF-8 replaced", func(t *testing.T) {
		res, err := extractBytes(FormatPlain, []byte("col1,col2\r\n1,2\xff\n"), testLimits)
		require.NoError(t, err)
		assert.Equal(t, "col1,col2\n1,2�", res.Text)
		assert.Zero(t, res.PageCount)
		assert.False(t, res.Truncated)
	})

	t.Run("an empty plain file is empty text, not an error", func(t *testing.T) {
		res, err := extractBytes(FormatPlain, nil, testLimits)
		require.NoError(t, err)
		assert.Equal(t, "", res.Text)
	})

	t.Run("pdf pages in order, each preceded by its marker", func(t *testing.T) {
		res, err := extractBytes(FormatPDF, textextracttest.PDF("First page text", "Second page text"), testLimits)
		require.NoError(t, err)
		assert.Equal(t, 2, res.PageCount)
		first := strings.Index(res.Text, "[page 1]")
		second := strings.Index(res.Text, "[page 2]")
		require.True(t, first == 0 && second > first, "text: %q", res.Text)
		assert.Contains(t, res.Text[first:second], "First page text")
		assert.Contains(t, res.Text[second:], "Second page text")
	})

	t.Run("a pdf with no text on any page is no text", func(t *testing.T) {
		_, err := extractBytes(FormatPDF, textextracttest.PDF("", ""), testLimits)
		assert.ErrorIs(t, err, ErrNoText)
	})

	t.Run("bytes that are not a pdf are damaged, not the type they claim", func(t *testing.T) {
		_, err := extractBytes(FormatPDF, []byte("%PDF-1.4 truncated garbage"), testLimits)
		assert.ErrorIs(t, err, ErrDamaged)
	})

	t.Run("a pdf that needs a password is password-protected", func(t *testing.T) {
		_, err := extractBytes(FormatPDF, textextracttest.EncryptedPDF(), testLimits)
		assert.ErrorIs(t, err, ErrEncrypted)
	})

	t.Run("an encrypted office document is password-protected", func(t *testing.T) {
		for _, f := range []Format{FormatDOCX, FormatPPTX} {
			_, err := extractBytes(f, textextracttest.EncryptedOffice(), testLimits)
			assert.ErrorIs(t, err, ErrEncrypted, f)
		}
	})

	t.Run("an archive without its main part is damaged", func(t *testing.T) {
		_, err := extractBytes(FormatDOCX, textextracttest.Zip("readme.txt", "not a document"), testLimits)
		assert.ErrorIs(t, err, ErrDamaged)
	})

	t.Run("docx paragraphs in order and table rows as cells joined by bars", func(t *testing.T) {
		body := textextracttest.Para("Agenda") +
			`<w:p><w:r><w:t>Item</w:t></w:r><w:r><w:tab/><w:t>one</w:t></w:r></w:p>` +
			`<w:p><w:r><w:delText>removed</w:delText></w:r><w:r><w:instrText>PAGE</w:instrText></w:r></w:p>` +
			`<w:tbl><w:tr><w:tc>` + textextracttest.Para("Owner") + `</w:tc><w:tc>` + textextracttest.Para("Due") + `</w:tc></w:tr>` +
			`<w:tr><w:tc>` + textextracttest.Para("Test User") + textextracttest.Para("Bob Fixture") + `</w:tc><w:tc>` + textextracttest.Para("Friday") + `</w:tc></w:tr></w:tbl>` +
			textextracttest.Para("After the table")
		res, err := extractBytes(FormatDOCX, textextracttest.DOCX(body), testLimits)
		require.NoError(t, err)
		assert.Equal(t, "Agenda\nItem\tone\n\nOwner | Due\nTest User Bob Fixture | Friday\nAfter the table", res.Text)
		assert.Zero(t, res.PageCount)
	})

	t.Run("a text box written twice (mc:AlternateContent) and a tracked move are read once", func(t *testing.T) {
		body := `<w:p xmlns:mc="http://schemas.openxmlformats.org/markup-compatibility/2006"><w:r><w:t>Anchor</w:t></w:r><w:r>` +
			`<mc:AlternateContent><mc:Choice Requires="wps"><w:drawing><w:txbxContent>` + textextracttest.Para("Box text") + `</w:txbxContent></w:drawing></mc:Choice>` +
			`<mc:Fallback><w:pict><w:txbxContent>` + textextracttest.Para("Box text") + `</w:txbxContent></w:pict></mc:Fallback></mc:AlternateContent>` +
			`</w:r></w:p>` +
			`<w:moveFrom><w:p><w:r><w:t>Moved</w:t></w:r></w:p></w:moveFrom>` +
			`<w:moveTo><w:p><w:r><w:t>Moved</w:t></w:r></w:p></w:moveTo>`
		res, err := extractBytes(FormatDOCX, textextracttest.DOCX(body), testLimits)
		require.NoError(t, err)
		assert.Equal(t, 1, strings.Count(res.Text, "Box text"), "text: %q", res.Text)
		assert.Equal(t, "Anchor\nBox text\nMoved", res.Text, "the box is its own line, with no empty line after its anchor")
		assert.Equal(t, 1, strings.Count(res.Text, "Moved"), "text: %q", res.Text)
		assert.Contains(t, res.Text, "Anchor")
	})

	t.Run("text that looks like a marker is text", func(t *testing.T) {
		res, err := extractBytes(FormatDOCX, textextracttest.DOCX(textextracttest.Para("[page 1]")), testLimits)
		require.NoError(t, err)
		assert.Equal(t, "[page 1]", res.Text)
	})

	t.Run("speaker notes cut at the text bound are truncated", func(t *testing.T) {
		limits := Limits{MaxChars: 1000, MaxZipEntries: 5000, MaxZipBytes: 100 << 20}
		notes := "A" + strings.Repeat(" ", 2<<20) + "Z"
		res, err := extractBytes(FormatPPTX, textextracttest.PPTX(textextracttest.Slide{Texts: []string{"Roadmap"}, Notes: notes}), limits)
		require.NoError(t, err)
		assert.True(t, res.Truncated)
		assert.Contains(t, res.Text, "Notes: A")
		assert.NotContains(t, res.Text, "Z")
	})

	t.Run("speaker notes read before the archive budget ends are kept", func(t *testing.T) {
		limits := Limits{MaxChars: 10_000_000, MaxZipEntries: 5000, MaxZipBytes: 1 << 20}
		notes := "Opening " + strings.Repeat("x", 2<<20)
		res, err := extractBytes(FormatPPTX, textextracttest.PPTX(textextracttest.Slide{Texts: []string{"Roadmap"}, Notes: notes}), limits)
		require.NoError(t, err)
		assert.True(t, res.Truncated)
		assert.Contains(t, res.Text, "Roadmap")
		assert.Contains(t, res.Text, "Notes: Opening x")
	})

	t.Run("pptx slides in presentation order with notes, without slide furniture", func(t *testing.T) {
		data := textextracttest.PPTX(
			textextracttest.Slide{Texts: []string{"Title slide", "Subtitle"}, Notes: "Welcome everyone"},
			textextracttest.Slide{Texts: []string{"Second slide"}},
		)
		res, err := extractBytes(FormatPPTX, data, testLimits)
		require.NoError(t, err)
		assert.Equal(t, "[slide 1]\nTitle slide\nSubtitle\nNotes: Welcome everyone\n\n[slide 2]\nSecond slide", res.Text)
		assert.Equal(t, 2, res.PageCount)
	})

	t.Run("an archive with more entries than the cap is refused", func(t *testing.T) {
		parts := []string{}
		for i := 0; i < 10; i++ {
			parts = append(parts, "x/"+strings.Repeat("a", i+1), "")
		}
		_, err := extractBytes(FormatDOCX, textextracttest.Zip(parts...), Limits{MaxChars: 100, MaxZipEntries: 5, MaxZipBytes: 1 << 20})
		assert.ErrorIs(t, err, ErrTooComplex)
	})

	t.Run("a zip bomb stops at the decompressed-bytes cap and returns what it read, truncated", func(t *testing.T) {
		data := textextracttest.ZipBombDOCX(64 << 20)
		require.Less(t, len(data), 1<<20, "the fixture is small on disk")
		res, err := extractBytes(FormatDOCX, data, Limits{MaxChars: 10_000_000, MaxZipEntries: 100, MaxZipBytes: 4 << 20})
		require.NoError(t, err)
		assert.True(t, res.Truncated)
		assert.NotEmpty(t, res.Text)
		assert.Less(t, len(res.Text), 4<<20, "no more text than the decompressed bytes read")
	})

	t.Run("text over the character cap is cut and truncated", func(t *testing.T) {
		res, err := extractBytes(FormatPlain, []byte(strings.Repeat("é", 50)), Limits{MaxChars: 10})
		require.NoError(t, err)
		assert.Equal(t, strings.Repeat("é", 10), res.Text)
		assert.True(t, res.Truncated)
	})

	t.Run("garbage for a zip format is damaged", func(t *testing.T) {
		for _, f := range []Format{FormatDOCX, FormatPPTX} {
			_, err := extractBytes(f, []byte("not a zip"), testLimits)
			assert.ErrorIs(t, err, ErrDamaged, f)
		}
	})

	t.Run("an unknown format is unsupported", func(t *testing.T) {
		_, err := extractBytes(FormatUnknown, []byte("x"), testLimits)
		assert.True(t, errors.Is(err, ErrUnsupported))
	})
}

func TestWalkParagraphs(t *testing.T) {
	t.Run("a DrawingML break between runs ends a line", func(t *testing.T) {
		out := newTextBuffer(1000)
		d := xml.NewDecoder(strings.NewReader(`<a:p><a:r><a:t>First</a:t></a:r><a:br/><a:r><a:t>Second</a:t></a:r></a:p>`))
		require.NoError(t, walkParagraphs(d, out))
		assert.Equal(t, "First\nSecond\n", out.String())
	})

	t.Run("a cut at the archive budget keeps the open table row and paragraph", func(t *testing.T) {
		out := newTextBuffer(1000)
		xmlText := `<w:tbl><w:tr><w:tc><w:p><w:r><w:t>A</w:t></w:r></w:p></w:tc><w:tc><w:p><w:r><w:t>B`
		d := xml.NewDecoder(io.MultiReader(strings.NewReader(xmlText), budgetErrReader{}))
		err := walkParagraphs(d, out)
		require.ErrorIs(t, err, errBudget)
		assert.Equal(t, "A | B\n", out.String())
	})
}

// budgetErrReader fails as the archive budget does when it is spent.
type budgetErrReader struct{}

func (budgetErrReader) Read([]byte) (int, error) { return 0, errBudget }

// extractBytes runs Extract on data held in memory.
func extractBytes(f Format, data []byte, limits Limits) (Result, error) {
	return Extract(f, bytes.NewReader(data), int64(len(data)), limits)
}
