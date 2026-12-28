// Copyright The Linux Foundation and each contributor to LFX.
// SPDX-License-Identifier: MIT

package eventing

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/url"
	"strings"
	"time"

	fgaconstants "github.com/linuxfoundation/lfx-v2-fga-sync/pkg/constants"
	indexerConstants "github.com/linuxfoundation/lfx-v2-indexer-service/pkg/constants"
	inviteapi "github.com/linuxfoundation/lfx-v2-invite-service/pkg/api"
	"github.com/linuxfoundation/lfx-v2-meeting-service/internal/domain"
	"github.com/linuxfoundation/lfx-v2-meeting-service/internal/domain/models"
	"github.com/linuxfoundation/lfx-v2-meeting-service/internal/logging"
	meetingconstants "github.com/linuxfoundation/lfx-v2-meeting-service/pkg/constants"
	"github.com/linuxfoundation/lfx-v2-meeting-service/pkg/utils"
	"github.com/nats-io/nats.go/jetstream"
)

// =============================================================================
// Registrant Event Handler
// =============================================================================

type registrantDBRaw struct {
	ID                              string           `json:"registrant_id"`
	MeetingID                       string           `json:"meeting_id"`
	Type                            string           `json:"type"`
	CommitteeID                     string           `json:"committee_id"`
	UserID                          string           `json:"user_id"`
	Email                           string           `json:"email"`
	CaseInsensitiveEmail            string           `json:"case_insensitive_email"`
	FirstName                       string           `json:"first_name"`
	LastName                        string           `json:"last_name"`
	Org                             string           `json:"org,omitempty"`
	OrgIsMember                     *bool            `json:"org_is_member,omitempty"`
	OrgIsProjectMember              *bool            `json:"org_is_project_member,omitempty"`
	JobTitle                        string           `json:"job_title,omitempty"`
	Host                            *bool            `json:"host"`
	Attendance                      string           `json:"attendance,omitempty"`
	Occurrence                      string           `json:"occurrence,omitempty"`
	ProfilePicture                  string           `json:"profile_picture"`
	Username                        string           `json:"username,omitempty"`
	LastInviteReceivedTime          string           `json:"last_invite_received_time"`
	LastInviteReceivedMessageID     *string          `json:"last_invite_received_message_id,omitempty"`
	LastInviteDeliverySuccessful    *bool            `json:"last_invite_delivery_successful,omitempty"`
	LastInviteDeliveredTime         string           `json:"last_invite_delivered_time,omitempty"`
	LastInviteBounced               *bool            `json:"last_invite_bounced,omitempty"`
	LastInviteBouncedTime           string           `json:"last_invite_bounced_time,omitempty"`
	LastInviteBouncedType           string           `json:"last_invite_bounced_type,omitempty"`
	LastInviteBouncedSubType        string           `json:"last_invite_bounced_sub_type,omitempty"`
	LastInviteBouncedDiagnosticCode string           `json:"last_invite_bounced_diagnostic_code,omitempty"`
	CreatedAt                       string           `json:"created_at"`
	ModifiedAt                      string           `json:"modified_at"`
	CreatedBy                       models.CreatedBy `json:"created_by"`
	UpdatedBy                       models.UpdatedBy `json:"updated_by"`
}

// UnmarshalJSON implements custom unmarshaling for registrantDBRaw.
func (r *registrantDBRaw) UnmarshalJSON(data []byte) error {
	type Alias registrantDBRaw
	tmp := struct{ *Alias }{Alias: (*Alias)(r)}
	return json.Unmarshal(data, &tmp)
}

// convertMapToRegistrantData converts v1 registrant data to v2 format
func convertMapToRegistrantData(
	ctx context.Context,
	v1Data map[string]interface{},
	userLookup domain.V1UserLookup,
	idMapper domain.IDMapper,
	logger *slog.Logger,
) (*models.RegistrantEventData, error) {
	rawRegistrant, err := decodeV1[registrantDBRaw](v1Data)
	if err != nil {
		return nil, fmt.Errorf("failed to decode registrant data: %w", err)
	}

	// Map committee ID if present
	var committeeUID string
	if rawRegistrant.CommitteeID != "" {
		committeeUID, err = idMapper.MapCommitteeV1ToV2(ctx, rawRegistrant.CommitteeID)
		if err != nil {
			logger.With(logging.ErrKey, err).WarnContext(ctx, "failed to map committee ID", "v1_id", rawRegistrant.CommitteeID)
			// Don't fail - just omit committee
		}
	}

	// Username resolution via V1UserLookup if username blank but user_id exists
	username := rawRegistrant.Username
	if username == "" && rawRegistrant.UserID != "" {
		v1User, err := userLookup.LookupUser(ctx, rawRegistrant.UserID)
		if err != nil {
			logger.With(logging.ErrKey, err).WarnContext(ctx, "failed to lookup v1 user", "user_id", rawRegistrant.UserID)
		} else if v1User != nil {
			username = v1User.Username
			// Enrich with other user data if available
			if rawRegistrant.Email == "" {
				rawRegistrant.Email = v1User.Email
			}
			if rawRegistrant.FirstName == "" {
				rawRegistrant.FirstName = v1User.FirstName
			}
			if rawRegistrant.LastName == "" {
				rawRegistrant.LastName = v1User.LastName
			}
			if rawRegistrant.ProfilePicture == "" {
				rawRegistrant.ProfilePicture = v1User.AvatarURL
			}
			if rawRegistrant.Org == "" {
				rawRegistrant.Org = v1User.OrgName
			}
		}
	}

	return &models.RegistrantEventData{
		UID:                             rawRegistrant.ID,
		MeetingID:                       rawRegistrant.MeetingID,
		Type:                            rawRegistrant.Type,
		CommitteeUID:                    committeeUID,
		UserID:                          rawRegistrant.UserID,
		Email:                           rawRegistrant.Email,
		CaseInsensitiveEmail:            rawRegistrant.CaseInsensitiveEmail,
		FirstName:                       rawRegistrant.FirstName,
		LastName:                        rawRegistrant.LastName,
		OrgName:                         rawRegistrant.Org,
		OrgIsMember:                     rawRegistrant.OrgIsMember,
		OrgIsProjectMember:              rawRegistrant.OrgIsProjectMember,
		JobTitle:                        rawRegistrant.JobTitle,
		Host:                            rawRegistrant.Host != nil && *rawRegistrant.Host,
		Attendance:                      rawRegistrant.Attendance,
		Occurrence:                      rawRegistrant.Occurrence,
		AvatarURL:                       rawRegistrant.ProfilePicture,
		Username:                        username,
		LastInviteReceivedTime:          rawRegistrant.LastInviteReceivedTime,
		LastInviteReceivedMessageID:     rawRegistrant.LastInviteReceivedMessageID,
		LastInviteDeliverySuccessful:    rawRegistrant.LastInviteDeliverySuccessful,
		LastInviteDeliveredTime:         rawRegistrant.LastInviteDeliveredTime,
		LastInviteBounced:               rawRegistrant.LastInviteBounced,
		LastInviteBouncedTime:           rawRegistrant.LastInviteBouncedTime,
		LastInviteBouncedType:           rawRegistrant.LastInviteBouncedType,
		LastInviteBouncedSubType:        rawRegistrant.LastInviteBouncedSubType,
		LastInviteBouncedDiagnosticCode: rawRegistrant.LastInviteBouncedDiagnosticCode,
		CreatedAt:                       rawRegistrant.CreatedAt,
		UpdatedAt:                       rawRegistrant.ModifiedAt,
		CreatedBy:                       models.CreatedBy(rawRegistrant.CreatedBy),
		UpdatedBy:                       models.UpdatedBy(rawRegistrant.UpdatedBy),
	}, nil
}

// handleRegistrantUpdate processes updates to meeting registrants
func (h *EventHandlers) handleRegistrantUpdate(
	ctx context.Context,
	key string,
	v1Data map[string]interface{},
) (retry bool) {
	funcLogger := h.logger.With("key", key, "handler", "registrant")
	funcLogger.DebugContext(ctx, "processing registrant update")

	// Convert v1Data to registrant event data
	registrantData, err := convertMapToRegistrantData(ctx, v1Data, h.userLookup, h.idMapper, funcLogger)
	if err != nil {
		funcLogger.With(logging.ErrKey, err).ErrorContext(ctx, "failed to convert v1Data to registrant")
		return isTransientError(err)
	}

	// Validate required fields
	if registrantData.UID == "" || registrantData.MeetingID == "" {
		funcLogger.ErrorContext(ctx, "missing required fields in registrant data")
		return false
	}
	funcLogger = funcLogger.With("registrant_uid", registrantData.UID, "meeting_id", registrantData.MeetingID)
	funcLogger.InfoContext(ctx, "processing registrant update")

	// Parent validation - meeting must exist and must not be soft-deleted.
	// This pre-requisite ensures that the meeting is not a meeting that is filtered out and won't be added
	// to the v1-mappings KV bucket after this event is processed.
	meetingMappingKey := fmt.Sprintf("v1_meetings.%s", registrantData.MeetingID)
	meetingEntry, err := h.v1MappingsKV.Get(ctx, meetingMappingKey)
	if err != nil {
		if errors.Is(err, jetstream.ErrKeyNotFound) {
			funcLogger.InfoContext(ctx, "parent meeting not in mappings (filtered/not indexed), skipping registrant")
			return false
		}
		funcLogger.With(logging.ErrKey, err).WarnContext(ctx, "transient error looking up parent meeting mapping, will retry")
		return true
	}
	if entryIsTombstoned(meetingEntry) {
		funcLogger.InfoContext(ctx, "parent meeting is deleted, skipping registrant")
		return false
	}

	// Determine action (created vs updated) and retrieve the previously-stored username
	// so we can detect when it has been cleared and revoke stale FGA access.
	// Distinguish ErrKeyNotFound (first-time create) from transient errors: a transient
	// failure would make us treat this as a create, overwrite the mapping, and permanently
	// lose the old username — exactly the stale-access condition we are trying to fix.
	mappingKey := fmt.Sprintf("v1_meeting_registrants.%s", registrantData.UID)
	indexerAction := indexerConstants.ActionCreated
	oldUsername := ""
	legacyMapping := false
	mappingAuthoritative := false
	if entry, err := h.v1MappingsKV.Get(ctx, mappingKey); err == nil {
		indexerAction = indexerConstants.ActionUpdated
		mapping := decodeRegistrantMapping(string(entry.Value()))
		oldUsername = mapping.Username
		mappingAuthoritative = mapping.PrincipalAuthoritative
		legacyMapping = oldUsername == "" && !mappingAuthoritative && !entryIsTombstoned(entry)
	} else if !errors.Is(err, jetstream.ErrKeyNotFound) {
		funcLogger.With(logging.ErrKey, err).WarnContext(ctx, "transient error reading registrant mapping, will retry")
		return true
	}

	// For updates, use the raw source username to honour explicit clears.
	// Enrichment (filling username from user_id) applies only on creates — an update
	// that explicitly clears the username field must revoke FGA access even when user_id
	// still resolves.
	//
	// When v1 removes a username, the CDC payload omits the "username" key entirely —
	// the same shape as a sparse update that didn't touch the field. Since these two cases
	// are indistinguishable by key-presence, always use the decoded value: absent key →
	// empty string, which correctly triggers revocation of the previously-stored username.
	if indexerAction == indexerConstants.ActionUpdated {
		registrantData.Username = utils.GetString(v1Data["username"])
	}

	// Collect the principals that may hold access from before this update: the stored
	// username, or — for a legacy mapping that recorded none — every principal the create
	// path could have granted from this registrant's retained v1 revisions.
	var oldUsernames []string
	if oldUsername != "" {
		oldUsernames = []string{oldUsername}
	}
	legacyKnown := true
	if legacyMapping {
		principals, _, known, retry := h.legacyRegistrantPrincipals(ctx, funcLogger, key, v1Data)
		if retry {
			return true
		}
		if !known {
			funcLogger.WarnContext(ctx, "cannot determine every principal previously granted access for this legacy registrant mapping; keeping the mapping for reconciliation")
		}
		oldUsernames, legacyKnown = principals, known
	}

	// If the username was removed or changed during an update, revoke the old FGA access
	// before publishing the new state so the user never has more access than intended.
	// Retry transient publish failures: if we continue and store the new mapping, the old
	// username is lost and the stale tuple can never be recovered.
	if retry, ok := h.publishRegistrantMemberRemoves(ctx, funcLogger, registrantData.MeetingID, oldUsernames, registrantData.Username); !ok {
		return retry
	}

	// Publish to indexer and FGA-sync
	if err := h.publisher.PublishRegistrantEvent(ctx, string(indexerAction), registrantData); err != nil {
		funcLogger.With(logging.ErrKey, err).ErrorContext(ctx, "failed to publish registrant event")
		return isTransientError(err)
	}

	// Store uid, username, and meetingID in the mapping so future updates and deletes
	// can recover them without an extra lookup. Retry transient write failures: the mapping
	// is the only durable record of the current username, so losing it prevents future
	// username-change detection.
	//
	// The mapping is authoritative only when it was before (or this is the first grant):
	// a legacy mapping may front grants from revisions no longer retained, so it stays
	// non-authoritative. It is left untouched when there is no new username to record, or
	// when a prior principal could not be resolved: replacing it with a non-empty username
	// would make later deletes trust that username and stop looking for the unresolved one.
	if !legacyMapping || (legacyKnown && registrantData.Username != "") {
		var mappingValue string
		if indexerAction == indexerConstants.ActionCreated || mappingAuthoritative {
			mappingValue = buildAuthoritativeRegistrantMappingValue(registrantData.UID, registrantData.Username, registrantData.MeetingID)
		} else {
			mappingValue = buildRegistrantMappingValue(registrantData.UID, registrantData.Username, registrantData.MeetingID)
		}
		if _, err := h.v1MappingsKV.Put(ctx, mappingKey, []byte(mappingValue)); err != nil {
			funcLogger.With(logging.ErrKey, err).WarnContext(ctx, "failed to store registrant mapping")
			return isTransientError(err)
		}
	}

	// Best-effort LFID invite: send an invite when a new registrant has no LFID yet.
	// Sent only after the registrant has been successfully written and indexed to avoid
	// duplicate invites when the event is redelivered on transient failure.
	// Errors here are logged and swallowed — they must never block indexing or cause a retry.
	if h.inviteEnabled() && indexerAction == indexerConstants.ActionCreated &&
		registrantData.Username == "" && registrantData.Email != "" {
		h.maybeSendInvite(ctx, funcLogger, registrantData.UID, registrantData.Email, registrantData.FirstName, registrantData.MeetingID, registrantData.CreatedBy)
	}

	funcLogger.InfoContext(ctx, "successfully processed registrant", "action", string(indexerAction))
	return false
}

// handleRegistrantDelete processes registrant deletions
func (h *EventHandlers) handleRegistrantDelete(ctx context.Context, key string, v1Data map[string]interface{}) (retry bool) {
	registrantUID := extractIDFromKey(key, "itx-zoom-meetings-registrants-v2.")
	funcLogger := h.logger.With("key", key, "registrant_uid", registrantUID)

	mappingKey := fmt.Sprintf("v1_meeting_registrants.%s", registrantUID)

	// Fetch the mapping once: check for tombstone and extract username/meetingID in one round-trip.
	// Retry transient errors: if this fails and we fall through with empty username, we skip
	// FGA removal and tombstone the mapping, making stale access unrecoverable.
	var mapping registrantMappingData
	mappingFound := false
	if entry, err := h.v1MappingsKV.Get(ctx, mappingKey); err == nil {
		if entryIsTombstoned(entry) {
			funcLogger.DebugContext(ctx, "registrant delete already processed, skipping")
			return false
		}
		mapping = decodeRegistrantMapping(string(entry.Value()))
		mappingFound = true
	} else if !errors.Is(err, jetstream.ErrKeyNotFound) {
		funcLogger.With(logging.ErrKey, err).WarnContext(ctx, "transient error reading registrant mapping on delete, will retry")
		return true
	}
	meetingID := mapping.MeetingID

	// Collect the principals to revoke. A legacy mapping (the "1" sentinel, or JSON/pipe
	// values written before the principal was tracked) can carry no username for a
	// registrant whose tuple the create path granted from user_id, so resolve every
	// principal that path could have granted. principalKnown is false when a tuple may
	// exist but its principal cannot be named.
	var usernames []string
	principalKnown := true
	switch {
	case mapping.Username != "":
		usernames = []string{mapping.Username}
	case mappingFound && !mapping.PrincipalAuthoritative:
		principals, recordMeetingID, known, retry := h.legacyRegistrantPrincipals(ctx, funcLogger, key, v1Data)
		if retry {
			return true
		}
		usernames, principalKnown = principals, known
		if meetingID == "" {
			meetingID = recordMeetingID
		}
	case !mappingFound:
		// No create was ever recorded for this registrant: revoke only what the payload names.
		if username := utils.GetString(v1Data["username"]); username != "" {
			usernames = []string{username}
		}
	}
	if meetingID == "" {
		meetingID = utils.GetString(v1Data["meeting_id"])
	}
	if len(usernames) > 0 && meetingID == "" {
		// The tuple lives on v1_meeting:<meeting_id>; it cannot be addressed without it.
		usernames = nil
		principalKnown = false
	}
	funcLogger.InfoContext(ctx, "processing registrant delete")

	if retry, ok := h.publishRegistrantMemberRemoves(ctx, funcLogger, meetingID, usernames, ""); !ok {
		return retry
	}

	cfg := meetingDeleteConfig{
		indexerSubject:   "lfx.index.v1_meeting_registrant",
		tombstoneKeyFmts: []string{"v1_meeting_registrants.%s"},
	}
	if !principalKnown {
		// Do not tombstone: the mapping is the only record that a grant may still exist, and
		// tombstoning would make this delete look complete. Leave it for reconciliation.
		funcLogger.ErrorContext(ctx, "cannot determine every principal granted access for deleted registrant; leaving its mapping in place for reconciliation",
			"meeting_id", meetingID)
		cfg.tombstoneKeyFmts = nil
	} else if len(usernames) == 0 {
		funcLogger.DebugContext(ctx, "registrant was granted no access, skipping access control message for registrant delete")
	}

	return h.handleMeetingTypeDelete(ctx, key, registrantUID, nil, cfg)
}

// publishRegistrantMemberRemoves publishes a member_remove on v1_meeting:<meetingID> for each
// of usernames other than keep. ok is false when the caller must stop and return retry.
func (h *EventHandlers) publishRegistrantMemberRemoves(
	ctx context.Context,
	logger *slog.Logger,
	meetingID string,
	usernames []string,
	keep string,
) (retry, ok bool) {
	for _, username := range usernames {
		if username == "" || username == keep {
			continue
		}
		payload, err := buildGenericMemberRemovePayload("v1_meeting", meetingID, username)
		if err != nil {
			logger.With(logging.ErrKey, err).ErrorContext(ctx, "failed to build member remove payload")
			return false, false
		}
		if err := h.publisher.PublishAccessDelete(ctx, fgaconstants.GenericMemberRemoveSubject, payload); err != nil {
			logger.With(logging.ErrKey, err).WarnContext(ctx, "failed to publish FGA member remove for registrant")
			return isTransientError(err), false
		}
	}
	return false, true
}

// registrantLFIDInviteSentKeyFmt tracks that an LFID invite was already sent for a registrant,
// preventing duplicate invites when KV events are redelivered after a partial write.
const registrantLFIDInviteSentKeyFmt = "v1_meeting_registrant_lfid_invite_sent.%s"

func registrantLFIDInviteSentKey(registrantUID string) string {
	return fmt.Sprintf(registrantLFIDInviteSentKeyFmt, registrantUID)
}

// maybeSendInvite performs a best-effort LFID invite for a new registrant who
// has no username. It pre-checks the auth service to avoid sending a duplicate
// invite if the user already has an LFID. All errors are logged and swallowed;
// this method must never cause a KV event to be retried.
func (h *EventHandlers) maybeSendInvite(ctx context.Context, logger *slog.Logger, registrantUID, email, firstName, meetingID string, createdBy models.CreatedBy) {
	email = strings.TrimSpace(email)
	if email == "" {
		return
	}

	inviteSentKey := registrantLFIDInviteSentKey(registrantUID)
	if _, err := h.v1MappingsKV.Get(ctx, inviteSentKey); err == nil {
		logger.DebugContext(ctx, "LFID invite already sent for registrant, skipping")
		return
	} else if !errors.Is(err, jetstream.ErrKeyNotFound) {
		// Transient KV failure — skip rather than risk a duplicate invite.
		logger.With(logging.ErrKey, err).WarnContext(ctx, "failed to check LFID invite sent marker; skipping invite")
		return
	}

	username, err := h.userReader.UsernameByEmail(ctx, email)
	if err == nil && username != "" {
		// User already has an LFID — no invite needed.
		logger.DebugContext(ctx, "registrant already has LFID, skipping invite")
		return
	}
	if err != nil && !errors.Is(err, domain.ErrUserNotFound) {
		// Transient auth-service failure — log and skip; do not block indexing.
		logger.With(logging.ErrKey, err).WarnContext(ctx, "failed to check LFID for registrant; skipping invite")
		return
	}
	// err == ErrUserNotFound (or nil with empty sub): no LFID — send invite.

	var meetingTitle, meetingPassword string
	meetingKey := fmt.Sprintf("itx-zoom-meetings-v2.%s", meetingID)
	if entry, kvErr := h.v1ObjectsKV.Get(ctx, meetingKey); kvErr == nil {
		if data, decErr := decodeData(entry.Value()); decErr == nil {
			meetingTitle = utils.GetString(data["topic"])
			meetingPassword = utils.GetString(data["password"])
		}
	}
	if meetingTitle == "" {
		logger.WarnContext(ctx, "could not resolve meeting title; skipping invite to avoid confusing email")
		return
	}

	returnURL := fmt.Sprintf("%s/meetings/%s", strings.TrimRight(h.selfServeBaseURL, "/"), url.PathEscape(meetingID))
	if meetingPassword != "" {
		// Intentional: pre-fill the self-serve meeting password field for registrants.
		// Zoom passwords grant meeting access to link holders — they travel in the invite
		// email URL and may appear in provider analytics, browser history, or forwarded mail.
		returnURL += "?password=" + url.QueryEscape(meetingPassword)
	}

	name := strings.TrimSpace(firstName)
	req := inviteapi.SendInviteRequest{
		Recipient: &inviteapi.Recipient{
			Email: email,
			Name:  name,
		},
		Resource: &inviteapi.Resource{
			UID:  meetingID,
			Name: meetingTitle,
			Type: meetingconstants.ResourceTypeMeeting,
		},
		Role:           meetingconstants.InviteRoleRegistrant,
		ReturnURL:      returnURL,
		ExpirationDays: 30,
	}
	// Only set the inviter when we have a real human identity — skip "Zoom Events",
	// which is an internal system actor and would look confusing in the invite email.
	if (createdBy.Name != "" || createdBy.Email != "" || createdBy.Username != "") &&
		createdBy.Name != "Zoom Events" {
		req.Inviter = &inviteapi.Inviter{
			Name:     createdBy.Name,
			Email:    createdBy.Email,
			Username: createdBy.Username,
			Avatar:   createdBy.ProfilePicture,
		}
	}

	// Claim dispatch before the external side effect. A lost response or failed
	// completion write leaves the claim pending for manual reconciliation; it
	// never authorizes a second invitation on replay or a concurrent worker.
	claimRevision, claimErr := h.v1MappingsKV.Create(ctx, inviteSentKey, []byte("pending"))
	if claimErr != nil {
		logger.With(logging.ErrKey, claimErr).WarnContext(ctx, "LFID invite dispatch not claimed; skipping invite")
		return
	}
	result, sendErr := h.inviteSender.SendInvite(ctx, req)
	if sendErr != nil {
		logger.With(logging.ErrKey, sendErr).WarnContext(ctx, "failed to send LFID invite for registrant; continuing")
		return
	}
	if result == nil || result.InviteUID == "" {
		logger.WarnContext(ctx, "LFID invite result unresolved; retaining dispatch claim")
		return
	}
	if _, err := h.v1MappingsKV.Update(ctx, inviteSentKey, []byte(result.InviteUID), claimRevision); err != nil {
		logger.With(logging.ErrKey, err).WarnContext(ctx, "failed to store registrant LFID invite sent marker")
	}
	logger.InfoContext(ctx, "sent LFID invite for registrant",
		"invite_uid", result.InviteUID,
		"expires_at", result.ExpiresAt,
	)
}

// =============================================================================
// Invite Response (RSVP) Event Handler
// =============================================================================

// inviteResponseDBRaw represents raw invite response data from v1 DynamoDB/NATS KV bucket
type inviteResponseDBRaw struct {
	ID                     string `json:"id"`
	MeetingAndOccurrenceID string `json:"meeting_and_occurrence_id"`
	MeetingID              string `json:"meeting_id"`
	OccurrenceID           string `json:"occurrence_id"`
	RegistrantID           string `json:"registrant_id"`
	Email                  string `json:"email"`
	Name                   string `json:"name"`
	UserID                 string `json:"user_id"`
	Username               string `json:"username"`
	Org                    string `json:"org"`
	JobTitle               string `json:"job_title"`
	Response               string `json:"response"`
	IsResponseRecurring    bool   `json:"is_response_recurring"`
	Scope                  string `json:"scope,omitempty"`
	Source                 string `json:"source,omitempty"`
	ResponseDate           string `json:"response_date"`
	ICSSequence            *int   `json:"ics_sequence,omitempty"`
	SESMessageID           string `json:"ses_message_id"`
	EmailSubject           string `json:"email_subject"`
	EmailText              string `json:"email_text"`
	CreatedAt              string `json:"created_at"`
	ModifiedAt             string `json:"modified_at"`
}

// UnmarshalJSON implements custom unmarshaling for inviteResponseDBRaw.
func (i *inviteResponseDBRaw) UnmarshalJSON(data []byte) error {
	type Alias inviteResponseDBRaw
	tmp := struct{ *Alias }{Alias: (*Alias)(i)}
	return json.Unmarshal(data, &tmp)
}

// convertMapToInviteResponseData converts v1 invite response data to v2 format
func convertMapToInviteResponseData(
	ctx context.Context,
	v1Data map[string]interface{},
	userLookup domain.V1UserLookup,
	idMapper domain.IDMapper,
	v1ObjectsKV jetstream.KeyValue,
	logger *slog.Logger,
) (*models.InviteResponseEventData, error) {
	rawResponse, err := decodeV1[inviteResponseDBRaw](v1Data)
	if err != nil {
		return nil, fmt.Errorf("failed to decode invite response data: %w", err)
	}

	// Filter out mailer daemon emails — these are bounce auto-replies, not real RSVPs.
	// Check before required-field validation so incomplete bounce payloads are also silently skipped.
	// Match only the local part to avoid false positives like user+mailer-daemon@example.org.
	emailLocal := strings.ToLower(strings.SplitN(rawResponse.Email, "@", 2)[0])
	if emailLocal == "mailer-daemon" {
		return nil, nil
	}
	// "NONE" is a v1 sentinel for invite responses not associated with a meeting — skip silently.
	// Check before required-field validation so malformed unassociated records are also skipped.
	if rawResponse.MeetingID == "NONE" {
		return nil, nil
	}

	// Validate required fields
	if rawResponse.ID == "" || rawResponse.MeetingID == "" {
		return nil, fmt.Errorf("missing required fields: id or meeting_id")
	}

	// If username is blank but we have a v1 Platform ID (user_id), lookup the username.
	username := rawResponse.Username
	if username == "" && rawResponse.UserID != "" {
		if v1User, lookupErr := userLookup.LookupUser(ctx, rawResponse.UserID); lookupErr == nil && v1User != nil && v1User.Username != "" {
			username = v1User.Username
			logger.With("user_id", rawResponse.UserID, "username", v1User.Username).DebugContext(ctx, "looked up username for invite response")
		} else if lookupErr != nil {
			logger.With(logging.ErrKey, lookupErr, "user_id", rawResponse.UserID).WarnContext(ctx, "failed to lookup v1 user for invite response")
		}
	}

	// Get project ID from meeting
	meetingKey := fmt.Sprintf("itx-zoom-meetings-v2.%s", rawResponse.MeetingID)
	meetingEntry, err := v1ObjectsKV.Get(ctx, meetingKey)
	if err != nil {
		return nil, fmt.Errorf("parent meeting not found (transient): %w", err)
	}

	meetingData, err := decodeData(meetingEntry.Value())
	if err != nil {
		return nil, fmt.Errorf("failed to decode meeting data: %w", err)
	}

	projectSFID := utils.GetString(meetingData["proj_id"])
	if projectSFID == "" {
		return nil, fmt.Errorf("meeting missing project ID")
	}

	// Map project ID. A missing mapping means the project isn't in v2 yet — return empty so the caller skips.
	// Any other error (e.g. NATS timeout) is transient and should be propagated for retry.
	projectUID, err := idMapper.MapProjectV1ToV2(ctx, projectSFID)
	if err != nil && domain.GetErrorType(err) != domain.ErrorTypeValidation {
		return nil, fmt.Errorf("failed to map project ID (transient): %w", err)
	}

	responseType, err := mapInviteResponseType(rawResponse.Response)
	if err != nil {
		return nil, err
	}

	// Derive scope from occurrence_id and is_response_recurring, matching v1-sync-helper logic.
	var scope string
	if rawResponse.OccurrenceID != "" {
		if rawResponse.IsResponseRecurring {
			scope = "this_and_following"
		} else {
			scope = "single"
		}
	} else {
		scope = "all"
	}
	isRecurring := scope == "all" || scope == "this_and_following"

	// Parse times — propagate errors only for non-empty but malformed strings;
	// absent timestamps (empty string) remain as zero-value time.Time.
	var createdAt, modifiedAt time.Time
	if rawResponse.CreatedAt != "" {
		if createdAt, err = parseTime(rawResponse.CreatedAt); err != nil {
			return nil, fmt.Errorf("failed to parse created_at: %w", err)
		}
	}
	if rawResponse.ModifiedAt != "" {
		if modifiedAt, err = parseTime(rawResponse.ModifiedAt); err != nil {
			return nil, fmt.Errorf("failed to parse modified_at: %w", err)
		}
	}

	return &models.InviteResponseEventData{
		ID:                     rawResponse.ID,
		MeetingAndOccurrenceID: rawResponse.MeetingAndOccurrenceID,
		MeetingID:              rawResponse.MeetingID,
		OccurrenceID:           rawResponse.OccurrenceID,
		RegistrantID:           rawResponse.RegistrantID,
		ProjectUID:             projectUID,
		UserID:                 rawResponse.UserID,
		Username:               username,
		Name:                   rawResponse.Name,
		Email:                  rawResponse.Email,
		Org:                    rawResponse.Org,
		JobTitle:               rawResponse.JobTitle,
		ResponseType:           responseType,
		Scope:                  scope,
		IsRecurring:            isRecurring,
		ICSSequence:            rawResponse.ICSSequence,
		CreatedAt:              createdAt,
		ModifiedAt:             modifiedAt,
	}, nil
}

// handleInviteResponseUpdate processes updates to meeting invite responses (RSVPs)
func (h *EventHandlers) handleInviteResponseUpdate(
	ctx context.Context,
	key string,
	v1Data map[string]interface{},
) (retry bool) {
	funcLogger := h.logger.With("key", key, "handler", "invite_response")
	funcLogger.DebugContext(ctx, "processing invite response update")

	// Convert v1Data to invite response event data
	responseData, err := convertMapToInviteResponseData(ctx, v1Data, h.userLookup, h.idMapper, h.v1ObjectsKV, funcLogger)
	if err != nil {
		funcLogger.With(logging.ErrKey, err).ErrorContext(ctx, "failed to convert v1Data to invite response")
		return isTransientError(err)
	}
	if responseData == nil {
		funcLogger.DebugContext(ctx, "skipping invite response (filtered)")
		return false
	}

	// Validate required fields
	if responseData.ID == "" || responseData.MeetingID == "" {
		funcLogger.ErrorContext(ctx, "missing required fields in invite response data")
		return false
	}
	if responseData.ProjectUID == "" {
		funcLogger.InfoContext(ctx, "skipping invite response sync - parent project not found in mappings")
		return false
	}
	funcLogger = funcLogger.With("response_id", responseData.ID)
	funcLogger.InfoContext(ctx, "processing invite response update")

	// Determine action (created vs updated)
	mappingKey := fmt.Sprintf("v1_invite_responses.%s", responseData.ID)
	indexerAction := indexerConstants.ActionCreated
	if _, err := h.v1MappingsKV.Get(ctx, mappingKey); err == nil {
		indexerAction = indexerConstants.ActionUpdated
	} else if !isKVAbsenceError(err) {
		return true
	}

	// Publish to indexer
	if err := h.publisher.PublishInviteResponseEvent(ctx, string(indexerAction), responseData); err != nil {
		funcLogger.With(logging.ErrKey, err).ErrorContext(ctx, "failed to publish invite response event")
		return isTransientError(err)
	}

	// Store mapping
	if _, err := h.v1MappingsKV.Put(ctx, mappingKey, []byte("1")); err != nil {
		funcLogger.With(logging.ErrKey, err).WarnContext(ctx, "failed to store invite response mapping")
		return true
	}

	funcLogger.InfoContext(ctx, "successfully processed invite response", "action", string(indexerAction))
	return false
}

// handleInviteResponseDelete processes invite response deletions
func (h *EventHandlers) handleInviteResponseDelete(ctx context.Context, key string, _ map[string]interface{}) (retry bool) {
	responseID := extractIDFromKey(key, "itx-zoom-meetings-invite-responses-v2.")
	mappingKey := fmt.Sprintf("v1_invite_responses.%s", responseID)
	if h.isTombstoned(ctx, mappingKey) {
		h.logger.DebugContext(ctx, "invite response delete already processed, skipping", "response_id", responseID)
		return false
	}
	h.logger.InfoContext(ctx, "processing invite response delete", "response_id", responseID)
	return h.handleMeetingTypeDelete(ctx, key, responseID, []byte(responseID), meetingDeleteConfig{
		indexerSubject:   "lfx.index.v1_meeting_rsvp",
		tombstoneKeyFmts: []string{"v1_invite_responses.%s"},
	})
}

// mapInviteResponseType maps v1 invite response type to v2 invite response type
func mapInviteResponseType(inviteResponseType string) (string, error) {
	switch strings.ToUpper(inviteResponseType) {
	case "ACCEPTED":
		return "accepted", nil
	case "TENTATIVE":
		return "maybe", nil
	case "DECLINED":
		return "declined", nil
	}
	return "", fmt.Errorf("invalid invite response type: %s", inviteResponseType)
}

// registrantMappingData holds the encoded data for a registrant mapping.
type registrantMappingData struct {
	UID       string `json:"uid"`
	Username  string `json:"username"`
	MeetingID string `json:"meeting_id"`
	// PrincipalAuthoritative is true when Username is exactly the principal the registrant
	// handlers hold an FGA member tuple for on the meeting ("" meaning none was granted).
	// Mappings without it — the legacy "1" sentinel, pipe-delimited values, and JSON written
	// before this field existed — may carry an empty username for a registrant whose access
	// was granted from user_id, so an empty username there does not mean "nothing to revoke".
	PrincipalAuthoritative bool `json:"principal_authoritative,omitempty"`
}

// buildRegistrantMappingValue encodes uid, username, and meetingID as JSON
// so they can be recovered on delete and on subsequent updates without an extra lookup.
// Uses JSON encoding to safely handle usernames containing special characters like "|".
func buildRegistrantMappingValue(uid, username, meetingID string) string {
	b, _ := json.Marshal(registrantMappingData{UID: uid, Username: username, MeetingID: meetingID})
	return string(b)
}

// buildAuthoritativeRegistrantMappingValue is buildRegistrantMappingValue for a username that
// is exactly the principal granted on the meeting, so delete can trust an empty one.
func buildAuthoritativeRegistrantMappingValue(uid, username, meetingID string) string {
	b, _ := json.Marshal(registrantMappingData{UID: uid, Username: username, MeetingID: meetingID, PrincipalAuthoritative: true})
	return string(b)
}

// decodeRegistrantMapping decodes a value written by buildRegistrantMappingValue or
// buildAuthoritativeRegistrantMappingValue. Supports JSON (primary) and legacy pipe-delimited
// format (uid|username|meetingID) for backward compatibility. Returns the zero value when the
// value is in an unrecognised format (e.g. the old "1" sentinel written before username
// tracking was added).
func decodeRegistrantMapping(value string) registrantMappingData {
	// Try JSON format first
	if strings.HasPrefix(value, "{") {
		var d registrantMappingData
		if err := json.Unmarshal([]byte(value), &d); err == nil {
			return d
		}
	}
	// Legacy pipe-delimited: uid|username|meetingID
	parts := strings.SplitN(value, "|", 3)
	if len(parts) == 3 {
		return registrantMappingData{UID: parts[0], Username: parts[1], MeetingID: parts[2]}
	}
	return registrantMappingData{}
}

// parseRegistrantMappingValue is decodeRegistrantMapping returning only uid, username and meetingID.
func parseRegistrantMappingValue(value string) (uid, username, meetingID string) {
	d := decodeRegistrantMapping(value)
	return d.UID, d.Username, d.MeetingID
}

// resolveRegistrantPrincipal returns the username the create path grants FGA access to for
// the v1 registrant record: its username field or, when that is blank, the lf_sso of its
// user_id via V1UserLookup — the same resolution convertMapToRegistrantData performs.
//
// known is false when the principal cannot be determined (no record, or a user_id that does
// not resolve); "" with known=true means the record names no principal, so none was granted.
// retry is true when the user lookup failed transiently.
func (h *EventHandlers) resolveRegistrantPrincipal(
	ctx context.Context,
	logger *slog.Logger,
	record map[string]any,
) (username string, known, retry bool) {
	if record == nil {
		return "", false, false
	}
	if username := utils.GetString(record["username"]); username != "" {
		return username, true, false
	}
	userID := utils.GetString(record["user_id"])
	if userID == "" {
		return "", true, false
	}
	v1User, err := h.userLookup.LookupUser(ctx, userID)
	if err != nil {
		if !errors.Is(err, jetstream.ErrKeyNotFound) && isTransientError(err) {
			logger.With(logging.ErrKey, err).WarnContext(ctx, "transient error resolving registrant principal from user_id, will retry")
			return "", false, true
		}
		logger.With(logging.ErrKey, err).WarnContext(ctx, "failed to resolve registrant principal from user_id")
		return "", false, false
	}
	if v1User == nil {
		return "", false, false
	}
	return v1User.Username, true, false
}

// legacyRegistrantPrincipals returns every principal the registrant handlers could have
// granted for a registrant behind a legacy mapping: the principal, resolved as
// convertMapToRegistrantData does, of the given record and of every revision of key the
// v1-objects bucket retains. The history matters because the record that produced a grant
// may differ from the current one (a changed user_id or username), and because a hard KV
// DEL/PURGE carries no record at all. It also returns the first meeting_id found.
//
// known is false when no record is available or any of them cannot be resolved; grants made
// from revisions the bucket no longer retains cannot be named either way. retry is true for
// transient KV or lookup failures.
func (h *EventHandlers) legacyRegistrantPrincipals(
	ctx context.Context,
	logger *slog.Logger,
	key string,
	current map[string]any,
) (principals []string, meetingID string, known, retry bool) {
	var records []map[string]any
	if current != nil {
		records = append(records, current)
	}
	known = true
	entries, err := h.v1ObjectsKV.History(ctx, key)
	if err != nil && !errors.Is(err, jetstream.ErrKeyNotFound) {
		logger.With(logging.ErrKey, err).WarnContext(ctx, "transient error reading v1 registrant history, will retry")
		return nil, "", false, true
	}
	for i := len(entries) - 1; i >= 0; i-- {
		if entries[i].Operation() != jetstream.KeyValuePut {
			continue
		}
		data, decErr := decodeData(entries[i].Value())
		if decErr != nil {
			known = false
			continue
		}
		records = append(records, data)
	}
	if len(records) == 0 {
		return nil, "", false, false
	}

	seen := map[string]bool{}
	resolved := map[string]bool{}
	for _, record := range records {
		if meetingID == "" {
			meetingID = utils.GetString(record["meeting_id"])
		}
		identity := utils.GetString(record["username"]) + "\x00" + utils.GetString(record["user_id"])
		if resolved[identity] {
			continue
		}
		resolved[identity] = true
		username, ok, retry := h.resolveRegistrantPrincipal(ctx, logger, record)
		if retry {
			return nil, "", false, true
		}
		known = known && ok
		if username != "" && !seen[username] {
			seen[username] = true
			principals = append(principals, username)
		}
	}
	return principals, meetingID, known, false
}
