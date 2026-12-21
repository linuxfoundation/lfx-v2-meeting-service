// Copyright The Linux Foundation and each contributor to LFX.
// SPDX-License-Identifier: MIT

// Package textextract turns the bytes of an uploaded meeting attachment into
// plain text: PDF, plain text, Markdown, CSV, Word (.docx) and PowerPoint
// (.pptx).
//
// The input is untrusted. Extract has no dependency on the HTTP layer, the
// service or any model, so it can be exercised with fixtures alone. It is meant
// to run in a child process (see the extractproc package) that is
// memory-limited and killed at a time budget; the limits here (Limits) bound the
// work inside that process. Text is data: it is returned as the file holds it,
// apart from the normalisation described on Normalize.
package textextract

import (
	"mime"
	"path"
	"strings"
)

// Format is a readable file format.
type Format string

// The readable formats. FormatUnknown is anything else.
const (
	FormatUnknown Format = ""
	FormatPlain   Format = "plain" // plain text, Markdown, CSV
	FormatPDF     Format = "pdf"
	FormatDOCX    Format = "docx"
	FormatPPTX    Format = "pptx"
)

// contentTypes maps the media types of the readable formats.
var contentTypes = map[string]Format{
	"application/pdf": FormatPDF,
	"text/plain":      FormatPlain,
	"text/markdown":   FormatPlain,
	"text/x-markdown": FormatPlain,
	"text/csv":        FormatPlain,
	"application/vnd.openxmlformats-officedocument.wordprocessingml.document":   FormatDOCX,
	"application/vnd.openxmlformats-officedocument.presentationml.presentation": FormatPPTX,
}

// extensions maps the file name extensions of the readable formats, used only
// when the media type is generic.
var extensions = map[string]Format{
	".pdf":      FormatPDF,
	".txt":      FormatPlain,
	".text":     FormatPlain,
	".md":       FormatPlain,
	".markdown": FormatPlain,
	".csv":      FormatPlain,
	".docx":     FormatDOCX,
	".pptx":     FormatPPTX,
}

// DetectFormat returns the format of a file from its recorded media type, and
// from its file name's extension when the media type is generic
// (application/octet-stream, binary/octet-stream or empty). A specific media type
// that is not a readable format (text/html, application/msword, an image) is
// FormatUnknown whatever the extension says: the label the upload recorded wins
// over the name. Media type parameters and case are ignored.
func DetectFormat(contentType, fileName string) Format {
	mediaType := strings.ToLower(strings.TrimSpace(contentType))
	if parsed, _, err := mime.ParseMediaType(mediaType); err == nil {
		mediaType = parsed
	}
	switch mediaType {
	case "", "application/octet-stream", "binary/octet-stream":
		return extensions[strings.ToLower(path.Ext(fileName))]
	}
	return contentTypes[mediaType]
}
