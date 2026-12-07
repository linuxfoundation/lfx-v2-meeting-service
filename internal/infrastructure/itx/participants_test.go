// Copyright The Linux Foundation and each contributor to LFX.
// SPDX-License-Identifier: MIT

package itx

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/linuxfoundation/lfx-v2-meeting-service/pkg/models/itx"
)

func TestClient_GetInvitee_ETag(t *testing.T) {
	t.Parallel()
	client, _ := ifMatchServer(t, http.StatusOK, "7", `{"uuid":"inv-1","first_name":"Ada"}`)

	invitee, err := client.GetInvitee(context.Background(), "pm-1", "inv-1")

	require.NoError(t, err)
	assert.Equal(t, "7", invitee.ETag)
	assert.Equal(t, "Ada", invitee.FirstName)
	out, err := json.Marshal(invitee)
	require.NoError(t, err)
	assert.NotContains(t, string(out), "ETag", "the revision is transport metadata, not part of the resource")
}

func TestClient_GetAttendee_ETag(t *testing.T) {
	t.Parallel()
	client, _ := ifMatchServer(t, http.StatusOK, "3", `{"id":"att-1","name":"Ada Lovelace"}`)

	attendee, err := client.GetAttendee(context.Background(), "pm-1", "att-1")

	require.NoError(t, err)
	assert.Equal(t, "3", attendee.ETag)
	assert.Equal(t, "Ada Lovelace", attendee.Name)
}

func TestClient_UpdateInvitee_IfMatch(t *testing.T) {
	t.Parallel()

	t.Run("a set precondition is sent as the If-Match header and not in the body", func(t *testing.T) {
		t.Parallel()
		client, got := ifMatchServer(t, http.StatusNoContent, "", "")

		_, err := client.UpdateInvitee(context.Background(), "pm-1", "inv-1", &itx.UpdateInviteeRequest{FirstName: "Ada", IfMatch: "7"})

		require.NoError(t, err)
		ifMatch, sent := got()
		assert.True(t, sent)
		assert.Equal(t, "7", ifMatch)
		body, err := json.Marshal(&itx.UpdateInviteeRequest{IfMatch: "7"})
		require.NoError(t, err)
		assert.NotContains(t, string(body), `"7"`)
	})

	t.Run("without a precondition no If-Match header is sent", func(t *testing.T) {
		t.Parallel()
		client, got := ifMatchServer(t, http.StatusNoContent, "", "")

		_, err := client.UpdateInvitee(context.Background(), "pm-1", "inv-1", &itx.UpdateInviteeRequest{FirstName: "Ada"})

		require.NoError(t, err)
		_, sent := got()
		assert.False(t, sent)
	})

	t.Run("a stale precondition is a precondition failure", func(t *testing.T) {
		t.Parallel()
		client, _ := ifMatchServer(t, http.StatusPreconditionFailed, "", `{"code":"412","message":"stale"}`)

		_, err := client.UpdateInvitee(context.Background(), "pm-1", "inv-1", &itx.UpdateInviteeRequest{IfMatch: "7"})

		require.Error(t, err)
		assert.Contains(t, err.Error(), "stale")
	})
}

func TestClient_UpdateAttendee_IfMatch(t *testing.T) {
	t.Parallel()

	t.Run("a set precondition is sent as the If-Match header", func(t *testing.T) {
		t.Parallel()
		client, got := ifMatchServer(t, http.StatusNoContent, "", "")

		_, err := client.UpdateAttendee(context.Background(), "pm-1", "att-1", &itx.UpdateAttendeeRequest{Org: "Corp", IfMatch: "3"})

		require.NoError(t, err)
		ifMatch, sent := got()
		assert.True(t, sent)
		assert.Equal(t, "3", ifMatch)
	})

	t.Run("without a precondition no If-Match header is sent", func(t *testing.T) {
		t.Parallel()
		client, got := ifMatchServer(t, http.StatusNoContent, "", "")

		_, err := client.UpdateAttendee(context.Background(), "pm-1", "att-1", &itx.UpdateAttendeeRequest{Org: "Corp"})

		require.NoError(t, err)
		_, sent := got()
		assert.False(t, sent)
	})
}
