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

// GetItxPastMeetingSummary retrieves a past meeting summary via ITX proxy
func (s *MeetingsAPI) GetItxPastMeetingSummary(ctx context.Context, p *meetingsvc.GetItxPastMeetingSummaryPayload) (*meetingsvc.GetItxPastMeetingSummaryResult, error) {
	resp, err := s.itxPastMeetingSummaryService.GetPastMeetingSummary(ctx, p.PastMeetingID, p.SummaryUID)
	if err != nil {
		return nil, handleError(ctx, err)
	}
	result := &meetingsvc.GetItxPastMeetingSummaryResult{Summary: service.ConvertPastMeetingSummaryToGoa(resp)}
	if resp.ETag != "" {
		etag := resp.ETag
		result.Etag = &etag
	}
	return result, nil
}

// UpdateItxPastMeetingSummary updates a past meeting summary via ITX proxy
func (s *MeetingsAPI) UpdateItxPastMeetingSummary(ctx context.Context, p *meetingsvc.UpdateItxPastMeetingSummaryPayload) (*meetingsvc.PastMeetingSummary, error) {
	req := service.ConvertUpdatePastMeetingSummaryPayload(p)
	req.IfMatch = utils.StringValue(p.IfMatch)
	resp, err := s.itxPastMeetingSummaryService.UpdatePastMeetingSummary(ctx, p.PastMeetingID, p.SummaryUID, req)
	if err != nil {
		return nil, handleError(ctx, err)
	}
	slog.InfoContext(ctx, "past meeting summary updated", "past_meeting_id", p.PastMeetingID, "summary_uid", p.SummaryUID)
	return service.ConvertPastMeetingSummaryToGoa(resp), nil
}
