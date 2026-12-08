// Copyright The Linux Foundation and each contributor to LFX.
// SPDX-License-Identifier: MIT

package main

import (
	"context"
	"log/slog"

	"github.com/linuxfoundation/lfx-v2-meeting-service/cmd/meeting-api/service"
	meetingsvc "github.com/linuxfoundation/lfx-v2-meeting-service/gen/meeting_service"
	"github.com/linuxfoundation/lfx-v2-meeting-service/internal/domain/models"
	"github.com/linuxfoundation/lfx-v2-meeting-service/pkg/utils"
)

// CreateItxPastMeetingParticipant creates a past meeting participant via ITX proxy
func (s *MeetingsAPI) CreateItxPastMeetingParticipant(ctx context.Context, p *meetingsvc.CreateItxPastMeetingParticipantPayload) (*meetingsvc.ITXPastMeetingParticipant, error) {
	inviteeReq, attendeeReq := service.ConvertCreateParticipantPayload(p)
	isInvited := p.IsInvited != nil && *p.IsInvited
	isAttended := p.IsAttended != nil && *p.IsAttended
	resp, err := s.itxPastMeetingParticipantService.CreateParticipant(ctx, p.PastMeetingID, isInvited, isAttended, inviteeReq, attendeeReq)
	if err != nil {
		return nil, handleError(ctx, err)
	}
	slog.InfoContext(ctx, "past meeting participant created", "past_meeting_id", p.PastMeetingID)
	return service.ConvertParticipantResponseToGoa(resp), nil
}

// GetItxPastMeetingParticipant returns a past meeting participant via ITX proxy. The ETag combines the revisions of
// its invitee and attendee records and is sent back as If-Match on update.
func (s *MeetingsAPI) GetItxPastMeetingParticipant(ctx context.Context, p *meetingsvc.GetItxPastMeetingParticipantPayload) (*meetingsvc.GetItxPastMeetingParticipantResult, error) {
	resp, err := s.itxPastMeetingParticipantService.GetParticipant(ctx, p.PastMeetingID, p.ParticipantID)
	if err != nil {
		return nil, handleError(ctx, err)
	}
	return &meetingsvc.GetItxPastMeetingParticipantResult{Participant: service.ConvertParticipantResponseToGoa(resp), Etag: utils.StringPtrOmitEmpty(resp.ETag)}, nil
}

// UpdateItxPastMeetingParticipant updates a past meeting participant via ITX proxy
func (s *MeetingsAPI) UpdateItxPastMeetingParticipant(ctx context.Context, p *meetingsvc.UpdateItxPastMeetingParticipantPayload) (*meetingsvc.ITXPastMeetingParticipant, error) {
	inviteeReq, attendeeReq := service.ConvertUpdateParticipantPayload(p)

	var inviteeID, attendeeID string
	if p.InviteeID != nil {
		inviteeID = *p.InviteeID
	}
	if p.AttendeeID != nil {
		attendeeID = *p.AttendeeID
	}

	resp, err := s.itxPastMeetingParticipantService.UpdateParticipant(ctx, &models.UpdatePastMeetingParticipant{
		IfMatch:       utils.StringValue(p.IfMatch),
		PastMeetingID: p.PastMeetingID,
		ParticipantID: p.ParticipantID,
		InviteeID:     inviteeID,
		AttendeeID:    attendeeID,
		IsInvited:     p.IsInvited,
		IsAttended:    p.IsAttended,
	}, inviteeReq, attendeeReq)
	if err != nil {
		return nil, handleError(ctx, err)
	}
	slog.InfoContext(ctx, "past meeting participant updated", "past_meeting_id", p.PastMeetingID, "participant_id", p.ParticipantID)
	return service.ConvertParticipantResponseToGoa(resp), nil
}

// DeleteItxPastMeetingParticipant deletes a past meeting participant via ITX proxy
func (s *MeetingsAPI) DeleteItxPastMeetingParticipant(ctx context.Context, p *meetingsvc.DeleteItxPastMeetingParticipantPayload) error {
	err := s.itxPastMeetingParticipantService.DeleteParticipant(ctx, p.PastMeetingID, p.ParticipantID)
	if err != nil {
		return handleError(ctx, err)
	}
	slog.InfoContext(ctx, "past meeting participant deleted", "past_meeting_id", p.PastMeetingID, "participant_id", p.ParticipantID)
	return nil
}
