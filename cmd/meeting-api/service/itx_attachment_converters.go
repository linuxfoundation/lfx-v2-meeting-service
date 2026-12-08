// Copyright The Linux Foundation and each contributor to LFX.
// SPDX-License-Identifier: MIT

package service

import (
	meetingservice "github.com/linuxfoundation/lfx-v2-meeting-service/gen/meeting_service"
	"github.com/linuxfoundation/lfx-v2-meeting-service/pkg/models/itx"
	"github.com/linuxfoundation/lfx-v2-meeting-service/pkg/utils"
)

// ============================================================================
// Meeting Attachment Converters
// ============================================================================
//
// Note: created_by / updated_by are stamped by the attachment services (see
// internal/service/itx/{meeting,past_meeting}_attachment_service.go), not here.
// That keeps the enrichment path (JWT principal → UserMetadataReader → full
// profile) in the same place across all ITX endpoints; converters just shape
// the payload.

// ConvertGoaToITXCreateMeetingAttachment converts Goa payload to ITX request
func ConvertGoaToITXCreateMeetingAttachment(payload *meetingservice.CreateItxMeetingAttachmentPayload) *itx.CreateMeetingAttachmentRequest {
	req := &itx.CreateMeetingAttachmentRequest{
		OccurrenceID: utils.StringValue(payload.OccurrenceID),
		Type:         payload.Type,
		Category:     payload.Category,
		Name:         payload.Name,
	}

	if payload.Link != nil {
		req.Link = *payload.Link
	}

	if payload.Description != nil {
		req.Description = *payload.Description
	}

	return req
}

// ConvertGoaToITXUpdateMeetingAttachment converts Goa payload to ITX request
func ConvertGoaToITXUpdateMeetingAttachment(payload *meetingservice.UpdateItxMeetingAttachmentPayload) *itx.UpdateMeetingAttachmentRequest {
	// ITX replaces the occurrence scope on every update, so an absent occurrence_id is passed through
	// as empty and makes the attachment apply to all occurrences.
	req := &itx.UpdateMeetingAttachmentRequest{
		OccurrenceID: utils.StringValue(payload.OccurrenceID),
		Type:         payload.Type,
		Category:     payload.Category,
		Name:         payload.Name,
	}

	if payload.Link != nil {
		req.Link = *payload.Link
	}

	if payload.Description != nil {
		req.Description = *payload.Description
	}

	return req
}

// ConvertGoaToITXCreateMeetingAttachmentPresign converts Goa payload to ITX request
func ConvertGoaToITXCreateMeetingAttachmentPresign(payload *meetingservice.CreateItxMeetingAttachmentPresignPayload) *itx.CreateAttachmentPresignRequest {
	req := &itx.CreateAttachmentPresignRequest{
		OccurrenceID: utils.StringValue(payload.OccurrenceID),
		Name:         payload.Name,
		FileSize:     payload.FileSize,
		FileType:     payload.FileType,
	}

	if payload.Description != nil {
		req.Description = *payload.Description
	}

	if payload.Category != nil {
		req.Category = *payload.Category
	}

	return req
}

// ConvertITXMeetingAttachmentsToGoa converts a list of ITX attachments to Goa types. A nil or empty list
// becomes an empty (non-nil) slice so the response is a JSON array rather than null.
func ConvertITXMeetingAttachmentsToGoa(resp []itx.MeetingAttachment) []*meetingservice.ITXMeetingAttachmentListItem {
	result := make([]*meetingservice.ITXMeetingAttachmentListItem, 0, len(resp))
	for i := range resp {
		// The list item has exactly the fields of a single attachment (see
		// ITXMeetingAttachmentListItem in the design), so the types convert directly.
		item := meetingservice.ITXMeetingAttachmentListItem(*ConvertITXMeetingAttachmentToGoa(&resp[i]))
		result = append(result, &item)
	}
	return result
}

// ConvertITXMeetingAttachmentToGoa converts ITX response to Goa type
func ConvertITXMeetingAttachmentToGoa(resp *itx.MeetingAttachment) *meetingservice.ITXMeetingAttachment {
	result := &meetingservice.ITXMeetingAttachment{
		UID:              resp.ID,
		MeetingID:        resp.MeetingID,
		OccurrenceID:     utils.StringPtrOmitEmpty(resp.OccurrenceID),
		Type:             resp.Type,
		Source:           utils.StringPtrOmitEmpty(resp.Source),
		Category:         resp.Category,
		Name:             resp.Name,
		FileUploaded:     utils.BoolPtrOmitFalse(resp.FileUploaded),
		Link:             utils.StringPtrOmitEmpty(resp.Link),
		Description:      utils.StringPtrOmitEmpty(resp.Description),
		FileName:         utils.StringPtrOmitEmpty(resp.FileName),
		FileSize:         utils.Int64PtrOmitZero(resp.FileSize),
		FileURL:          utils.StringPtrOmitEmpty(resp.FileURL),
		FileUploadStatus: utils.StringPtrOmitEmpty(resp.FileUploadStatus),
		FileContentType:  utils.StringPtrOmitEmpty(resp.FileContentType),
		CreatedAt:        utils.StringPtrOmitEmpty(resp.CreatedAt),
		UpdatedAt:        utils.StringPtrOmitEmpty(resp.UpdatedAt),
		FileUploadedAt:   utils.StringPtrOmitEmpty(resp.FileUploadedAt),
	}

	if resp.CreatedBy != nil {
		result.CreatedBy = convertITXUserToGoa(resp.CreatedBy)
	}

	if resp.UpdatedBy != nil {
		result.UpdatedBy = convertITXUserToGoa(resp.UpdatedBy)
	}

	if resp.FileUploadedBy != nil {
		result.FileUploadedBy = convertITXUserToGoa(resp.FileUploadedBy)
	}

	return result
}

// ConvertITXMeetingAttachmentPresignToGoa converts ITX presign response to Goa type
func ConvertITXMeetingAttachmentPresignToGoa(resp *itx.MeetingAttachmentPresignResponse) *meetingservice.ITXMeetingAttachmentPresignResponse {
	result := &meetingservice.ITXMeetingAttachmentPresignResponse{
		UID:              resp.ID,
		MeetingID:        resp.MeetingID,
		OccurrenceID:     utils.StringPtrOmitEmpty(resp.OccurrenceID),
		FileURL:          resp.FileURL, // Required field
		Type:             utils.StringPtrOmitEmpty(resp.Type),
		Category:         utils.StringPtrOmitEmpty(resp.Category),
		Name:             utils.StringPtrOmitEmpty(resp.Name),
		Description:      utils.StringPtrOmitEmpty(resp.Description),
		FileName:         utils.StringPtrOmitEmpty(resp.FileName),
		FileSize:         utils.Int64PtrOmitZero(resp.FileSize),
		FileUploadStatus: utils.StringPtrOmitEmpty(resp.FileUploadStatus),
		FileContentType:  utils.StringPtrOmitEmpty(resp.FileContentType),
		CreatedAt:        utils.StringPtrOmitEmpty(resp.CreatedAt),
		UpdatedAt:        utils.StringPtrOmitEmpty(resp.UpdatedAt),
	}

	if resp.CreatedBy != nil {
		result.CreatedBy = convertITXUserToGoa(resp.CreatedBy)
	}

	if resp.UpdatedBy != nil {
		result.UpdatedBy = convertITXUserToGoa(resp.UpdatedBy)
	}

	return result
}

// ============================================================================
// Past Meeting Attachment Converters
// ============================================================================

// ConvertGoaToITXCreatePastMeetingAttachment converts Goa payload to ITX request
func ConvertGoaToITXCreatePastMeetingAttachment(payload *meetingservice.CreateItxPastMeetingAttachmentPayload) *itx.CreatePastMeetingAttachmentRequest {
	req := &itx.CreatePastMeetingAttachmentRequest{
		Type:     payload.Type,
		Category: payload.Category,
		Name:     payload.Name,
	}

	if payload.Link != nil {
		req.Link = *payload.Link
	}

	if payload.Description != nil {
		req.Description = *payload.Description
	}

	return req
}

// ConvertGoaToITXUpdatePastMeetingAttachment converts Goa payload to ITX request
func ConvertGoaToITXUpdatePastMeetingAttachment(payload *meetingservice.UpdateItxPastMeetingAttachmentPayload) *itx.UpdatePastMeetingAttachmentRequest {
	req := &itx.UpdatePastMeetingAttachmentRequest{
		Type:     payload.Type,
		Category: payload.Category,
		Name:     payload.Name,
	}

	if payload.Link != nil {
		req.Link = *payload.Link
	}

	if payload.Description != nil {
		req.Description = *payload.Description
	}

	return req
}

// ConvertGoaToITXCreatePastMeetingAttachmentPresign converts Goa payload to ITX request
func ConvertGoaToITXCreatePastMeetingAttachmentPresign(payload *meetingservice.CreateItxPastMeetingAttachmentPresignPayload) *itx.CreateAttachmentPresignRequest {
	req := &itx.CreateAttachmentPresignRequest{
		Name:     payload.Name,
		FileSize: payload.FileSize,
		FileType: payload.FileType,
	}

	if payload.Description != nil {
		req.Description = *payload.Description
	}

	if payload.Category != nil {
		req.Category = *payload.Category
	}

	return req
}

// ConvertITXPastMeetingAttachmentToGoa converts ITX response to Goa type
func ConvertITXPastMeetingAttachmentToGoa(resp *itx.PastMeetingAttachment) *meetingservice.ITXPastMeetingAttachment {
	result := &meetingservice.ITXPastMeetingAttachment{
		UID:                    resp.ID,
		MeetingAndOccurrenceID: resp.MeetingAndOccurrenceID,
		MeetingID:              resp.MeetingID,
		Type:                   resp.Type,
		Source:                 utils.StringPtrOmitEmpty(resp.Source),
		Category:               resp.Category,
		Name:                   resp.Name,
		FileUploaded:           utils.BoolPtrOmitFalse(resp.FileUploaded),
		Link:                   utils.StringPtrOmitEmpty(resp.Link),
		Description:            utils.StringPtrOmitEmpty(resp.Description),
		FileName:               utils.StringPtrOmitEmpty(resp.FileName),
		FileSize:               utils.Int64PtrOmitZero(resp.FileSize),
		FileURL:                utils.StringPtrOmitEmpty(resp.FileURL),
		FileUploadStatus:       utils.StringPtrOmitEmpty(resp.FileUploadStatus),
		FileContentType:        utils.StringPtrOmitEmpty(resp.FileContentType),
		CreatedAt:              utils.StringPtrOmitEmpty(resp.CreatedAt),
		UpdatedAt:              utils.StringPtrOmitEmpty(resp.UpdatedAt),
		FileUploadedAt:         utils.StringPtrOmitEmpty(resp.FileUploadedAt),
	}

	if resp.CreatedBy != nil {
		result.CreatedBy = convertITXUserToGoa(resp.CreatedBy)
	}

	if resp.UpdatedBy != nil {
		result.UpdatedBy = convertITXUserToGoa(resp.UpdatedBy)
	}

	if resp.FileUploadedBy != nil {
		result.FileUploadedBy = convertITXUserToGoa(resp.FileUploadedBy)
	}

	return result
}

// ConvertITXPastMeetingAttachmentPresignToGoa converts ITX presign response to Goa type
func ConvertITXPastMeetingAttachmentPresignToGoa(resp *itx.PastMeetingAttachmentPresignResponse) *meetingservice.ITXPastMeetingAttachmentPresignResponse {
	result := &meetingservice.ITXPastMeetingAttachmentPresignResponse{
		UID:                    resp.ID,
		MeetingAndOccurrenceID: resp.MeetingAndOccurrenceID,
		FileURL:                resp.FileURL, // Required field
		MeetingID:              utils.StringPtrOmitEmpty(resp.MeetingID),
		Type:                   utils.StringPtrOmitEmpty(resp.Type),
		Category:               utils.StringPtrOmitEmpty(resp.Category),
		Name:                   utils.StringPtrOmitEmpty(resp.Name),
		Description:            utils.StringPtrOmitEmpty(resp.Description),
		FileName:               utils.StringPtrOmitEmpty(resp.FileName),
		FileSize:               utils.Int64PtrOmitZero(resp.FileSize),
		FileUploadStatus:       utils.StringPtrOmitEmpty(resp.FileUploadStatus),
		FileContentType:        utils.StringPtrOmitEmpty(resp.FileContentType),
		CreatedAt:              utils.StringPtrOmitEmpty(resp.CreatedAt),
		UpdatedAt:              utils.StringPtrOmitEmpty(resp.UpdatedAt),
	}

	if resp.CreatedBy != nil {
		result.CreatedBy = convertITXUserToGoa(resp.CreatedBy)
	}

	if resp.UpdatedBy != nil {
		result.UpdatedBy = convertITXUserToGoa(resp.UpdatedBy)
	}

	return result
}

// ConvertITXAttachmentDownloadToGoa converts ITX download response to Goa type
func ConvertITXAttachmentDownloadToGoa(resp *itx.AttachmentDownloadResponse) *meetingservice.ITXAttachmentDownloadResponse {
	return &meetingservice.ITXAttachmentDownloadResponse{
		DownloadURL: resp.DownloadURL,
	}
}

// ============================================================================
// Helper Functions
// ============================================================================

// convertITXUserToGoa converts ITX user info to Goa type
func convertITXUserToGoa(user *itx.CreatedUpdatedBy) *meetingservice.ITXUser {
	if user == nil {
		return nil
	}
	result := &meetingservice.ITXUser{}

	if user.Username != "" {
		username := user.Username
		result.Username = &username
	}

	if user.Email != "" {
		email := user.Email
		result.Email = &email
	}

	if user.Name != "" {
		name := user.Name
		result.Name = &name
	}

	return result
}
