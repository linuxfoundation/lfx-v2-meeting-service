// Copyright The Linux Foundation and each contributor to LFX.
// SPDX-License-Identifier: MIT

package itx

import (
	"context"
	"net/http"

	"github.com/linuxfoundation/lfx-v2-meeting-service/pkg/models/itx"
)

// CreatePastMeeting creates a past meeting record via ITX proxy.
func (c *Client) CreatePastMeeting(ctx context.Context, req *itx.CreatePastMeetingRequest) (*itx.PastMeetingResponse, error) {
	return doJSONTyped[itx.PastMeetingResponse](c, ctx, apiRequest{
		method:          http.MethodPost,
		path:            "/v2/zoom/past_meetings",
		body:            req,
		accept:          acceptJSON,
		parseError:      "failed to unmarshal response",
		debugOp:         "CreatePastMeeting",
		skipBodyLog:     true,
		skipResponseLog: true,
	})
}

// GetPastMeeting retrieves a past meeting record via ITX proxy.
func (c *Client) GetPastMeeting(ctx context.Context, pastMeetingID string) (*itx.PastMeetingResponse, error) {
	pastMeeting, header, err := doJSONTypedWithHeaders[itx.PastMeetingResponse](c, ctx, apiRequest{
		method:          http.MethodGet,
		path:            "/v2/zoom/past_meetings/%s",
		pathArgs:        []string{pastMeetingID},
		accept:          acceptJSON,
		parseError:      "failed to unmarshal response",
		debugOp:         "GetPastMeeting",
		debugFields:     []any{"pastMeetingID", pastMeetingID},
		skipResponseLog: true,
	})
	if err != nil {
		return nil, err
	}
	pastMeeting.ETag = header.Get("ETag")
	return pastMeeting, nil
}

// UpdatePastMeeting updates a past meeting record via ITX proxy. A non-empty req.IfMatch makes the update
// conditional on the past meeting's revision.
// Returns a parsed response when ITX returns 200 with JSON, or (nil, nil) on 204 No Content.
func (c *Client) UpdatePastMeeting(ctx context.Context, pastMeetingID string, req *itx.CreatePastMeetingRequest) (*itx.PastMeetingResponse, error) {
	return doJSONTypedOptional[itx.PastMeetingResponse](c, ctx, apiRequest{
		method:          http.MethodPut,
		path:            "/v2/zoom/past_meetings/%s",
		pathArgs:        []string{pastMeetingID},
		body:            req,
		headers:         ifMatchHeaders(req.IfMatch),
		accept:          acceptJSON,
		debugOp:         "UpdatePastMeeting",
		debugFields:     []any{"pastMeetingID", pastMeetingID},
		skipBodyLog:     true,
		skipResponseLog: true,
	})
}

// DeletePastMeeting deletes a past meeting record via ITX proxy.
func (c *Client) DeletePastMeeting(ctx context.Context, pastMeetingID string) error {
	return c.doNoContent(ctx, apiRequest{
		method:      http.MethodDelete,
		path:        "/v2/zoom/past_meetings/%s",
		pathArgs:    []string{pastMeetingID},
		debugOp:     "DeletePastMeeting",
		debugFields: []any{"pastMeetingID", pastMeetingID},
	})
}

// DeletePastMeetingRecording deletes a past meeting's recording through ITX, which deletes the files from Zoom.
func (c *Client) DeletePastMeetingRecording(ctx context.Context, pastMeetingID string, req *itx.DeletePastMeetingArtifactRequest) error {
	return c.doNoContent(ctx, apiRequest{
		method:      http.MethodDelete,
		path:        "/v2/zoom/past_meetings/%s/recording",
		pathArgs:    []string{pastMeetingID},
		body:        req,
		skipBodyLog: true,
		debugOp:     "DeletePastMeetingRecording",
		debugFields: []any{"pastMeetingID", pastMeetingID},
	})
}

// DeletePastMeetingTranscript deletes a past meeting's transcript through ITX, which deletes the files from Zoom.
func (c *Client) DeletePastMeetingTranscript(ctx context.Context, pastMeetingID string, req *itx.DeletePastMeetingArtifactRequest) error {
	return c.doNoContent(ctx, apiRequest{
		method:      http.MethodDelete,
		path:        "/v2/zoom/past_meetings/%s/transcript",
		pathArgs:    []string{pastMeetingID},
		body:        req,
		skipBodyLog: true,
		debugOp:     "DeletePastMeetingTranscript",
		debugFields: []any{"pastMeetingID", pastMeetingID},
	})
}

// RestorePastMeetingRecording restores a deleted past meeting recording through ITX, which recovers the files from
// Zoom's trash.
func (c *Client) RestorePastMeetingRecording(ctx context.Context, pastMeetingID string, req *itx.RestorePastMeetingArtifactRequest) error {
	return c.doNoContent(ctx, apiRequest{
		method:      http.MethodPost,
		path:        "/v2/zoom/past_meetings/%s/recording/restore",
		pathArgs:    []string{pastMeetingID},
		body:        req,
		skipBodyLog: true,
		debugOp:     "RestorePastMeetingRecording",
		debugFields: []any{"pastMeetingID", pastMeetingID},
	})
}

// RestorePastMeetingTranscript restores a deleted past meeting transcript through ITX, which recovers the files from
// Zoom's trash.
func (c *Client) RestorePastMeetingTranscript(ctx context.Context, pastMeetingID string, req *itx.RestorePastMeetingArtifactRequest) error {
	return c.doNoContent(ctx, apiRequest{
		method:      http.MethodPost,
		path:        "/v2/zoom/past_meetings/%s/transcript/restore",
		pathArgs:    []string{pastMeetingID},
		body:        req,
		skipBodyLog: true,
		debugOp:     "RestorePastMeetingTranscript",
		debugFields: []any{"pastMeetingID", pastMeetingID},
	})
}

// DeletePastMeetingSummary deletes a past meeting's AI summary through ITX, which deletes it from Zoom.
func (c *Client) DeletePastMeetingSummary(ctx context.Context, pastMeetingID, summaryID string, req *itx.DeletePastMeetingArtifactRequest) error {
	return c.doNoContent(ctx, apiRequest{
		method:      http.MethodDelete,
		path:        "/v2/zoom/past_meetings/%s/summaries/%s",
		pathArgs:    []string{pastMeetingID, summaryID},
		body:        req,
		skipBodyLog: true,
		debugOp:     "DeletePastMeetingSummary",
		debugFields: []any{"pastMeetingID", pastMeetingID, "summaryID", summaryID},
	})
}

// GetPastMeetingSummary retrieves a past meeting summary from ITX.
func (c *Client) GetPastMeetingSummary(ctx context.Context, pastMeetingID, summaryID string) (*itx.PastMeetingSummaryResponse, error) {
	summary, header, err := doJSONTypedWithHeaders[itx.PastMeetingSummaryResponse](c, ctx, apiRequest{
		method:          http.MethodGet,
		path:            "/v2/zoom/past_meetings/%s/summaries/%s",
		pathArgs:        []string{pastMeetingID, summaryID},
		accept:          acceptJSON,
		parseError:      "failed to unmarshal response",
		debugOp:         "GetPastMeetingSummary",
		debugFields:     []any{"pastMeetingID", pastMeetingID, "summaryID", summaryID},
		skipResponseLog: true,
	})
	if err != nil {
		return nil, err
	}
	summary.ETag = header.Get("ETag")
	return summary, nil
}

// UpdatePastMeetingSummary updates a past meeting summary in ITX. A non-empty req.IfMatch makes the update
// conditional on the summary's revision.
func (c *Client) UpdatePastMeetingSummary(ctx context.Context, pastMeetingID, summaryID string, req *itx.UpdatePastMeetingSummaryRequest) (*itx.PastMeetingSummaryResponse, error) {
	return doJSONTyped[itx.PastMeetingSummaryResponse](c, ctx, apiRequest{
		method:          http.MethodPut,
		path:            "/v2/zoom/past_meetings/%s/summaries/%s",
		pathArgs:        []string{pastMeetingID, summaryID},
		body:            req,
		headers:         ifMatchHeaders(req.IfMatch),
		accept:          acceptJSON,
		parseError:      "failed to unmarshal response",
		debugOp:         "UpdatePastMeetingSummary",
		debugFields:     []any{"pastMeetingID", pastMeetingID, "summaryID", summaryID},
		skipBodyLog:     true,
		skipResponseLog: true,
	})
}
