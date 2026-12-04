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
	result := &meetingsvc.GetItxPastMeetingResult{PastMeeting: service.ConvertPastMeetingToGoa(resp)}
	if resp.ETag != "" {
		etag := resp.ETag
		result.Etag = &etag
	}
	return result, nil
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
