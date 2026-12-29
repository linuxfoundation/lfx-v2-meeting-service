// Copyright The Linux Foundation and each contributor to LFX.
// SPDX-License-Identifier: MIT

package itx

import (
	"context"
	"net/http"
	"net/url"

	"github.com/linuxfoundation/lfx-v2-meeting-service/pkg/models/itx"
)

// CreateZoomMeeting creates a new Zoom meeting in ITX.
func (c *Client) CreateZoomMeeting(ctx context.Context, req *itx.CreateZoomMeetingRequest) (*itx.ZoomMeetingResponse, error) {
	return doJSONTyped[itx.ZoomMeetingResponse](c, ctx, apiRequest{
		method:          http.MethodPost,
		path:            "/v2/zoom/meetings",
		body:            req,
		accept:          acceptJSON,
		debugOp:         "CreateZoomMeeting",
		skipBodyLog:     true,
		skipResponseLog: true,
	})
}

// GetZoomMeeting retrieves a Zoom meeting from ITX.
func (c *Client) GetZoomMeeting(ctx context.Context, meetingID string) (*itx.ZoomMeetingResponse, error) {
	meeting, header, err := doJSONTypedWithHeaders[itx.ZoomMeetingResponse](c, ctx, apiRequest{
		method:          http.MethodGet,
		path:            "/v2/zoom/meetings/%s",
		pathArgs:        []string{meetingID},
		accept:          acceptJSON,
		debugOp:         "GetZoomMeeting",
		debugFields:     []any{"meetingID", meetingID},
		skipResponseLog: true,
	})
	if err != nil {
		return nil, err
	}
	meeting.ETag = header.Get("ETag")
	return meeting, nil
}

// DeleteZoomMeeting deletes a Zoom meeting from ITX. A nil req sends no body.
func (c *Client) DeleteZoomMeeting(ctx context.Context, meetingID string, req *itx.DeleteMeetingRequest) error {
	apiReq := apiRequest{
		method:      http.MethodDelete,
		path:        "/v2/zoom/meetings/%s",
		pathArgs:    []string{meetingID},
		debugOp:     "DeleteZoomMeeting",
		debugFields: []any{"meetingID", meetingID},
	}
	// Leave the body unset for nil: a typed nil pointer in the interface field would be sent as "null".
	if req != nil {
		apiReq.body = req
		// The note is free text written by the organizer, so the body is kept out of the logs.
		apiReq.skipBodyLog = true
	}
	return c.doNoContent(ctx, apiReq)
}

// ifMatchHeaders returns the request headers of an update: the If-Match precondition when the caller sent one.
func ifMatchHeaders(ifMatch string) map[string]string {
	if ifMatch == "" {
		return nil
	}
	return map[string]string{"If-Match": ifMatch}
}

// UpdateZoomMeeting updates a Zoom meeting in ITX. A non-empty req.IfMatch makes the update conditional on the
// meeting's revision.
func (c *Client) UpdateZoomMeeting(ctx context.Context, meetingID string, req *itx.CreateZoomMeetingRequest) error {
	return c.doNoContent(ctx, apiRequest{
		method:      http.MethodPut,
		path:        "/v2/zoom/meetings/%s",
		pathArgs:    []string{meetingID},
		body:        req,
		headers:     ifMatchHeaders(req.IfMatch),
		debugOp:     "UpdateZoomMeeting",
		debugFields: []any{"meetingID", meetingID},
		skipBodyLog: true,
	})
}

// GetMeetingCount retrieves the count of meetings for a project from ITX.
func (c *Client) GetMeetingCount(ctx context.Context, projectID string) (*itx.MeetingCountResponse, error) {
	return doJSONTyped[itx.MeetingCountResponse](c, ctx, apiRequest{
		method:      http.MethodGet,
		path:        "/v2/zoom/meeting_count",
		query:       url.Values{"project": {projectID}},
		accept:      acceptJSON,
		debugOp:     "GetMeetingCount",
		debugFields: []any{"projectID", projectID},
	})
}

// GetMeetingJoinLink retrieves a join link for a meeting from ITX.
func (c *Client) GetMeetingJoinLink(ctx context.Context, req *itx.GetJoinLinkRequest) (*itx.ZoomMeetingJoinLink, error) {
	query := url.Values{}
	if req.UseEmail {
		query.Add("use_email", "true")
	}
	if req.UserID != "" {
		query.Add("user_id", req.UserID)
	}
	if req.Name != "" {
		query.Add("name", req.Name)
	}
	if req.Email != "" {
		query.Add("email", req.Email)
	}
	if req.Register {
		query.Add("register", "true")
	}

	return doJSONTyped[itx.ZoomMeetingJoinLink](c, ctx, apiRequest{
		method:      http.MethodGet,
		path:        "/v2/zoom/meetings/%s/join_link",
		pathArgs:    []string{req.MeetingID},
		query:       query,
		accept:      acceptJSON,
		debugOp:     "GetMeetingJoinLink",
		debugFields: []any{"meetingID", req.MeetingID},
		// email/name/user_id ride in the query string above; never let them
		// reach logs unredacted.
		redactQuery:     []string{"email", "name", "user_id"},
		skipResponseLog: true,
	})
}

// ResendMeetingInvitations resends meeting invitations to all registrants via ITX proxy.
func (c *Client) ResendMeetingInvitations(ctx context.Context, meetingID string, req *itx.ResendMeetingInvitationsRequest) error {
	if req == nil {
		req = &itx.ResendMeetingInvitationsRequest{}
	}
	return c.doNoContent(ctx, apiRequest{
		method:      http.MethodPost,
		path:        "/v2/zoom/meetings/%s/resend",
		pathArgs:    []string{meetingID},
		body:        req,
		debugOp:     "ResendMeetingInvitations",
		debugFields: []any{"meetingID", meetingID},
	})
}

// RegisterCommitteeMembers registers committee members to a meeting asynchronously via ITX proxy.
func (c *Client) RegisterCommitteeMembers(ctx context.Context, meetingID string) error {
	return c.doNoContent(ctx, apiRequest{
		method:      http.MethodPost,
		path:        "/v2/zoom/meetings/%s/register_committee_members",
		pathArgs:    []string{meetingID},
		debugOp:     "RegisterCommitteeMembers",
		debugFields: []any{"meetingID", meetingID},
	})
}

// UpdateOccurrence updates a specific occurrence of a recurring meeting via ITX proxy.
func (c *Client) UpdateOccurrence(ctx context.Context, meetingID, occurrenceID string, req *itx.UpdateOccurrenceRequest) error {
	return c.doNoContent(ctx, apiRequest{
		method:      http.MethodPut,
		path:        "/v2/zoom/meetings/%s/occurrences/%s",
		pathArgs:    []string{meetingID, occurrenceID},
		body:        req,
		headers:     ifMatchHeaders(req.IfMatch),
		debugOp:     "UpdateOccurrence",
		debugFields: []any{"meetingID", meetingID, "occurrenceID", occurrenceID},
		skipBodyLog: true,
	})
}

// DeleteOccurrence deletes a specific occurrence of a recurring meeting via ITX proxy.
// The note is free text written by the organizer, so the body is kept out of the logs.
func (c *Client) DeleteOccurrence(ctx context.Context, meetingID, occurrenceID string, req *itx.DeleteOccurrenceRequest) error {
	return c.doNoContent(ctx, apiRequest{
		method:      http.MethodDelete,
		path:        "/v2/zoom/meetings/%s/occurrences/%s",
		pathArgs:    []string{meetingID, occurrenceID},
		body:        req,
		debugOp:     "DeleteOccurrence",
		debugFields: []any{"meetingID", meetingID, "occurrenceID", occurrenceID},
		skipBodyLog: true,
	})
}

// SubmitMeetingResponse submits a meeting response for a meeting or occurrence via ITX proxy.
func (c *Client) SubmitMeetingResponse(ctx context.Context, meetingAndOccurrenceID string, req *itx.MeetingResponseRequest) (*itx.MeetingResponseResult, error) {
	return doJSONTyped[itx.MeetingResponseResult](c, ctx, apiRequest{
		method:          http.MethodPost,
		path:            "/v2/zoom/meetings/%s/responses",
		pathArgs:        []string{meetingAndOccurrenceID},
		body:            req,
		accept:          acceptJSON,
		parseError:      "failed to unmarshal response",
		debugOp:         "SubmitMeetingResponse",
		debugFields:     []any{"meetingAndOccurrenceID", meetingAndOccurrenceID},
		skipResponseLog: true,
	})
}
