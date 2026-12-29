// Copyright The Linux Foundation and each contributor to LFX.
// SPDX-License-Identifier: MIT

package itx

import (
	"context"
	"net/http"

	"github.com/linuxfoundation/lfx-v2-meeting-service/pkg/models/itx"
)

// CreateRegistrant creates a meeting registrant via ITX proxy.
func (c *Client) CreateRegistrant(ctx context.Context, meetingID string, req *itx.ZoomMeetingRegistrant) (*itx.ZoomMeetingRegistrant, error) {
	return doJSONTyped[itx.ZoomMeetingRegistrant](c, ctx, apiRequest{
		method:          http.MethodPost,
		path:            "/v2/zoom/meetings/%s/registrants",
		pathArgs:        []string{meetingID},
		body:            req,
		accept:          acceptJSON,
		debugOp:         "CreateRegistrant",
		debugFields:     []any{"meetingID", meetingID},
		skipBodyLog:     true,
		skipResponseLog: true,
	})
}

// GetRegistrant retrieves a meeting registrant via ITX proxy.
func (c *Client) GetRegistrant(ctx context.Context, meetingID, registrantID string) (*itx.ZoomMeetingRegistrant, error) {
	registrant, header, err := doJSONTypedWithHeaders[itx.ZoomMeetingRegistrant](c, ctx, apiRequest{
		method:          http.MethodGet,
		path:            "/v2/zoom/meetings/%s/registrants/%s",
		pathArgs:        []string{meetingID, registrantID},
		accept:          acceptJSON,
		debugOp:         "GetRegistrant",
		debugFields:     []any{"meetingID", meetingID, "registrantID", registrantID},
		skipResponseLog: true,
	})
	if err != nil {
		return nil, err
	}
	registrant.ETag = header.Get("ETag")
	return registrant, nil
}

// UpdateRegistrant updates a meeting registrant via ITX proxy.
func (c *Client) UpdateRegistrant(ctx context.Context, meetingID, registrantID string, req *itx.ZoomMeetingRegistrant) error {
	return c.doNoContent(ctx, apiRequest{
		method:      http.MethodPut,
		path:        "/v2/zoom/meetings/%s/registrants/%s",
		pathArgs:    []string{meetingID, registrantID},
		body:        req,
		headers:     ifMatchHeaders(req.IfMatch),
		debugOp:     "UpdateRegistrant",
		debugFields: []any{"meetingID", meetingID, "registrantID", registrantID},
		skipBodyLog: true,
	})
}

// DeleteRegistrant deletes a meeting registrant via ITX proxy. req is optional: pass nil for an
// admin removal, or a request with SelfRemoval set when the registrant is removing themselves.
func (c *Client) DeleteRegistrant(ctx context.Context, meetingID, registrantID string, req *itx.DeleteRegistrantRequest) error {
	apiReq := apiRequest{
		method:      http.MethodDelete,
		path:        "/v2/zoom/meetings/%s/registrants/%s",
		pathArgs:    []string{meetingID, registrantID},
		debugOp:     "DeleteRegistrant",
		debugFields: []any{"meetingID", meetingID, "registrantID", registrantID},
	}
	// Leave the body unset for nil: a typed nil pointer in the interface field would be sent as "null".
	if req != nil {
		apiReq.body = req
		apiReq.skipBodyLog = true
	}
	return c.doNoContent(ctx, apiReq)
}

// GetRegistrantICS retrieves an ICS calendar file for a meeting registrant via ITX proxy.
func (c *Client) GetRegistrantICS(ctx context.Context, meetingID, registrantID string) (*itx.RegistrantICS, error) {
	content, err := c.doRaw(ctx, apiRequest{
		method:      http.MethodGet,
		path:        "/v2/zoom/meetings/%s/registrants/%s/ics",
		pathArgs:    []string{meetingID, registrantID},
		accept:      acceptCalendar,
		debugOp:     "GetRegistrantICS",
		debugFields: []any{"meetingID", meetingID, "registrantID", registrantID},
	})
	if err != nil {
		return nil, err
	}
	return &itx.RegistrantICS{Content: content}, nil
}

// ResendRegistrantInvitation resends a meeting invitation to a registrant via ITX proxy.
func (c *Client) ResendRegistrantInvitation(ctx context.Context, meetingID, registrantID string) error {
	return c.doNoContent(ctx, apiRequest{
		method:      http.MethodPost,
		path:        "/v2/zoom/meetings/%s/registrants/%s/resend",
		pathArgs:    []string{meetingID, registrantID},
		debugOp:     "ResendRegistrantInvitation",
		debugFields: []any{"meetingID", meetingID, "registrantID", registrantID},
	})
}
