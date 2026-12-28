// Copyright The Linux Foundation and each contributor to LFX.
// SPDX-License-Identifier: MIT

package textextract

import (
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"path"
	"strings"
)

// relTypeOfficeDocument is the package relationship to the main document part.
const relTypeOfficeDocument = "/officeDocument"

// mainPart returns the archive's main document part, from the package
// relationships, or fallback when they name none.
func (p *ooxmlPackage) mainPart(fallback string) (string, error) {
	rels, err := p.relationships("_rels/.rels", "")
	if err != nil {
		return "", err
	}
	for _, rel := range rels {
		if strings.HasSuffix(rel.typ, relTypeOfficeDocument) && p.has(rel.target) {
			return rel.target, nil
		}
	}
	if p.has(fallback) {
		return fallback, nil
	}
	return "", fmt.Errorf("%w: no main document part", ErrDamaged)
}

// extractDOCX writes the body's paragraphs in order, one per line, and each
// table row as one line of its cells joined by " | " (a cell's paragraphs joined
// by spaces). Deleted text of tracked changes and field codes are not text.
// Headers, footers, comments and notes are not read.
func extractDOCX(r io.ReaderAt, size int64, limits Limits, out *textBuffer) error {
	pkg, err := openOOXML(r, size, limits)
	if err != nil {
		return err
	}
	part, err := pkg.mainPart("word/document.xml")
	if err != nil {
		return err
	}
	d, closeFn, err := pkg.decoder(part)
	if err != nil {
		return err
	}
	defer closeFn()

	err = walkParagraphs(d, out)
	out.zipCut = out.zipCut || pkg.cut
	if errors.Is(err, errBudget) {
		return nil
	}
	return err
}

// walkParagraphs streams the WordprocessingML or DrawingML elements of one part
// and writes its paragraphs and table rows. Both vocabularies name a paragraph
// "p", a run "r", run text "t", a break "br", a table row "tr" and a cell "tc"
// ("tab" and "cr" are WordprocessingML's), so one walk serves .docx and .pptx.
// Elements are matched by local name.
func walkParagraphs(d *xml.Decoder, out *textBuffer) error {
	w := &paragraphWriter{out: out}
	for !out.full() {
		tok, err := d.Token()
		if err == io.EOF {
			return nil
		}
		if err != nil {
			if errors.Is(err, errBudget) {
				w.finish()
			}
			return partError(err)
		}
		w.token(tok)
	}
	return nil
}

// paragraphWriter turns a stream of paragraph, run and table tokens into lines.
type paragraphWriter struct {
	out   *textBuffer
	runs  int // depth inside run elements
	inT   bool
	para  strings.Builder
	cells []*tableRow // open table rows, innermost last
	skip  int         // depth inside a skipped subtree (see skippedSubtree)
	depth int         // depth inside paragraph elements
	split bool        // the outer paragraph was ended early by a nested one
}

// markupCompatibilityNS is the namespace of mc:AlternateContent.
const markupCompatibilityNS = "http://schemas.openxmlformats.org/markup-compatibility/2006"

// skippedSubtree reports whether an element's whole subtree is not text:
//   - mc:Fallback, the older copy of content an mc:AlternateContent also holds in
//     its mc:Choice (Word writes every text box twice this way, PowerPoint some
//     shapes), so its text would be read twice;
//   - w:moveFrom, the source of a tracked move, whose text w:moveTo holds.
func skippedSubtree(name xml.Name) bool {
	return (name.Space == markupCompatibilityNS && name.Local == "Fallback") || name.Local == "moveFrom"
}

type tableRow struct {
	cells []string
	cell  []string // paragraphs of the open cell
}

func (w *paragraphWriter) token(tok xml.Token) {
	if w.skipping(tok) {
		return
	}
	switch t := tok.(type) {
	case xml.StartElement:
		switch t.Name.Local {
		case "p":
			w.depth++
			if w.depth > 1 && w.para.Len() > 0 {
				// A paragraph inside a paragraph (a text box anchored in a run):
				// the anchor's text read so far is its own line.
				w.endParagraph()
				w.split = true
			}
		case "r":
			w.runs++
		case "t":
			w.inT = w.runs > 0
		case "tab":
			if w.runs > 0 {
				w.para.WriteByte('\t')
			}
		case "br", "cr":
			// WordprocessingML puts a break inside a run, DrawingML (a:br)
			// between the runs of a paragraph.
			w.para.WriteByte('\n')
		case "tr":
			w.cells = append(w.cells, &tableRow{})
		case "tc":
			if row := w.row(); row != nil {
				row.cell = nil
			}
		}
	case xml.EndElement:
		switch t.Name.Local {
		case "r":
			if w.runs > 0 {
				w.runs--
			}
		case "t":
			w.inT = false
		case "p":
			if w.depth > 0 {
				w.depth--
			}
			if w.split && w.depth == 0 {
				// The anchor paragraph closes: with nothing after its text box, it
				// adds no empty line.
				w.split = false
				if w.para.Len() == 0 {
					break
				}
			}
			w.endParagraph()
		case "tc":
			if row := w.row(); row != nil {
				row.cells = append(row.cells, strings.Join(row.cell, " "))
				row.cell = nil
			}
		case "tr":
			w.endRow()
		}
	case xml.CharData:
		if w.inT {
			w.para.Write(t)
		}
	}
}

// skipping reports whether tok is inside (or opens or closes) a skipped subtree.
func (w *paragraphWriter) skipping(tok xml.Token) bool {
	switch t := tok.(type) {
	case xml.StartElement:
		if w.skip > 0 || skippedSubtree(t.Name) {
			w.skip++
			return true
		}
	case xml.EndElement:
		if w.skip > 0 {
			w.skip--
			return true
		}
	default:
		return w.skip > 0
	}
	return false
}

func (w *paragraphWriter) row() *tableRow {
	if len(w.cells) == 0 {
		return nil
	}
	return w.cells[len(w.cells)-1]
}

// endParagraph ends a paragraph: into the open cell inside a table, else as a line.
func (w *paragraphWriter) endParagraph() {
	text := w.para.String()
	w.para.Reset()
	if row := w.row(); row != nil {
		if s := strings.TrimSpace(text); s != "" {
			row.cell = append(row.cell, s)
		}
		return
	}
	w.out.WriteString(text)
	w.out.WriteString("\n")
}

// finish writes what a part cut at the archive budget left open: the paragraph
// the cut fell in, as far as it was read, and the open table rows with their
// cells, so text read before the cut is kept.
func (w *paragraphWriter) finish() {
	if w.para.Len() > 0 {
		w.endParagraph()
	}
	for row := w.row(); row != nil; row = w.row() {
		if len(row.cell) > 0 {
			row.cells = append(row.cells, strings.Join(row.cell, " "))
			row.cell = nil
		}
		w.endRow()
	}
}

// endRow ends a table row: a nested row becomes text of the enclosing cell, an
// outermost row a line.
func (w *paragraphWriter) endRow() {
	row := w.row()
	if row == nil {
		return
	}
	w.cells = w.cells[:len(w.cells)-1]
	line := strings.Join(row.cells, " | ")
	if parent := w.row(); parent != nil {
		if strings.TrimSpace(line) != "" {
			parent.cell = append(parent.cell, line)
		}
		return
	}
	w.out.WriteString(line)
	w.out.WriteString("\n")
}

// partDir returns the directory of a part name, for resolving its relationships.
func partDir(name string) string {
	return path.Dir(name)
}

// relsOf returns the relationships part name of a part
// ("ppt/slides/slide1.xml" → "ppt/slides/_rels/slide1.xml.rels").
func relsOf(name string) string {
	return path.Join(path.Dir(name), "_rels", path.Base(name)+".rels")
}
