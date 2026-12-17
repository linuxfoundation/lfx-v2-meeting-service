// Copyright The Linux Foundation and each contributor to LFX.
// SPDX-License-Identifier: MIT

package eventing

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"testing"

	"github.com/nats-io/nats.go/jetstream"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
	"github.com/vmihailenco/msgpack/v5"

	"github.com/linuxfoundation/lfx-v2-meeting-service/internal/domain/models"
)

// =============================================================================
// recordingTestPublisher — captures recording and transcript publish calls
// =============================================================================

type recordingTestPublisher struct {
	recordingAction string
	recordingData   *models.RecordingEventData
	transcriptData  *models.TranscriptEventData
	indexerDeletes  []string // "subject:id"
}

func (p *recordingTestPublisher) PublishPastMeetingRecordingEvent(_ context.Context, action string, data *models.RecordingEventData) error {
	p.recordingAction = action
	p.recordingData = data
	return nil
}
func (p *recordingTestPublisher) PublishPastMeetingTranscriptEvent(_ context.Context, _ string, data *models.TranscriptEventData) error {
	p.transcriptData = data
	return nil
}
func (p *recordingTestPublisher) PublishMeetingEvent(_ context.Context, _ string, _ *models.MeetingEventData) error {
	return nil
}
func (p *recordingTestPublisher) PublishMeetingHostCredentialsEvent(_ context.Context, _ string, _ *models.MeetingHostCredentialsEventData) error {
	return nil
}
func (p *recordingTestPublisher) PublishRegistrantEvent(_ context.Context, _ string, _ *models.RegistrantEventData) error {
	return nil
}
func (p *recordingTestPublisher) PublishInviteResponseEvent(_ context.Context, _ string, _ *models.InviteResponseEventData) error {
	return nil
}
func (p *recordingTestPublisher) PublishPastMeetingEvent(_ context.Context, _ string, _ *models.PastMeetingEventData) error {
	return nil
}
func (p *recordingTestPublisher) PublishPastMeetingSummaryEvent(_ context.Context, _ string, _ *models.SummaryEventData, _ string) error {
	return nil
}
func (p *recordingTestPublisher) PublishPastMeetingParticipantEvent(_ context.Context, _ string, _ *models.PastMeetingParticipantEventData) error {
	return nil
}
func (p *recordingTestPublisher) PublishMeetingAttachmentEvent(_ context.Context, _ string, _ *models.MeetingAttachmentEventData) error {
	return nil
}
func (p *recordingTestPublisher) PublishPastMeetingAttachmentEvent(_ context.Context, _ string, _ *models.PastMeetingAttachmentEventData) error {
	return nil
}
func (p *recordingTestPublisher) PublishAccessDelete(_ context.Context, _ string, _ []byte) error {
	return nil
}
func (p *recordingTestPublisher) PublishIndexerDelete(_ context.Context, subject string, id string) error {
	p.indexerDeletes = append(p.indexerDeletes, subject+":"+id)
	return nil
}
func (p *recordingTestPublisher) Close() error { return nil }

// =============================================================================
// recordingTestIDMapper — returns a fixed project UID so the handler proceeds
// =============================================================================

type recordingTestIDMapper struct{}

func (recordingTestIDMapper) MapProjectV1ToV2(_ context.Context, _ string) (string, error) {
	return "00000000-0000-0000-0000-000000000001", nil
}
func (recordingTestIDMapper) MapProjectV2ToV1(_ context.Context, _ string) (string, error) {
	return "proj-sfid", nil
}
func (recordingTestIDMapper) MapCommitteeV1ToV2(_ context.Context, _ string) (string, error) {
	return "", nil
}
func (recordingTestIDMapper) MapCommitteeV2ToV1(_ context.Context, _ string) (string, error) {
	return "", nil
}
func (recordingTestIDMapper) MapInviteeIDToParticipantV2(_ context.Context, _ string) (string, error) {
	return "", nil
}
func (recordingTestIDMapper) MapAttendeeIDToParticipantV2(_ context.Context, _ string) (string, error) {
	return "", nil
}
func (recordingTestIDMapper) MapParticipantV2ToInviteeID(_ context.Context, _ string) (string, error) {
	return "", nil
}
func (recordingTestIDMapper) MapParticipantV2ToAttendeeID(_ context.Context, _ string) (string, error) {
	return "", nil
}

// =============================================================================
// helpers
// =============================================================================

// mustMsgpackKV encodes v as msgpack for use in mockKeyValueEntry (parent KV lookups).
func mustMsgpackKV(t *testing.T, v any) []byte {
	t.Helper()
	b, err := msgpack.Marshal(v)
	require.NoError(t, err)
	return b
}

// buildRecordingHandler wires up an EventHandlers with the supplied KVs and publisher.
func buildRecordingHandler(pub *recordingTestPublisher, v1ObjectsKV, v1MappingsKV jetstream.KeyValue) *EventHandlers {
	return &EventHandlers{
		publisher:    pub,
		idMapper:     recordingTestIDMapper{},
		v1ObjectsKV:  v1ObjectsKV,
		v1MappingsKV: v1MappingsKV,
		logger:       slog.New(slog.NewTextHandler(io.Discard, nil)),
	}
}

// =============================================================================
// TestHandlePastMeetingRecordingUpdate_AccessOverride
// =============================================================================

// TestHandlePastMeetingRecordingUpdate_AccessOverride verifies that the recording handler
// always uses the parent past meeting record as the authoritative source for
// recording_access and transcript_access, overriding the stale snapshot on the
// recording KV record.
func TestHandlePastMeetingRecordingUpdate_AccessOverride(t *testing.T) {
	const (
		meetingAndOccID = "99000000001:1700000000"
		projSFID        = "proj-sfid"
		recordingKey    = "itx-zoom-past-meetings-recordings." + meetingAndOccID
		parentKey       = "itx-zoom-past-meetings." + meetingAndOccID
		mappingKey      = "v1_past_meeting_recordings." + meetingAndOccID
	)

	// baseRecordingData returns a minimal valid recording map with the given access fields.
	baseRecordingData := func(recordingAccess, transcriptAccess string) map[string]any {
		return map[string]any{
			"meeting_and_occurrence_id": meetingAndOccID,
			"meeting_id":                "99000000001",
			"occurrence_id":             "1700000000",
			"proj_id":                   projSFID,
			"project_slug":              "test-project",
			"recording_access":          recordingAccess,
			"transcript_access":         transcriptAccess,
			"topic":                     "Test Meeting",
			"recording_files":           []any{},
			"sessions":                  []any{},
		}
	}

	// baseParentData returns a minimal parent past meeting map with the given access fields.
	baseParentData := func(recordingAccess, transcriptAccess string) map[string]any {
		return map[string]any{
			"meeting_and_occurrence_id": meetingAndOccID,
			"proj_id":                   projSFID,
			"project_slug":              "test-project",
			"recording_access":          recordingAccess,
			"transcript_access":         transcriptAccess,
		}
	}

	setupKVs := func(t *testing.T, recordingData, parentData map[string]any) (v1Objects, v1Mappings *mockKeyValue) {
		t.Helper()
		v1Objects = &mockKeyValue{}
		v1Mappings = &mockKeyValue{}

		v1Objects.On("Get", mock.Anything, parentKey).
			Return(mockKeyValueEntry{key: parentKey, value: mustMsgpackKV(t, parentData)}, nil)
		// Committee mapping KV: no committee entry — returns not found, which is fine.
		v1Mappings.On("Get", mock.Anything, mock.MatchedBy(func(k string) bool {
			return k != mappingKey
		})).Return(nil, jetstream.ErrKeyNotFound)
		// Mapping key presence check (created vs updated): return not found → "created"
		v1Mappings.On("Get", mock.Anything, mappingKey).Return(nil, jetstream.ErrKeyNotFound)
		v1Mappings.On("Put", mock.Anything, mappingKey, mock.Anything).Return(uint64(1), nil)

		return v1Objects, v1Mappings
	}

	t.Run("parent public overrides snapshot meeting_hosts on recording", func(t *testing.T) {
		pub := &recordingTestPublisher{}
		recordingMap := baseRecordingData("meeting_hosts", "")
		v1Objects, v1Mappings := setupKVs(t, recordingMap, baseParentData("public", "public"))
		h := buildRecordingHandler(pub, v1Objects, v1Mappings)

		retry := h.handlePastMeetingRecordingUpdate(context.Background(), recordingKey, recordingMap)
		require.False(t, retry)
		require.NotNil(t, pub.recordingData)
		assert.Equal(t, "public", pub.recordingData.RecordingAccess, "parent public must override snapshot meeting_hosts")
	})

	t.Run("parent meeting_hosts overrides snapshot public on recording", func(t *testing.T) {
		pub := &recordingTestPublisher{}
		recordingMap := baseRecordingData("public", "public")
		v1Objects, v1Mappings := setupKVs(t, recordingMap, baseParentData("meeting_hosts", "meeting_hosts"))
		h := buildRecordingHandler(pub, v1Objects, v1Mappings)

		retry := h.handlePastMeetingRecordingUpdate(context.Background(), recordingKey, recordingMap)
		require.False(t, retry)
		require.NotNil(t, pub.recordingData)
		assert.Equal(t, "meeting_hosts", pub.recordingData.RecordingAccess, "parent meeting_hosts must override snapshot public")
	})

	t.Run("parent not found falls back to meeting_hosts (fail-closed)", func(t *testing.T) {
		pub := &recordingTestPublisher{}
		v1Objects := &mockKeyValue{}
		v1Mappings := &mockKeyValue{}
		v1Objects.On("Get", mock.Anything, parentKey).Return(nil, jetstream.ErrKeyNotFound)
		v1Mappings.On("Get", mock.Anything, mock.Anything).Return(nil, jetstream.ErrKeyNotFound)
		v1Mappings.On("Put", mock.Anything, mappingKey, mock.Anything).Return(uint64(1), nil)
		h := buildRecordingHandler(pub, v1Objects, v1Mappings)

		recordingMap := baseRecordingData("public", "public")
		retry := h.handlePastMeetingRecordingUpdate(context.Background(), recordingKey, recordingMap)
		require.False(t, retry)
		require.NotNil(t, pub.recordingData)
		assert.Equal(t, defaultArtifactAccess, pub.recordingData.RecordingAccess, "parent not found must fail closed to meeting_hosts")
	})

	t.Run("parent empty access falls back to meeting_hosts for recording", func(t *testing.T) {
		// When the parent carries no access values, recording_access defaults to "meeting_hosts"
		// (fail-closed). transcript_access is NOT defaulted here because baseRecordingData has
		// no transcript files (TranscriptEnabled == false), so the field stays empty (omitempty).
		pub := &recordingTestPublisher{}
		recordingMap := baseRecordingData("public", "public")
		v1Objects, v1Mappings := setupKVs(t, recordingMap, baseParentData("", ""))
		h := buildRecordingHandler(pub, v1Objects, v1Mappings)

		retry := h.handlePastMeetingRecordingUpdate(context.Background(), recordingKey, recordingMap)
		require.False(t, retry)
		require.NotNil(t, pub.recordingData)
		assert.Equal(t, defaultArtifactAccess, pub.recordingData.RecordingAccess, "empty parent recording_access must fall back to meeting_hosts")
		assert.Empty(t, pub.recordingData.TranscriptAccess, "no transcript files: transcript_access must stay empty (omitempty), not defaulted to meeting_hosts")
	})

	t.Run("recordingData.TranscriptAccess is set from parent when transcript files exist", func(t *testing.T) {
		// When a TRANSCRIPT file is present (TranscriptEnabled == true), the recording document's
		// embedded transcript_access must come from the parent, not the stale snapshot.
		pub := &recordingTestPublisher{}
		recordingMapWithTranscript := baseRecordingData("meeting_hosts", "public") // snapshot: transcript public
		recordingMapWithTranscript["recording_files"] = []any{
			map[string]any{"file_type": "TRANSCRIPT"},
		}
		v1Objects, v1Mappings := setupKVs(t, recordingMapWithTranscript, baseParentData("meeting_hosts", "meeting_hosts"))
		h := buildRecordingHandler(pub, v1Objects, v1Mappings)

		retry := h.handlePastMeetingRecordingUpdate(context.Background(), recordingKey, recordingMapWithTranscript)
		require.False(t, retry)
		require.NotNil(t, pub.recordingData)
		assert.Equal(t, "meeting_hosts", pub.recordingData.TranscriptAccess,
			"recording doc TranscriptAccess must use parent value, not stale snapshot")
		// With a transcript file, a separate transcript document is published.
		require.NotNil(t, pub.transcriptData, "transcript file present means transcript document is published")
		assert.Equal(t, "meeting_hosts", pub.transcriptData.TranscriptAccess,
			"transcript doc TranscriptAccess must also use parent value")
	})
}

// TestHandlePastMeetingRecordingUpdate_ParentVisibility verifies that the recording and
// transcript documents carry the parent past meeting's visibility, not the snapshot on the
// recording record, since the index treats an artifact as public only when its past meeting is.
func TestHandlePastMeetingRecordingUpdate_ParentVisibility(t *testing.T) {
	const meetingAndOccID = "99000000002:1700000000"

	run := func(t *testing.T, snapshotVisibility string, parent map[string]any) *recordingTestPublisher {
		t.Helper()
		recordingKey := "itx-zoom-past-meetings-recordings." + meetingAndOccID
		parentKey := "itx-zoom-past-meetings." + meetingAndOccID

		v1Objects := &mockKeyValue{}
		if parent == nil {
			v1Objects.On("Get", mock.Anything, parentKey).Return(nil, jetstream.ErrKeyNotFound)
		} else {
			v1Objects.On("Get", mock.Anything, parentKey).Return(mockKeyValueEntry{key: parentKey, value: mustMsgpackKV(t, parent)}, nil)
		}
		v1Mappings := &mockKeyValue{}
		v1Mappings.On("Get", mock.Anything, mock.Anything).Return(nil, jetstream.ErrKeyNotFound)
		v1Mappings.On("Put", mock.Anything, "v1_past_meeting_recordings."+meetingAndOccID, mock.Anything).Return(uint64(1), nil)

		pub := &recordingTestPublisher{}
		h := buildRecordingHandler(pub, v1Objects, v1Mappings)
		require.False(t, h.handlePastMeetingRecordingUpdate(context.Background(), recordingKey, map[string]any{
			"meeting_and_occurrence_id": meetingAndOccID,
			"proj_id":                   "proj-sfid",
			"visibility":                snapshotVisibility,
			"recording_files": []any{
				map[string]any{"file_type": "MP4"},
				map[string]any{"file_type": "TRANSCRIPT"},
			},
		}))
		require.NotNil(t, pub.recordingData)
		require.NotNil(t, pub.transcriptData)
		return pub
	}

	t.Run("a private past meeting overrides a public snapshot", func(t *testing.T) {
		pub := run(t, "public", map[string]any{
			"meeting_and_occurrence_id": meetingAndOccID,
			"proj_id":                   "proj-sfid",
			"visibility":                "private",
			"recording_access":          "public",
			"transcript_access":         "public",
		})
		assert.Equal(t, "private", pub.recordingData.Visibility)
		assert.Equal(t, "private", pub.transcriptData.Visibility)
	})

	t.Run("a public past meeting overrides a private snapshot", func(t *testing.T) {
		pub := run(t, "private", map[string]any{
			"meeting_and_occurrence_id": meetingAndOccID,
			"proj_id":                   "proj-sfid",
			"visibility":                "public",
			"recording_access":          "public",
			"transcript_access":         "public",
		})
		assert.Equal(t, "public", pub.recordingData.Visibility)
		assert.Equal(t, "public", pub.transcriptData.Visibility)
	})

	t.Run("a missing past meeting leaves no visibility", func(t *testing.T) {
		pub := run(t, "public", nil)
		assert.Empty(t, pub.recordingData.Visibility)
		assert.Empty(t, pub.transcriptData.Visibility)
	})

	t.Run("a soft-deleted public past meeting leaves no visibility", func(t *testing.T) {
		pub := run(t, "public", map[string]any{
			"meeting_and_occurrence_id": meetingAndOccID,
			"proj_id":                   "proj-sfid",
			"visibility":                "public",
			"recording_access":          "public",
			"transcript_access":         "public",
			"_sdc_deleted_at":           "2026-01-02T00:00:00Z",
		})
		assert.Empty(t, pub.recordingData.Visibility)
		assert.Empty(t, pub.transcriptData.Visibility)
	})
}

// TestConvertMapToRecordingData_LeavesOutChatFiles verifies that the saved chat file of a
// recording reaches neither the recording nor the transcript document, so its links are not
// indexed; the chat route is the only path that serves it.
func TestConvertMapToRecordingData_LeavesOutChatFiles(t *testing.T) {
	const chatURL = "https://zoom.example.com/rec/download/chat-file"
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))

	recording, transcript, err := convertMapToRecordingData(context.Background(), map[string]any{
		"meeting_and_occurrence_id": "99000000003:1700000000",
		"proj_id":                   "proj-sfid",
		"recording_files": []any{
			map[string]any{"id": "f-1", "file_type": "MP4", "play_url": "https://zoom.example.com/rec/play/video"},
			map[string]any{"id": "f-2", "file_type": "CHAT", "download_url": chatURL, "play_url": chatURL},
			map[string]any{"id": "f-3", "file_type": "TRANSCRIPT", "download_url": "https://zoom.example.com/rec/download/vtt"},
		},
	}, recordingTestIDMapper{}, logger)
	require.NoError(t, err)
	require.NotNil(t, recording)
	require.NotNil(t, transcript)

	require.Len(t, recording.RecordingFiles, 1)
	assert.Equal(t, "MP4", recording.RecordingFiles[0].FileType)
	require.Len(t, transcript.RecordingFiles, 1)
	assert.Equal(t, "TRANSCRIPT", transcript.RecordingFiles[0].FileType)

	for name, doc := range map[string]any{"recording": recording, "transcript": transcript} {
		b, err := json.Marshal(doc)
		require.NoError(t, err)
		assert.NotContains(t, string(b), chatURL, "%s document must not carry the chat file link", name)
		assert.NotContains(t, string(b), `"CHAT"`, "%s document must not list the chat file", name)
	}
}

// publishRecordingUpdate runs the recording handler on data, the recording record of the past meeting, whose parent
// past meeting lets the transcript be public to meeting hosts, and returns what it published. previouslyIndexed is
// whether the recording was indexed before (the mapping exists).
func publishRecordingUpdate(t *testing.T, meetingAndOccID string, previouslyIndexed bool, data map[string]any) *recordingTestPublisher {
	t.Helper()
	recordingKey := "itx-zoom-past-meetings-recordings." + meetingAndOccID
	parentKey := "itx-zoom-past-meetings." + meetingAndOccID
	mappingKey := "v1_past_meeting_recordings." + meetingAndOccID

	v1Objects := &mockKeyValue{}
	v1Objects.On("Get", mock.Anything, parentKey).Return(mockKeyValueEntry{key: parentKey, value: mustMsgpackKV(t, map[string]any{
		"meeting_and_occurrence_id": meetingAndOccID,
		"proj_id":                   "proj-sfid",
		"transcript_access":         "meeting_hosts",
	})}, nil)
	v1Mappings := &mockKeyValue{}
	if previouslyIndexed {
		v1Mappings.On("Get", mock.Anything, mappingKey).Return(mockKeyValueEntry{key: mappingKey, value: []byte("1")}, nil)
	}
	v1Mappings.On("Get", mock.Anything, mock.Anything).Return(nil, jetstream.ErrKeyNotFound)
	v1Mappings.On("Put", mock.Anything, mappingKey, mock.Anything).Return(uint64(1), nil)

	pub := &recordingTestPublisher{}
	h := buildRecordingHandler(pub, v1Objects, v1Mappings)
	require.False(t, h.handlePastMeetingRecordingUpdate(context.Background(), recordingKey, data))
	return pub
}

// TestHandlePastMeetingRecordingUpdate_StaleTranscriptDelete verifies that a recording update
// with no transcript files deletes the transcript document, so a transcript indexed as public
// cannot outlive its files and keep that flag.
func TestHandlePastMeetingRecordingUpdate_StaleTranscriptDelete(t *testing.T) {
	const (
		meetingAndOccID  = "99000000002-1700000000000"
		transcriptDelete = "lfx.index.v1_past_meeting_transcript:" + meetingAndOccID
	)

	recordingMap := func(fileTypes ...string) map[string]any {
		files := []any{}
		for _, ft := range fileTypes {
			files = append(files, map[string]any{"file_type": ft})
		}
		return map[string]any{
			"meeting_and_occurrence_id": meetingAndOccID,
			"proj_id":                   "proj-sfid",
			"recording_files":           files,
		}
	}

	run := func(t *testing.T, previouslyIndexed bool, data map[string]any) *recordingTestPublisher {
		t.Helper()
		return publishRecordingUpdate(t, meetingAndOccID, previouslyIndexed, data)
	}

	t.Run("recording without transcript files deletes the transcript document", func(t *testing.T) {
		pub := run(t, true, recordingMap("MP4"))
		assert.Nil(t, pub.transcriptData)
		assert.Equal(t, []string{transcriptDelete}, pub.indexerDeletes)
	})

	t.Run("recording without transcript files deletes the transcript document even without a mapping", func(t *testing.T) {
		pub := run(t, false, recordingMap("MP4"))
		assert.Equal(t, []string{transcriptDelete}, pub.indexerDeletes)
	})

	t.Run("recording with transcript files publishes the transcript and sends no delete", func(t *testing.T) {
		pub := run(t, true, recordingMap("MP4", "TRANSCRIPT"))
		require.NotNil(t, pub.transcriptData)
		assert.Empty(t, pub.indexerDeletes)
	})
}

// TestHandlePastMeetingRecordingUpdate_Tombstones verifies that a recording or transcript a user deleted stays indexed
// as a tombstone with when and by whom it was deleted, and with none of its files or share URLs.
func TestHandlePastMeetingRecordingUpdate_Tombstones(t *testing.T) {
	const meetingAndOccID = "99000000003-1700000000000"
	deletedBy := map[string]any{"id": "user-1", "username": "alice", "name": "Alice Example", "email": "alice@example.com"}

	recordingMap := func(extra map[string]any, fileTypes ...string) map[string]any {
		files := []any{}
		for _, ft := range fileTypes {
			files = append(files, map[string]any{"file_type": ft})
		}
		data := map[string]any{
			"meeting_and_occurrence_id": meetingAndOccID,
			"proj_id":                   "proj-sfid",
			"recording_files":           files,
			"sessions":                  []any{map[string]any{"uuid": "session-1", "share_url": ""}},
		}
		for k, v := range extra {
			data[k] = v
		}
		return data
	}

	t.Run("a deleted recording is indexed with deleted_at and deleted_by and no files or share URLs", func(t *testing.T) {
		pub := publishRecordingUpdate(t, meetingAndOccID, true, recordingMap(map[string]any{
			"recording_deleted_at": "2026-12-07T10:00:00Z",
			"recording_deleted_by": deletedBy,
			"sessions":             []any{map[string]any{"uuid": "session-1", "share_url": "https://zoom.example/rec/share/abc"}},
		}, "MP4"))

		require.NotNil(t, pub.recordingData)
		require.NotNil(t, pub.recordingData.DeletedAt)
		assert.Equal(t, "2026-12-07T10:00:00Z", pub.recordingData.DeletedAt.UTC().Format("2006-01-02T15:04:05Z"))
		require.NotNil(t, pub.recordingData.DeletedBy)
		assert.Equal(t, "user-1", pub.recordingData.DeletedBy.UserID, "ITX stores the user ID as id")
		assert.Equal(t, "alice", pub.recordingData.DeletedBy.Username)
		assert.Empty(t, pub.recordingData.DeletedBy.Email, "the deleter's email is not indexed")
		assert.Empty(t, pub.recordingData.RecordingFiles)
		for _, session := range pub.recordingData.Sessions {
			assert.Empty(t, session.ShareURL)
		}
	})

	t.Run("a deleted recording's share URLs are not indexed on a surviving transcript document", func(t *testing.T) {
		pub := publishRecordingUpdate(t, meetingAndOccID, true, recordingMap(map[string]any{
			"recording_deleted_at": "2026-12-07T10:00:00Z",
			"sessions":             []any{map[string]any{"uuid": "session-1", "share_url": "https://zoom.example/rec/share/abc"}},
		}, "TRANSCRIPT"))

		require.NotNil(t, pub.transcriptData, "the transcript is still indexed")
		require.NotEmpty(t, pub.transcriptData.Sessions)
		for _, session := range pub.transcriptData.Sessions {
			assert.Empty(t, session.ShareURL, "the deleted recording's share URL must not reach the transcript document")
		}
		for _, session := range pub.recordingData.Sessions {
			assert.Empty(t, session.ShareURL)
		}
	})

	t.Run("a deleted transcript is indexed as a tombstone instead of being removed", func(t *testing.T) {
		pub := publishRecordingUpdate(t, meetingAndOccID, true, recordingMap(map[string]any{
			"transcript_deleted_at": "2026-12-07T11:00:00Z",
			"transcript_deleted_by": map[string]any{"user_id": "user-2", "username": "bob"},
		}, "MP4", "TRANSCRIPT"))

		require.NotNil(t, pub.transcriptData, "the tombstone is published, so the transcript does not silently vanish")
		assert.Empty(t, pub.indexerDeletes, "the transcript document is not deleted")
		require.NotNil(t, pub.transcriptData.DeletedAt)
		require.NotNil(t, pub.transcriptData.DeletedBy)
		assert.Equal(t, "user-2", pub.transcriptData.DeletedBy.UserID, "a user_id key is read as it is")
		assert.Equal(t, "meeting_hosts", pub.transcriptData.TranscriptAccess, "the tombstone keeps the parent's access")
		assert.Empty(t, pub.transcriptData.RecordingFiles)
		assert.Nil(t, pub.recordingData.DeletedAt, "deleting the transcript does not mark the recording deleted")
	})

	t.Run("a deleted transcript with no transcript files left is still indexed as a tombstone", func(t *testing.T) {
		// This is the state ITX leaves after a transcript delete: the transcript files are gone from the record.
		pub := publishRecordingUpdate(t, meetingAndOccID, true, recordingMap(map[string]any{
			"transcript_deleted_at": "2026-12-07T11:00:00Z",
			"transcript_deleted_by": map[string]any{"user_id": "user-2", "username": "bob"},
		}, "MP4"))

		require.NotNil(t, pub.transcriptData, "the tombstone is published even though no transcript file is left")
		assert.Empty(t, pub.indexerDeletes, "no indexer delete is sent for the transcript")
		require.NotNil(t, pub.transcriptData.DeletedAt)
		assert.Equal(t, "meeting_hosts", pub.transcriptData.TranscriptAccess, "the tombstone keeps the parent's access")
		assert.Empty(t, pub.transcriptData.RecordingFiles)
		assert.False(t, pub.recordingData.TranscriptEnabled, "the recording no longer advertises a transcript")
	})

	t.Run("a deleted_at that does not parse still marks the artifact deleted", func(t *testing.T) {
		pub := publishRecordingUpdate(t, meetingAndOccID, true, recordingMap(map[string]any{
			"recording_deleted_at": "not a time",
			"modified_at":          "2026-12-07T12:00:00Z",
		}))

		require.NotNil(t, pub.recordingData.DeletedAt)
		assert.Equal(t, pub.recordingData.UpdatedAt, *pub.recordingData.DeletedAt, "falls back to the last modification")
		assert.Nil(t, pub.recordingData.DeletedBy)
	})

	t.Run("a recording nobody deleted has no tombstone fields", func(t *testing.T) {
		pub := publishRecordingUpdate(t, meetingAndOccID, true, recordingMap(nil, "MP4", "TRANSCRIPT"))

		assert.Nil(t, pub.recordingData.DeletedAt)
		assert.Nil(t, pub.recordingData.DeletedBy)
		require.NotNil(t, pub.transcriptData)
		assert.Nil(t, pub.transcriptData.DeletedAt)
	})
}
