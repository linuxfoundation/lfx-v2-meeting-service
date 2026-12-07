// Copyright The Linux Foundation and each contributor to LFX.
// SPDX-License-Identifier: MIT

package service

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"strings"
	"unicode/utf8"

	meetingservice "github.com/linuxfoundation/lfx-v2-meeting-service/gen/meeting_service"
	"github.com/linuxfoundation/lfx-v2-meeting-service/internal/domain"
	"github.com/linuxfoundation/lfx-v2-meeting-service/internal/domain/models"
	"github.com/linuxfoundation/lfx-v2-meeting-service/pkg/models/itx"
	"github.com/linuxfoundation/lfx-v2-meeting-service/pkg/utils"
)

// ConvertCreateITXMeetingPayloadToDomain converts Goa payload to ITX meeting request
func ConvertCreateITXMeetingPayloadToDomain(p *meetingservice.CreateItxMeetingPayload) *models.CreateITXMeetingRequest {
	req := &models.CreateITXMeetingRequest{
		ProjectUID:               p.ProjectUID,
		Title:                    p.Title,
		StartTime:                p.StartTime,
		Duration:                 p.Duration,
		Timezone:                 p.Timezone,
		Visibility:               itx.MeetingVisibility(p.Visibility),
		Description:              utils.StringValue(p.Description),
		Restricted:               utils.BoolValue(p.Restricted),
		MeetingType:              itx.MeetingType(utils.StringValue(p.MeetingType)),
		EarlyJoinTimeMinutes:     utils.IntValue(p.EarlyJoinTimeMinutes),
		RecordingEnabled:         utils.BoolValue(p.RecordingEnabled),
		TranscriptEnabled:        utils.BoolValue(p.TranscriptEnabled),
		YoutubeUploadEnabled:     utils.BoolValue(p.YoutubeUploadEnabled),
		AISummaryEnabled:         utils.BoolValue(p.AiSummaryEnabled),
		RequireAISummaryApproval: utils.BoolValue(p.RequireAiSummaryApproval),
		ArtifactVisibility:       itx.ArtifactAccess(utils.StringValue(p.ArtifactVisibility)),
		AutoEmailReminderEnabled: p.AutoEmailReminderEnabled,
		AutoEmailReminderTime:    utils.IntValue(p.AutoEmailReminderTime),
		ShowMeetingAttendees:     p.ShowMeetingAttendees,
		Owner:                    convertGoaITXUserToITX(p.Owner),
	}

	// Convert committees
	if len(p.Committees) > 0 {
		req.Committees = make([]models.Committee, len(p.Committees))
		for i, c := range p.Committees {
			if c != nil {
				req.Committees[i] = models.Committee{
					UID:                   utils.StringValue(c.UID),
					AllowedVotingStatuses: utils.CastSlice[itx.CommitteeFilter](c.AllowedVotingStatuses),
				}
			}
		}
	}

	// Convert recurrence if present
	if p.Recurrence != nil {
		req.Recurrence = &models.ITXRecurrence{
			Type:           itx.RecurrenceType(utils.IntValue(p.Recurrence.Type)),
			RepeatInterval: utils.IntValue(p.Recurrence.RepeatInterval),
			WeeklyDays:     utils.StringValue(p.Recurrence.WeeklyDays),
			MonthlyDay:     utils.IntValue(p.Recurrence.MonthlyDay),
			MonthlyWeek:    utils.IntValue(p.Recurrence.MonthlyWeek),
			MonthlyWeekDay: utils.IntValue(p.Recurrence.MonthlyWeekDay),
			EndTimes:       utils.IntValue(p.Recurrence.EndTimes),
			EndDateTime:    utils.StringValue(p.Recurrence.EndDateTime),
		}
	}

	return req
}

// ConvertITXMeetingResponseToGoa converts ITX response to Goa response
func ConvertITXMeetingResponseToGoa(resp *itx.ZoomMeetingResponse) *meetingservice.ITXZoomMeetingResponse {
	goaResp := &meetingservice.ITXZoomMeetingResponse{
		// Request fields echoed back
		ProjectUID:                         &resp.Project,
		Title:                              &resp.Topic,
		StartTime:                          &resp.StartTime,
		Duration:                           &resp.Duration,
		Timezone:                           &resp.Timezone,
		Visibility:                         (*string)(&resp.Visibility),
		Description:                        utils.StringPtrOmitEmpty(resp.Agenda),
		Restricted:                         utils.BoolPtrOmitFalse(resp.Restricted),
		MeetingType:                        utils.StringPtrOmitEmpty(string(resp.MeetingType)),
		EarlyJoinTimeMinutes:               utils.IntPtrOmitZero(resp.EarlyJoinTime),
		RecordingEnabled:                   &resp.RecordingEnabled,
		TranscriptEnabled:                  &resp.TranscriptEnabled,
		YoutubeUploadEnabled:               &resp.YoutubeUploadEnabled,
		AiSummaryEnabled:                   &resp.ZoomAIEnabled,
		RequireAiSummaryApproval:           utils.BoolPtrOmitFalse(resp.RequireAISummaryApproval),
		ArtifactVisibility:                 utils.StringPtrOmitEmpty(string(utils.Coalesce(resp.RecordingAccess, resp.TranscriptAccess, resp.AISummaryAccess))),
		AutoEmailReminderEnabled:           utils.BoolPtrOmitFalse(resp.AutoEmailReminderEnabled),
		AutoEmailReminderTime:              utils.IntPtrOmitZero(resp.AutoEmailReminderTime),
		ShowMeetingAttendees:               utils.BoolPtrOmitFalse(resp.ShowMeetingAttendees),
		IsInviteResponsesEnabled:           utils.BoolPtrOmitFalse(resp.IsInviteResponsesEnabled),
		ResponseCountYes:                   utils.IntPtrOmitZero(resp.ResponseCountYes),
		ResponseCountMaybe:                 utils.IntPtrOmitZero(resp.ResponseCountMaybe),
		ResponseCountNo:                    utils.IntPtrOmitZero(resp.ResponseCountNo),
		LastBulkRegistrantJobStatus:        utils.StringPtrOmitEmpty(resp.LastBulkRegistrantJobStatus),
		LastBulkRegistrantsJobWarningCount: utils.IntPtrOmitZero(resp.LastBulkRegistrantsJobWarningCount),
		EmailDeliveryErrorCount:            utils.IntPtrOmitZero(resp.EmailDeliveryErrorCount),

		LastMailingListMembersSyncJobStatus:       utils.StringPtrOmitEmpty(resp.LastMailingListMembersSyncJobStatus),
		LastMailingListMembersSyncJobFailedCount:  utils.IntPtrOmitZero(resp.LastMailingListMembersSyncJobFailedCount),
		LastMailingListMembersSyncJobWarningCount: utils.IntPtrOmitZero(resp.LastMailingListMembersSyncJobWarningCount),

		Owner: convertITXWireUserToGoa(resp.Owner),

		// Read-only response fields
		NextOccurrenceStartTime: utils.StringPtrOmitEmpty(resp.NextOccurrenceStartTime),
		ID:                      &resp.ID,
		Passcode:                &resp.Passcode,
		Password:                &resp.Password,
		PublicLink:              &resp.PublicLink,
		CreatedAt:               &resp.CreatedAt,
		ModifiedAt:              &resp.ModifiedAt,
		RegistrantCount:         utils.IntPtrOmitZero(resp.RegistrantCount),
	}

	// Convert committees
	if len(resp.Committees) > 0 {
		goaResp.Committees = make([]*meetingservice.Committee, len(resp.Committees))
		for i := range resp.Committees {
			id := resp.Committees[i].ID
			goaResp.Committees[i] = &meetingservice.Committee{
				UID:                   &id,
				AllowedVotingStatuses: filterVotingStatuses(resp.Committees[i].Filters),
			}
		}
	}

	// Convert recurrence if present
	if resp.Recurrence != nil {
		goaResp.Recurrence = &meetingservice.Recurrence{
			Type:           utils.IntPtrOmitZero(int(resp.Recurrence.Type)),
			RepeatInterval: utils.IntPtrOmitZero(resp.Recurrence.RepeatInterval),
			WeeklyDays:     utils.StringPtrOmitEmpty(resp.Recurrence.WeeklyDays),
			MonthlyDay:     utils.IntPtrOmitZero(resp.Recurrence.MonthlyDay),
			MonthlyWeek:    utils.IntPtrOmitZero(resp.Recurrence.MonthlyWeek),
			MonthlyWeekDay: utils.IntPtrOmitZero(resp.Recurrence.MonthlyWeekDay),
			EndTimes:       utils.IntPtrOmitZero(resp.Recurrence.EndTimes),
			EndDateTime:    utils.StringPtrOmitEmpty(resp.Recurrence.EndDateTime),
		}
	}

	// Convert occurrences
	if len(resp.Occurrences) > 0 {
		goaResp.Occurrences = make([]*meetingservice.ITXOccurrence, len(resp.Occurrences))
		for i := range resp.Occurrences {
			occurrenceID := resp.Occurrences[i].OccurrenceID
			startTime := resp.Occurrences[i].StartTime
			duration := resp.Occurrences[i].Duration
			status := string(resp.Occurrences[i].Status)
			goaResp.Occurrences[i] = &meetingservice.ITXOccurrence{
				OccurrenceID:    &occurrenceID,
				StartTime:       &startTime,
				Duration:        &duration,
				Status:          &status,
				RegistrantCount: utils.IntPtrOmitZero(resp.Occurrences[i].RegistrantCount),
				Title:           utils.StringPtrOmitEmpty(resp.Occurrences[i].Topic),
				Description:     utils.StringPtrOmitEmpty(resp.Occurrences[i].Agenda),
				Overridden:      convertITXOccurrenceOverrideInfo(resp.Occurrences[i].Overridden),
			}
		}
	}

	return goaResp
}

// convertITXOccurrenceOverrideInfo converts ITX's override info onto the Goa response type, or
// nil when the occurrence carries none (the common case -- most occurrences are never moved).
func convertITXOccurrenceOverrideInfo(info *itx.OccurrenceOverrideInfo) *meetingservice.ITXOccurrenceOverrideInfo {
	if info == nil {
		return nil
	}
	originalOccurrenceID := info.OriginalOccurrenceID
	originalStartTime := info.OriginalStartTime
	return &meetingservice.ITXOccurrenceOverrideInfo{
		OriginalOccurrenceID: &originalOccurrenceID,
		OriginalStartTime:    &originalStartTime,
	}
}

// ConvertGetJoinLinkPayloadToITX converts Goa payload to ITX join link request
func ConvertGetJoinLinkPayloadToITX(p *meetingservice.GetItxJoinLinkPayload) *itx.GetJoinLinkRequest {
	req := &itx.GetJoinLinkRequest{
		MeetingID: p.MeetingID,
	}

	if p.UseEmail != nil {
		req.UseEmail = *p.UseEmail
	}
	if p.UserID != nil {
		req.UserID = *p.UserID
	}
	if p.Name != nil {
		req.Name = *p.Name
	}
	if p.Email != nil {
		req.Email = *p.Email
	}
	if p.Register != nil {
		req.Register = *p.Register
	}

	return req
}

// ConvertITXJoinLinkResponseToGoa converts ITX join link response to Goa response
func ConvertITXJoinLinkResponseToGoa(resp *itx.ZoomMeetingJoinLink) *meetingservice.ITXZoomMeetingJoinLink {
	return &meetingservice.ITXZoomMeetingJoinLink{
		Link: resp.Link,
	}
}

// ConvertUpdateOccurrencePayloadToITX converts Goa payload to ITX update occurrence request
func ConvertUpdateOccurrencePayloadToITX(p *meetingservice.UpdateItxOccurrencePayload) *itx.UpdateOccurrenceRequest {
	req := &itx.UpdateOccurrenceRequest{IfMatch: utils.StringValue(p.IfMatch)}

	if p.StartTime != nil {
		req.StartTime = *p.StartTime
	}
	if p.Duration != nil {
		req.Duration = *p.Duration
	}
	if p.Topic != nil {
		req.Topic = *p.Topic
	}
	if p.Agenda != nil {
		req.Agenda = *p.Agenda
	}
	if p.Recurrence != nil {
		req.Recurrence = &itx.Recurrence{
			Type:           itx.RecurrenceType(utils.IntValue(p.Recurrence.Type)),
			RepeatInterval: utils.IntValue(p.Recurrence.RepeatInterval),
			WeeklyDays:     utils.StringValue(p.Recurrence.WeeklyDays),
			MonthlyDay:     utils.IntValue(p.Recurrence.MonthlyDay),
			MonthlyWeek:    utils.IntValue(p.Recurrence.MonthlyWeek),
			MonthlyWeekDay: utils.IntValue(p.Recurrence.MonthlyWeekDay),
			EndTimes:       utils.IntValue(p.Recurrence.EndTimes),
			EndDateTime:    utils.StringValue(p.Recurrence.EndDateTime),
		}
	}

	return req
}

// ConvertSubmitITXMeetingResponsePayloadToITX converts Goa payload to ITX meeting response request
func ConvertSubmitITXMeetingResponsePayloadToITX(p *meetingservice.SubmitItxMeetingResponsePayload) *itx.MeetingResponseRequest {
	return &itx.MeetingResponseRequest{
		Response:     p.Response,
		Scope:        p.Scope,
		RegistrantID: p.RegistrantID,
	}
}

// ConvertITXMeetingResponseResultToGoa converts an ITX meeting response result to a Goa response
func ConvertITXMeetingResponseResultToGoa(r *itx.MeetingResponseResult) *meetingservice.ITXMeetingResponseResult {
	return &meetingservice.ITXMeetingResponseResult{
		ID:           r.ID,
		MeetingID:    r.MeetingID,
		RegistrantID: r.RegistrantID,
		Username:     utils.StringPtrOmitEmpty(r.Username),
		Email:        utils.StringPtrOmitEmpty(r.Email),
		Response:     r.Response,
		Scope:        r.Scope,
		OccurrenceID: utils.StringPtrOmitEmpty(r.OccurrenceID),
		CreatedAt:    utils.StringPtrOmitEmpty(r.CreatedAt),
		UpdatedAt:    utils.StringPtrOmitEmpty(r.UpdatedAt),
	}
}

// convertGoaITXUserToITX converts an optional Goa ITXUser to the ITX wire user model.
// Returns nil when the field was not provided so downstream callers can distinguish
// "omitted" from "set".
func convertGoaITXUserToITX(u *meetingservice.ITXUser) *itx.User {
	if u == nil {
		return nil
	}
	return &itx.User{
		Username:       utils.StringValue(u.Username),
		Name:           utils.StringValue(u.Name),
		Email:          utils.StringValue(u.Email),
		ProfilePicture: utils.StringValue(u.ProfilePicture),
	}
}

// convertITXWireUserToGoa converts an optional ITX wire user to a Goa ITXUser.
// (convertITXUserToGoa in itx_attachment_converters.go covers the itx.CreatedUpdatedBy shape.)
func convertITXWireUserToGoa(u *itx.User) *meetingservice.ITXUser {
	if u == nil {
		return nil
	}
	return &meetingservice.ITXUser{
		Username:       utils.StringPtrOmitEmpty(u.Username),
		Name:           utils.StringPtrOmitEmpty(u.Name),
		Email:          utils.StringPtrOmitEmpty(u.Email),
		ProfilePicture: utils.StringPtrOmitEmpty(u.ProfilePicture),
	}
}

// filterVotingStatuses converts ITX committee filters to API enum values, dropping any
// unrecognized values that ITX may return to avoid violating the OpenAPI contract.
func filterVotingStatuses(filters []itx.CommitteeFilter) []meetingservice.AllowedVotingStatus {
	known := map[itx.CommitteeFilter]struct{}{
		itx.CommitteeFilterVotingRep:    {},
		itx.CommitteeFilterAltVotingRep: {},
		itx.CommitteeFilterObserver:     {},
		itx.CommitteeFilterEmeritus:     {},
		itx.CommitteeFilterNone:         {},
	}
	result := make([]meetingservice.AllowedVotingStatus, 0, len(filters))
	for _, f := range filters {
		if _, ok := known[f]; ok {
			result = append(result, meetingservice.AllowedVotingStatus(f))
		}
	}
	return result
}

// MaxOccurrenceCancelNoteLength mirrors the ITX limit on the note sent with an occurrence cancellation.
const MaxOccurrenceCancelNoteLength = 4000

// maxDeleteOccurrenceBodyBytes bounds the hand-read delete body: a maximal note of 4-byte runes,
// JSON-escaped, fits well inside it.
const maxDeleteOccurrenceBodyBytes = 64 << 10

// deleteOccurrenceBody is the optional JSON body accepted by delete-itx-occurrence.
type deleteOccurrenceBody struct {
	Note *string `json:"note"`
}

// ParseDeleteITXOccurrenceBody reads the optional {"note": "..."} body of an occurrence delete.
// A missing or blank body is valid and yields an empty request; the note is trimmed.
func ParseDeleteITXOccurrenceBody(body io.Reader) (*itx.DeleteOccurrenceRequest, error) {
	req := &itx.DeleteOccurrenceRequest{}
	if body == nil {
		return req, nil
	}

	raw, err := io.ReadAll(io.LimitReader(body, maxDeleteOccurrenceBodyBytes+1))
	if err != nil {
		return nil, domain.NewValidationError("failed to read request body", err)
	}
	if len(raw) > maxDeleteOccurrenceBodyBytes {
		return nil, domain.NewValidationError("request body too large")
	}
	if len(bytes.TrimSpace(raw)) == 0 {
		return req, nil
	}

	var parsed deleteOccurrenceBody
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return nil, domain.NewValidationError("request body must be a JSON object with an optional string note", err)
	}
	if parsed.Note == nil {
		return req, nil
	}

	note := strings.TrimSpace(*parsed.Note)
	if utf8.RuneCountInString(note) > MaxOccurrenceCancelNoteLength {
		return nil, domain.NewValidationError(fmt.Sprintf("note cannot exceed %d characters", MaxOccurrenceCancelNoteLength))
	}
	req.Note = note
	return req, nil
}

// ParseDeleteITXMeetingBody reads the optional {"note": "..."} body of a meeting delete,
// with the same rules as ParseDeleteITXOccurrenceBody.
func ParseDeleteITXMeetingBody(body io.Reader) (*itx.DeleteMeetingRequest, error) {
	occ, err := ParseDeleteITXOccurrenceBody(body)
	if err != nil {
		return nil, err
	}
	return &itx.DeleteMeetingRequest{Note: occ.Note}, nil
}
