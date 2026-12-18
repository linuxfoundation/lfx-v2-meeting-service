// Copyright The Linux Foundation and each contributor to LFX.
// SPDX-License-Identifier: MIT

package main

import (
	"context"

	"github.com/linuxfoundation/lfx-v2-meeting-service/cmd/meeting-api/service"
	meetingsvc "github.com/linuxfoundation/lfx-v2-meeting-service/gen/meeting_service"
	itxservice "github.com/linuxfoundation/lfx-v2-meeting-service/internal/service/itx"
)

// GetItxMeetingAttachmentText returns one page of a meeting attachment's text.
// Authorization is Heimdall's viewer check on the meeting (chart ruleset); the service
// reads the attachment from ITX, fetches its file and extracts the text.
func (s *MeetingsAPI) GetItxMeetingAttachmentText(ctx context.Context, p *meetingsvc.GetItxMeetingAttachmentTextPayload) (*meetingsvc.ITXAttachmentText, error) {
	resp, err := s.itxAttachmentTextService.GetMeetingAttachmentText(ctx, p.MeetingID, p.AttachmentID, itxservice.AttachmentTextWindow{
		Offset: p.Offset,
		Limit:  p.Limit,
	})
	if err != nil {
		return nil, textFetchError(handleError(ctx, err), err)
	}
	return service.ConvertAttachmentTextToGoa(resp), nil
}

// GetItxPastMeetingAttachmentText returns one page of a past meeting attachment's
// text. Authorization is Heimdall's viewer check on the past meeting (chart ruleset).
func (s *MeetingsAPI) GetItxPastMeetingAttachmentText(ctx context.Context, p *meetingsvc.GetItxPastMeetingAttachmentTextPayload) (*meetingsvc.ITXAttachmentText, error) {
	resp, err := s.itxAttachmentTextService.GetPastMeetingAttachmentText(ctx, p.MeetingAndOccurrenceID, p.AttachmentID, itxservice.AttachmentTextWindow{
		Offset: p.Offset,
		Limit:  p.Limit,
	})
	if err != nil {
		return nil, textFetchError(handleError(ctx, err), err)
	}
	return service.ConvertAttachmentTextToGoa(resp), nil
}
