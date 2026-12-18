// Copyright The Linux Foundation and each contributor to LFX.
// SPDX-License-Identifier: MIT

package service

import (
	meetingservice "github.com/linuxfoundation/lfx-v2-meeting-service/gen/meeting_service"
	"github.com/linuxfoundation/lfx-v2-meeting-service/pkg/models/itx"
	"github.com/linuxfoundation/lfx-v2-meeting-service/pkg/utils"
)

// ConvertAttachmentTextToGoa converts the service's attachment text page to the Goa
// type. page_count is omitted for formats without pages (zero); next_offset is
// omitted at the end (nil); every other field is always present
// (docs/api-contracts/itx-attachment-text-api.md).
func ConvertAttachmentTextToGoa(resp *itx.AttachmentTextResponse) *meetingservice.ITXAttachmentText {
	if resp == nil {
		return nil
	}
	return &meetingservice.ITXAttachmentText{
		AttachmentID:    resp.AttachmentID,
		Name:            resp.Name,
		FileContentType: resp.FileContentType,
		PageCount:       utils.IntPtrOmitZero(resp.PageCount),
		TotalChars:      resp.TotalChars,
		Offset:          resp.Offset,
		NextOffset:      resp.NextOffset,
		Truncated:       resp.Truncated,
		Text:            resp.Text,
	}
}
