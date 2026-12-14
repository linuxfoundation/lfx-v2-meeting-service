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

// CreateItxPastMeeting creates a past meeting via ITX proxy
func (s *MeetingsAPI) CreateItxPastMeeting(ctx context.Context, p *meetingsvc.CreateItxPastMeetingPayload) (*meetingsvc.ITXPastZoomMeeting, error) {
	req := service.ConvertCreatePastMeetingPayload(p)
	resp, err := s.itxPastMeetingService.CreatePastMeeting(ctx, req)
	if err != nil {
		return nil, handleError(ctx, err)
	}
	slog.InfoContext(ctx, "past meeting created", "past_meeting_id", resp.PastMeetingID)
	return service.ConvertPastMeetingToGoa(resp), nil
}

// GetItxPastMeeting retrieves a past meeting via ITX proxy
func (s *MeetingsAPI) GetItxPastMeeting(ctx context.Context, p *meetingsvc.GetItxPastMeetingPayload) (*meetingsvc.GetItxPastMeetingResult, error) {
	resp, err := s.itxPastMeetingService.GetPastMeeting(ctx, p.PastMeetingID)
	if err != nil {
		return nil, handleError(ctx, err)
	}
	return &meetingsvc.GetItxPastMeetingResult{PastMeeting: service.ConvertPastMeetingToGoa(resp), Etag: utils.StringPtrOmitEmpty(resp.ETag)}, nil
}

// UpdateItxPastMeeting updates a past meeting via ITX proxy
func (s *MeetingsAPI) UpdateItxPastMeeting(ctx context.Context, p *meetingsvc.UpdateItxPastMeetingPayload) error {
	req := service.ConvertUpdatePastMeetingPayload(p)
	req.IfMatch = utils.StringValue(p.IfMatch)
	_, err := s.itxPastMeetingService.UpdatePastMeeting(ctx, p.PastMeetingID, req)
	if err != nil {
		return handleError(ctx, err)
	}
	slog.InfoContext(ctx, "past meeting updated", "past_meeting_id", p.PastMeetingID)
	return nil
}

// DeleteItxPastMeeting deletes a past meeting via ITX proxy
func (s *MeetingsAPI) DeleteItxPastMeeting(ctx context.Context, p *meetingsvc.DeleteItxPastMeetingPayload) error {
	err := s.itxPastMeetingService.DeletePastMeeting(ctx, p.PastMeetingID)
	if err != nil {
		return handleError(ctx, err)
	}
	slog.InfoContext(ctx, "past meeting deleted", "past_meeting_id", p.PastMeetingID)
	return nil
}

// DeleteItxPastMeetingRecording deletes a past meeting's recording via ITX proxy
func (s *MeetingsAPI) DeleteItxPastMeetingRecording(ctx context.Context, p *meetingsvc.DeleteItxPastMeetingRecordingPayload) error {
	if err := s.itxPastMeetingService.DeletePastMeetingRecording(ctx, p.PastMeetingID); err != nil {
		return handleError(ctx, err)
	}
	slog.InfoContext(ctx, "past meeting recording deleted", "past_meeting_id", p.PastMeetingID)
	return nil
}

// RestoreItxPastMeetingRecording restores a deleted past meeting recording via ITX proxy
func (s *MeetingsAPI) RestoreItxPastMeetingRecording(ctx context.Context, p *meetingsvc.RestoreItxPastMeetingRecordingPayload) error {
	if err := s.itxPastMeetingService.RestorePastMeetingRecording(ctx, p.PastMeetingID); err != nil {
		return handleError(ctx, err)
	}
	slog.InfoContext(ctx, "past meeting recording restored", "past_meeting_id", p.PastMeetingID)
	return nil
}

// RestoreItxPastMeetingTranscript restores a deleted past meeting transcript via ITX proxy
func (s *MeetingsAPI) RestoreItxPastMeetingTranscript(ctx context.Context, p *meetingsvc.RestoreItxPastMeetingTranscriptPayload) error {
	if err := s.itxPastMeetingService.RestorePastMeetingTranscript(ctx, p.PastMeetingID); err != nil {
		return handleError(ctx, err)
	}
	slog.InfoContext(ctx, "past meeting transcript restored", "past_meeting_id", p.PastMeetingID)
	return nil
}

// DeleteItxPastMeetingTranscript deletes a past meeting's transcript via ITX proxy
func (s *MeetingsAPI) DeleteItxPastMeetingTranscript(ctx context.Context, p *meetingsvc.DeleteItxPastMeetingTranscriptPayload) error {
	if err := s.itxPastMeetingService.DeletePastMeetingTranscript(ctx, p.PastMeetingID); err != nil {
		return handleError(ctx, err)
	}
	slog.InfoContext(ctx, "past meeting transcript deleted", "past_meeting_id", p.PastMeetingID)
	return nil
}
