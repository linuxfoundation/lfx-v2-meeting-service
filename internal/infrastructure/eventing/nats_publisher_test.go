// Copyright The Linux Foundation and each contributor to LFX.
// SPDX-License-Identifier: MIT

package eventing

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/linuxfoundation/lfx-v2-meeting-service/internal/domain/models"
)

func TestPastMeetingSummaryIndexingConfig(t *testing.T) {
	const (
		summaryID       = "00000000-0000-0000-0000-000000000001"
		meetingAndOccID = "12345678901-1700000000000"
	)

	tests := []struct {
		name             string
		requiresApproval bool
		approved         bool
		visibility       string
		summaryAccess    string
		wantPublic       bool
		wantAccess       string
		wantHistory      string
	}{
		{
			name:             "awaiting approval with public access is approver-only",
			requiresApproval: true,
			visibility:       "public",
			summaryAccess:    "public",
			wantPublic:       false,
			wantAccess:       "summary_approver",
			wantHistory:      "summary_approver",
		},
		{
			name:             "awaiting approval with participant access is approver-only",
			requiresApproval: true,
			visibility:       "public",
			summaryAccess:    "meeting_participants",
			wantPublic:       false,
			wantAccess:       "summary_approver",
			wantHistory:      "summary_approver",
		},
		{
			name:             "awaiting approval with no access value is approver-only",
			requiresApproval: true,
			visibility:       "public",
			summaryAccess:    "",
			wantPublic:       false,
			wantAccess:       "summary_approver",
			wantHistory:      "summary_approver",
		},
		{
			name:             "approved with public access is public",
			requiresApproval: true,
			approved:         true,
			visibility:       "public",
			summaryAccess:    "public",
			wantPublic:       true,
			wantAccess:       "ai_summary_viewer",
			wantHistory:      "auditor",
		},
		{
			name:             "approved with host access uses ai_summary_viewer",
			requiresApproval: true,
			approved:         true,
			visibility:       "public",
			summaryAccess:    "meeting_hosts",
			wantPublic:       false,
			wantAccess:       "ai_summary_viewer",
			wantHistory:      "auditor",
		},
		{
			name:          "approval not required with public access is public",
			visibility:    "public",
			summaryAccess: "public",
			wantPublic:    true,
			wantAccess:    "ai_summary_viewer",
			wantHistory:   "auditor",
		},
		{
			name:          "approval not required with host access uses ai_summary_viewer",
			visibility:    "public",
			summaryAccess: "meeting_hosts",
			wantPublic:    false,
			wantAccess:    "ai_summary_viewer",
			wantHistory:   "auditor",
		},
		{
			name:          "approval not required with no access value is not public",
			visibility:    "public",
			summaryAccess: "",
			wantPublic:    false,
			wantAccess:    "ai_summary_viewer",
			wantHistory:   "auditor",
		},
		{
			name:          "approved with public access on a private past meeting is not public",
			approved:      true,
			visibility:    "private",
			summaryAccess: "public",
			wantPublic:    false,
			wantAccess:    "ai_summary_viewer",
			wantHistory:   "auditor",
		},
		{
			name:          "public access with no past meeting visibility is not public",
			summaryAccess: "public",
			wantPublic:    false,
			wantAccess:    "ai_summary_viewer",
			wantHistory:   "auditor",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			summary := &models.SummaryEventData{
				ID:                     summaryID,
				MeetingAndOccurrenceID: meetingAndOccID,
				MeetingID:              "12345678901",
				RequiresApproval:       tt.requiresApproval,
				Approved:               tt.approved,
				Visibility:             tt.visibility,
			}

			cfg := PastMeetingSummaryIndexingConfig(summary, tt.summaryAccess)

			require.NotNil(t, cfg)
			require.NotNil(t, cfg.Public)
			assert.Equal(t, tt.wantPublic, *cfg.Public)
			assert.Equal(t, summaryID, cfg.ObjectID)
			assert.Equal(t, "v1_past_meeting:"+meetingAndOccID, cfg.AccessCheckObject)
			assert.Equal(t, tt.wantAccess, cfg.AccessCheckRelation)
			assert.Equal(t, "v1_past_meeting:"+meetingAndOccID, cfg.HistoryCheckObject)
			assert.Equal(t, tt.wantHistory, cfg.HistoryCheckRelation)
			assert.Equal(t, summary.Tags(), cfg.Tags)
			assert.Equal(t, summary.ParentRefs(), cfg.ParentRefs)
		})
	}
}

func TestPastMeetingSummaryIndexerMessage(t *testing.T) {
	const meetingAndOccID = "12345678901-1700000000000"

	tests := []struct {
		name        string
		approved    bool
		wantAccess  string
		wantHistory string
		wantPublic  bool
	}{
		{
			name:        "summary awaiting approval is indexed for summary approvers only",
			approved:    false,
			wantAccess:  "summary_approver",
			wantHistory: "summary_approver",
			wantPublic:  false,
		},
		{
			name:        "approved summary is indexed for ai summary viewers",
			approved:    true,
			wantAccess:  "ai_summary_viewer",
			wantHistory: "auditor",
			wantPublic:  true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			summary := &models.SummaryEventData{
				ID:                     "00000000-0000-0000-0000-000000000001",
				MeetingAndOccurrenceID: meetingAndOccID,
				MeetingID:              "12345678901",
				RequiresApproval:       true,
				Approved:               tt.approved,
				Visibility:             "public",
			}

			msg := pastMeetingSummaryIndexerMessage("updated", summary, "public")

			assert.Equal(t, "updated", string(msg.Action))
			assert.Equal(t, summary, msg.Data)
			assert.Equal(t, summary.Tags(), msg.Tags)
			require.NotNil(t, msg.IndexingConfig)
			require.NotNil(t, msg.IndexingConfig.Public)
			assert.Equal(t, tt.wantPublic, *msg.IndexingConfig.Public)
			assert.Equal(t, "v1_past_meeting:"+meetingAndOccID, msg.IndexingConfig.AccessCheckObject)
			assert.Equal(t, tt.wantAccess, msg.IndexingConfig.AccessCheckRelation)
			assert.Equal(t, tt.wantHistory, msg.IndexingConfig.HistoryCheckRelation)
		})
	}
}

func TestPastMeetingArtifactIsPublic(t *testing.T) {
	tests := []struct {
		name       string
		visibility string
		access     string
		want       bool
	}{
		{name: "public access on a public past meeting is public", visibility: "public", access: "public", want: true},
		{name: "public access on a private past meeting is not public", visibility: "private", access: "public", want: false},
		{name: "public access with no past meeting visibility is not public", visibility: "", access: "public", want: false},
		{name: "participant access on a public past meeting is not public", visibility: "public", access: "meeting_participants", want: false},
		{name: "host access on a public past meeting is not public", visibility: "public", access: "meeting_hosts", want: false},
		{name: "no access value on a public past meeting is not public", visibility: "public", access: "", want: false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.Equal(t, tt.want, pastMeetingArtifactIsPublic(tt.visibility, tt.access))
		})
	}
}

// TestPastMeetingRecordingAndTranscriptIndexerMessage verifies that the recording and transcript
// envelopes mark the document public only when the past meeting is public and the artifact's
// access is "public", so a public artifact of a private meeting is never served without the
// access check.
func TestPastMeetingRecordingAndTranscriptIndexerMessage(t *testing.T) {
	const meetingAndOccID = "12345678901-1700000000000"

	tests := []struct {
		name       string
		visibility string
		access     string
		wantPublic bool
	}{
		{name: "public access on a public past meeting", visibility: "public", access: "public", wantPublic: true},
		{name: "public access on a private past meeting", visibility: "private", access: "public", wantPublic: false},
		{name: "public access with no past meeting visibility", visibility: "", access: "public", wantPublic: false},
		{name: "host access on a public past meeting", visibility: "public", access: "meeting_hosts", wantPublic: false},
	}

	for _, tt := range tests {
		t.Run("recording: "+tt.name, func(t *testing.T) {
			recording := &models.RecordingEventData{
				ID:                     meetingAndOccID,
				MeetingAndOccurrenceID: meetingAndOccID,
				Visibility:             tt.visibility,
				RecordingAccess:        tt.access,
			}

			msg := pastMeetingRecordingIndexerMessage("updated", recording)

			assert.Equal(t, "updated", string(msg.Action))
			assert.Equal(t, recording, msg.Data)
			require.NotNil(t, msg.IndexingConfig)
			require.NotNil(t, msg.IndexingConfig.Public)
			assert.Equal(t, tt.wantPublic, *msg.IndexingConfig.Public)
			assert.Equal(t, "v1_past_meeting:"+meetingAndOccID, msg.IndexingConfig.AccessCheckObject)
			assert.Equal(t, "recording_viewer", msg.IndexingConfig.AccessCheckRelation)
			assert.Equal(t, "auditor", msg.IndexingConfig.HistoryCheckRelation)
		})

		t.Run("transcript: "+tt.name, func(t *testing.T) {
			transcript := &models.TranscriptEventData{
				ID:                     meetingAndOccID,
				MeetingAndOccurrenceID: meetingAndOccID,
				Visibility:             tt.visibility,
				TranscriptAccess:       tt.access,
			}

			msg := pastMeetingTranscriptIndexerMessage("updated", transcript)

			assert.Equal(t, "updated", string(msg.Action))
			assert.Equal(t, transcript, msg.Data)
			require.NotNil(t, msg.IndexingConfig)
			require.NotNil(t, msg.IndexingConfig.Public)
			assert.Equal(t, tt.wantPublic, *msg.IndexingConfig.Public)
			assert.Equal(t, "v1_past_meeting:"+meetingAndOccID, msg.IndexingConfig.AccessCheckObject)
			assert.Equal(t, "transcript_viewer", msg.IndexingConfig.AccessCheckRelation)
			assert.Equal(t, "auditor", msg.IndexingConfig.HistoryCheckRelation)
		})
	}
}
