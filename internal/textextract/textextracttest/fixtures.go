// Copyright The Linux Foundation and each contributor to LFX.
// SPDX-License-Identifier: MIT

// Package textextracttest builds small PDF, .docx and .pptx files in memory for
// the tests of textextract, extractproc and the attachment text service, so no
// binary fixture is committed. It is used by tests only.
package textextracttest

import (
	"archive/zip"
	"bytes"
	"compress/flate"
	"compress/zlib"
	"fmt"
	"io"
	"strings"
)

// PDF returns a valid PDF with one page per entry of pages, each showing its
// text in a standard font. Text must be ASCII without parentheses or
// backslashes.
func PDF(pages ...string) []byte {
	contents := make([][]byte, len(pages))
	for i, text := range pages {
		contents[i] = []byte("BT /F1 12 Tf 72 720 Td (" + text + ") Tj ET")
	}
	return buildPDF(contents, false, "")
}

// EncryptedPDF returns a one-page PDF encrypted with the standard handler (RC4,
// 40-bit) under a user password that is not empty, so it does not open without it.
func EncryptedPDF() []byte {
	content := [][]byte{[]byte("BT /F1 12 Tf 72 720 Td (Secret) Tj ET")}
	o := strings.Repeat("\\101", 32) // 32 bytes, escaped
	u := strings.Repeat("\\102", 32)
	return buildPDF(content, false, " /Encrypt << /Filter /Standard /V 1 /R 2 /Length 40 /P -4 /O ("+o+") /U ("+u+") >> /ID [(0123456789abcdef) (0123456789abcdef)]")
}

// EncryptedOffice returns the start of an encrypted .docx or .pptx: an OLE
// compound file (its signature, then filler), which is not a zip archive.
func EncryptedOffice() []byte {
	return append([]byte{0xD0, 0xCF, 0x11, 0xE0, 0xA1, 0xB1, 0x1A, 0xE1}, bytes.Repeat([]byte{0}, 504)...)
}

// FlateBombPDF returns a PDF of one page whose content stream is Flate-compressed
// and expands to expandedBytes bytes: a decompression bomb of a few hundred
// kilobytes on disk for a large expandedBytes.
func FlateBombPDF(expandedBytes int64) []byte {
	var buf bytes.Buffer
	zw, _ := zlib.NewWriterLevel(&buf, flate.BestCompression)
	prefix := []byte("BT /F1 12 Tf 72 720 Td (")
	_, _ = zw.Write(prefix)
	_, _ = io.CopyN(zw, repeatReader('A'), expandedBytes)
	_, _ = zw.Write([]byte(") Tj ET"))
	_ = zw.Close()
	return buildPDF([][]byte{buf.Bytes()}, true, "")
}

type repeatReader byte

func (r repeatReader) Read(p []byte) (int, error) {
	for i := range p {
		p[i] = byte(r)
	}
	return len(p), nil
}

// buildPDF lays out the catalog, the page tree, one font and one page and
// content stream per entry, with a correct cross-reference table.
// buildPDF writes the PDF; trailerExtra is appended inside the trailer dictionary.
func buildPDF(contents [][]byte, flateEncoded bool, trailerExtra string) []byte {
	var b bytes.Buffer
	var offsets []int
	obj := func(body string) {
		offsets = append(offsets, b.Len())
		fmt.Fprintf(&b, "%d 0 obj\n%s\nendobj\n", len(offsets), body)
	}
	b.WriteString("%PDF-1.4\n")

	n := len(contents)
	// Objects: 1 catalog, 2 pages, 3 font, then a page and its content per entry.
	kids := make([]string, n)
	for i := range contents {
		kids[i] = fmt.Sprintf("%d 0 R", 4+2*i)
	}
	obj("<< /Type /Catalog /Pages 2 0 R >>")
	obj(fmt.Sprintf("<< /Type /Pages /Kids [%s] /Count %d >>", strings.Join(kids, " "), n))
	obj("<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica >>")
	for i, content := range contents {
		obj(fmt.Sprintf("<< /Type /Page /Parent 2 0 R /MediaBox [0 0 612 792] /Resources << /Font << /F1 3 0 R >> >> /Contents %d 0 R >>", 5+2*i))
		filter := ""
		if flateEncoded {
			filter = " /Filter /FlateDecode"
		}
		offsets = append(offsets, b.Len())
		fmt.Fprintf(&b, "%d 0 obj\n<< /Length %d%s >>\nstream\n", len(offsets), len(content), filter)
		b.Write(content)
		b.WriteString("\nendstream\nendobj\n")
	}

	xref := b.Len()
	fmt.Fprintf(&b, "xref\n0 %d\n0000000000 65535 f \n", len(offsets)+1)
	for _, off := range offsets {
		fmt.Fprintf(&b, "%010d 00000 n \n", off)
	}
	fmt.Fprintf(&b, "trailer\n<< /Size %d /Root 1 0 R%s >>\nstartxref\n%d\n%%%%EOF\n", len(offsets)+1, trailerExtra, xref)
	return b.Bytes()
}

// Zip returns a zip archive of the given parts, in the order given (name, content
// pairs).
func Zip(parts ...string) []byte {
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for i := 0; i+1 < len(parts); i += 2 {
		w, _ := zw.Create(parts[i])
		_, _ = w.Write([]byte(parts[i+1]))
	}
	_ = zw.Close()
	return buf.Bytes()
}

const (
	wNS = `xmlns:w="http://schemas.openxmlformats.org/wordprocessingml/2006/main"`
	aNS = `xmlns:a="http://schemas.openxmlformats.org/drawingml/2006/main"`
	pNS = `xmlns:p="http://schemas.openxmlformats.org/presentationml/2006/main"`
	rNS = `xmlns:r="http://schemas.openxmlformats.org/officeDocument/2006/relationships"`

	relBase = "http://schemas.openxmlformats.org/officeDocument/2006/relationships"
)

// DOCX returns a .docx whose body is bodyXML (WordprocessingML elements inside
// w:body, using the w: prefix).
func DOCX(bodyXML string) []byte {
	return Zip(
		"_rels/.rels", `<?xml version="1.0"?><Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships">`+
			`<Relationship Id="rId1" Type="`+relBase+`/officeDocument" Target="word/document.xml"/></Relationships>`,
		"word/document.xml", `<?xml version="1.0"?><w:document `+wNS+`><w:body>`+bodyXML+`</w:body></w:document>`,
	)
}

// Para returns a WordprocessingML paragraph of one run of text.
func Para(text string) string {
	return `<w:p><w:r><w:t xml:space="preserve">` + text + `</w:t></w:r></w:p>`
}

// Slide is one slide of a PPTX fixture: its shapes' texts and its notes.
type Slide struct {
	Texts []string
	Notes string
}

// PPTX returns a .pptx with the given slides. The slide parts are named in
// reverse of the presentation order, so a reader that sorts part names instead
// of following the presentation's slide list gets the order wrong.
func PPTX(slides ...Slide) []byte {
	n := len(slides)
	var ids, presRels strings.Builder
	parts := []string{
		"_rels/.rels", `<?xml version="1.0"?><Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships">` +
			`<Relationship Id="rId1" Type="` + relBase + `/officeDocument" Target="ppt/presentation.xml"/></Relationships>`,
	}
	for i, s := range slides {
		file := n - i // reverse naming
		fmt.Fprintf(&ids, `<p:sldId id="%d" r:id="rId%d"/>`, 256+i, i+1)
		fmt.Fprintf(&presRels, `<Relationship Id="rId%d" Type="%s/slide" Target="slides/slide%d.xml"/>`, i+1, relBase, file)

		var shapes strings.Builder
		shapes.WriteString(`<p:sp><p:nvSpPr><p:nvPr><p:ph type="sldNum"/></p:nvPr></p:nvSpPr><p:txBody><a:p><a:r><a:t>99</a:t></a:r></a:p></p:txBody></p:sp>`)
		for _, t := range s.Texts {
			shapes.WriteString(`<p:sp><p:txBody><a:p><a:r><a:t>` + t + `</a:t></a:r></a:p></p:txBody></p:sp>`)
		}
		parts = append(parts, fmt.Sprintf("ppt/slides/slide%d.xml", file),
			`<?xml version="1.0"?><p:sld `+aNS+` `+pNS+`><p:cSld><p:spTree>`+shapes.String()+`</p:spTree></p:cSld></p:sld>`)
		if s.Notes != "" {
			parts = append(parts,
				fmt.Sprintf("ppt/slides/_rels/slide%d.xml.rels", file),
				fmt.Sprintf(`<?xml version="1.0"?><Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships"><Relationship Id="rId1" Type="%s/notesSlide" Target="../notesSlides/notesSlide%d.xml"/></Relationships>`, relBase, file),
				fmt.Sprintf("ppt/notesSlides/notesSlide%d.xml", file),
				`<?xml version="1.0"?><p:notes `+aNS+` `+pNS+`><p:cSld><p:spTree>`+
					`<p:sp><p:nvSpPr><p:nvPr><p:ph type="sldImg"/></p:nvPr></p:nvSpPr></p:sp>`+
					`<p:sp><p:nvSpPr><p:nvPr><p:ph type="body"/></p:nvPr></p:nvSpPr><p:txBody><a:p><a:r><a:t>`+s.Notes+`</a:t></a:r></a:p></p:txBody></p:sp>`+
					`<p:sp><p:nvSpPr><p:nvPr><p:ph type="sldNum"/></p:nvPr></p:nvSpPr><p:txBody><a:p><a:fld type="slidenum"><a:t>7</a:t></a:fld></a:p></p:txBody></p:sp>`+
					`</p:spTree></p:cSld></p:notes>`)
		}
	}
	parts = append(parts,
		"ppt/presentation.xml", `<?xml version="1.0"?><p:presentation `+pNS+` `+rNS+`><p:sldIdLst>`+ids.String()+`</p:sldIdLst></p:presentation>`,
		"ppt/_rels/presentation.xml.rels", `<?xml version="1.0"?><Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships">`+presRels.String()+`</Relationships>`,
	)
	return Zip(parts...)
}

// ZipBombDOCX returns a .docx whose document part decompresses to about
// expandedBytes bytes of paragraphs of 1,000 characters each.
func ZipBombDOCX(expandedBytes int64) []byte {
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	w, _ := zw.Create("_rels/.rels")
	_, _ = w.Write([]byte(`<?xml version="1.0"?><Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships">` +
		`<Relationship Id="rId1" Type="` + relBase + `/officeDocument" Target="word/document.xml"/></Relationships>`))
	w, _ = zw.CreateHeader(&zip.FileHeader{Name: "word/document.xml", Method: zip.Deflate})
	_, _ = w.Write([]byte(`<?xml version="1.0"?><w:document ` + wNS + `><w:body>`))
	para := []byte(`<w:p><w:r><w:t>` + strings.Repeat("A", 1000) + `</w:t></w:r></w:p>`)
	for written := int64(0); written < expandedBytes; written += int64(len(para)) {
		_, _ = w.Write(para)
	}
	_, _ = w.Write([]byte(`</w:body></w:document>`))
	_ = zw.Close()
	return buf.Bytes()
}
