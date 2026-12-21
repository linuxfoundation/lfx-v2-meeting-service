// Copyright The Linux Foundation and each contributor to LFX.
// SPDX-License-Identifier: MIT

package textextract

import (
	"encoding/xml"
	"errors"
	"io"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

const (
	relTypeSlide      = "/slide"
	relTypeNotesSlide = "/notesSlide"
)

// skippedPlaceholders are placeholder shapes whose text is slide furniture, not
// content: the slide number, date, header and footer, and the notes page's
// slide image.
var skippedPlaceholders = map[string]bool{"sldNum": true, "dt": true, "hdr": true, "ftr": true, "sldImg": true}

// slidePartName matches the conventional slide part names, the fallback order
// when the presentation part names none.
var slidePartName = regexp.MustCompile(`^ppt/slides/slide([0-9]+)\.xml$`)

// extractPPTX writes each slide, in presentation order, preceded by a line
// "[slide N]": its text in shape order (a table row as one line of cells joined
// by " | "), then its speaker notes after "Notes: ". It returns the slide count.
func extractPPTX(r io.ReaderAt, size int64, limits Limits, out *textBuffer) (int, error) {
	pkg, err := openOOXML(r, size, limits)
	if err != nil {
		return 0, err
	}
	slides, err := pkg.slideOrder()
	if err != nil {
		if errors.Is(err, errBudget) {
			out.zipCut = true
			return 0, nil
		}
		return 0, err
	}

	for i, slide := range slides {
		if out.full() {
			break
		}
		out.marker("[slide " + strconv.Itoa(i+1) + "]\n")
		if err := pkg.writeShapes(slide, out); err != nil {
			if errors.Is(err, errBudget) {
				break
			}
			return 0, err
		}
		// Notes read before a cut at the archive budget are kept.
		notes, notesCut, err := pkg.notesOf(slide, out)
		if err != nil && !errors.Is(err, errBudget) {
			return 0, err
		}
		if notes != "" {
			out.WriteString("Notes: " + notes + "\n")
		}
		if notesCut {
			// Normalizing the notes may have shrunk them below the bound they hit.
			out.overflow = true
		}
		if err != nil {
			break
		}
		out.WriteString("\n")
	}
	out.zipCut = out.zipCut || pkg.cut
	return len(slides), nil
}

// slideOrder returns the slide part names in presentation order: the slide id
// list of the presentation part, resolved through its relationships. When that
// names none, the conventional slide parts in numeric order.
func (p *ooxmlPackage) slideOrder() ([]string, error) {
	main, err := p.mainPart("ppt/presentation.xml")
	if err != nil {
		return nil, err
	}
	rels, err := p.relationships(relsOf(main), partDir(main))
	if err != nil {
		return nil, err
	}
	d, closeFn, err := p.decoder(main)
	if err != nil {
		return nil, err
	}
	defer closeFn()

	var slides []string
	for {
		tok, err := d.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, partError(err)
		}
		se, ok := tok.(xml.StartElement)
		if !ok || se.Name.Local != "sldId" {
			continue
		}
		for _, a := range se.Attr {
			if a.Name.Local != "id" || a.Name.Space == "" {
				continue // the numeric id attribute has no namespace; the relationship id has
			}
			if rel, ok := rels[a.Value]; ok && strings.HasSuffix(rel.typ, relTypeSlide) && p.has(rel.target) {
				slides = append(slides, rel.target)
			}
		}
	}
	if len(slides) > 0 {
		return slides, nil
	}
	return p.conventionalSlides(), nil
}

// conventionalSlides lists ppt/slides/slideN.xml in numeric order.
func (p *ooxmlPackage) conventionalSlides() []string {
	type numbered struct {
		n    int
		name string
	}
	var found []numbered
	for name := range p.files {
		if m := slidePartName.FindStringSubmatch(name); m != nil {
			n, err := strconv.Atoi(m[1])
			if err == nil {
				found = append(found, numbered{n, name})
			}
		}
	}
	sort.Slice(found, func(i, j int) bool { return found[i].n < found[j].n })
	names := make([]string, len(found))
	for i, f := range found {
		names[i] = f.name
	}
	return names
}

// writeShapes writes the text of one slide or notes part in document order,
// skipping the placeholders in skippedPlaceholders.
func (p *ooxmlPackage) writeShapes(part string, out *textBuffer) error {
	d, closeFn, err := p.decoder(part)
	if err != nil {
		return err
	}
	defer closeFn()

	w := &paragraphWriter{out: out}
	var shapes []bool // open shapes, true when skipped
	skipping := func() bool {
		for _, s := range shapes {
			if s {
				return true
			}
		}
		return false
	}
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
		switch t := tok.(type) {
		case xml.StartElement:
			switch t.Name.Local {
			case "sp":
				shapes = append(shapes, false)
			case "ph":
				if len(shapes) > 0 {
					for _, a := range t.Attr {
						if a.Name.Local == "type" && skippedPlaceholders[a.Value] {
							shapes[len(shapes)-1] = true
						}
					}
				}
			}
		case xml.EndElement:
			if t.Name.Local == "sp" && len(shapes) > 0 {
				skipped := skipping()
				shapes = shapes[:len(shapes)-1]
				if skipped {
					continue
				}
			}
		}
		if !skipping() {
			w.token(xml.CopyToken(tok))
		}
	}
	return nil
}

// notesOf returns the speaker notes of a slide as text, "" when it has none,
// and whether they were cut at the text bound. On a cut at the archive budget
// it returns the notes read so far with the error.
func (p *ooxmlPackage) notesOf(slide string, out *textBuffer) (string, bool, error) {
	rels, err := p.relationships(relsOf(slide), partDir(slide))
	if err != nil {
		return "", false, err
	}
	for _, rel := range rels {
		if !strings.HasSuffix(rel.typ, relTypeNotesSlide) || !p.has(rel.target) {
			continue
		}
		notes := &textBuffer{maxBytes: out.maxBytes}
		err := p.writeShapes(rel.target, notes)
		if err != nil && !errors.Is(err, errBudget) {
			return "", false, err
		}
		return strings.TrimSpace(Normalize(notes.String())), notes.overflow, err
	}
	return "", false, nil
}
