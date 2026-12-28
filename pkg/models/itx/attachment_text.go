// Copyright The Linux Foundation and each contributor to LFX.
// SPDX-License-Identifier: MIT

package itx

// AttachmentTextResponse is one page of the text extracted from a meeting or past
// meeting attachment's file. It is the service's own shape, not an ITX one. It carries
// no file link, storage key or uploader identity by contract.
type AttachmentTextResponse struct {
	AttachmentID    string `json:"attachment_id"`
	Name            string `json:"name"`
	FileContentType string `json:"file_content_type"`
	// PageCount is the number of PDF pages or PowerPoint slides; 0 (omitted) for other formats.
	PageCount  int    `json:"page_count,omitempty"`
	TotalChars int    `json:"total_chars"`
	Offset     int    `json:"offset"`
	NextOffset *int   `json:"next_offset,omitempty"`
	Truncated  bool   `json:"truncated"`
	Text       string `json:"text"`
}
