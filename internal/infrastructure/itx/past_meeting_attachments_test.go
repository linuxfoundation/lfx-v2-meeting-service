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

	"github.com/linuxfoundation/lfx-v2-meeting-service/internal/domain"
	"github.com/linuxfoundation/lfx-v2-meeting-service/pkg/models/itx"
)

func TestClient_GetPastMeetingAttachment_ETag(t *testing.T) {
	t.Parallel()

	t.Run("the ETag response header is returned with the attachment and kept out of the body", func(t *testing.T) {
		t.Parallel()
		client, _ := ifMatchServer(t, http.StatusOK, "4", `{"uid":"att-1","name":"Agenda"}`)

		attachment, err := client.GetPastMeetingAttachment(context.Background(), "mtg-1-1640995200", "att-1")

		require.NoError(t, err)
		assert.Equal(t, "4", attachment.ETag)
		assert.Equal(t, "Agenda", attachment.Name)
		out, err := json.Marshal(attachment)
		require.NoError(t, err)
		assert.NotContains(t, string(out), "ETag", "the revision is transport metadata, not part of the resource")
	})

	t.Run("a response without an ETag leaves it empty", func(t *testing.T) {
		t.Parallel()
		client, _ := ifMatchServer(t, http.StatusOK, "", `{"uid":"att-1","name":"Agenda"}`)

		attachment, err := client.GetPastMeetingAttachment(context.Background(), "mtg-1-1640995200", "att-1")

		require.NoError(t, err)
		assert.Empty(t, attachment.ETag)
	})
}

func TestClient_UpdatePastMeetingAttachment_IfMatch(t *testing.T) {
	t.Parallel()

	t.Run("a set precondition is sent as the If-Match header and not in the body", func(t *testing.T) {
		t.Parallel()
		client, got := ifMatchServer(t, http.StatusNoContent, "", "")

		require.NoError(t, client.UpdatePastMeetingAttachment(context.Background(), "mtg-1-1640995200", "att-1", &itx.UpdatePastMeetingAttachmentRequest{Name: "Agenda", IfMatch: "7"}))

		ifMatch, sent := got()
		assert.True(t, sent)
		assert.Equal(t, "7", ifMatch)
		out, err := json.Marshal(&itx.UpdatePastMeetingAttachmentRequest{Name: "Agenda", IfMatch: "7"})
		require.NoError(t, err)
		assert.NotContains(t, string(out), "7", "If-Match is transport metadata, never part of the request body")
	})

	t.Run("without a precondition no If-Match header is sent", func(t *testing.T) {
		t.Parallel()
		client, got := ifMatchServer(t, http.StatusNoContent, "", "")

		require.NoError(t, client.UpdatePastMeetingAttachment(context.Background(), "mtg-1-1640995200", "att-1", &itx.UpdatePastMeetingAttachmentRequest{Name: "Agenda"}))

		_, sent := got()
		assert.False(t, sent)
	})

	t.Run("a stale precondition from ITX is a precondition failed error", func(t *testing.T) {
		t.Parallel()
		client, _ := ifMatchServer(t, http.StatusPreconditionFailed, "", `{"message":"this attachment was changed by someone else since you read it"}`)

		err := client.UpdatePastMeetingAttachment(context.Background(), "mtg-1-1640995200", "att-1", &itx.UpdatePastMeetingAttachmentRequest{IfMatch: "3"})

		require.Error(t, err)
		assert.Equal(t, domain.ErrorTypePreconditionFailed, domain.GetErrorType(err))
	})
}
