// Copyright The Linux Foundation and each contributor to LFX.
// SPDX-License-Identifier: MIT

package idmapper

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/linuxfoundation/lfx-v2-meeting-service/internal/domain"
	"github.com/nats-io/nats.go"
)

const (
	// NATS subject for v1-sync-helper lookup
	lookupSubject = "lfx.lookup_v1_mapping"

	// Default request timeout
	defaultTimeout = 5 * time.Second

	// tombstonedReply is the exact v1-sync-helper reply for a mapping that was deleted
	tombstonedReply = "error: mapping_tombstoned"
)

// Config holds the configuration for the NATS-based ID mapper
type Config struct {
	URL              string
	Timeout          time.Duration
	StateDatabaseURL string
}

// NATSMapper implements IDMapper using NATS messaging to the v1-sync-helper service
type NATSMapper struct {
	conn             *nats.Conn
	timeout          time.Duration
	stateDatabaseURL string
	stateMu          sync.Mutex
	state            aliasState
	stateInit        *aliasInitialization
	stateClosed      bool
	openState        func(context.Context, string) (aliasState, error)
}

// NewNATSMapper creates a new NATS-based ID mapper
func NewNATSMapper(cfg Config) (*NATSMapper, error) {
	if cfg.URL == "" {
		return nil, fmt.Errorf("NATS URL is required")
	}
	if cfg.Timeout < 0 {
		return nil, fmt.Errorf("NATS timeout must not be negative")
	}

	timeout := cfg.Timeout
	if timeout == 0 {
		timeout = defaultTimeout
	}

	// Connect to NATS server
	conn, err := nats.Connect(cfg.URL)
	if err != nil {
		return nil, fmt.Errorf("failed to connect to NATS: %w", err)
	}

	return &NATSMapper{
		conn:             conn,
		timeout:          timeout,
		stateDatabaseURL: cfg.StateDatabaseURL,
	}, nil
}

// Close closes the NATS connection
func (m *NATSMapper) Close() {
	m.stateMu.Lock()
	m.stateClosed = true
	state, init := m.state, m.stateInit
	m.state = nil
	if init != nil {
		init.cancel()
	}
	m.stateMu.Unlock()
	if init != nil {
		<-init.done
	}
	if state != nil {
		state.Close()
	}
	if m.conn != nil {
		m.conn.Close()
	}
}

// MapProjectV2ToV1 maps a v2 project UID to v1 project SFID
func (m *NATSMapper) MapProjectV2ToV1(ctx context.Context, v2UID string) (string, error) {
	if v2UID == "" {
		return "", domain.NewValidationError("v2 project UID is required")
	}

	// Request format: project.uid.{v2_uuid} returns {v1_sfid}
	key := fmt.Sprintf("project.uid.%s", v2UID)
	return m.lookup(ctx, key)
}

// MapProjectV1ToV2 maps a v1 project SFID to v2 project UID
func (m *NATSMapper) MapProjectV1ToV2(ctx context.Context, v1SFID string) (string, error) {
	if v1SFID == "" {
		return "", domain.NewValidationError("v1 project SFID is required")
	}

	// Request format: project.sfid.{v1_sfid} returns {v2_uuid}
	key := fmt.Sprintf("project.sfid.%s", v1SFID)
	return m.lookup(ctx, key)
}

// Verify optional interface compliance at compile time.
var _ domain.CommitteeProjectResolver = (*NATSMapper)(nil)

// MapCommitteeV2ToV1 maps a v2 committee UID to v1 committee SFID
// The NATS response format is {project_sfid}:{committee_sfid}, but we only return the committee SFID
func (m *NATSMapper) MapCommitteeV2ToV1(ctx context.Context, v2UID string) (string, error) {
	if v2UID == "" {
		return "", domain.NewValidationError("v2 committee UID is required")
	}

	_, committeeSFID, err := m.lookupCommittee(ctx, v2UID)
	if err != nil {
		return "", err
	}
	return committeeSFID, nil
}

// MapCommitteeV2ToV1Project returns the v1 project SFID that owns the committee
// identified by v2UID, taken from the {project_sfid}:{committee_sfid} mapping
// reply. It returns "" with a nil error when the reply carries no project SFID.
func (m *NATSMapper) MapCommitteeV2ToV1Project(ctx context.Context, v2UID string) (string, error) {
	if v2UID == "" {
		return "", domain.NewValidationError("v2 committee UID is required")
	}

	projectSFID, _, err := m.lookupCommittee(ctx, v2UID)
	if err != nil {
		return "", err
	}
	return projectSFID, nil
}

// lookupCommittee resolves a v2 committee UID to its owning v1 project SFID and
// v1 committee SFID.
func (m *NATSMapper) lookupCommittee(ctx context.Context, v2UID string) (string, string, error) {
	// Request format: committee.uid.{v2_uuid} returns {project_sfid}:{committee_sfid}
	key := fmt.Sprintf("committee.uid.%s", v2UID)
	response, err := m.lookup(ctx, key)
	if err != nil {
		return "", "", err
	}
	return parseCommitteeMapping(response)
}

// parseCommitteeMapping splits a committee mapping reply into its project SFID
// and committee SFID.
// Format: "projectSFID:committeeSFID". If no colon is present, the response is
// assumed to be just the committee SFID and the project SFID is returned empty.
func parseCommitteeMapping(response string) (string, string, error) {
	parts := strings.Split(response, ":")
	if len(parts) == 1 {
		return "", response, nil
	}

	if len(parts) != 2 {
		return "", "", domain.NewUnavailableError(fmt.Sprintf("unexpected committee mapping format: %s", response))
	}

	committeeSFID := parts[1]
	if committeeSFID == "" {
		return "", "", domain.NewUnavailableError("committee SFID is empty in mapping response")
	}

	return parts[0], committeeSFID, nil
}

// MapCommitteeV1ToV2 maps a v1 committee SFID to v2 committee UID
func (m *NATSMapper) MapCommitteeV1ToV2(ctx context.Context, v1SFID string) (string, error) {
	if v1SFID == "" {
		return "", domain.NewValidationError("v1 committee SFID is required")
	}

	// Request format: committee.sfid.{v1_sfid} returns {v2_uuid}
	key := fmt.Sprintf("committee.sfid.%s", v1SFID)
	return m.lookup(ctx, key)
}

// lookup performs the NATS request/reply lookup
func (m *NATSMapper) lookup(ctx context.Context, key string) (string, error) {
	// Apply the mapper's own timeout ceiling while still respecting any shorter
	// deadline already on ctx (context.WithTimeout picks the sooner of the two).
	mapperCtx, cancel := context.WithTimeout(ctx, m.timeout)
	defer cancel()

	msg, err := m.conn.RequestWithContext(mapperCtx, lookupSubject, []byte(key))
	if err != nil {
		if err == context.DeadlineExceeded || err == nats.ErrTimeout {
			return "", domain.NewUnavailableError("v1-sync-helper lookup timed out", err)
		}
		return "", domain.NewUnavailableError("failed to lookup ID mapping", err)
	}

	return parseLookupReply(key, string(msg.Data))
}

// parseLookupReply classifies a v1-sync-helper lookup reply: a mapped ID, an empty reply
// (no mapping), the exact tombstone reply (deleted mapping), or any other `error: ` reply
// (helper or store failure).
func parseLookupReply(key, response string) (string, error) {
	// A deleted mapping is permanent, not a helper failure: report it like a missing
	// mapping so callers skip it rather than retry it.
	if response == tombstonedReply {
		return "", domain.NewValidationError(fmt.Sprintf("invalid ID: mapping deleted for %s", key), domain.ErrMappingTombstoned)
	}

	// Check for error response (prefixed with "error: ")
	if strings.HasPrefix(response, "error: ") {
		errMsg := strings.TrimPrefix(response, "error: ")
		return "", domain.NewUnavailableError(fmt.Sprintf("v1-sync-helper error: %s", errMsg))
	}

	// Empty response means not found - return as validation error since client provided invalid ID
	if response == "" {
		return "", domain.NewValidationError(fmt.Sprintf("invalid ID: mapping not found for %s", key))
	}

	return response, nil
}

// MapInviteeIDToParticipantV2 maps ITX invitee ID to V2 participant ID
func (m *NATSMapper) MapInviteeIDToParticipantV2(ctx context.Context, inviteeID string) (string, error) {
	if inviteeID == "" {
		return "", domain.NewValidationError("invitee ID is required")
	}

	// Request format: past_meeting_participant.invitee_id.{invitee_id} returns {v2_participant_id}
	key := fmt.Sprintf("past_meeting_participant.invitee_id.%s", inviteeID)
	return m.lookupParticipantAlias(ctx, key)
}

// MapAttendeeIDToParticipantV2 maps ITX attendee ID to V2 participant ID
func (m *NATSMapper) MapAttendeeIDToParticipantV2(ctx context.Context, attendeeID string) (string, error) {
	if attendeeID == "" {
		return "", domain.NewValidationError("attendee ID is required")
	}

	// Request format: past_meeting_participant.attendee_id.{attendee_id} returns {v2_participant_id}
	key := fmt.Sprintf("past_meeting_participant.attendee_id.%s", attendeeID)
	return m.lookupParticipantAlias(ctx, key)
}

// MapParticipantV2ToInviteeID maps a V2 participant ID to ITX invitee ID
func (m *NATSMapper) MapParticipantV2ToInviteeID(ctx context.Context, v2ParticipantID string) (string, error) {
	if v2ParticipantID == "" {
		return "", domain.NewValidationError("v2 participant ID is required")
	}

	// Request format: past_meeting_participant.participant_to_invitee_id.{v2_participant_id} returns {invitee_id}
	key := fmt.Sprintf("past_meeting_participant.participant_to_invitee_id.%s", v2ParticipantID)
	return m.lookupParticipantAlias(ctx, key)
}

// MapParticipantV2ToAttendeeID maps a V2 participant ID to ITX attendee ID
func (m *NATSMapper) MapParticipantV2ToAttendeeID(ctx context.Context, v2ParticipantID string) (string, error) {
	if v2ParticipantID == "" {
		return "", domain.NewValidationError("v2 participant ID is required")
	}

	// Request format: past_meeting_participant.participant_to_attendee_id.{v2_participant_id} returns {attendee_id}
	key := fmt.Sprintf("past_meeting_participant.participant_to_attendee_id.%s", v2ParticipantID)
	return m.lookupParticipantAlias(ctx, key)
}
