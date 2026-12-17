// Copyright The Linux Foundation and each contributor to LFX.
// SPDX-License-Identifier: MIT

package textextract

import (
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"

	"github.com/ledongthuc/pdf"
)

// extractPDF writes each page's text in order, each page preceded by a line
// "[page N]", and returns the page count. An encrypted PDF that does not open
// with the empty password is ErrEncrypted, a file that does not parse ErrDamaged.
// A page whose text cannot be read is left empty; the others are kept.
func extractPDF(r io.ReaderAt, size int64, out *textBuffer) (int, error) {
	reader, err := pdf.NewReader(r, size)
	if err != nil {
		// The library's error may quote the file: it is dropped, after reading
		// whether it is about encryption (a password, or a scheme it lacks).
		if errors.Is(err, pdf.ErrInvalidPassword) || strings.Contains(err.Error(), "encrypt") {
			return 0, fmt.Errorf("%w: encrypted pdf", ErrEncrypted)
		}
		return 0, fmt.Errorf("%w: not a readable pdf", ErrDamaged)
	}
	pages := reader.NumPage()
	for n := 1; n <= pages && !out.full(); n++ {
		out.marker("[page " + strconv.Itoa(n) + "]\n")
		page := reader.Page(n)
		if page.V.IsNull() {
			continue
		}
		text, err := page.GetPlainText(nil)
		if err != nil {
			continue
		}
		out.WriteString(text)
		out.WriteString("\n\n")
	}
	return pages, nil
}
