// Copyright The Linux Foundation and each contributor to LFX.
// SPDX-License-Identifier: MIT

package service

import (
	meetingservice "github.com/linuxfoundation/lfx-v2-meeting-service/gen/meeting_service"
	"github.com/linuxfoundation/lfx-v2-meeting-service/pkg/models/itx"
)

// ConvertPastMeetingTranscriptToGoa converts the service's transcript page to the Goa
// type. Per the contract (docs/api-contracts/itx-past-meeting-transcript-api.md) the
// session timestamps are omitted when the recording record carried no parsable value,
// next_offset is omitted at the end of the transcript, and speakers, sessions and
// turns are always present: empty arrays, never null.
func ConvertPastMeetingTranscriptToGoa(resp *itx.PastMeetingTranscriptResponse) *meetingservice.PastMeetingTranscript {
	out := &meetingservice.PastMeetingTranscript{
		MeetingAndOccurrenceID: resp.MeetingAndOccurrenceID,
		TotalTurns:             resp.TotalTurns,
		Offset:                 resp.Offset,
		NextOffset:             resp.NextOffset,
		Truncated:              resp.Truncated,
		Speakers:               make([]string, 0, len(resp.Speakers)),
		Sessions:               make([]*meetingservice.PastMeetingTranscriptSession, 0, len(resp.Sessions)),
		Turns:                  make([]*meetingservice.PastMeetingTranscriptTurn, 0, len(resp.Turns)),
	}
	out.Speakers = append(out.Speakers, resp.Speakers...)
	for _, s := range resp.Sessions {
		out.Sessions = append(out.Sessions, &meetingservice.PastMeetingTranscriptSession{
			RecordingStart: rfc3339PtrOmitZero(s.RecordingStart),
			RecordingEnd:   rfc3339PtrOmitZero(s.RecordingEnd),
			TurnCount:      s.TurnCount,
		})
	}
	for _, t := range resp.Turns {
		out.Turns = append(out.Turns, &meetingservice.PastMeetingTranscriptTurn{
			Session: t.Session,
			Offset:  t.Offset,
			Speaker: t.Speaker,
			Text:    t.Text,
		})
	}
	return out
}
