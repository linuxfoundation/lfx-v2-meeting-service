// Copyright The Linux Foundation and each contributor to LFX.
// SPDX-License-Identifier: MIT

package itx

import (
	"context"
	"net/http"
	"net/url"

	"github.com/linuxfoundation/lfx-v2-meeting-service/pkg/models/itx"
)

// ListMeetingAttachments lists the attachments of a meeting. When occurrenceID is set, ITX returns
// only the attachments that apply to that occurrence: the ones scoped to it plus the series-wide ones.
func (c *Client) ListMeetingAttachments(ctx context.Context, meetingID, occurrenceID string) ([]itx.MeetingAttachment, error) {
	query := url.Values{}
	if occurrenceID != "" {
		query.Set("occurrence_id", occurrenceID)
	}
	attachments, err := doJSONTyped[[]itx.MeetingAttachment](c, ctx, apiRequest{
		method:      http.MethodGet,
		path:        "/v2/zoom/meetings/%s/attachments",
		pathArgs:    []string{meetingID},
		query:       query,
		accept:      acceptJSON,
		debugOp:     "ListMeetingAttachments",
		debugFields: []any{"meetingID", meetingID, "occurrenceID", occurrenceID},
		parseError:  "failed to parse ITX response",
	})
	if err != nil {
		return nil, err
	}
	if attachments == nil || *attachments == nil {
		return []itx.MeetingAttachment{}, nil
	}
	return *attachments, nil
}

// CreateMeetingAttachmentPresignURL generates a presigned URL for meeting attachment upload.
func (c *Client) CreateMeetingAttachmentPresignURL(ctx context.Context, meetingID string, req *itx.CreateAttachmentPresignRequest) (*itx.MeetingAttachmentPresignResponse, error) {
	return doJSONTyped[itx.MeetingAttachmentPresignResponse](c, ctx, apiRequest{
		method:          http.MethodPost,
		path:            "/v2/zoom/meetings/%s/attachments/presign",
		pathArgs:        []string{meetingID},
		body:            req,
		accept:          acceptJSON,
		debugOp:         "CreateMeetingAttachmentPresignURL",
		debugFields:     []any{"meetingID", meetingID},
		skipResponseLog: true,
		parseError:      "failed to parse ITX response",
	})
}

// GetMeetingAttachmentDownloadURL generates a presigned URL for meeting attachment download.
func (c *Client) GetMeetingAttachmentDownloadURL(ctx context.Context, meetingID, attachmentID string) (*itx.AttachmentDownloadResponse, error) {
	return doJSONTyped[itx.AttachmentDownloadResponse](c, ctx, apiRequest{
		method:          http.MethodGet,
		path:            "/v2/zoom/meetings/%s/attachments/%s/download",
		pathArgs:        []string{meetingID, attachmentID},
		accept:          acceptJSON,
		debugOp:         "GetMeetingAttachmentDownloadURL",
		debugFields:     []any{"meetingID", meetingID, "attachmentID", attachmentID},
		skipResponseLog: true,
		parseError:      "failed to parse ITX response",
	})
}

// CreateMeetingAttachment creates a new meeting attachment.
func (c *Client) CreateMeetingAttachment(ctx context.Context, meetingID string, req *itx.CreateMeetingAttachmentRequest) (*itx.MeetingAttachment, error) {
	return doJSONTyped[itx.MeetingAttachment](c, ctx, apiRequest{
		method:      http.MethodPost,
		path:        "/v2/zoom/meetings/%s/attachments",
		pathArgs:    []string{meetingID},
		body:        req,
		accept:      acceptJSON,
		debugOp:     "CreateMeetingAttachment",
		debugFields: []any{"meetingID", meetingID},
		parseError:  "failed to parse ITX response",
	})
}

// GetMeetingAttachment retrieves a meeting attachment by ID.
func (c *Client) GetMeetingAttachment(ctx context.Context, meetingID, attachmentID string) (*itx.MeetingAttachment, error) {
	attachment, header, err := doJSONTypedWithHeaders[itx.MeetingAttachment](c, ctx, apiRequest{
		method:      http.MethodGet,
		path:        "/v2/zoom/meetings/%s/attachments/%s",
		pathArgs:    []string{meetingID, attachmentID},
		accept:      acceptJSON,
		debugOp:     "GetMeetingAttachment",
		debugFields: []any{"meetingID", meetingID, "attachmentID", attachmentID},
		parseError:  "failed to parse ITX response",
	})
	if err != nil {
		return nil, err
	}
	attachment.ETag = header.Get("ETag")
	return attachment, nil
}

// UpdateMeetingAttachment updates a meeting attachment. A non-empty req.IfMatch makes the update conditional on
// the attachment's revision.
func (c *Client) UpdateMeetingAttachment(ctx context.Context, meetingID, attachmentID string, req *itx.UpdateMeetingAttachmentRequest) error {
	return c.doNoContent(ctx, apiRequest{
		method:      http.MethodPut,
		path:        "/v2/zoom/meetings/%s/attachments/%s",
		pathArgs:    []string{meetingID, attachmentID},
		body:        req,
		headers:     ifMatchHeaders(req.IfMatch),
		accept:      acceptJSON,
		debugOp:     "UpdateMeetingAttachment",
		debugFields: []any{"meetingID", meetingID, "attachmentID", attachmentID},
	})
}

// DeleteMeetingAttachment deletes a meeting attachment.
func (c *Client) DeleteMeetingAttachment(ctx context.Context, meetingID, attachmentID string) error {
	return c.doNoContent(ctx, apiRequest{
		method:      http.MethodDelete,
		path:        "/v2/zoom/meetings/%s/attachments/%s",
		pathArgs:    []string{meetingID, attachmentID},
		debugOp:     "DeleteMeetingAttachment",
		debugFields: []any{"meetingID", meetingID, "attachmentID", attachmentID},
	})
}
