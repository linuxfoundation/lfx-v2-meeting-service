// Copyright The Linux Foundation and each contributor to LFX.
// SPDX-License-Identifier: MIT

package idmapper

import (
	"context"
	"errors"
	"testing"

	"github.com/linuxfoundation/lfx-v2-meeting-service/internal/domain"
	"github.com/nats-io/nats.go/jetstream"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestParticipantAliasesNeverFallBackToHelper(t *testing.T) {
	mapper := &NATSMapper{}
	for name, lookup := range map[string]func(context.Context, string) (string, error){
		"invitee":                 mapper.MapInviteeIDToParticipantV2,
		"attendee":                mapper.MapAttendeeIDToParticipantV2,
		"participant to invitee":  mapper.MapParticipantV2ToInviteeID,
		"participant to attendee": mapper.MapParticipantV2ToAttendeeID,
	} {
		t.Run(name, func(t *testing.T) {
			_, err := lookup(context.Background(), "test-id")
			require.Error(t, err)
			require.Equal(t, domain.ErrorTypeUnavailable, domain.GetErrorType(err))
			_, err = lookup(context.Background(), "")
			require.Equal(t, domain.ErrorTypeValidation, domain.GetErrorType(err))
		})
	}
}

// The owning project SFID from the committee mapping reply is what CreateMeeting
// uses to bind a committee-authorized create to the committee's own project.
func TestParseCommitteeMapping(t *testing.T) {
	t.Run("returns project and committee SFIDs", func(t *testing.T) {
		project, committee, err := parseCommitteeMapping("a0P000000PROJSFID1EAC:a0C000000COMMSFID01AC")
		require.NoError(t, err)
		assert.Equal(t, "a0P000000PROJSFID1EAC", project)
		assert.Equal(t, "a0C000000COMMSFID01AC", committee)
	})

	t.Run("returns an empty project when the reply has no project SFID", func(t *testing.T) {
		project, committee, err := parseCommitteeMapping("a0C000000COMMSFID01AC")
		require.NoError(t, err)
		assert.Empty(t, project)
		assert.Equal(t, "a0C000000COMMSFID01AC", committee)
	})

	t.Run("rejects malformed replies", func(t *testing.T) {
		for _, reply := range []string{"a:b:c", "a0P000000PROJSFID1EAC:"} {
			_, _, err := parseCommitteeMapping(reply)
			assert.Error(t, err, reply)
		}
	})
}

// The reply classification decides retry behavior in the event handlers: validation
// errors (missing or deleted mapping) are skipped or degraded, anything else is retried.
func TestParseLookupReply(t *testing.T) {
	const key = "committee.sfid.a0C000000COMMSFID01AC"

	t.Run("returns the mapped ID", func(t *testing.T) {
		got, err := parseLookupReply(key, "00000000-0000-0000-0000-000000000001")
		require.NoError(t, err)
		assert.Equal(t, "00000000-0000-0000-0000-000000000001", got)
	})

	t.Run("empty reply is a validation error that is not a tombstone", func(t *testing.T) {
		_, err := parseLookupReply(key, "")
		require.Error(t, err)
		assert.Equal(t, domain.ErrorTypeValidation, domain.GetErrorType(err))
		assert.False(t, errors.Is(err, domain.ErrMappingTombstoned))
	})

	t.Run("tombstoned reply is a validation error wrapping ErrMappingTombstoned", func(t *testing.T) {
		_, err := parseLookupReply(key, "error: mapping_tombstoned")
		require.Error(t, err)
		assert.Equal(t, domain.ErrorTypeValidation, domain.GetErrorType(err))
		assert.True(t, errors.Is(err, domain.ErrMappingTombstoned))
	})

	t.Run("other error replies stay unavailable", func(t *testing.T) {
		for _, reply := range []string{"error: store unavailable", "error: mapping_tombstoned_extra", "error: "} {
			_, err := parseLookupReply(key, reply)
			require.Error(t, err, reply)
			assert.Equal(t, domain.ErrorTypeUnavailable, domain.GetErrorType(err), reply)
			assert.False(t, errors.Is(err, domain.ErrMappingTombstoned), reply)
		}
	})
}

type invalidKeyState struct{}

func (invalidKeyState) Get(context.Context, string) (jetstream.KeyValueEntry, error) {
	return nil, jetstream.ErrInvalidKey
}
func (invalidKeyState) Ready(context.Context) error { return nil }
func (invalidKeyState) Close()                      {}

func TestParticipantAliasInvalidKeyIsAValidationError(t *testing.T) {
	mapper := &NATSMapper{state: invalidKeyState{}}
	_, err := mapper.lookupParticipantAlias(context.Background(), "bad id with spaces")
	require.Equal(t, domain.ErrorTypeValidation, domain.GetErrorType(err))
}
