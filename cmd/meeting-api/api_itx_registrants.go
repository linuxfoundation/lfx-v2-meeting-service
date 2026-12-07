// Copyright The Linux Foundation and each contributor to LFX.
// SPDX-License-Identifier: MIT

package main

import (
	"context"
	"log/slog"

	"github.com/linuxfoundation/lfx-v2-meeting-service/cmd/meeting-api/service"
	meetingsvc "github.com/linuxfoundation/lfx-v2-meeting-service/gen/meeting_service"
	"github.com/linuxfoundation/lfx-v2-meeting-service/pkg/utils"
)

// CreateItxRegistrant creates a meeting registrant via ITX proxy
func (s *MeetingsAPI) CreateItxRegistrant(ctx context.Context, p *meetingsvc.CreateItxRegistrantPayload) (*meetingsvc.ITXZoomMeetingRegistrant, error) {
	req := service.ConvertCreateITXRegistrantPayloadToITX(p)
	resp, err := s.itxRegistrantService.CreateRegistrant(ctx, p.MeetingID, req)
	if err != nil {
		return nil, handleError(ctx, err)
	}
	slog.InfoContext(ctx, "registrant created", "meeting_id", p.MeetingID, "registrant_id", resp.ID)
	return service.ConvertITXRegistrantToGoa(resp), nil
}

// SelfRegisterItxMeeting registers the authenticated user as a meeting registrant.
// The user's email is sourced from their bearer token JWT, not from the request body.
func (s *MeetingsAPI) SelfRegisterItxMeeting(ctx context.Context, p *meetingsvc.SelfRegisterItxMeetingPayload) (*meetingsvc.ITXZoomMeetingRegistrant, error) {
	req := service.ConvertSelfRegisterPayloadToITX(p)
	resp, err := s.itxRegistrantService.SelfRegisterForMeeting(ctx, p.MeetingID, req)
	if err != nil {
		return nil, handleError(ctx, err)
	}
	slog.InfoContext(ctx, "self-registration completed", "meeting_id", p.MeetingID, "registrant_id", resp.ID)
	return service.ConvertITXRegistrantToGoa(resp), nil
}

// SelfUnregisterItxMeeting removes the authenticated user from a meeting as a registrant.
// The caller supplies their own registrant_id; the service verifies ownership before deleting.
func (s *MeetingsAPI) SelfUnregisterItxMeeting(ctx context.Context, p *meetingsvc.SelfUnregisterItxMeetingPayload) error {
	if err := s.itxRegistrantService.SelfUnregisterFromMeeting(ctx, p.MeetingID, p.RegistrantID); err != nil {
		return handleError(ctx, err)
	}
	slog.InfoContext(ctx, "self-unregistration completed", "meeting_id", p.MeetingID, "registrant_id", p.RegistrantID)
	return nil
}

// GetItxRegistrant retrieves a meeting registrant via ITX proxy
func (s *MeetingsAPI) GetItxRegistrant(ctx context.Context, p *meetingsvc.GetItxRegistrantPayload) (*meetingsvc.GetItxRegistrantResult, error) {
	resp, err := s.itxRegistrantService.GetRegistrant(ctx, p.MeetingID, p.RegistrantID)
	if err != nil {
		return nil, handleError(ctx, err)
	}
	return &meetingsvc.GetItxRegistrantResult{Registrant: service.ConvertITXRegistrantToGoa(resp), Etag: utils.StringPtrOmitEmpty(resp.ETag)}, nil
}

// UpdateItxRegistrant updates a meeting registrant via ITX proxy
func (s *MeetingsAPI) UpdateItxRegistrant(ctx context.Context, p *meetingsvc.UpdateItxRegistrantPayload) error {
	req := service.ConvertUpdateITXRegistrantPayloadToITX(p)
	err := s.itxRegistrantService.UpdateRegistrant(ctx, p.MeetingID, p.RegistrantID, req)
	if err != nil {
		return handleError(ctx, err)
	}
	slog.InfoContext(ctx, "registrant updated", "meeting_id", p.MeetingID, "registrant_id", p.RegistrantID)
	return nil
}

// DeleteItxRegistrant deletes a meeting registrant via ITX proxy
func (s *MeetingsAPI) DeleteItxRegistrant(ctx context.Context, p *meetingsvc.DeleteItxRegistrantPayload) error {
	err := s.itxRegistrantService.DeleteRegistrant(ctx, p.MeetingID, p.RegistrantID)
	if err != nil {
		return handleError(ctx, err)
	}
	slog.InfoContext(ctx, "registrant deleted", "meeting_id", p.MeetingID, "registrant_id", p.RegistrantID)
	return nil
}

// GetItxRegistrantIcs retrieves an ICS calendar file for a meeting registrant via ITX proxy
func (s *MeetingsAPI) GetItxRegistrantIcs(ctx context.Context, p *meetingsvc.GetItxRegistrantIcsPayload) ([]byte, error) {
	resp, err := s.itxRegistrantService.GetRegistrantICS(ctx, p.MeetingID, p.RegistrantID)
	if err != nil {
		return nil, handleError(ctx, err)
	}
	return resp.Content, nil
}

// ResendItxRegistrantInvitation resends a meeting invitation to a registrant via ITX proxy
func (s *MeetingsAPI) ResendItxRegistrantInvitation(ctx context.Context, p *meetingsvc.ResendItxRegistrantInvitationPayload) error {
	err := s.itxRegistrantService.ResendRegistrantInvitation(ctx, p.MeetingID, p.RegistrantID)
	if err != nil {
		return handleError(ctx, err)
	}
	slog.InfoContext(ctx, "registrant invitation resent", "meeting_id", p.MeetingID, "registrant_id", p.RegistrantID)
	return nil
}

// SelfResendItxRegistrantInvitation resends the meeting invitation to the authenticated user's own registrant record.
// The caller supplies their own registrant_id; the service verifies ownership before resending.
func (s *MeetingsAPI) SelfResendItxRegistrantInvitation(ctx context.Context, p *meetingsvc.SelfResendItxRegistrantInvitationPayload) error {
	if err := s.itxRegistrantService.SelfResendRegistrantInvitation(ctx, p.MeetingID, p.RegistrantID); err != nil {
		return handleError(ctx, err)
	}
	slog.InfoContext(ctx, "self-resend of registrant invitation completed", "meeting_id", p.MeetingID, "registrant_id", p.RegistrantID)
	return nil
}
