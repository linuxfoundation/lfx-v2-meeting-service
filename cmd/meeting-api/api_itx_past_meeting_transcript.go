// Copyright The Linux Foundation and each contributor to LFX.
// SPDX-License-Identifier: MIT

package main

import (
	"context"
	"math"

	"github.com/linuxfoundation/lfx-v2-meeting-service/cmd/meeting-api/service"
	meetingsvc "github.com/linuxfoundation/lfx-v2-meeting-service/gen/meeting_service"
	"github.com/linuxfoundation/lfx-v2-meeting-service/internal/domain"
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
		return nil, textFetchError(handleError(ctx, err), err)
	}
	return service.ConvertPastMeetingTranscriptToGoa(resp), nil
}

// textFetchError gives the 429 and 503 of a route that fetches a file to read as
// text their Retry-After, from the wait the domain error sets (none when waiting
// does not help), and the 503 its own type, which carries that header.
func textFetchError(goaErr, domainErr error) error {
	var retryAfter *int
	if wait, ok := domain.RetryAfterOf(domainErr); ok {
		seconds := int(math.Ceil(wait.Seconds()))
		retryAfter = &seconds
	}
	switch e := goaErr.(type) {
	case *meetingsvc.TooManyRequestsError:
		e.RetryAfter = retryAfter
	case *meetingsvc.ServiceUnavailableError:
		return &meetingsvc.TextFetchUnavailableError{Code: e.Code, Message: e.Message, RetryAfter: retryAfter}
	}
	return goaErr
}
