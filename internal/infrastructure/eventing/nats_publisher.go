// Copyright The Linux Foundation and each contributor to LFX.
// SPDX-License-Identifier: MIT

package eventing

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"

	"github.com/nats-io/nats.go"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/trace"

	fgaconstants "github.com/linuxfoundation/lfx-v2-fga-sync/pkg/constants"
	fgatypes "github.com/linuxfoundation/lfx-v2-fga-sync/pkg/types"
	indexerConstants "github.com/linuxfoundation/lfx-v2-indexer-service/pkg/constants"
	indexerTypes "github.com/linuxfoundation/lfx-v2-indexer-service/pkg/types"

	"github.com/linuxfoundation/lfx-v2-meeting-service/internal/domain"
	"github.com/linuxfoundation/lfx-v2-meeting-service/internal/domain/models"
)

// MessageAction represents the type of action performed on an object
type MessageAction string

// objectType constants for v1 indexer access-check strings.
// These were removed from lfx-v2-indexer-service v0.4.25, so we define them locally.
const (
	objectTypeV1Meeting     = "v1_meeting"
	objectTypeV1PastMeeting = "v1_past_meeting"
)

const (
	ActionCreated MessageAction = "created"
	ActionUpdated MessageAction = "updated"
	ActionDeleted MessageAction = "deleted"

	authorizationHeaderValue = "Bearer lfx-v2-meeting-service"

	// NATS subjects for indexer messages.
	IndexV1MeetingSubject                = "lfx.index.v1_meeting"
	IndexV1MeetingRegistrantSubject      = "lfx.index.v1_meeting_registrant"
	IndexV1MeetingRSVPSubject            = "lfx.index.v1_meeting_rsvp"
	IndexV1PastMeetingSubject            = "lfx.index.v1_past_meeting"
	IndexV1PastMeetingParticipantSubject = "lfx.index.v1_past_meeting_participant"
	IndexV1PastMeetingRecordingSubject   = "lfx.index.v1_past_meeting_recording"
	IndexV1PastMeetingTranscriptSubject  = "lfx.index.v1_past_meeting_transcript"
	IndexV1PastMeetingSummarySubject     = "lfx.index.v1_past_meeting_summary"
	IndexV1MeetingAttachmentSubject      = "lfx.index.v1_meeting_attachment"
	IndexV1PastMeetingAttachmentSubject  = "lfx.index.v1_past_meeting_attachment"
	IndexV1MeetingHostCredentialsSubject = "lfx.index.v1_meeting_host_credentials"
)

// IndexerMessage is the structure for indexer messages
type IndexerMessage struct {
	Action  MessageAction     `json:"action"`
	Headers map[string]string `json:"headers"`
	Data    interface{}       `json:"data"`
	Tags    []string          `json:"tags"`
}

// NATSPublisher implements the EventPublisher interface using core NATS pub/sub
type NATSPublisher struct {
	nc     *nats.Conn
	logger *slog.Logger
}

// NewNATSPublisher creates a new NATS event publisher
func NewNATSPublisher(nc *nats.Conn, logger *slog.Logger) (*NATSPublisher, error) {
	return &NATSPublisher{
		nc:     nc,
		logger: logger,
	}, nil
}

// PublishMeetingEvent publishes a meeting event to indexer and FGA-sync services
func (p *NATSPublisher) PublishMeetingEvent(ctx context.Context, action string, meeting *models.MeetingEventData) error {
	p.logger.InfoContext(ctx, "publishing meeting event", "action", action, "meeting_id", meeting.ID)

	tags := meeting.Tags()
	isPublic := meeting.Visibility == "public"
	indexerMsg := indexerTypes.IndexerMessageEnvelope{
		Action:  indexerConstants.MessageAction(action),
		Headers: map[string]string{"authorization": authorizationHeaderValue},
		Data:    meeting,
		Tags:    tags,
		IndexingConfig: &indexerTypes.IndexingConfig{
			ObjectID:             meeting.ID,
			Public:               &isPublic,
			AccessCheckObject:    objectTypeV1Meeting + ":" + meeting.ID,
			AccessCheckRelation:  "viewer",
			HistoryCheckObject:   objectTypeV1Meeting + ":" + meeting.ID,
			HistoryCheckRelation: "auditor",
			ParentRefs:           meeting.ParentRefs(),
			Tags:                 tags,
			SortName:             meeting.SortName(),
			NameAndAliases:       meeting.NameAndAliases(),
			Fulltext:             meeting.FullText(),
		},
	}

	if err := p.publish(ctx, IndexV1MeetingSubject, indexerMsg); err != nil {
		return fmt.Errorf("failed to publish meeting to indexer: %w", err)
	}

	// Publish access control message using generic FGA format
	relations := map[string][]string{}
	references := map[string][]string{}

	if meeting.ProjectUID != "" {
		references["project"] = []string{meeting.ProjectUID}
	}

	if len(meeting.Committees) > 0 {
		committeeUIDs := make([]string, 0, len(meeting.Committees))
		for _, committee := range meeting.Committees {
			if committee.UID != "" {
				committeeUIDs = append(committeeUIDs, committee.UID)
			}
		}
		if len(committeeUIDs) > 0 {
			references["committee"] = committeeUIDs
		}
	}

	accessMsg := fgatypes.GenericFGAMessage{
		ObjectType: "v1_meeting",
		Operation:  "update_access",
		Data: fgatypes.GenericAccessData{
			UID:              meeting.ID,
			Public:           isPublic,
			Relations:        relations,
			References:       references,
			ExcludeRelations: []string{"participant", "host"},
		},
	}

	if err := p.publish(ctx, fgaconstants.GenericUpdateAccessSubject, accessMsg); err != nil {
		return fmt.Errorf("failed to publish meeting access control: %w", err)
	}

	return nil
}

// PublishMeetingHostCredentialsEvent publishes a meeting_host_credentials event to the indexer.
// The credentials object is a permissioned sub-document keyed by meeting ID — only organizers
// (as enforced by FGA) can retrieve it from the indexer.
func (p *NATSPublisher) PublishMeetingHostCredentialsEvent(ctx context.Context, action string, credentials *models.MeetingHostCredentialsEventData) error {
	p.logger.InfoContext(ctx, "publishing meeting host credentials event", "action", action, "meeting_id", credentials.MeetingID)

	publicFalse := false
	tags := credentials.Tags()
	indexerMsg := indexerTypes.IndexerMessageEnvelope{
		Action:  indexerConstants.MessageAction(action),
		Headers: map[string]string{"authorization": authorizationHeaderValue},
		Data:    credentials,
		Tags:    tags,
		IndexingConfig: &indexerTypes.IndexingConfig{
			ObjectID:             credentials.MeetingID,
			Public:               &publicFalse,
			AccessCheckObject:    objectTypeV1Meeting + ":" + credentials.MeetingID,
			AccessCheckRelation:  "host",
			HistoryCheckObject:   objectTypeV1Meeting + ":" + credentials.MeetingID,
			HistoryCheckRelation: "auditor",
			ParentRefs:           credentials.ParentRefs(),
			Tags:                 tags,
			SortName:             credentials.SortName(),
			NameAndAliases:       credentials.NameAndAliases(),
			Fulltext:             credentials.FullText(),
		},
	}

	if err := p.publish(ctx, IndexV1MeetingHostCredentialsSubject, indexerMsg); err != nil {
		return fmt.Errorf("failed to publish meeting host credentials to indexer: %w", err)
	}

	return nil
}

// PublishRegistrantEvent publishes a registrant event to indexer and FGA-sync services
func (p *NATSPublisher) PublishRegistrantEvent(ctx context.Context, action string, registrant *models.RegistrantEventData) error {
	p.logger.InfoContext(ctx, "publishing registrant event", "action", action, "registrant_uid", registrant.UID)

	indexerMsg := registrantIndexerMessage(action, registrant)

	if err := p.publish(ctx, IndexV1MeetingRegistrantSubject, indexerMsg); err != nil {
		return fmt.Errorf("failed to publish registrant to indexer: %w", err)
	}

	// If registrant has username (authenticated user), publish access control.
	// fga-sync sets either "host" or "participant" exclusively — access as a participant
	// is granted transitively via the schema (participant: [user] or host).
	if registrant.Username != "" {
		relation := "participant"
		mutuallyExclusive := "host"
		if registrant.Host {
			relation = "host"
			mutuallyExclusive = "participant"
		}

		memberMsg := fgatypes.GenericFGAMessage{
			ObjectType: "v1_meeting",
			Operation:  "member_put",
			Data: fgatypes.GenericMemberData{
				UID:                   registrant.MeetingID,
				Username:              registrant.Username,
				Relations:             []string{relation},
				MutuallyExclusiveWith: []string{mutuallyExclusive},
			},
		}

		if err := p.publish(ctx, fgaconstants.GenericMemberPutSubject, memberMsg); err != nil {
			return fmt.Errorf("failed to publish registrant access control: %w", err)
		}
	}

	return nil
}

// registrantIndexerMessage builds the indexer envelope that PublishRegistrantEvent
// sends for a meeting registrant.
//
// A registrant document carries the registrant's personal data (email, name,
// organization, job title, username, invite delivery diagnostics), so it is
// access-checked with v1_meeting#auditor — the relation the HTTP API requires to
// read a single registrant (GET /itx/meetings/{id}/registrants/{rid}) — and not
// viewer, which every registrant holds on the meeting.
func registrantIndexerMessage(action string, registrant *models.RegistrantEventData) indexerTypes.IndexerMessageEnvelope {
	tags := registrant.Tags()
	publicFalse := false
	return indexerTypes.IndexerMessageEnvelope{
		Action:  indexerConstants.MessageAction(action),
		Headers: map[string]string{"authorization": authorizationHeaderValue},
		Data:    registrant,
		Tags:    tags,
		IndexingConfig: &indexerTypes.IndexingConfig{
			ObjectID:             registrant.UID,
			Public:               &publicFalse,
			AccessCheckObject:    objectTypeV1Meeting + ":" + registrant.MeetingID,
			AccessCheckRelation:  "auditor",
			HistoryCheckObject:   objectTypeV1Meeting + ":" + registrant.MeetingID,
			HistoryCheckRelation: "auditor",
			ParentRefs:           registrant.ParentRefs(),
			Tags:                 tags,
			SortName:             registrant.SortName(),
			NameAndAliases:       registrant.NameAndAliases(),
			Fulltext:             registrant.FullText(),
		},
	}
}

// PublishInviteResponseEvent publishes an invite response (RSVP) event to indexer service
func (p *NATSPublisher) PublishInviteResponseEvent(ctx context.Context, action string, response *models.InviteResponseEventData) error {
	p.logger.InfoContext(ctx, "publishing invite response event", "action", action, "response_id", response.ID)

	indexerMsg := inviteResponseIndexerMessage(action, response)

	if err := p.publish(ctx, IndexV1MeetingRSVPSubject, indexerMsg); err != nil {
		return fmt.Errorf("failed to publish invite response to indexer: %w", err)
	}

	return nil
}

// inviteResponseIndexerMessage builds the indexer envelope that
// PublishInviteResponseEvent sends for an RSVP. An RSVP carries the same
// registrant personal data as the registrant document plus the registrant's
// answer, so it uses the same v1_meeting#auditor access check.
func inviteResponseIndexerMessage(action string, response *models.InviteResponseEventData) indexerTypes.IndexerMessageEnvelope {
	tags := response.Tags()
	publicFalse := false
	return indexerTypes.IndexerMessageEnvelope{
		Action:  indexerConstants.MessageAction(action),
		Headers: map[string]string{"authorization": authorizationHeaderValue},
		Data:    response,
		Tags:    tags,
		IndexingConfig: &indexerTypes.IndexingConfig{
			ObjectID:             response.ID,
			Public:               &publicFalse,
			AccessCheckObject:    objectTypeV1Meeting + ":" + response.MeetingID,
			AccessCheckRelation:  "auditor",
			HistoryCheckObject:   objectTypeV1Meeting + ":" + response.MeetingID,
			HistoryCheckRelation: "auditor",
			ParentRefs:           response.ParentRefs(),
			Tags:                 tags,
			SortName:             response.SortName(),
			NameAndAliases:       response.NameAndAliases(),
			Fulltext:             response.FullText(),
		},
	}
}

// PublishPastMeetingEvent publishes a past meeting event to indexer and FGA-sync services
func (p *NATSPublisher) PublishPastMeetingEvent(ctx context.Context, action string, meeting *models.PastMeetingEventData) error {
	if meeting.MeetingAndOccurrenceID == "" {
		return domain.NewValidationError("meeting_and_occurrence_id is required for publishing messages about the past meeting")
	}

	p.logger.InfoContext(ctx, "publishing past meeting event", "action", action, "past_meeting_id", meeting.MeetingAndOccurrenceID)

	tags := meeting.Tags()
	isPublic := meeting.Visibility == "public"
	indexerMsg := indexerTypes.IndexerMessageEnvelope{
		Action:  indexerConstants.MessageAction(action),
		Headers: map[string]string{"authorization": authorizationHeaderValue},
		Data:    meeting,
		Tags:    tags,
		IndexingConfig: &indexerTypes.IndexingConfig{
			ObjectID:             meeting.MeetingAndOccurrenceID,
			Public:               &isPublic,
			AccessCheckObject:    objectTypeV1PastMeeting + ":" + meeting.MeetingAndOccurrenceID,
			AccessCheckRelation:  "viewer",
			HistoryCheckObject:   objectTypeV1PastMeeting + ":" + meeting.MeetingAndOccurrenceID,
			HistoryCheckRelation: "auditor",
			ParentRefs:           meeting.ParentRefs(),
			Tags:                 tags,
			SortName:             meeting.SortName(),
			NameAndAliases:       meeting.NameAndAliases(),
			Fulltext:             meeting.FullText(),
		},
	}

	if err := p.publish(ctx, IndexV1PastMeetingSubject, indexerMsg); err != nil {
		return fmt.Errorf("failed to publish past meeting to indexer: %w", err)
	}

	// Publish past meeting access control via generic FGA handler.
	// Per-artifact conditional relations (recording_viewer, transcript_viewer, ai_summary_viewer)
	// are written here — not in the artifact publishers — so FGA is updated whenever the past
	// meeting record changes, not only when an artifact is re-published.
	pastMeetingRefs := map[string][]string{}
	pastMeetingRelations := map[string][]string{}
	if meeting.MeetingID != "" {
		pastMeetingRefs["meeting"] = []string{"v1_meeting:" + meeting.MeetingID}
	}
	if meeting.ProjectUID != "" {
		pastMeetingRefs["project"] = []string{meeting.ProjectUID}
	}
	committeeUIDs := make([]string, 0, len(meeting.Committees))
	for _, c := range meeting.Committees {
		if c.UID != "" {
			committeeUIDs = append(committeeUIDs, c.UID)
		}
	}
	if len(committeeUIDs) > 0 {
		pastMeetingRefs["committee"] = committeeUIDs
	}

	// Per-artifact access: self-referential references enable role-based access
	// via the existing host/attendee/invitee tuples on the same v1_past_meeting object.
	selfRef := "v1_past_meeting:" + meeting.MeetingAndOccurrenceID

	switch meeting.RecordingAccess {
	case "public":
		pastMeetingRelations["recording_viewer"] = []string{"*"}
	case "meeting_participants":
		pastMeetingRefs["past_meeting_for_host_recording_view"] = []string{selfRef}
		pastMeetingRefs["past_meeting_for_attendee_recording_view"] = []string{selfRef}
		pastMeetingRefs["past_meeting_for_participant_recording_view"] = []string{selfRef}
	default: // meeting_hosts, unset, or any unrecognised value
		pastMeetingRefs["past_meeting_for_host_recording_view"] = []string{selfRef}
	}

	switch meeting.TranscriptAccess {
	case "public":
		pastMeetingRelations["transcript_viewer"] = []string{"*"}
	case "meeting_participants":
		pastMeetingRefs["past_meeting_for_host_transcript_view"] = []string{selfRef}
		pastMeetingRefs["past_meeting_for_attendee_transcript_view"] = []string{selfRef}
		pastMeetingRefs["past_meeting_for_participant_transcript_view"] = []string{selfRef}
	default: // meeting_hosts, unset, or any unrecognised value
		pastMeetingRefs["past_meeting_for_host_transcript_view"] = []string{selfRef}
	}

	switch meeting.AISummaryAccess {
	case "public":
		pastMeetingRelations["ai_summary_viewer"] = []string{"*"}
	case "meeting_participants":
		pastMeetingRefs["past_meeting_for_host_summary_view"] = []string{selfRef}
		pastMeetingRefs["past_meeting_for_attendee_summary_view"] = []string{selfRef}
		pastMeetingRefs["past_meeting_for_participant_summary_view"] = []string{selfRef}
	default: // meeting_hosts, unset, or any unrecognised value
		pastMeetingRefs["past_meeting_for_host_summary_view"] = []string{selfRef}
	}

	pastMeetingAccessMsg := fgatypes.GenericFGAMessage{
		ObjectType: "v1_past_meeting",
		Operation:  "update_access",
		Data: fgatypes.GenericAccessData{
			UID:        meeting.MeetingAndOccurrenceID,
			Public:     isPublic,
			Relations:  pastMeetingRelations,
			References: pastMeetingRefs,
			// host/invitee/attendee are managed by PublishPastMeetingParticipantEvent
			// and must not be overwritten here.
			ExcludeRelations: []string{"host", "invitee", "attendee"},
		},
	}

	if err := p.publish(ctx, fgaconstants.GenericUpdateAccessSubject, pastMeetingAccessMsg); err != nil {
		return fmt.Errorf("failed to publish past meeting access control: %w", err)
	}

	return nil
}

// PublishPastMeetingParticipantEvent publishes a participant event to indexer and FGA-sync services
func (p *NATSPublisher) PublishPastMeetingParticipantEvent(ctx context.Context, action string, participant *models.PastMeetingParticipantEventData) error {
	if participant.MeetingAndOccurrenceID == "" {
		return domain.NewValidationError("meeting_and_occurrence_id is required for participant event")
	}
	p.logger.InfoContext(ctx, "publishing past meeting participant event", "action", action, "participant_uid", participant.UID)

	indexerMsg := pastMeetingParticipantIndexerMessage(action, participant)

	if err := p.publish(ctx, IndexV1PastMeetingParticipantSubject, indexerMsg); err != nil {
		return fmt.Errorf("failed to publish participant to indexer: %w", err)
	}

	// If participant has username (authenticated user), publish access control.
	if participant.Username != "" {
		// Build the set of desired relations based on participant flags.
		// v1_past_meeting uses "host", "invitee", and "attendee" relations.
		var relations []string
		if participant.Host {
			relations = append(relations, "host")
		}
		if participant.IsInvited {
			relations = append(relations, "invitee")
		}
		if participant.IsAttended {
			relations = append(relations, "attendee")
		}

		memberMsg := fgatypes.GenericFGAMessage{
			ObjectType: "v1_past_meeting",
			Operation:  "member_put",
			Data: fgatypes.GenericMemberData{
				UID:                   participant.MeetingAndOccurrenceID,
				Username:              participant.Username,
				Relations:             relations,
				MutuallyExclusiveWith: []string{"host", "invitee", "attendee"},
			},
		}

		if err := p.publish(ctx, fgaconstants.GenericMemberPutSubject, memberMsg); err != nil {
			return fmt.Errorf("failed to publish participant access control: %w", err)
		}
	}

	return nil
}

// pastMeetingParticipantIndexerMessage builds the indexer envelope that
// PublishPastMeetingParticipantEvent sends for an invitee or attendee record.
//
// A participant document carries the participant's personal data (email, name,
// organization, job title, username, Zoom display name, join/leave sessions). The
// HTTP API exposes participant records to meeting organizers only, so the document
// is access-checked with v1_past_meeting#organizer — not viewer, which every
// invitee and attendee holds. The history check uses organizer as well because
// auditor is broader than organizer, and the history audience must not exceed the
// access audience.
func pastMeetingParticipantIndexerMessage(action string, participant *models.PastMeetingParticipantEventData) indexerTypes.IndexerMessageEnvelope {
	tags := participant.Tags()
	publicFalse := false
	return indexerTypes.IndexerMessageEnvelope{
		Action:  indexerConstants.MessageAction(action),
		Headers: map[string]string{"authorization": authorizationHeaderValue},
		Data:    participant,
		Tags:    tags,
		IndexingConfig: &indexerTypes.IndexingConfig{
			ObjectID:             participant.UID,
			Public:               &publicFalse,
			AccessCheckObject:    objectTypeV1PastMeeting + ":" + participant.MeetingAndOccurrenceID,
			AccessCheckRelation:  "organizer",
			HistoryCheckObject:   objectTypeV1PastMeeting + ":" + participant.MeetingAndOccurrenceID,
			HistoryCheckRelation: "organizer",
			ParentRefs:           participant.ParentRefs(),
			Tags:                 tags,
			SortName:             participant.SortName(),
			NameAndAliases:       participant.NameAndAliases(),
			Fulltext:             participant.FullText(),
		},
	}
}

// PublishPastMeetingRecordingEvent publishes a recording event to the indexer only; it sends no
// FGA message (see the note at the end of the function).
func (p *NATSPublisher) PublishPastMeetingRecordingEvent(ctx context.Context, action string, recording *models.RecordingEventData) error {
	p.logger.InfoContext(ctx, "publishing past meeting recording event", "action", action, "recording_id", recording.ID)

	tags := recording.Tags()
	isPublic := recording.RecordingAccess == "public"
	indexerMsg := indexerTypes.IndexerMessageEnvelope{
		Action:  indexerConstants.MessageAction(action),
		Headers: map[string]string{"authorization": authorizationHeaderValue},
		Data:    recording,
		Tags:    tags,
		IndexingConfig: &indexerTypes.IndexingConfig{
			ObjectID:             recording.ID,
			Public:               &isPublic,
			AccessCheckObject:    objectTypeV1PastMeeting + ":" + recording.MeetingAndOccurrenceID,
			AccessCheckRelation:  "recording_viewer",
			HistoryCheckObject:   objectTypeV1PastMeeting + ":" + recording.MeetingAndOccurrenceID,
			HistoryCheckRelation: "auditor",
			ParentRefs:           recording.ParentRefs(),
			Tags:                 tags,
			SortName:             recording.SortName(),
			NameAndAliases:       recording.NameAndAliases(),
			Fulltext:             recording.FullText(),
		},
	}

	if err := p.publish(ctx, IndexV1PastMeetingRecordingSubject, indexerMsg); err != nil {
		return fmt.Errorf("failed to publish recording to indexer: %w", err)
	}

	// FGA access for recordings is managed in PublishPastMeetingEvent, not here,
	// because recording_access lives on the past meeting record. This ensures FGA
	// stays in sync when the access setting changes without a new recording event.
	return nil
}

// PublishPastMeetingTranscriptEvent publishes a transcript event to the indexer only; it sends no
// FGA message (see the note at the end of the function).
func (p *NATSPublisher) PublishPastMeetingTranscriptEvent(ctx context.Context, action string, transcript *models.TranscriptEventData) error {
	p.logger.InfoContext(ctx, "publishing past meeting transcript event", "action", action, "transcript_id", transcript.ID)

	tags := transcript.Tags()
	isPublic := transcript.TranscriptAccess == "public"
	indexerMsg := indexerTypes.IndexerMessageEnvelope{
		Action:  indexerConstants.MessageAction(action),
		Headers: map[string]string{"authorization": authorizationHeaderValue},
		Data:    transcript,
		Tags:    tags,
		IndexingConfig: &indexerTypes.IndexingConfig{
			ObjectID:             transcript.ID,
			Public:               &isPublic,
			AccessCheckObject:    objectTypeV1PastMeeting + ":" + transcript.MeetingAndOccurrenceID,
			AccessCheckRelation:  "transcript_viewer",
			HistoryCheckObject:   objectTypeV1PastMeeting + ":" + transcript.MeetingAndOccurrenceID,
			HistoryCheckRelation: "auditor",
			ParentRefs:           transcript.ParentRefs(),
			Tags:                 tags,
			SortName:             transcript.SortName(),
			NameAndAliases:       transcript.NameAndAliases(),
			Fulltext:             transcript.FullText(),
		},
	}

	if err := p.publish(ctx, IndexV1PastMeetingTranscriptSubject, indexerMsg); err != nil {
		return fmt.Errorf("failed to publish transcript to indexer: %w", err)
	}

	// FGA access for transcripts is managed in PublishPastMeetingEvent, not here,
	// because transcript_access lives on the past meeting record.
	return nil
}

// PublishPastMeetingSummaryEvent publishes a summary event to the indexer.
// summaryAccess is the ai_summary_access value from the parent past meeting record.
// The index access relation depends on the summary's approval state; see
// PastMeetingSummaryIndexingConfig.
func (p *NATSPublisher) PublishPastMeetingSummaryEvent(ctx context.Context, action string, summary *models.SummaryEventData, summaryAccess string) error {
	p.logger.InfoContext(ctx, "publishing past meeting summary event", "action", action, "summary_id", summary.ID)

	indexerMsg := pastMeetingSummaryIndexerMessage(action, summary, summaryAccess)

	if err := p.publish(ctx, IndexV1PastMeetingSummarySubject, indexerMsg); err != nil {
		return fmt.Errorf("failed to publish summary to indexer: %w", err)
	}

	// No FGA message is sent for summaries: the ai_summary_viewer tuples live on the
	// past meeting and are written by PublishPastMeetingEvent, because
	// ai_summary_access lives on the past meeting record. Approval state only
	// narrows the relation the index checks against.
	return nil
}

// pastMeetingSummaryIndexerMessage builds the indexer envelope that
// PublishPastMeetingSummaryEvent sends for a past meeting summary.
func pastMeetingSummaryIndexerMessage(action string, summary *models.SummaryEventData, summaryAccess string) indexerTypes.IndexerMessageEnvelope {
	indexingConfig := PastMeetingSummaryIndexingConfig(summary, summaryAccess)
	return indexerTypes.IndexerMessageEnvelope{
		Action:         indexerConstants.MessageAction(action),
		Headers:        map[string]string{"authorization": authorizationHeaderValue},
		Data:           summary,
		Tags:           indexingConfig.Tags,
		IndexingConfig: indexingConfig,
	}
}

// PastMeetingSummaryIndexingConfig builds the indexing config for a past meeting summary.
//
// A summary awaiting approval (requires_approval && !approved) is visible to the
// meeting organizers and hosts only, matching LFX Self Serve: it is indexed as
// non-public with v1_past_meeting#summary_approver for both the access and the
// history check, regardless of ai_summary_access. The history check uses
// summary_approver as well because auditor is broader than it, and the history
// audience must not exceed the access audience.
//
// Any other summary is public when ai_summary_access is "public" and is checked
// against v1_past_meeting#ai_summary_viewer, with auditor for history.
//
// Every publish carries the full config, so approving a summary (or revoking an
// approval) re-indexes the document with the matching relation.
func PastMeetingSummaryIndexingConfig(summary *models.SummaryEventData, summaryAccess string) *indexerTypes.IndexingConfig {
	isPublic := summaryAccess == "public"
	accessRelation := "ai_summary_viewer"
	historyRelation := "auditor"
	if summary.AwaitingApproval() {
		isPublic = false
		accessRelation = "summary_approver"
		historyRelation = "summary_approver"
	}

	pastMeetingObject := objectTypeV1PastMeeting + ":" + summary.MeetingAndOccurrenceID
	return &indexerTypes.IndexingConfig{
		ObjectID:             summary.ID,
		Public:               &isPublic,
		AccessCheckObject:    pastMeetingObject,
		AccessCheckRelation:  accessRelation,
		HistoryCheckObject:   pastMeetingObject,
		HistoryCheckRelation: historyRelation,
		ParentRefs:           summary.ParentRefs(),
		Tags:                 summary.Tags(),
		SortName:             summary.SortName(),
		NameAndAliases:       summary.NameAndAliases(),
		Fulltext:             summary.FullText(),
	}
}

// PublishMeetingAttachmentEvent publishes a meeting attachment event to the indexer only. It sends
// no FGA message: the document is access-checked with viewer on the parent v1_meeting.
func (p *NATSPublisher) PublishMeetingAttachmentEvent(ctx context.Context, action string, attachment *models.MeetingAttachmentEventData) error {
	p.logger.InfoContext(ctx, "publishing meeting attachment event", "action", action, "attachment_uid", attachment.UID)

	tags := attachment.Tags()
	isPublic := false
	indexerMsg := indexerTypes.IndexerMessageEnvelope{
		Action:  indexerConstants.MessageAction(action),
		Headers: map[string]string{"authorization": authorizationHeaderValue},
		Data:    attachment,
		Tags:    tags,
		IndexingConfig: &indexerTypes.IndexingConfig{
			ObjectID:             attachment.UID,
			Public:               &isPublic,
			AccessCheckObject:    objectTypeV1Meeting + ":" + attachment.MeetingID,
			AccessCheckRelation:  "viewer",
			HistoryCheckObject:   objectTypeV1Meeting + ":" + attachment.MeetingID,
			HistoryCheckRelation: "auditor",
			ParentRefs:           attachment.ParentRefs(),
			Tags:                 tags,
			SortName:             attachment.SortName(),
			NameAndAliases:       attachment.NameAndAliases(),
			Fulltext:             attachment.FullText(),
		},
	}

	if err := p.publish(ctx, IndexV1MeetingAttachmentSubject, indexerMsg); err != nil {
		return fmt.Errorf("failed to publish meeting attachment to indexer: %w", err)
	}

	return nil
}

// PublishPastMeetingAttachmentEvent publishes a past meeting attachment event to the indexer only.
// It sends no FGA message: the document is access-checked with viewer on the parent v1_past_meeting.
func (p *NATSPublisher) PublishPastMeetingAttachmentEvent(ctx context.Context, action string, attachment *models.PastMeetingAttachmentEventData) error {
	p.logger.InfoContext(ctx, "publishing past meeting attachment event", "action", action, "attachment_uid", attachment.UID)

	tags := attachment.Tags()
	isPublic := false
	indexerMsg := indexerTypes.IndexerMessageEnvelope{
		Action:  indexerConstants.MessageAction(action),
		Headers: map[string]string{"authorization": authorizationHeaderValue},
		Data:    attachment,
		Tags:    tags,
		IndexingConfig: &indexerTypes.IndexingConfig{
			ObjectID:             attachment.UID,
			Public:               &isPublic,
			AccessCheckObject:    objectTypeV1PastMeeting + ":" + attachment.MeetingAndOccurrenceID,
			AccessCheckRelation:  "viewer",
			HistoryCheckObject:   objectTypeV1PastMeeting + ":" + attachment.MeetingAndOccurrenceID,
			HistoryCheckRelation: "auditor",
			ParentRefs:           attachment.ParentRefs(),
			Tags:                 tags,
			SortName:             attachment.SortName(),
			NameAndAliases:       attachment.NameAndAliases(),
			Fulltext:             attachment.FullText(),
		},
	}

	if err := p.publish(ctx, IndexV1PastMeetingAttachmentSubject, indexerMsg); err != nil {
		return fmt.Errorf("failed to publish past meeting attachment to indexer: %w", err)
	}

	return nil
}

// PublishIndexerDelete sends a "deleted" indexer message for the given resource ID to subject.
func (p *NATSPublisher) PublishIndexerDelete(ctx context.Context, subject, id string) error {
	msg := IndexerMessage{
		Action:  ActionDeleted,
		Headers: map[string]string{"authorization": authorizationHeaderValue},
		Data:    id,
		Tags:    []string{},
	}
	return p.publish(ctx, subject, msg)
}

// PublishAccessDelete sends a pre-built access control message payload to subject.
// The caller is responsible for marshalling the payload; pass []byte(id) for simple deletes.
func (p *NATSPublisher) PublishAccessDelete(ctx context.Context, subject string, payload []byte) error {
	return p.publishWithSpan(ctx, subject, payload)
}

// publishWithSpan wraps conn.PublishMsg with an OTel producer span and injects
// trace context into the NATS message headers.
func (p *NATSPublisher) publishWithSpan(ctx context.Context, subject string, data []byte) error {
	ctx, span := tracer.Start(ctx, "nats.publish",
		trace.WithSpanKind(trace.SpanKindProducer),
		trace.WithAttributes(
			attribute.String("messaging.system", "nats"),
			attribute.String("messaging.destination.name", subject),
			attribute.Int("messaging.message.body.size", len(data)),
		),
	)
	defer span.End()

	msg := nats.NewMsg(subject)
	msg.Data = data
	otel.GetTextMapPropagator().Inject(ctx, natsHeaderCarrier(msg.Header))

	if err := p.nc.PublishMsg(msg); err != nil {
		span.RecordError(err)
		span.SetStatus(codes.Error, err.Error())
		return domain.NewInternalError(fmt.Sprintf("failed to publish to subject %s", subject), err)
	}
	return nil
}

// publish is a helper method to publish a message to a subject
func (p *NATSPublisher) publish(ctx context.Context, subject string, data interface{}) error {
	payload, err := json.Marshal(data)
	if err != nil {
		return fmt.Errorf("failed to marshal event data for subject %s: %w", subject, err)
	}

	if err := p.publishWithSpan(ctx, subject, payload); err != nil {
		return err
	}

	p.logger.DebugContext(ctx, "successfully published event", "subject", subject, "payload_size", len(payload))
	return nil
}

// Close closes the NATS publisher and releases resources
func (p *NATSPublisher) Close() error {
	// NATS connection is managed externally, so we don't close it here
	return nil
}

// Ensure NATSPublisher implements EventPublisher
var _ domain.EventPublisher = (*NATSPublisher)(nil)
