// Copyright The Linux Foundation and each contributor to LFX.
// SPDX-License-Identifier: MIT

package textextract

import (
	"archive/zip"
	"bytes"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"path"
	"strings"
)

// ooxmlPackage reads named parts of a .docx or .pptx archive under the
// archive's limits: the entry count is checked when the archive opens, and
// every part is read through one shared budget of decompressed bytes.
type ooxmlPackage struct {
	files  map[string]*zip.File
	budget int64 // decompressed bytes left to read; <= 0 means the budget is spent
	cut    bool  // a part was cut at the budget
}

// errBudget stops a reader when the decompressed-bytes budget is spent.
var errBudget = errors.New("decompressed size budget spent")

// oleSignature starts an OLE compound file, which is what an encrypted .docx or
// .pptx is: the encrypted package inside a compound file, not a zip archive.
var oleSignature = []byte{0xD0, 0xCF, 0x11, 0xE0, 0xA1, 0xB1, 0x1A, 0xE1}

// openOOXML opens the size bytes of r as a zip archive of at most
// limits.MaxZipEntries entries. An encrypted document is ErrEncrypted, an archive
// with more entries ErrTooComplex, anything else that is not such an archive
// ErrDamaged.
func openOOXML(r io.ReaderAt, size int64, limits Limits) (*ooxmlPackage, error) {
	archive, err := zip.NewReader(r, size)
	if err != nil {
		head := make([]byte, len(oleSignature))
		if n, _ := r.ReadAt(head, 0); n == len(head) && bytes.Equal(head, oleSignature) {
			return nil, fmt.Errorf("%w: encrypted office document", ErrEncrypted)
		}
		return nil, fmt.Errorf("%w: not a readable archive", ErrDamaged)
	}
	if limits.MaxZipEntries > 0 && len(archive.File) > limits.MaxZipEntries {
		return nil, fmt.Errorf("%w: archive has too many entries", ErrTooComplex)
	}
	files := make(map[string]*zip.File, len(archive.File))
	for _, f := range archive.File {
		files[strings.TrimPrefix(f.Name, "/")] = f
	}
	budget := limits.MaxZipBytes
	if budget <= 0 {
		budget = 1 << 62
	}
	return &ooxmlPackage{files: files, budget: budget}, nil
}

// has reports whether the archive holds the named part.
func (p *ooxmlPackage) has(name string) bool {
	_, ok := p.files[name]
	return ok
}

// decoder opens the named part for XML decoding through the remaining budget.
// The returned close function must be called. A missing part is an error.
func (p *ooxmlPackage) decoder(name string) (*xml.Decoder, func(), error) {
	f, ok := p.files[name]
	if !ok {
		return nil, nil, fmt.Errorf("%w: missing part", ErrDamaged)
	}
	rc, err := f.Open()
	if err != nil {
		return nil, nil, fmt.Errorf("%w: unreadable part", ErrDamaged)
	}
	// encoding/xml expands no external entity and reads no DTD, so a part cannot
	// pull in other content or expand an entity bomb.
	d := xml.NewDecoder(&budgetReader{r: rc, pkg: p})
	return d, func() { _ = rc.Close() }, nil
}

// budgetReader counts decompressed bytes against the package's shared budget.
type budgetReader struct {
	r   io.Reader
	pkg *ooxmlPackage
}

func (b *budgetReader) Read(buf []byte) (int, error) {
	if b.pkg.budget <= 0 {
		b.pkg.cut = true
		return 0, errBudget
	}
	if int64(len(buf)) > b.pkg.budget {
		buf = buf[:b.pkg.budget]
	}
	n, err := b.r.Read(buf)
	b.pkg.budget -= int64(n)
	return n, err
}

// relationships reads a .rels part into a map from relationship id to its
// resolved target part name and its type. base is the directory the targets are
// relative to. A missing part yields an empty map.
func (p *ooxmlPackage) relationships(relsName, base string) (map[string]relationship, error) {
	rels := map[string]relationship{}
	if !p.has(relsName) {
		return rels, nil
	}
	d, closeFn, err := p.decoder(relsName)
	if err != nil {
		return nil, err
	}
	defer closeFn()
	for {
		tok, err := d.Token()
		if err == io.EOF {
			return rels, nil
		}
		if err != nil {
			return nil, partError(err)
		}
		se, ok := tok.(xml.StartElement)
		if !ok || se.Name.Local != "Relationship" {
			continue
		}
		var id, target, typ, mode string
		for _, a := range se.Attr {
			switch a.Name.Local {
			case "Id":
				id = a.Value
			case "Target":
				target = a.Value
			case "Type":
				typ = a.Value
			case "TargetMode":
				mode = a.Value
			}
		}
		if id == "" || target == "" || mode == "External" {
			continue
		}
		rels[id] = relationship{target: resolvePart(base, target), typ: typ}
	}
}

type relationship struct {
	target string
	typ    string
}

// resolvePart resolves a relationship target against the directory of its
// source part. An absolute target ("/ppt/slides/slide1.xml") is taken from the
// archive root.
func resolvePart(base, target string) string {
	if strings.HasPrefix(target, "/") {
		return strings.TrimPrefix(path.Clean(target), "/")
	}
	return strings.TrimPrefix(path.Clean(path.Join(base, target)), "/")
}

// partError maps a decoding error: a spent budget is not an error (the caller
// keeps what it read), anything else is ErrDamaged.
func partError(err error) error {
	if errors.Is(err, errBudget) {
		return errBudget
	}
	return fmt.Errorf("%w: malformed part", ErrDamaged)
}
