// Copyright The Linux Foundation and each contributor to LFX.
// SPDX-License-Identifier: MIT

package itx

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestFormatParticipantETag(t *testing.T) {
	tests := []struct {
		name         string
		invitee      string
		hasInvitee   bool
		attendee     string
		hasAttendee  bool
		expectedETag string
	}{
		{"both records", "7", true, "3", true, "i7.a3"},
		{"invitee only", "7", true, "", false, "i7"},
		{"attendee only", "", false, "3", true, "a3"},
		{"quoted ITX ETags", `"7"`, true, `"3"`, true, "i7.a3"},
		{"a missing invitee ETag leaves none", "", true, "3", true, ""},
		{"a missing attendee ETag leaves none", "7", true, "", true, ""},
		{"neither record", "", false, "", false, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.Equal(t, tt.expectedETag, formatParticipantETag(tt.invitee, tt.hasInvitee, tt.attendee, tt.hasAttendee))
		})
	}
}

func TestParseParticipantIfMatch(t *testing.T) {
	t.Run("an empty value is no precondition", func(t *testing.T) {
		parsed, err := parseParticipantIfMatch("  ")
		require.NoError(t, err)
		assert.False(t, parsed.present)
	})

	t.Run("valid values", func(t *testing.T) {
		tests := []struct {
			value       string
			invitee     string
			hasInvitee  bool
			attendee    string
			hasAttendee bool
		}{
			{"i7.a3", "7", true, "3", true},
			{"a3.i7", "7", true, "3", true},
			{`"i7.a3"`, "7", true, "3", true},
			{"i0", "0", true, "", false},
			{"a12", "", false, "12", true},
		}
		for _, tt := range tests {
			parsed, err := parseParticipantIfMatch(tt.value)
			require.NoError(t, err, tt.value)
			assert.True(t, parsed.present)
			assert.Equal(t, tt.invitee, parsed.invitee, tt.value)
			assert.Equal(t, tt.hasInvitee, parsed.hasInvitee, tt.value)
			assert.Equal(t, tt.attendee, parsed.attendee, tt.value)
			assert.Equal(t, tt.hasAttendee, parsed.hasAttendee, tt.value)
		}
	})

	t.Run("values that are not a participant ETag", func(t *testing.T) {
		for _, value := range []string{"*", "7", `W/"i7"`, "i", "i7.", ".i7", "i7.i8", "a1.a2", "i7.a3.i4", "x7", "i-7", "i7a3", "i 7"} {
			_, err := parseParticipantIfMatch(value)
			assert.Error(t, err, value)
		}
	})
}

func TestParticipantIfMatchRevisions(t *testing.T) {
	t.Run("without a precondition both are empty", func(t *testing.T) {
		invitee, err := participantIfMatch{}.inviteeRevision()
		require.NoError(t, err)
		assert.Empty(t, invitee)
		attendee, err := participantIfMatch{}.attendeeRevision()
		require.NoError(t, err)
		assert.Empty(t, attendee)
	})

	t.Run("a precondition without the record is stale", func(t *testing.T) {
		parsed, err := parseParticipantIfMatch("i7")
		require.NoError(t, err)
		_, err = parsed.attendeeRevision()
		assert.Error(t, err)
		invitee, err := parsed.inviteeRevision()
		require.NoError(t, err)
		assert.Equal(t, "7", invitee)
	})
}
