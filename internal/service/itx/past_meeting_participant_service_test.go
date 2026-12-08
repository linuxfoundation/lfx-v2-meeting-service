// Copyright The Linux Foundation and each contributor to LFX.
// SPDX-License-Identifier: MIT

package itx

import (
	"context"
	"errors"
	"fmt"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/linuxfoundation/lfx-v2-meeting-service/internal/domain"
	"github.com/linuxfoundation/lfx-v2-meeting-service/internal/domain/models"
	"github.com/linuxfoundation/lfx-v2-meeting-service/pkg/models/itx"
)

// fakeParticipantClient records the create/update/delete calls made through it so
// tests can pin down created_by / updated_by stamping across both invitee and
// attendee paths.
type fakeParticipantClient struct {
	domain.ITXPastMeetingParticipantClient

	inviteeCreateReq  *itx.CreateInviteeRequest
	inviteeUpdateReq  *itx.UpdateInviteeRequest
	attendeeCreateReq *itx.CreateAttendeeRequest
	attendeeUpdateReq *itx.UpdateAttendeeRequest

	// children is what GetPastMeetingParticipantIDs reports; nil means the past
	// meeting owns invitee and attendee "p-1", the IDs participantIDMapper
	// resolves participant "p-1" to. childrenErr fails the lookup instead.
	children    *itx.PastMeetingParticipantIDs
	childrenErr error

	// getInvitee and getAttendee are what GetInvitee and GetAttendee return, with getInviteeErr and getAttendeeErr
	// failing them instead. GetAttendee fails when neither is set.
	getInvitee     *itx.InviteeResponse
	getInviteeErr  error
	getAttendee    *itx.AttendeeResponse
	getAttendeeErr error

	// inviteeUpdateErr fails UpdateInvitee, as ITX does with a conflict.
	inviteeUpdateErr error

	// Child IDs passed to the ITX calls that target an existing record.
	inviteeUpdates  []string
	inviteeDeletes  []string
	attendeeGets    []string
	attendeeUpdates []string
	attendeeDeletes []string
}

func (f *fakeParticipantClient) GetPastMeetingParticipantIDs(_ context.Context, _ string) (*itx.PastMeetingParticipantIDs, error) {
	if f.childrenErr != nil {
		return nil, f.childrenErr
	}
	if f.children != nil {
		return f.children, nil
	}
	return pastMeetingParticipantIDs([]string{"p-1"}, []string{"p-1"}), nil
}

// pastMeetingParticipantIDs builds the ITX past meeting child-ID view.
func pastMeetingParticipantIDs(inviteeIDs, attendeeIDs []string) *itx.PastMeetingParticipantIDs {
	ids := &itx.PastMeetingParticipantIDs{}
	for _, id := range inviteeIDs {
		ids.Invitees = append(ids.Invitees, struct {
			UUID string `json:"uuid"`
		}{UUID: id})
	}
	for _, id := range attendeeIDs {
		ids.Attendees = append(ids.Attendees, struct {
			ID string `json:"id"`
		}{ID: id})
	}
	return ids
}

func (f *fakeParticipantClient) CreateInvitee(_ context.Context, _ string, req *itx.CreateInviteeRequest) (*itx.InviteeResponse, error) {
	f.inviteeCreateReq = req
	return &itx.InviteeResponse{UUID: "invitee-1"}, nil
}

func (f *fakeParticipantClient) UpdateInvitee(_ context.Context, _, inviteeID string, req *itx.UpdateInviteeRequest) (*itx.InviteeResponse, error) {
	f.inviteeUpdates = append(f.inviteeUpdates, inviteeID)
	f.inviteeUpdateReq = req
	if f.inviteeUpdateErr != nil {
		return nil, f.inviteeUpdateErr
	}
	return &itx.InviteeResponse{UUID: "invitee-1"}, nil
}

func (f *fakeParticipantClient) DeleteInvitee(_ context.Context, _, inviteeID string) error {
	f.inviteeDeletes = append(f.inviteeDeletes, inviteeID)
	return nil
}

func (f *fakeParticipantClient) CreateAttendee(_ context.Context, _ string, req *itx.CreateAttendeeRequest) (*itx.AttendeeResponse, error) {
	f.attendeeCreateReq = req
	return &itx.AttendeeResponse{ID: "attendee-1"}, nil
}

func (f *fakeParticipantClient) UpdateAttendee(_ context.Context, _, attendeeID string, req *itx.UpdateAttendeeRequest) (*itx.AttendeeResponse, error) {
	f.attendeeUpdates = append(f.attendeeUpdates, attendeeID)
	f.attendeeUpdateReq = req
	return &itx.AttendeeResponse{ID: "attendee-1"}, nil
}

func (f *fakeParticipantClient) DeleteAttendee(_ context.Context, _, attendeeID string) error {
	f.attendeeDeletes = append(f.attendeeDeletes, attendeeID)
	return nil
}

func (f *fakeParticipantClient) GetInvitee(_ context.Context, _, _ string) (*itx.InviteeResponse, error) {
	if f.getInviteeErr != nil {
		return nil, f.getInviteeErr
	}
	if f.getInvitee != nil {
		return f.getInvitee, nil
	}
	return nil, errors.New("fakeParticipantClient: GetInvitee not configured")
}

func (f *fakeParticipantClient) GetAttendee(_ context.Context, _, attendeeID string) (*itx.AttendeeResponse, error) {
	f.attendeeGets = append(f.attendeeGets, attendeeID)
	if f.getAttendeeErr != nil {
		return nil, f.getAttendeeErr
	}
	if f.getAttendee != nil {
		return f.getAttendee, nil
	}
	return nil, errors.New("fakeParticipantClient: GetAttendee not configured")
}

// participantIDMapper lets tests toggle whether the invitee / attendee mappings
// resolve, which is how the participant service decides between create and update
// paths on an update request.
type participantIDMapper struct {
	noOpIDMapper
	inviteeExists  bool
	attendeeExists bool
}

func (m participantIDMapper) MapParticipantV2ToInviteeID(_ context.Context, v2UID string) (string, error) {
	if !m.inviteeExists {
		return "", nil
	}
	return v2UID, nil
}
func (m participantIDMapper) MapParticipantV2ToAttendeeID(_ context.Context, v2UID string) (string, error) {
	if !m.attendeeExists {
		return "", nil
	}
	return v2UID, nil
}

func TestPastMeetingParticipantService_CreateParticipant_StampsCreatedBy(t *testing.T) {
	// Ticket flagged that CreateInviteeRequest and CreateAttendeeRequest didn't even
	// have created_by fields. These tests pin down that both are populated from the
	// authenticated principal.

	client := &fakeParticipantClient{}
	reader := &fakeUserMetadataReader{profile: &domain.UserProfile{
		Username: "alice", Name: "Alice", Email: "alice@example.com",
	}}
	svc := NewPastMeetingParticipantService(client, noOpIDMapper{}, reader)

	_, err := svc.CreateParticipant(
		ctxWithPrincipal("alice", ""),
		"pm-1",
		true, true,
		&itx.CreateInviteeRequest{PrimaryEmail: "invitee@example.com"},
		&itx.CreateAttendeeRequest{Email: "invitee@example.com"},
	)
	require.NoError(t, err)

	require.NotNil(t, client.inviteeCreateReq.CreatedBy)
	assert.Equal(t, "alice", client.inviteeCreateReq.CreatedBy.Username)
	assert.Equal(t, "Alice", client.inviteeCreateReq.CreatedBy.Name)

	require.NotNil(t, client.attendeeCreateReq.CreatedBy)
	assert.Equal(t, "alice", client.attendeeCreateReq.CreatedBy.Username)
}

func TestPastMeetingParticipantService_UpdateParticipant_StampsUpdatedByOnExistingRecords(t *testing.T) {
	client := &fakeParticipantClient{}
	reader := &fakeUserMetadataReader{profile: &domain.UserProfile{Username: "bob"}}
	svc := NewPastMeetingParticipantService(
		client,
		participantIDMapper{inviteeExists: true, attendeeExists: true},
		reader,
	)

	trueVal := true
	_, err := svc.UpdateParticipant(
		ctxWithPrincipal("bob", ""),
		&models.UpdatePastMeetingParticipant{
			PastMeetingID: "pm-1",
			ParticipantID: "p-1",
			IsInvited:     &trueVal,
			IsAttended:    &trueVal,
		},
		&itx.UpdateInviteeRequest{FirstName: "Bob", LastName: "Test"},
		&itx.UpdateAttendeeRequest{Org: "Corp"},
	)
	require.NoError(t, err)

	require.NotNil(t, client.inviteeUpdateReq, "invitee update should have been called")
	require.NotNil(t, client.inviteeUpdateReq.UpdatedBy)
	assert.Equal(t, "bob", client.inviteeUpdateReq.UpdatedBy.Username)

	require.NotNil(t, client.attendeeUpdateReq, "attendee update should have been called")
	require.NotNil(t, client.attendeeUpdateReq.UpdatedBy)
	assert.Equal(t, "bob", client.attendeeUpdateReq.UpdatedBy.Username)
}

func TestPastMeetingParticipantService_UpdateParticipant_StampsCreatedByOnMissingRecords(t *testing.T) {
	// Update path: when the underlying invitee / attendee doesn't yet exist, the
	// service creates it. Those creation calls must stamp created_by, not
	// updated_by, since ITX treats them as fresh records.

	client := &fakeParticipantClient{children: pastMeetingParticipantIDs(nil, nil)}
	reader := &fakeUserMetadataReader{profile: &domain.UserProfile{Username: "carol"}}
	svc := NewPastMeetingParticipantService(
		client,
		participantIDMapper{inviteeExists: false, attendeeExists: false},
		reader,
	)

	trueVal := true
	_, err := svc.UpdateParticipant(
		ctxWithPrincipal("carol", ""),
		&models.UpdatePastMeetingParticipant{
			PastMeetingID: "pm-1",
			ParticipantID: "p-1",
			IsInvited:     &trueVal,
			IsAttended:    &trueVal,
		},
		&itx.UpdateInviteeRequest{FirstName: "Carol", LastName: "Test", PrimaryEmail: "carol@example.com"},
		&itx.UpdateAttendeeRequest{Org: "Corp"},
	)
	require.NoError(t, err)

	require.NotNil(t, client.inviteeCreateReq, "should fall back to create when invitee doesn't exist")
	require.NotNil(t, client.inviteeCreateReq.CreatedBy)
	assert.Equal(t, "carol", client.inviteeCreateReq.CreatedBy.Username)

	require.NotNil(t, client.attendeeCreateReq, "should fall back to create when attendee doesn't exist")
	require.NotNil(t, client.attendeeCreateReq.CreatedBy)
	assert.Equal(t, "carol", client.attendeeCreateReq.CreatedBy.Username)
}

func TestPastMeetingParticipantService_UpdateParticipant_ResolvesRequesterOnce(t *testing.T) {
	// Regression guard for the pattern where each helper independently called
	// buildRequestingUser. ResolveProfile is a NATS request with a 2s timeout, so
	// firing it twice per update (once for invitee, once for attendee) could add up
	// to 4s of latency and could produce inconsistent stamps if one lookup returned
	// a full profile and the other timed out. UpdateParticipant now resolves the
	// requester once and threads it down.

	assertSingleResolve := func(t *testing.T, mapper participantIDMapper, inviteeReq *itx.UpdateInviteeRequest, attendeeReq *itx.UpdateAttendeeRequest) {
		t.Helper()
		client := &fakeParticipantClient{}
		reader := &fakeUserMetadataReader{profile: &domain.UserProfile{Username: "dana", Name: "Dana"}}
		svc := NewPastMeetingParticipantService(client, mapper, reader)

		trueVal := true
		_, err := svc.UpdateParticipant(
			ctxWithPrincipal("dana", ""),
			&models.UpdatePastMeetingParticipant{
				PastMeetingID: "pm-1",
				ParticipantID: "p-1",
				IsInvited:     &trueVal,
				IsAttended:    &trueVal,
			},
			inviteeReq,
			attendeeReq,
		)
		require.NoError(t, err)
		assert.Equal(t, []string{"dana"}, reader.calls,
			"UpdateParticipant must resolve the requester once and share it across the invitee and attendee paths")
	}

	t.Run("both records exist (double update)", func(t *testing.T) {
		assertSingleResolve(t,
			participantIDMapper{inviteeExists: true, attendeeExists: true},
			&itx.UpdateInviteeRequest{FirstName: "D", LastName: "T"},
			&itx.UpdateAttendeeRequest{Org: "Corp"},
		)
	})

	t.Run("neither record exists (double create-from-update fallback)", func(t *testing.T) {
		assertSingleResolve(t,
			participantIDMapper{inviteeExists: false, attendeeExists: false},
			&itx.UpdateInviteeRequest{FirstName: "D", LastName: "T", PrimaryEmail: "d@example.com"},
			&itx.UpdateAttendeeRequest{Org: "Corp"},
		)
	})

	t.Run("mixed (update invitee, create attendee)", func(t *testing.T) {
		assertSingleResolve(t,
			participantIDMapper{inviteeExists: true, attendeeExists: false},
			&itx.UpdateInviteeRequest{FirstName: "D", LastName: "T"},
			&itx.UpdateAttendeeRequest{Org: "Corp"},
		)
	})
}

func TestMergeParticipantResponses_CarriesAttendeeReconciliationFields(t *testing.T) {
	attendee := &itx.AttendeeResponse{
		ID:                "attendee-1",
		IsVerified:        true,
		IsUnknown:         false,
		IsAIReconciled:    true,
		IsAutoMatched:     true,
		ZoomUserName:      "Alice Example (Zoom)",
		MappedInviteeName: "Alice Example",
	}

	unified := mergeParticipantResponses("mtg-1-occ-1", nil, attendee, false, true)

	assert.True(t, unified.IsVerified)
	assert.True(t, unified.IsAIReconciled)
	assert.True(t, unified.IsAutoMatched)
	assert.Equal(t, "Alice Example (Zoom)", unified.ZoomUserName)
	assert.Equal(t, "Alice Example", unified.MappedInviteeName)
}

func TestPastMeetingParticipantService_UpdateParticipant_CarriesReconciliationFieldsOnAttendeeCreate(t *testing.T) {
	// When an update targets an attendee that doesn't exist yet, the service falls
	// back to creating one. Reconciliation fields set on the update request must
	// survive that create fallback, not just a straight update.

	client := &fakeParticipantClient{children: pastMeetingParticipantIDs(nil, nil)}
	reader := &fakeUserMetadataReader{profile: &domain.UserProfile{Username: "erin"}}
	svc := NewPastMeetingParticipantService(
		client,
		participantIDMapper{inviteeExists: true, attendeeExists: false},
		reader,
	)

	trueVal := true
	zoomUserName := "Erin (Zoom)"
	mappedInviteeName := "Erin Test"
	_, err := svc.UpdateParticipant(
		ctxWithPrincipal("erin", ""),
		&models.UpdatePastMeetingParticipant{
			PastMeetingID: "pm-1",
			ParticipantID: "p-1",
			IsInvited:     &trueVal,
			IsAttended:    &trueVal,
		},
		&itx.UpdateInviteeRequest{FirstName: "Erin", LastName: "Test"},
		&itx.UpdateAttendeeRequest{
			IsAIReconciled:    &trueVal,
			IsAutoMatched:     &trueVal,
			ZoomUserName:      &zoomUserName,
			MappedInviteeName: &mappedInviteeName,
		},
	)
	require.NoError(t, err)

	require.NotNil(t, client.attendeeCreateReq, "should fall back to create when attendee doesn't exist")
	assert.True(t, client.attendeeCreateReq.IsAIReconciled)
	assert.True(t, client.attendeeCreateReq.IsAutoMatched)
	assert.Equal(t, "Erin (Zoom)", client.attendeeCreateReq.ZoomUserName)
	assert.Equal(t, "Erin Test", client.attendeeCreateReq.MappedInviteeName)
}

func TestPastMeetingParticipantService_UpdateParticipant_CarriesIdentityFieldsOnAttendeeCreate(t *testing.T) {
	// Identity fields set on the update request (attaching a matched identity to
	// an attendee that doesn't exist yet) must survive the create fallback.

	client := &fakeParticipantClient{children: pastMeetingParticipantIDs(nil, nil)}
	reader := &fakeUserMetadataReader{profile: &domain.UserProfile{Username: "iris"}}
	svc := NewPastMeetingParticipantService(
		client,
		participantIDMapper{inviteeExists: true, attendeeExists: false},
		reader,
	)

	trueVal := true
	falseVal := false
	_, err := svc.UpdateParticipant(
		ctxWithPrincipal("iris", ""),
		&models.UpdatePastMeetingParticipant{
			PastMeetingID: "pm-1",
			ParticipantID: "p-1",
			IsInvited:     &trueVal,
			IsAttended:    &trueVal,
		},
		&itx.UpdateInviteeRequest{FirstName: "Iris", LastName: "Test"},
		&itx.UpdateAttendeeRequest{
			Name:      "Iris Test",
			Email:     "iris@example.com",
			LFSSO:     "iris",
			LFUserID:  "sf-002",
			IsUnknown: &falseVal,
		},
	)
	require.NoError(t, err)

	require.NotNil(t, client.attendeeCreateReq, "should fall back to create when attendee doesn't exist")
	assert.Equal(t, "Iris Test", client.attendeeCreateReq.Name)
	assert.Equal(t, "iris@example.com", client.attendeeCreateReq.Email)
	assert.Equal(t, "iris", client.attendeeCreateReq.LFSSO)
	assert.Equal(t, "sf-002", client.attendeeCreateReq.LFUserID)
	assert.False(t, client.attendeeCreateReq.IsUnknown)
}

func TestPastMeetingParticipantService_UpdateParticipant_EchoesIdentityFieldsOn204(t *testing.T) {
	// ITX returns 204 No Content on a successful attendee update, so the ITX client
	// returns (nil, nil). The synchronous API response must still reflect the
	// identity fields that were just persisted (e.g. a "Confirm Match" action)
	// instead of silently reporting zero values.

	client := &fake204ParticipantClient{}
	reader := &fakeUserMetadataReader{profile: &domain.UserProfile{Username: "jack"}}
	svc := NewPastMeetingParticipantService(
		client,
		participantIDMapper{inviteeExists: false, attendeeExists: true},
		reader,
	)

	trueVal := true
	falseVal := false
	resp, err := svc.UpdateParticipant(
		ctxWithPrincipal("jack", ""),
		&models.UpdatePastMeetingParticipant{
			PastMeetingID: "pm-1",
			ParticipantID: "p-1",
			IsAttended:    &trueVal,
		},
		nil,
		&itx.UpdateAttendeeRequest{
			Name:      "Jack Test",
			Email:     "jack@example.com",
			LFSSO:     "jack",
			LFUserID:  "sf-003",
			IsUnknown: &falseVal,
		},
	)
	require.NoError(t, err)
	require.NotNil(t, resp)

	assert.Equal(t, "Jack Test", resp.FirstName)
	assert.Equal(t, "jack@example.com", resp.Email)
	assert.Equal(t, "jack", resp.Username)
	assert.Equal(t, "sf-003", resp.LFUserID)
	assert.False(t, resp.IsUnknown)
}

func TestPastMeetingParticipantService_UpdateParticipant_RefetchesIsUnknownOn204(t *testing.T) {
	// Regression test: an identity-only update that omits is_unknown must not
	// falsely collapse a previously-unknown attendee's is_unknown flag to false.
	// The 204 fallback must refetch ground truth via GetAttendee rather than
	// echoing the request, since a nil IsUnknown pointer means "don't change it",
	// not "set it to false".

	client := &fake204ParticipantClient{
		getAttendeeResp: &itx.AttendeeResponse{
			ID:        "attendee-1",
			Name:      "Karen Test",
			Email:     "karen@example.com",
			IsUnknown: true,
		},
	}
	reader := &fakeUserMetadataReader{profile: &domain.UserProfile{Username: "karen"}}
	svc := NewPastMeetingParticipantService(
		client,
		participantIDMapper{inviteeExists: false, attendeeExists: true},
		reader,
	)

	trueVal := true
	resp, err := svc.UpdateParticipant(
		ctxWithPrincipal("karen", ""),
		&models.UpdatePastMeetingParticipant{
			PastMeetingID: "pm-1",
			ParticipantID: "p-1",
			IsAttended:    &trueVal,
		},
		nil,
		&itx.UpdateAttendeeRequest{
			Name:  "Karen Test",
			Email: "karen@example.com",
			// IsUnknown intentionally omitted (nil): identity-only update.
		},
	)
	require.NoError(t, err)
	require.NotNil(t, resp)

	assert.True(t, resp.IsUnknown, "must reflect the persisted is_unknown value from the refetch, not falsely collapse the omitted field to false")
}

// fakeDegradedParticipantClient simulates the case where the pre-update snapshot
// (taken before the write) succeeds, but the post-update refetch (after the 204)
// fails - exercising the degraded-fallback merge path.
type fakeDegradedParticipantClient struct {
	fakeParticipantClient

	preUpdateResp   *itx.AttendeeResponse
	getAttendeeCall int
}

func (f *fakeDegradedParticipantClient) UpdateAttendee(_ context.Context, _, _ string, req *itx.UpdateAttendeeRequest) (*itx.AttendeeResponse, error) {
	f.attendeeUpdateReq = req
	return nil, nil
}

func (f *fakeDegradedParticipantClient) GetAttendee(_ context.Context, _, _ string) (*itx.AttendeeResponse, error) {
	f.getAttendeeCall++
	if f.getAttendeeCall == 1 {
		// The pre-update snapshot call.
		return f.preUpdateResp, nil
	}
	// The post-update refetch call - simulate a transient failure.
	return nil, errors.New("fakeDegradedParticipantClient: post-update refetch failed")
}

func TestPastMeetingParticipantService_UpdateParticipant_DegradedFallbackUsesPreUpdateSnapshot(t *testing.T) {
	// Regression test: when the post-update refetch fails after a 204, the
	// degraded-fallback response must not collapse an omitted (nil) field to its
	// Go zero value. It must instead carry forward the pre-update snapshot's true
	// persisted value, since the update never touched that field.

	client := &fakeDegradedParticipantClient{
		preUpdateResp: &itx.AttendeeResponse{
			ID:         "attendee-1",
			Email:      "laura@example.com",
			IsVerified: true,
			IsUnknown:  true,
		},
	}
	reader := &fakeUserMetadataReader{profile: &domain.UserProfile{Username: "laura"}}
	svc := NewPastMeetingParticipantService(
		client,
		participantIDMapper{inviteeExists: false, attendeeExists: true},
		reader,
	)

	trueVal := true
	resp, err := svc.UpdateParticipant(
		ctxWithPrincipal("laura", ""),
		&models.UpdatePastMeetingParticipant{
			PastMeetingID: "pm-1",
			ParticipantID: "p-1",
			IsAttended:    &trueVal,
		},
		nil,
		&itx.UpdateAttendeeRequest{
			Name: "Laura Test",
			// Email, IsVerified, and IsUnknown intentionally omitted: identity-only
			// update via a non-empty field (Name) that doesn't touch these.
		},
	)
	require.NoError(t, err)
	require.NotNil(t, resp)

	assert.True(t, resp.IsUnknown, "degraded fallback must carry the pre-update snapshot's true is_unknown value, not collapse the omitted field to false")
	assert.Equal(t, "laura@example.com", resp.Email, "degraded fallback must carry the pre-update snapshot's persisted email, not collapse the omitted scalar field to an empty string")
	assert.True(t, resp.IsVerified, "degraded fallback must carry the pre-update snapshot's persisted is_verified, not collapse the omitted scalar field to false")
}

func TestPastMeetingParticipantService_UpdateParticipant_ReconciliationOnlyDoesNotCreateAttendee(t *testing.T) {
	// A reconciliation-only update (isAttended == nil, i.e. no attendance status
	// change requested) against a participant with no existing attendee record
	// must not implicitly create one - there's nothing to reconcile yet.

	client := &fakeParticipantClient{children: pastMeetingParticipantIDs(nil, nil)}
	reader := &fakeUserMetadataReader{profile: &domain.UserProfile{Username: "frank"}}
	svc := NewPastMeetingParticipantService(
		client,
		participantIDMapper{inviteeExists: true, attendeeExists: false},
		reader,
	)

	trueVal := true
	_, err := svc.UpdateParticipant(
		ctxWithPrincipal("frank", ""),
		&models.UpdatePastMeetingParticipant{
			PastMeetingID: "pm-1",
			ParticipantID: "p-1",
			IsInvited:     &trueVal,
			// IsAttended intentionally omitted (nil): reconciliation-only update.
		},
		&itx.UpdateInviteeRequest{FirstName: "Frank", LastName: "Test"},
		&itx.UpdateAttendeeRequest{IsAIReconciled: &trueVal},
	)
	require.NoError(t, err)

	assert.Nil(t, client.attendeeCreateReq, "should not create an attendee for a reconciliation-only update")
	assert.Nil(t, client.attendeeUpdateReq, "should not update a non-existent attendee either")
}

// failingAttendeeUpdateClient simulates ITX rejecting an attendee update (e.g. a
// 4xx/5xx response) instead of the 204-no-content success case.
type failingAttendeeUpdateClient struct {
	fakeParticipantClient
}

func (f *failingAttendeeUpdateClient) UpdateAttendee(_ context.Context, _, _ string, _ *itx.UpdateAttendeeRequest) (*itx.AttendeeResponse, error) {
	return nil, errors.New("itx: attendee update rejected")
}

func TestPastMeetingParticipantService_UpdateParticipant_PropagatesAttendeeUpdateError(t *testing.T) {
	// If ITX fails to persist the attendee update, UpdateParticipant must
	// return an error instead of silently reporting a fake-successful response.

	client := &failingAttendeeUpdateClient{}
	reader := &fakeUserMetadataReader{profile: &domain.UserProfile{Username: "henry"}}
	svc := NewPastMeetingParticipantService(
		client,
		participantIDMapper{inviteeExists: false, attendeeExists: true},
		reader,
	)

	trueVal := true
	resp, err := svc.UpdateParticipant(
		ctxWithPrincipal("henry", ""),
		&models.UpdatePastMeetingParticipant{
			PastMeetingID: "pm-1",
			ParticipantID: "p-1",
			IsAttended:    &trueVal,
		},
		nil,
		&itx.UpdateAttendeeRequest{IsAIReconciled: &trueVal},
	)

	require.Error(t, err)
	assert.Nil(t, resp)
}

// failingInviteeUpdateClient simulates ITX rejecting an invitee update. It also
// tracks whether the attendee side was ever invoked, so tests can assert that
// UpdateParticipant aborts before issuing the attendee operation.
type failingInviteeUpdateClient struct {
	fakeParticipantClient
}

func (f *failingInviteeUpdateClient) UpdateInvitee(_ context.Context, _, _ string, _ *itx.UpdateInviteeRequest) (*itx.InviteeResponse, error) {
	return nil, errors.New("itx: invitee update rejected")
}

func TestPastMeetingParticipantService_UpdateParticipant_AbortsAttendeeOperationOnInviteeError(t *testing.T) {
	// If the invitee operation fails, UpdateParticipant must return before
	// attempting the attendee operation at all - running it anyway would
	// persist partial state and encourage a retry of an already-applied write.

	client := &failingInviteeUpdateClient{}
	reader := &fakeUserMetadataReader{profile: &domain.UserProfile{Username: "jack"}}
	svc := NewPastMeetingParticipantService(
		client,
		participantIDMapper{inviteeExists: true, attendeeExists: false},
		reader,
	)

	trueVal := true
	resp, err := svc.UpdateParticipant(
		ctxWithPrincipal("jack", ""),
		&models.UpdatePastMeetingParticipant{
			PastMeetingID: "pm-1",
			ParticipantID: "p-1",
			IsInvited:     &trueVal,
			IsAttended:    &trueVal,
		},
		&itx.UpdateInviteeRequest{FirstName: "Jack", LastName: "Test"},
		&itx.UpdateAttendeeRequest{IsAIReconciled: &trueVal},
	)

	require.Error(t, err)
	assert.Nil(t, resp)
	assert.Nil(t, client.attendeeCreateReq, "attendee operation must not run once the invitee operation has failed")
	assert.Nil(t, client.attendeeUpdateReq, "attendee operation must not run once the invitee operation has failed")
}

// failingAttendeeDeleteClient simulates ITX rejecting an attendee delete.
type failingAttendeeDeleteClient struct {
	fakeParticipantClient
}

func (f *failingAttendeeDeleteClient) DeleteAttendee(_ context.Context, _, _ string) error {
	return errors.New("itx: attendee delete rejected")
}

func TestPastMeetingParticipantService_UpdateParticipant_PropagatesAttendeeDeleteError(t *testing.T) {
	// If ITX fails to delete an attendee record on isAttended=false, the record
	// is still present in ITX and the response must not claim it was removed.

	client := &failingAttendeeDeleteClient{}
	reader := &fakeUserMetadataReader{profile: &domain.UserProfile{Username: "ivy"}}
	svc := NewPastMeetingParticipantService(
		client,
		participantIDMapper{attendeeExists: true},
		reader,
	)

	falseVal := false
	resp, err := svc.UpdateParticipant(
		ctxWithPrincipal("ivy", ""),
		&models.UpdatePastMeetingParticipant{
			PastMeetingID: "pm-1",
			ParticipantID: "p-1",
			IsAttended:    &falseVal,
		},
		nil,
		nil,
	)

	require.Error(t, err)
	assert.Nil(t, resp)
}

// mappingErrorIDMapper simulates a transient ID-mapper failure (e.g. NATS
// timeout) that must be distinguished from a genuine "not found".
type mappingErrorIDMapper struct {
	noOpIDMapper
}

func (m mappingErrorIDMapper) MapParticipantV2ToAttendeeID(_ context.Context, _ string) (string, error) {
	return "", domain.NewUnavailableError("v1-sync-helper lookup timed out")
}

func TestPastMeetingParticipantService_UpdateParticipant_PropagatesAttendeeMappingError(t *testing.T) {
	// A reconciliation-only update (isAttended == nil) must not silently succeed
	// when the ID mapper fails transiently - that failure must not be
	// indistinguishable from "attendee genuinely doesn't exist yet".

	client := &fakeParticipantClient{}
	reader := &fakeUserMetadataReader{profile: &domain.UserProfile{Username: "jack"}}
	svc := NewPastMeetingParticipantService(
		client,
		mappingErrorIDMapper{},
		reader,
	)

	trueVal := true
	resp, err := svc.UpdateParticipant(
		ctxWithPrincipal("jack", ""),
		&models.UpdatePastMeetingParticipant{
			PastMeetingID: "pm-1",
			ParticipantID: "p-1",
		},
		nil,
		&itx.UpdateAttendeeRequest{IsAIReconciled: &trueVal},
	)

	require.Error(t, err)
	assert.Nil(t, resp)
	assert.Nil(t, client.attendeeCreateReq, "must not create an attendee off a mapping error")
	assert.Nil(t, client.attendeeUpdateReq, "must not update off a mapping error")
}

func TestPastMeetingParticipantService_UpdateParticipant_BindsChildrenToPastMeeting(t *testing.T) {
	// Heimdall authorizes on the path past meeting only, so an invitee or
	// attendee ID - from the body or from the global participant mapping - that
	// belongs to another past meeting must never reach an ITX child call.
	trueVal, falseVal := true, false

	newSvc := func(client *fakeParticipantClient, mapper domain.IDMapper) *PastMeetingParticipantService {
		return NewPastMeetingParticipantService(client, mapper, &fakeUserMetadataReader{profile: &domain.UserProfile{Username: "lee"}})
	}
	assertNoChildCalls := func(t *testing.T, client *fakeParticipantClient) {
		t.Helper()
		assert.Empty(t, client.inviteeUpdates)
		assert.Empty(t, client.inviteeDeletes)
		assert.Empty(t, client.attendeeGets)
		assert.Empty(t, client.attendeeUpdates)
		assert.Empty(t, client.attendeeDeletes)
		assert.Nil(t, client.inviteeCreateReq)
		assert.Nil(t, client.attendeeCreateReq)
	}

	for _, isInvited := range []bool{true, false} {
		t.Run(fmt.Sprintf("foreign body invitee_id is not found (is_invited=%t)", isInvited), func(t *testing.T) {
			client := &fakeParticipantClient{}
			_, err := newSvc(client, participantIDMapper{}).UpdateParticipant(ctxWithPrincipal("lee", ""),
				&models.UpdatePastMeetingParticipant{
					PastMeetingID: "pm-1",
					ParticipantID: "p-1",
					InviteeID:     "foreign-invitee",
					IsInvited:     &isInvited,
				},
				&itx.UpdateInviteeRequest{FirstName: "Lee", LastName: "Test"},
				nil,
			)
			require.Error(t, err)
			assert.Equal(t, domain.ErrorTypeNotFound, domain.GetErrorType(err))
			assertNoChildCalls(t, client)
		})
	}

	for _, isAttended := range []*bool{&trueVal, &falseVal, nil} {
		label := "nil"
		if isAttended != nil {
			label = fmt.Sprint(*isAttended)
		}
		t.Run("foreign body attendee_id is not found (is_attended="+label+")", func(t *testing.T) {
			client := &fakeParticipantClient{}
			_, err := newSvc(client, participantIDMapper{}).UpdateParticipant(ctxWithPrincipal("lee", ""),
				&models.UpdatePastMeetingParticipant{
					PastMeetingID: "pm-1",
					ParticipantID: "p-1",
					AttendeeID:    "foreign-attendee",
					IsAttended:    isAttended,
				},
				nil,
				&itx.UpdateAttendeeRequest{IsAIReconciled: &trueVal},
			)
			require.Error(t, err)
			assert.Equal(t, domain.ErrorTypeNotFound, domain.GetErrorType(err))
			assertNoChildCalls(t, client)
		})
	}

	t.Run("foreign body attendee_id rejects before the invitee is deleted", func(t *testing.T) {
		client := &fakeParticipantClient{children: pastMeetingParticipantIDs([]string{"inv-1"}, nil)}
		_, err := newSvc(client, participantIDMapper{}).UpdateParticipant(ctxWithPrincipal("lee", ""),
			&models.UpdatePastMeetingParticipant{
				PastMeetingID: "pm-1",
				ParticipantID: "p-1",
				InviteeID:     "inv-1",
				AttendeeID:    "foreign-attendee",
				IsInvited:     &falseVal,
				IsAttended:    &falseVal,
			},
			nil,
			nil,
		)
		require.Error(t, err)
		assert.Equal(t, domain.ErrorTypeNotFound, domain.GetErrorType(err))
		assertNoChildCalls(t, client)
	})

	t.Run("member body ids are updated", func(t *testing.T) {
		client := &fakeParticipantClient{children: pastMeetingParticipantIDs([]string{"inv-1"}, []string{"att-1", "att-2"})}
		_, err := newSvc(client, participantIDMapper{}).UpdateParticipant(ctxWithPrincipal("lee", ""),
			&models.UpdatePastMeetingParticipant{
				PastMeetingID: "pm-1",
				ParticipantID: "p-1",
				InviteeID:     "inv-1",
				AttendeeID:    "att-2",
				IsInvited:     &trueVal,
				IsAttended:    &trueVal,
			},
			&itx.UpdateInviteeRequest{FirstName: "Lee", LastName: "Test"},
			&itx.UpdateAttendeeRequest{Org: "Test Org"},
		)
		require.NoError(t, err)
		assert.Equal(t, []string{"inv-1"}, client.inviteeUpdates)
		assert.Equal(t, []string{"att-2"}, client.attendeeUpdates)
	})

	t.Run("mapped children of another past meeting are not deleted", func(t *testing.T) {
		client := &fakeParticipantClient{children: pastMeetingParticipantIDs(nil, nil)}
		_, err := newSvc(client, participantIDMapper{inviteeExists: true, attendeeExists: true}).UpdateParticipant(ctxWithPrincipal("lee", ""),
			&models.UpdatePastMeetingParticipant{
				PastMeetingID: "pm-1",
				ParticipantID: "p-1",
				IsInvited:     &falseVal,
				IsAttended:    &falseVal,
			},
			nil,
			nil,
		)
		require.NoError(t, err)
		assertNoChildCalls(t, client)
	})

	t.Run("mapped children of another past meeting are not updated", func(t *testing.T) {
		client := &fakeParticipantClient{children: pastMeetingParticipantIDs(nil, nil)}
		_, err := newSvc(client, participantIDMapper{inviteeExists: true, attendeeExists: true}).UpdateParticipant(ctxWithPrincipal("lee", ""),
			&models.UpdatePastMeetingParticipant{
				PastMeetingID: "pm-1",
				ParticipantID: "p-1",
				IsInvited:     &trueVal,
				IsAttended:    &trueVal,
			},
			&itx.UpdateInviteeRequest{FirstName: "Lee", LastName: "Test"},
			&itx.UpdateAttendeeRequest{Org: "Test Org"},
		)
		require.NoError(t, err)
		assert.Empty(t, client.inviteeUpdates)
		assert.Empty(t, client.attendeeGets)
		assert.Empty(t, client.attendeeUpdates)
		// Treated as absent from this past meeting, so the records are created
		// under the authorized past meeting instead.
		assert.NotNil(t, client.inviteeCreateReq)
		assert.NotNil(t, client.attendeeCreateReq)
	})

	t.Run("past meeting lookup failure stops all writes", func(t *testing.T) {
		client := &fakeParticipantClient{childrenErr: domain.NewUnavailableError("itx unavailable")}
		_, err := newSvc(client, participantIDMapper{inviteeExists: true, attendeeExists: true}).UpdateParticipant(ctxWithPrincipal("lee", ""),
			&models.UpdatePastMeetingParticipant{
				PastMeetingID: "pm-1",
				ParticipantID: "p-1",
				IsInvited:     &falseVal,
				IsAttended:    &falseVal,
			},
			nil,
			nil,
		)
		require.Error(t, err)
		assertNoChildCalls(t, client)
	})
}

func TestPastMeetingParticipantService_DeleteParticipant(t *testing.T) {
	newSvc := func(client *fakeParticipantClient, mapper domain.IDMapper) *PastMeetingParticipantService {
		return NewPastMeetingParticipantService(client, mapper, nil)
	}

	t.Run("deletes mapped invitee and attendee of the past meeting", func(t *testing.T) {
		client := &fakeParticipantClient{}
		err := newSvc(client, participantIDMapper{inviteeExists: true, attendeeExists: true}).DeleteParticipant(context.Background(), "pm-1", "p-1")
		require.NoError(t, err)
		assert.Equal(t, []string{"p-1"}, client.inviteeDeletes)
		assert.Equal(t, []string{"p-1"}, client.attendeeDeletes)
	})

	t.Run("deletes only the kind the past meeting has", func(t *testing.T) {
		client := &fakeParticipantClient{children: pastMeetingParticipantIDs([]string{"inv-1"}, nil)}
		err := newSvc(client, participantIDMapper{}).DeleteParticipant(context.Background(), "pm-1", "inv-1")
		require.NoError(t, err)
		assert.Equal(t, []string{"inv-1"}, client.inviteeDeletes)
		assert.Empty(t, client.attendeeDeletes)
	})

	t.Run("raw id of another past meeting is not found", func(t *testing.T) {
		client := &fakeParticipantClient{children: pastMeetingParticipantIDs([]string{"inv-1"}, []string{"att-1"})}
		err := newSvc(client, participantIDMapper{}).DeleteParticipant(context.Background(), "pm-1", "foreign-child")
		require.Error(t, err)
		assert.Equal(t, domain.ErrorTypeNotFound, domain.GetErrorType(err))
		assert.Empty(t, client.inviteeDeletes)
		assert.Empty(t, client.attendeeDeletes)
	})

	t.Run("mapped children of another past meeting are not found", func(t *testing.T) {
		client := &fakeParticipantClient{children: pastMeetingParticipantIDs(nil, nil)}
		err := newSvc(client, participantIDMapper{inviteeExists: true, attendeeExists: true}).DeleteParticipant(context.Background(), "pm-1", "p-1")
		require.Error(t, err)
		assert.Equal(t, domain.ErrorTypeNotFound, domain.GetErrorType(err))
		assert.Empty(t, client.inviteeDeletes)
		assert.Empty(t, client.attendeeDeletes)
	})

	t.Run("mapping failure stops all deletes", func(t *testing.T) {
		client := &fakeParticipantClient{}
		err := newSvc(client, mappingErrorIDMapper{}).DeleteParticipant(context.Background(), "pm-1", "p-1")
		require.Error(t, err)
		assert.Equal(t, domain.ErrorTypeUnavailable, domain.GetErrorType(err))
		assert.Empty(t, client.inviteeDeletes)
		assert.Empty(t, client.attendeeDeletes)
	})

	t.Run("past meeting lookup failure stops all deletes", func(t *testing.T) {
		client := &fakeParticipantClient{childrenErr: domain.NewUnavailableError("itx unavailable")}
		err := newSvc(client, participantIDMapper{inviteeExists: true, attendeeExists: true}).DeleteParticipant(context.Background(), "pm-1", "p-1")
		require.Error(t, err)
		assert.Empty(t, client.inviteeDeletes)
		assert.Empty(t, client.attendeeDeletes)
	})
}

func TestMergeParticipantResponses_OmitsAttendeeFieldsWhenInviteeOnly(t *testing.T) {
	invitee := &itx.InviteeResponse{UUID: "invitee-1", FirstName: "Bob"}

	unified := mergeParticipantResponses("mtg-1-occ-1", invitee, nil, true, false)

	assert.False(t, unified.IsAIReconciled)
	assert.False(t, unified.IsAutoMatched)
	assert.Empty(t, unified.ZoomUserName)
	assert.Empty(t, unified.MappedInviteeName)
}

// fake204ParticipantClient simulates ITX's real behavior on an attendee update:
// a 204 No Content response, surfaced here as (nil, nil). By default GetAttendee
// is unconfigured and returns an error, exercising the graceful-degradation
// fallback; set getAttendeeResp to simulate a successful refetch instead.
type fake204ParticipantClient struct {
	fakeParticipantClient

	getAttendeeResp *itx.AttendeeResponse
	getAttendeeErr  error
}

func (f *fake204ParticipantClient) UpdateAttendee(_ context.Context, _, _ string, req *itx.UpdateAttendeeRequest) (*itx.AttendeeResponse, error) {
	f.attendeeUpdateReq = req
	return nil, nil
}

func (f *fake204ParticipantClient) GetAttendee(_ context.Context, _, _ string) (*itx.AttendeeResponse, error) {
	if f.getAttendeeResp != nil {
		return f.getAttendeeResp, nil
	}
	if f.getAttendeeErr != nil {
		return nil, f.getAttendeeErr
	}
	return nil, errors.New("fake204ParticipantClient: GetAttendee not configured")
}

func TestPastMeetingParticipantService_UpdateParticipant_EchoesReconciliationFieldsOn204(t *testing.T) {
	// ITX returns 204 No Content on a successful attendee update, so the ITX client
	// returns (nil, nil). The synchronous API response must still reflect the
	// values that were just persisted instead of silently reporting zero values.

	client := &fake204ParticipantClient{}
	reader := &fakeUserMetadataReader{profile: &domain.UserProfile{Username: "gina"}}
	svc := NewPastMeetingParticipantService(
		client,
		participantIDMapper{inviteeExists: false, attendeeExists: true},
		reader,
	)

	trueVal := true
	zoomUserName := "Gina (Zoom)"
	mappedInviteeName := "Gina Test"
	resp, err := svc.UpdateParticipant(
		ctxWithPrincipal("gina", ""),
		&models.UpdatePastMeetingParticipant{
			PastMeetingID: "pm-1",
			ParticipantID: "p-1",
			IsAttended:    &trueVal,
		},
		nil,
		&itx.UpdateAttendeeRequest{
			IsAIReconciled:    &trueVal,
			IsAutoMatched:     &trueVal,
			ZoomUserName:      &zoomUserName,
			MappedInviteeName: &mappedInviteeName,
		},
	)
	require.NoError(t, err)
	require.NotNil(t, resp)

	assert.True(t, resp.IsAIReconciled)
	assert.True(t, resp.IsAutoMatched)
	assert.Equal(t, "Gina (Zoom)", resp.ZoomUserName)
	assert.Equal(t, "Gina Test", resp.MappedInviteeName)
}

func TestPastMeetingParticipantService_UpdateParticipant_ReconciliationOnlyUpdateWithoutIsAttended(t *testing.T) {
	// A reconciliation-only update (e.g. re-running AI matching) carries no
	// is_attended flag at all. It must still reach ITX rather than being silently
	// dropped by the isAttended==nil early return.

	client := &fakeParticipantClient{}
	reader := &fakeUserMetadataReader{profile: &domain.UserProfile{Username: "hank"}}
	svc := NewPastMeetingParticipantService(
		client,
		participantIDMapper{inviteeExists: false, attendeeExists: true},
		reader,
	)

	trueVal := true
	_, err := svc.UpdateParticipant(
		ctxWithPrincipal("hank", ""),
		&models.UpdatePastMeetingParticipant{
			PastMeetingID: "pm-1",
			ParticipantID: "p-1",
		},
		nil,
		&itx.UpdateAttendeeRequest{IsAIReconciled: &trueVal},
	)
	require.NoError(t, err)

	require.NotNil(t, client.attendeeUpdateReq, "reconciliation-only update must still call ITX")
	require.NotNil(t, client.attendeeUpdateReq.IsAIReconciled)
	assert.True(t, *client.attendeeUpdateReq.IsAIReconciled)
}

func TestPastMeetingParticipantService_GetParticipant_ETag(t *testing.T) {
	ctx := context.Background()
	mapper := participantIDMapper{inviteeExists: true, attendeeExists: true}

	t.Run("combines the revisions of the invitee and the attendee", func(t *testing.T) {
		client := &fakeParticipantClient{
			getInvitee:  &itx.InviteeResponse{UUID: "p-1", ETag: "7"},
			getAttendee: &itx.AttendeeResponse{ID: "p-1", ETag: "3"},
		}
		svc := NewPastMeetingParticipantService(client, mapper, nil)

		resp, err := svc.GetParticipant(ctx, "pm-1", "p-1")

		require.NoError(t, err)
		assert.Equal(t, "i7.a3", resp.ETag)
		assert.True(t, resp.IsInvited)
		assert.True(t, resp.IsAttended)
	})

	t.Run("a participant with only an invitee has only that part", func(t *testing.T) {
		client := &fakeParticipantClient{
			children:   pastMeetingParticipantIDs([]string{"p-1"}, nil),
			getInvitee: &itx.InviteeResponse{UUID: "p-1", ETag: "7"},
		}
		svc := NewPastMeetingParticipantService(client, participantIDMapper{inviteeExists: true}, nil)

		resp, err := svc.GetParticipant(ctx, "pm-1", "p-1")

		require.NoError(t, err)
		assert.Equal(t, "i7", resp.ETag)
		assert.False(t, resp.IsAttended)
	})

	t.Run("a record ITX no longer has is left out", func(t *testing.T) {
		client := &fakeParticipantClient{
			getInvitee:     &itx.InviteeResponse{UUID: "p-1", ETag: "7"},
			getAttendeeErr: domain.NewNotFoundError("attendee not found"),
		}
		svc := NewPastMeetingParticipantService(client, mapper, nil)

		resp, err := svc.GetParticipant(ctx, "pm-1", "p-1")

		require.NoError(t, err)
		assert.Equal(t, "i7", resp.ETag)
	})

	t.Run("no ETag when ITX sent none", func(t *testing.T) {
		client := &fakeParticipantClient{
			getInvitee:  &itx.InviteeResponse{UUID: "p-1"},
			getAttendee: &itx.AttendeeResponse{ID: "p-1", ETag: "3"},
		}
		svc := NewPastMeetingParticipantService(client, mapper, nil)

		resp, err := svc.GetParticipant(ctx, "pm-1", "p-1")

		require.NoError(t, err)
		assert.Empty(t, resp.ETag, "a partial ETag could never match, so none is returned")
	})

	t.Run("not found when the past meeting has neither record", func(t *testing.T) {
		client := &fakeParticipantClient{children: pastMeetingParticipantIDs(nil, nil)}
		svc := NewPastMeetingParticipantService(client, participantIDMapper{}, nil)

		_, err := svc.GetParticipant(ctx, "pm-1", "p-1")

		assert.Equal(t, domain.ErrorTypeNotFound, domain.GetErrorType(err))
	})

	t.Run("a record of another past meeting is not returned", func(t *testing.T) {
		client := &fakeParticipantClient{children: pastMeetingParticipantIDs([]string{"other"}, []string{"other"})}
		svc := NewPastMeetingParticipantService(client, mapper, nil)

		_, err := svc.GetParticipant(ctx, "pm-1", "p-1")

		assert.Equal(t, domain.ErrorTypeNotFound, domain.GetErrorType(err))
	})
}

func TestPastMeetingParticipantService_UpdateParticipant_IfMatch(t *testing.T) {
	ctx := context.Background()
	mapper := participantIDMapper{inviteeExists: true, attendeeExists: true}
	yes := true
	update := func(client *fakeParticipantClient, ifMatch string) error {
		svc := NewPastMeetingParticipantService(client, mapper, nil)
		_, err := svc.UpdateParticipant(ctx,
			&models.UpdatePastMeetingParticipant{PastMeetingID: "pm-1", ParticipantID: "p-1", IsInvited: &yes, IsAttended: &yes, IfMatch: ifMatch},
			&itx.UpdateInviteeRequest{FirstName: "Bob", LastName: "Test"},
			&itx.UpdateAttendeeRequest{Org: "Corp"},
		)
		return err
	}
	current := func() *fakeParticipantClient {
		return &fakeParticipantClient{
			getInvitee:  &itx.InviteeResponse{UUID: "p-1", ETag: "7"},
			getAttendee: &itx.AttendeeResponse{ID: "p-1", ETag: "3"},
		}
	}

	t.Run("each record gets its own revision as If-Match", func(t *testing.T) {
		client := current()

		require.NoError(t, update(client, "i7.a3"))

		require.NotNil(t, client.inviteeUpdateReq)
		assert.Equal(t, "7", client.inviteeUpdateReq.IfMatch)
		require.NotNil(t, client.attendeeUpdateReq)
		assert.Equal(t, "3", client.attendeeUpdateReq.IfMatch)
	})

	t.Run("a quoted ETag is accepted", func(t *testing.T) {
		client := current()

		require.NoError(t, update(client, `"i7.a3"`))

		assert.Equal(t, "7", client.inviteeUpdateReq.IfMatch)
	})

	t.Run("without If-Match the update is unconditional", func(t *testing.T) {
		client := current()

		require.NoError(t, update(client, ""))

		assert.Empty(t, client.inviteeUpdateReq.IfMatch)
		assert.Empty(t, client.attendeeUpdateReq.IfMatch)
	})

	t.Run("a stale attendee is turned away before the invitee is changed", func(t *testing.T) {
		client := current()
		client.getAttendee = &itx.AttendeeResponse{ID: "p-1", ETag: "9"}

		err := update(client, "i7.a3")

		assert.Equal(t, domain.ErrorTypePreconditionFailed, domain.GetErrorType(err))
		assert.Empty(t, client.inviteeUpdates, "no record is changed when the participant is stale")
		assert.Empty(t, client.attendeeUpdates)
	})

	t.Run("a stale invitee is turned away before anything is changed", func(t *testing.T) {
		client := current()
		client.getInvitee = &itx.InviteeResponse{UUID: "p-1", ETag: "8"}

		err := update(client, "i7.a3")

		assert.Equal(t, domain.ErrorTypePreconditionFailed, domain.GetErrorType(err))
		assert.Empty(t, client.inviteeUpdates)
		assert.Empty(t, client.attendeeUpdates)
	})

	t.Run("an ETag read before the participant had an attendee is stale", func(t *testing.T) {
		client := current()

		err := update(client, "i7")

		assert.Equal(t, domain.ErrorTypePreconditionFailed, domain.GetErrorType(err))
		assert.Empty(t, client.attendeeUpdates)
	})

	t.Run("an ITX conflict on a write is a precondition failure", func(t *testing.T) {
		client := current()
		client.inviteeUpdateErr = domain.NewPreconditionFailedError("stale")

		err := update(client, "i7.a3")

		assert.Equal(t, domain.ErrorTypePreconditionFailed, domain.GetErrorType(err))
	})

	t.Run("a value that is not a participant ETag is rejected before any call", func(t *testing.T) {
		for _, value := range []string{"7", "*", `W/"i7.a3"`, "i7.i8", "i7.a3.x9", "ix.a3", "i.a3", "i-7"} {
			client := current()

			err := update(client, value)

			assert.Equal(t, domain.ErrorTypeValidation, domain.GetErrorType(err), "If-Match %q", value)
			assert.Empty(t, client.inviteeUpdates)
			assert.Empty(t, client.attendeeUpdates)
		}
	})
}

func TestPastMeetingParticipantService_UpdateParticipant_IfMatchNamesRemovedRecord(t *testing.T) {
	ctx := context.Background()
	yes, no := true, false
	// The attendee has been deleted since the ETag was read: the past meeting only has the invitee now.
	removedAttendee := func() *fakeParticipantClient {
		return &fakeParticipantClient{
			children:   pastMeetingParticipantIDs([]string{"p-1"}, nil),
			getInvitee: &itx.InviteeResponse{UUID: "p-1", ETag: "7"},
		}
	}
	mapper := participantIDMapper{inviteeExists: true, attendeeExists: false}

	t.Run("updating both sides rejects before the invitee is written", func(t *testing.T) {
		client := removedAttendee()
		svc := NewPastMeetingParticipantService(client, mapper, nil)

		_, err := svc.UpdateParticipant(ctx,
			&models.UpdatePastMeetingParticipant{PastMeetingID: "pm-1", ParticipantID: "p-1", IsInvited: &yes, IsAttended: &yes, IfMatch: "i7.a3"},
			&itx.UpdateInviteeRequest{FirstName: "Bob", LastName: "Test"},
			&itx.UpdateAttendeeRequest{Org: "Corp"},
		)

		assert.Equal(t, domain.ErrorTypePreconditionFailed, domain.GetErrorType(err))
		assert.Empty(t, client.inviteeUpdates, "the invitee must not be written when the attendee is already gone")
		assert.Nil(t, client.attendeeCreateReq)
	})

	t.Run("a reconciliation-only update is rejected, not silently dropped", func(t *testing.T) {
		client := removedAttendee()
		svc := NewPastMeetingParticipantService(client, mapper, nil)
		reconciled := true

		_, err := svc.UpdateParticipant(ctx,
			&models.UpdatePastMeetingParticipant{PastMeetingID: "pm-1", ParticipantID: "p-1", IfMatch: "i7.a3"},
			nil,
			&itx.UpdateAttendeeRequest{IsAIReconciled: &reconciled},
		)

		assert.Equal(t, domain.ErrorTypePreconditionFailed, domain.GetErrorType(err))
	})

	t.Run("deleting the removed record stays unconditional", func(t *testing.T) {
		client := removedAttendee()
		svc := NewPastMeetingParticipantService(client, mapper, nil)

		_, err := svc.UpdateParticipant(ctx,
			&models.UpdatePastMeetingParticipant{PastMeetingID: "pm-1", ParticipantID: "p-1", IsAttended: &no, IfMatch: "i7.a3"},
			nil, nil,
		)

		assert.NoError(t, err)
	})
}

func TestPastMeetingParticipantService_ResolveByChildID(t *testing.T) {
	ctx := context.Background()
	yes := true
	// The participant has an invitee "inv-1" and an attendee "att-1"; the path carries the raw invitee ID, which
	// has no participant mapping, while the attendee maps to the participant "part-1".
	mapper := childIDMapper{participantByAttendee: map[string]string{"att-1": "part-1"}, attendeeByParticipant: map[string]string{"part-1": "att-1"}, inviteeByParticipant: map[string]string{"part-1": "inv-1"}}
	client := func() *fakeParticipantClient {
		return &fakeParticipantClient{
			children:    pastMeetingParticipantIDs([]string{"inv-1"}, []string{"att-1"}),
			getInvitee:  &itx.InviteeResponse{UUID: "inv-1", ETag: "7"},
			getAttendee: &itx.AttendeeResponse{ID: "att-1", ETag: "3"},
		}
	}

	t.Run("GET on a raw attendee ID finds the invitee sibling", func(t *testing.T) {
		svc := NewPastMeetingParticipantService(client(), mapper, nil)

		resp, err := svc.GetParticipant(ctx, "pm-1", "att-1")

		require.NoError(t, err)
		assert.Equal(t, "i7.a3", resp.ETag)
	})

	t.Run("PUT on a raw invitee ID accepts the ETag GET returned", func(t *testing.T) {
		c := client()
		svc := NewPastMeetingParticipantService(c, mapper, nil)

		_, err := svc.UpdateParticipant(ctx,
			&models.UpdatePastMeetingParticipant{PastMeetingID: "pm-1", ParticipantID: "inv-1", IsInvited: &yes, IfMatch: "i7.a3"},
			&itx.UpdateInviteeRequest{FirstName: "Bob", LastName: "Test"}, nil,
		)

		require.NoError(t, err)
		require.NotNil(t, c.inviteeUpdateReq)
		assert.Equal(t, "7", c.inviteeUpdateReq.IfMatch)
	})
}

// childIDMapper maps the participant "part-1" to its invitee and attendee, and the attendee back to the participant.
// The raw invitee ID has no participant mapping of its own, only the reverse one used to find its sibling.
type childIDMapper struct {
	noOpIDMapper
	participantByAttendee map[string]string
	attendeeByParticipant map[string]string
	inviteeByParticipant  map[string]string
	participantByInvitee  map[string]string
}

func (m childIDMapper) MapParticipantV2ToInviteeID(_ context.Context, id string) (string, error) {
	return m.inviteeByParticipant[id], nil
}

func (m childIDMapper) MapParticipantV2ToAttendeeID(_ context.Context, id string) (string, error) {
	return m.attendeeByParticipant[id], nil
}

func (m childIDMapper) MapInviteeIDToParticipantV2(_ context.Context, id string) (string, error) {
	if v, ok := m.participantByInvitee[id]; ok {
		return v, nil
	}
	return id, nil
}

func (m childIDMapper) MapAttendeeIDToParticipantV2(_ context.Context, id string) (string, error) {
	if v, ok := m.participantByAttendee[id]; ok {
		return v, nil
	}
	return id, nil
}

func TestPastMeetingParticipantService_UpdateParticipant_IfMatchChecksBeforeAnyWrite(t *testing.T) {
	ctx := context.Background()
	yes, no := true, false
	staleAttendee := func() *fakeParticipantClient {
		return &fakeParticipantClient{
			getInvitee:  &itx.InviteeResponse{UUID: "p-1", ETag: "7"},
			getAttendee: &itx.AttendeeResponse{ID: "p-1", ETag: "9"},
		}
	}

	t.Run("a stale attendee is found before the invitee is deleted", func(t *testing.T) {
		client := staleAttendee()
		svc := NewPastMeetingParticipantService(client, participantIDMapper{inviteeExists: true, attendeeExists: true}, nil)

		_, err := svc.UpdateParticipant(ctx,
			&models.UpdatePastMeetingParticipant{PastMeetingID: "pm-1", ParticipantID: "p-1", IsInvited: &no, IsAttended: &yes, IfMatch: "i7.a3"},
			nil, &itx.UpdateAttendeeRequest{Org: "Corp"},
		)

		assert.Equal(t, domain.ErrorTypePreconditionFailed, domain.GetErrorType(err))
		assert.Empty(t, client.inviteeDeletes, "the invitee must not be deleted when the attendee is stale")
		assert.Empty(t, client.attendeeUpdates)
	})

	t.Run("a stale attendee is found before the invitee is created", func(t *testing.T) {
		client := staleAttendee()
		client.children = pastMeetingParticipantIDs(nil, []string{"p-1"})
		svc := NewPastMeetingParticipantService(client, participantIDMapper{inviteeExists: false, attendeeExists: true}, nil)

		_, err := svc.UpdateParticipant(ctx,
			&models.UpdatePastMeetingParticipant{PastMeetingID: "pm-1", ParticipantID: "p-1", IsInvited: &yes, IsAttended: &yes, IfMatch: "a3"},
			&itx.UpdateInviteeRequest{FirstName: "Bob", LastName: "Test"}, &itx.UpdateAttendeeRequest{Org: "Corp"},
		)

		assert.Equal(t, domain.ErrorTypePreconditionFailed, domain.GetErrorType(err))
		assert.Nil(t, client.inviteeCreateReq, "the invitee must not be created when the attendee is stale")
	})

	t.Run("an ETag that omits the attendee is stale before the invitee is deleted", func(t *testing.T) {
		client := staleAttendee()
		svc := NewPastMeetingParticipantService(client, participantIDMapper{inviteeExists: true, attendeeExists: true}, nil)

		_, err := svc.UpdateParticipant(ctx,
			&models.UpdatePastMeetingParticipant{PastMeetingID: "pm-1", ParticipantID: "p-1", IsInvited: &no, IsAttended: &yes, IfMatch: "i7"},
			nil, &itx.UpdateAttendeeRequest{Org: "Corp"},
		)

		assert.Equal(t, domain.ErrorTypePreconditionFailed, domain.GetErrorType(err))
		assert.Empty(t, client.inviteeDeletes, "the invitee must not be deleted when the ETag does not cover the attendee")
		assert.Empty(t, client.attendeeUpdates)
	})

	t.Run("an invitee-only update does not check an attendee write that never happens", func(t *testing.T) {
		client := staleAttendee()
		client.children = pastMeetingParticipantIDs([]string{"p-1"}, nil)
		client.getInvitee = nil
		client.getInviteeErr = domain.NewUnavailableError("itx down")
		svc := NewPastMeetingParticipantService(client, participantIDMapper{inviteeExists: true, attendeeExists: false}, nil)
		zoomName := "Zoom Bob"

		// An attendee request is built from zoom_user_name, but there is no attendee and is_attended is not set.
		_, err := svc.UpdateParticipant(ctx,
			&models.UpdatePastMeetingParticipant{PastMeetingID: "pm-1", ParticipantID: "p-1", IsInvited: &yes, IfMatch: "i7"},
			&itx.UpdateInviteeRequest{FirstName: "Bob", LastName: "Test"}, &itx.UpdateAttendeeRequest{ZoomUserName: &zoomName},
		)

		assert.NoError(t, err, "no pre-write check, so the invitee read is never needed")
		assert.Equal(t, []string{"p-1"}, client.inviteeUpdates)
	})

	t.Run("a record deleted before the check is a precondition failure, not a 404", func(t *testing.T) {
		client := staleAttendee()
		client.getAttendee = nil
		client.getAttendeeErr = domain.NewNotFoundError("attendee not found")
		svc := NewPastMeetingParticipantService(client, participantIDMapper{inviteeExists: true, attendeeExists: true}, nil)

		_, err := svc.UpdateParticipant(ctx,
			&models.UpdatePastMeetingParticipant{PastMeetingID: "pm-1", ParticipantID: "p-1", IsInvited: &yes, IsAttended: &yes, IfMatch: "i7.a3"},
			&itx.UpdateInviteeRequest{FirstName: "Bob", LastName: "Test"}, &itx.UpdateAttendeeRequest{Org: "Corp"},
		)

		assert.Equal(t, domain.ErrorTypePreconditionFailed, domain.GetErrorType(err))
		assert.Empty(t, client.inviteeUpdates)
	})

	t.Run("an upstream error other than not found is passed through", func(t *testing.T) {
		client := staleAttendee()
		client.getAttendee = nil
		client.getAttendeeErr = domain.NewUnavailableError("itx down")
		svc := NewPastMeetingParticipantService(client, participantIDMapper{inviteeExists: true, attendeeExists: true}, nil)

		_, err := svc.UpdateParticipant(ctx,
			&models.UpdatePastMeetingParticipant{PastMeetingID: "pm-1", ParticipantID: "p-1", IsInvited: &yes, IsAttended: &yes, IfMatch: "i7.a3"},
			&itx.UpdateInviteeRequest{FirstName: "Bob", LastName: "Test"}, &itx.UpdateAttendeeRequest{Org: "Corp"},
		)

		assert.Equal(t, domain.ErrorTypeUnavailable, domain.GetErrorType(err))
		assert.Empty(t, client.inviteeUpdates)
	})
}

func TestPastMeetingParticipantService_UpdateParticipant_IfMatchBodyIDs(t *testing.T) {
	ctx := context.Background()
	yes := true
	mapper := participantIDMapper{inviteeExists: true, attendeeExists: true}
	client := func() *fakeParticipantClient {
		return &fakeParticipantClient{
			children:    pastMeetingParticipantIDs([]string{"p-1", "other-inv"}, []string{"p-1", "other-att"}),
			getInvitee:  &itx.InviteeResponse{UUID: "p-1", ETag: "7"},
			getAttendee: &itx.AttendeeResponse{ID: "p-1", ETag: "3"},
		}
	}

	t.Run("a body invitee ID of another record is rejected when If-Match is sent", func(t *testing.T) {
		c := client()
		svc := NewPastMeetingParticipantService(c, mapper, nil)

		_, err := svc.UpdateParticipant(ctx,
			&models.UpdatePastMeetingParticipant{PastMeetingID: "pm-1", ParticipantID: "p-1", InviteeID: "other-inv", IsInvited: &yes, IfMatch: "i7.a3"},
			&itx.UpdateInviteeRequest{FirstName: "Bob", LastName: "Test"}, nil,
		)

		assert.Equal(t, domain.ErrorTypeValidation, domain.GetErrorType(err))
		assert.Empty(t, c.inviteeUpdates)
	})

	t.Run("a body attendee ID of another record is rejected when If-Match is sent", func(t *testing.T) {
		c := client()
		svc := NewPastMeetingParticipantService(c, mapper, nil)

		_, err := svc.UpdateParticipant(ctx,
			&models.UpdatePastMeetingParticipant{PastMeetingID: "pm-1", ParticipantID: "p-1", AttendeeID: "other-att", IsAttended: &yes, IfMatch: "a3"},
			nil, &itx.UpdateAttendeeRequest{Org: "Corp"},
		)

		assert.Equal(t, domain.ErrorTypeValidation, domain.GetErrorType(err))
		assert.Empty(t, c.attendeeUpdates)
	})

	t.Run("the participant's own record ID is accepted", func(t *testing.T) {
		c := client()
		svc := NewPastMeetingParticipantService(c, mapper, nil)

		_, err := svc.UpdateParticipant(ctx,
			&models.UpdatePastMeetingParticipant{PastMeetingID: "pm-1", ParticipantID: "p-1", InviteeID: "p-1", IsInvited: &yes, IfMatch: "i7.a3"},
			&itx.UpdateInviteeRequest{FirstName: "Bob", LastName: "Test"}, nil,
		)

		require.NoError(t, err)
		assert.Equal(t, []string{"p-1"}, c.inviteeUpdates)
	})

	t.Run("without If-Match a body ID of another record is still used", func(t *testing.T) {
		c := client()
		svc := NewPastMeetingParticipantService(c, mapper, nil)

		_, err := svc.UpdateParticipant(ctx,
			&models.UpdatePastMeetingParticipant{PastMeetingID: "pm-1", ParticipantID: "p-1", InviteeID: "other-inv", IsInvited: &yes},
			&itx.UpdateInviteeRequest{FirstName: "Bob", LastName: "Test"}, nil,
		)

		require.NoError(t, err)
		assert.Equal(t, []string{"other-inv"}, c.inviteeUpdates)
	})
}

func TestPastMeetingParticipantService_ResolveByRawInviteeID(t *testing.T) {
	ctx := context.Background()
	yes := true
	mapper := childIDMapper{
		participantByInvitee:  map[string]string{"inv-1": "part-1"},
		attendeeByParticipant: map[string]string{"part-1": "att-1"},
	}
	client := &fakeParticipantClient{
		children:    pastMeetingParticipantIDs([]string{"inv-1"}, []string{"att-1"}),
		getInvitee:  &itx.InviteeResponse{UUID: "inv-1", ETag: "7"},
		getAttendee: &itx.AttendeeResponse{ID: "att-1", ETag: "3"},
	}
	svc := NewPastMeetingParticipantService(client, mapper, nil)

	got, err := svc.GetParticipant(ctx, "pm-1", "inv-1")
	require.NoError(t, err)
	require.Equal(t, "i7.a3", got.ETag, "the attendee sibling is found from the raw invitee ID")

	_, err = svc.UpdateParticipant(ctx,
		&models.UpdatePastMeetingParticipant{PastMeetingID: "pm-1", ParticipantID: "inv-1", IsInvited: &yes, IsAttended: &yes, IfMatch: got.ETag},
		&itx.UpdateInviteeRequest{FirstName: "Bob", LastName: "Test"}, &itx.UpdateAttendeeRequest{Org: "Corp"},
	)

	require.NoError(t, err)
	assert.Equal(t, []string{"inv-1"}, client.inviteeUpdates)
	assert.Equal(t, []string{"att-1"}, client.attendeeUpdates)
	assert.Equal(t, "7", client.inviteeUpdateReq.IfMatch)
	assert.Equal(t, "3", client.attendeeUpdateReq.IfMatch)
}

func TestPastMeetingParticipantService_UpdateParticipant_IfMatchBodyIDOfRemovedRecord(t *testing.T) {
	ctx := context.Background()
	yes, no := true, false
	// Both records were removed since the ETag was read; the body still carries the IDs the GET returned.
	gone := func() *fakeParticipantClient {
		return &fakeParticipantClient{children: pastMeetingParticipantIDs(nil, nil)}
	}
	mapper := participantIDMapper{inviteeExists: false, attendeeExists: false}

	t.Run("a removed invitee the update keeps is a precondition failure, not a 404", func(t *testing.T) {
		c := gone()
		svc := NewPastMeetingParticipantService(c, mapper, nil)

		_, err := svc.UpdateParticipant(ctx,
			&models.UpdatePastMeetingParticipant{PastMeetingID: "pm-1", ParticipantID: "p-1", InviteeID: "p-1", IsInvited: &yes, IfMatch: "i7"},
			&itx.UpdateInviteeRequest{FirstName: "Bob", LastName: "Test"}, nil,
		)

		assert.Equal(t, domain.ErrorTypePreconditionFailed, domain.GetErrorType(err))
		assert.Nil(t, c.inviteeCreateReq)
	})

	t.Run("a removed attendee the update keeps is a precondition failure, not a 404", func(t *testing.T) {
		c := gone()
		svc := NewPastMeetingParticipantService(c, mapper, nil)

		_, err := svc.UpdateParticipant(ctx,
			&models.UpdatePastMeetingParticipant{PastMeetingID: "pm-1", ParticipantID: "p-1", AttendeeID: "p-1", IsAttended: &yes, IfMatch: "a3"},
			nil, &itx.UpdateAttendeeRequest{Org: "Corp"},
		)

		assert.Equal(t, domain.ErrorTypePreconditionFailed, domain.GetErrorType(err))
		assert.Nil(t, c.attendeeCreateReq)
	})

	t.Run("a removed record the update deletes stays not found", func(t *testing.T) {
		c := gone()
		svc := NewPastMeetingParticipantService(c, mapper, nil)

		_, err := svc.UpdateParticipant(ctx,
			&models.UpdatePastMeetingParticipant{PastMeetingID: "pm-1", ParticipantID: "p-1", AttendeeID: "p-1", IsAttended: &no, IfMatch: "a3"},
			nil, nil,
		)

		assert.Equal(t, domain.ErrorTypeNotFound, domain.GetErrorType(err))
	})

	t.Run("an ID the ETag does not name stays not found", func(t *testing.T) {
		c := gone()
		svc := NewPastMeetingParticipantService(c, mapper, nil)

		_, err := svc.UpdateParticipant(ctx,
			&models.UpdatePastMeetingParticipant{PastMeetingID: "pm-1", ParticipantID: "p-1", InviteeID: "stranger", IsInvited: &yes, IfMatch: "a3"},
			&itx.UpdateInviteeRequest{FirstName: "Bob", LastName: "Test"}, nil,
		)

		assert.Equal(t, domain.ErrorTypeNotFound, domain.GetErrorType(err))
	})

	t.Run("an ID of another record of the past meeting is rejected", func(t *testing.T) {
		c := &fakeParticipantClient{children: pastMeetingParticipantIDs([]string{"other-inv"}, nil)}
		svc := NewPastMeetingParticipantService(c, mapper, nil)

		_, err := svc.UpdateParticipant(ctx,
			&models.UpdatePastMeetingParticipant{PastMeetingID: "pm-1", ParticipantID: "p-1", InviteeID: "other-inv", IsInvited: &yes, IfMatch: "i7"},
			&itx.UpdateInviteeRequest{FirstName: "Bob", LastName: "Test"}, nil,
		)

		assert.Equal(t, domain.ErrorTypeValidation, domain.GetErrorType(err))
		assert.Empty(t, c.inviteeUpdates)
	})

	t.Run("without If-Match an ID outside the past meeting is still not found", func(t *testing.T) {
		c := gone()
		svc := NewPastMeetingParticipantService(c, mapper, nil)

		_, err := svc.UpdateParticipant(ctx,
			&models.UpdatePastMeetingParticipant{PastMeetingID: "pm-1", ParticipantID: "p-1", InviteeID: "p-1", IsInvited: &yes},
			&itx.UpdateInviteeRequest{FirstName: "Bob", LastName: "Test"}, nil,
		)

		assert.Equal(t, domain.ErrorTypeNotFound, domain.GetErrorType(err))
	})
}
