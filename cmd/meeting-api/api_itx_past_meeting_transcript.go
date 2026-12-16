// Copyright The Linux Foundation and each contributor to LFX.
// SPDX-License-Identifier: MIT

package main

import (
	"context"

	"github.com/linuxfoundation/lfx-v2-meeting-service/cmd/meeting-api/service"
	meetingsvc "github.com/linuxfoundation/lfx-v2-meeting-service/gen/meeting_service"
	itxservice "github.com/linuxfoundation/lfx-v2-meeting-service/internal/service/itx"
)

// GetItxPastMeetingTranscript returns one page of the transcript saved with a past
// meeting's recording. Authorization is Heimdall's transcript_viewer check on the past
// meeting (chart ruleset); the service reads the recording record and fetches the
// transcript files.
func (s *MeetingsAPI) GetItxPastMeetingTranscript(ctx context.Context, p *meetingsvc.GetItxPastMeetingTranscriptPayload) (*meetingsvc.PastMeetingTranscript, error) {
	resp, err := s.itxPastMeetingTranscriptService.GetPastMeetingTranscript(ctx, p.PastMeetingID, itxservice.PastMeetingTranscriptWindow{
		Limit:  p.Limit,
		Offset: p.Offset,
	})
	if err != nil {
		return nil, handleError(ctx, err)
	}
	return service.ConvertPastMeetingTranscriptToGoa(resp), nil
}
