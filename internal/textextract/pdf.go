// Copyright The Linux Foundation and each contributor to LFX.
// SPDX-License-Identifier: MIT

package textextract

import (
	"bytes"
	"fmt"
	"strconv"

	"github.com/ledongthuc/pdf"
)

// extractPDF writes each page's text in order, each page preceded by a line
// "[page N]", and returns the page count. An encrypted PDF that does not open
// with the empty password, or a file that does not parse, is ErrNoText. A page
// whose text cannot be read is left empty; the others are kept.
func extractPDF(data []byte, out *textBuffer) (int, error) {
	reader, err := pdf.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		// The library's error may quote the file: it is dropped.
		return 0, fmt.Errorf("%w: not a readable pdf", ErrNoText)
	}
	pages := reader.NumPage()
	for n := 1; n <= pages && !out.full(); n++ {
		out.WriteString("[page " + strconv.Itoa(n) + "]\n")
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
