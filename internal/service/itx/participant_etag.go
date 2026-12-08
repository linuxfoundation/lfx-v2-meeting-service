// Copyright The Linux Foundation and each contributor to LFX.
// SPDX-License-Identifier: MIT

package itx

import (
	"strings"

	"github.com/linuxfoundation/lfx-v2-meeting-service/internal/domain"
)

// A participant is a merged view of two ITX records, an invitee and an attendee, and each has its own revision.
// The ETag of a participant combines the revisions of the records that exist: `i7.a3` for an invitee at
// revision 7 and an attendee at revision 3, `i7` for a participant with only an invitee, `a3` for one with only
// an attendee. The client treats it as opaque and sends it back unchanged as If-Match; the service splits it and
// sends each part to ITX as the If-Match of the record it writes. ITX itself only ever sees a single revision.
const (
	inviteeETagPrefix  = "i"
	attendeeETagPrefix = "a"
	participantETagSep = "."
)

// formatParticipantETag builds the participant ETag from the ETag ITX returned for the invitee and for the
// attendee. A record the participant does not have is left out. It returns "" when a record that exists came back
// without an ETag, which is what an ITX that does not return revisions yet does: a partial value would be a
// precondition that can never match, so none is sent.
func formatParticipantETag(inviteeETag string, hasInvitee bool, attendeeETag string, hasAttendee bool) string {
	parts := make([]string, 0, 2)
	if hasInvitee {
		revision := trimETag(inviteeETag)
		if revision == "" {
			return ""
		}
		parts = append(parts, inviteeETagPrefix+revision)
	}
	if hasAttendee {
		revision := trimETag(attendeeETag)
		if revision == "" {
			return ""
		}
		parts = append(parts, attendeeETagPrefix+revision)
	}
	return strings.Join(parts, participantETagSep)
}

// participantIfMatch is a parsed If-Match of a participant update.
type participantIfMatch struct {
	// present is false when the caller sent no If-Match, which makes the update unconditional.
	present     bool
	invitee     string
	hasInvitee  bool
	attendee    string
	hasAttendee bool
}

// parseParticipantIfMatch parses the If-Match of a participant update. An empty value means no precondition. The
// wildcard, a weak value, an unknown part, a part repeated or a revision that is not a number are validation
// errors, so that a value that is not a participant ETag is never silently treated as no precondition.
func parseParticipantIfMatch(value string) (participantIfMatch, error) {
	value = strings.TrimSpace(value)
	if value == "" {
		return participantIfMatch{}, nil
	}
	if strings.HasPrefix(value, "W/") || value == "*" {
		return participantIfMatch{}, domain.NewValidationError("If-Match must be the ETag of a GET of the participant")
	}
	value = trimETag(value)

	parsed := participantIfMatch{present: true}
	parts := strings.Split(value, participantETagSep)
	if len(parts) > 2 {
		return participantIfMatch{}, domain.NewValidationError("If-Match is not a participant ETag")
	}
	for _, part := range parts {
		if len(part) < 2 || !isDecimal(part[1:]) {
			return participantIfMatch{}, domain.NewValidationError("If-Match is not a participant ETag")
		}
		switch part[:1] {
		case inviteeETagPrefix:
			if parsed.hasInvitee {
				return participantIfMatch{}, domain.NewValidationError("If-Match is not a participant ETag")
			}
			parsed.invitee, parsed.hasInvitee = part[1:], true
		case attendeeETagPrefix:
			if parsed.hasAttendee {
				return participantIfMatch{}, domain.NewValidationError("If-Match is not a participant ETag")
			}
			parsed.attendee, parsed.hasAttendee = part[1:], true
		default:
			return participantIfMatch{}, domain.NewValidationError("If-Match is not a participant ETag")
		}
	}
	return parsed, nil
}

// inviteeRevision returns the If-Match to send to ITX for an update of the invitee. Without a precondition it is
// empty. A precondition that does not name an invitee was read when the participant had none, so the invitee has
// been added since and the update is stale.
func (m participantIfMatch) inviteeRevision() (string, error) {
	if !m.present {
		return "", nil
	}
	if !m.hasInvitee {
		return "", domain.NewPreconditionFailedError("the participant changed since it was read: it has an invitee now")
	}
	return m.invitee, nil
}

// attendeeRevision is inviteeRevision for the attendee.
func (m participantIfMatch) attendeeRevision() (string, error) {
	if !m.present {
		return "", nil
	}
	if !m.hasAttendee {
		return "", domain.NewPreconditionFailedError("the participant changed since it was read: it has an attendee now")
	}
	return m.attendee, nil
}

// trimETag removes the quotes of an entity tag, so that `7` and `"7"` are the same revision.
func trimETag(etag string) string {
	return strings.Trim(strings.TrimSpace(etag), `"`)
}

func isDecimal(s string) bool {
	if s == "" {
		return false
	}
	for _, r := range s {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}
