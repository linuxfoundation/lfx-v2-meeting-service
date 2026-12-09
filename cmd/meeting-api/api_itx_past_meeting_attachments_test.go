// Copyright The Linux Foundation and each contributor to LFX.
// SPDX-License-Identifier: MIT

package main

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	meetingsvc "github.com/linuxfoundation/lfx-v2-meeting-service/gen/meeting_service"
)

func TestGetItxPastMeetingAttachment_ETag(t *testing.T) {
	payload := &meetingsvc.GetItxPastMeetingAttachmentPayload{MeetingAndOccurrenceID: "pm-1", AttachmentID: wireAttachmentID}

	t.Run("the revision from ITX is returned as the etag", func(t *testing.T) {
		api := newITXTestAPI(t, &fakeITX{etag: "4"})

		result, err := api.GetItxPastMeetingAttachment(context.Background(), payload)

		require.NoError(t, err)
		require.NotNil(t, result.Etag)
		assert.Equal(t, "4", *result.Etag)
		assert.Equal(t, "Agenda", result.Attachment.Name)
	})

	t.Run("no etag is returned when ITX sent none", func(t *testing.T) {
		api := newITXTestAPI(t, &fakeITX{})

		result, err := api.GetItxPastMeetingAttachment(context.Background(), payload)

		require.NoError(t, err)
		assert.Nil(t, result.Etag)
	})
}

func TestUpdateItxPastMeetingAttachment_IfMatch(t *testing.T) {
	payload := func(ifMatch *string) *meetingsvc.UpdateItxPastMeetingAttachmentPayload {
		return &meetingsvc.UpdateItxPastMeetingAttachmentPayload{MeetingAndOccurrenceID: "pm-1", AttachmentID: wireAttachmentID, Type: "link", Category: "Notes", Name: "Agenda", IfMatch: ifMatch}
	}

	t.Run("a set If-Match is forwarded to ITX", func(t *testing.T) {
		itx := &fakeITX{writeStatus: http.StatusNoContent}
		api := newITXTestAPI(t, itx)

		require.NoError(t, api.UpdateItxPastMeetingAttachment(context.Background(), payload(strPtr("4"))))

		ifMatch, sent := itx.lastWrite()
		assert.True(t, sent)
		assert.Equal(t, "4", ifMatch)
	})

	t.Run("without If-Match the update is unconditional", func(t *testing.T) {
		itx := &fakeITX{writeStatus: http.StatusNoContent}
		api := newITXTestAPI(t, itx)

		require.NoError(t, api.UpdateItxPastMeetingAttachment(context.Background(), payload(nil)))

		_, sent := itx.lastWrite()
		assert.False(t, sent)
	})

	t.Run("a stale If-Match is answered 412", func(t *testing.T) {
		api := newITXTestAPI(t, &fakeITX{writeStatus: http.StatusPreconditionFailed, writeBody: staleBody})

		err := api.UpdateItxPastMeetingAttachment(context.Background(), payload(strPtr("1")))

		var precondition *meetingsvc.PreconditionFailedError
		require.ErrorAs(t, err, &precondition)
		assert.Equal(t, "412", precondition.Code)
	})
}

func TestItxPastMeetingAttachmentETagWireBehavior(t *testing.T) {
	const path = "/itx/past_meetings/pm-1/attachments/" + wireAttachmentID
	const body = `{"type":"link","category":"Notes","name":"Agenda","link":"https://example.com/agenda"}`

	t.Run("GET returns the ETag as a header and not in the body", func(t *testing.T) {
		h := newWireTestHandler(newITXTestAPI(t, &fakeITX{etag: "4"}))

		rec := wireRequest(h, http.MethodGet, path, "", "")

		require.Equal(t, http.StatusOK, rec.Code, "response body: %s", rec.Body.String())
		assert.Equal(t, "4", rec.Header().Get("ETag"))
		var got map[string]any
		require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &got))
		assert.Equal(t, "Agenda", got["name"])
		assert.NotContains(t, got, "etag", "the ETag travels in the header only")
	})

	t.Run("GET has no ETag header when ITX sent none", func(t *testing.T) {
		h := newWireTestHandler(newITXTestAPI(t, &fakeITX{}))

		rec := wireRequest(h, http.MethodGet, path, "", "")

		require.Equal(t, http.StatusOK, rec.Code)
		assert.Empty(t, rec.Header().Values("ETag"))
	})

	t.Run("PUT forwards If-Match to ITX and answers 204 with no body or ETag", func(t *testing.T) {
		itx := &fakeITX{writeStatus: http.StatusNoContent}
		h := newWireTestHandler(newITXTestAPI(t, itx))

		rec := wireRequest(h, http.MethodPut, path, body, "4")

		require.Equal(t, http.StatusNoContent, rec.Code, "response body: %s", rec.Body.String())
		ifMatch, sent := itx.lastWrite()
		assert.True(t, sent)
		assert.Equal(t, "4", ifMatch)
		assert.Empty(t, rec.Body.String())
		assert.Empty(t, rec.Header().Get("ETag"))
	})

	t.Run("PUT without If-Match is unconditional", func(t *testing.T) {
		itx := &fakeITX{writeStatus: http.StatusNoContent}
		h := newWireTestHandler(newITXTestAPI(t, itx))

		rec := wireRequest(h, http.MethodPut, path, body, "")

		require.Equal(t, http.StatusNoContent, rec.Code, "response body: %s", rec.Body.String())
		_, sent := itx.lastWrite()
		assert.False(t, sent)
	})

	t.Run("PUT with a stale If-Match is answered 412", func(t *testing.T) {
		h := newWireTestHandler(newITXTestAPI(t, &fakeITX{writeStatus: http.StatusPreconditionFailed, writeBody: staleBody}))

		rec := wireRequest(h, http.MethodPut, path, body, "3")

		require.Equal(t, http.StatusPreconditionFailed, rec.Code, "response body: %s", rec.Body.String())
		var got map[string]any
		require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &got))
		assert.Equal(t, "412", got["code"])
	})

	t.Run("PUT with a malformed If-Match is answered 400 by ITX", func(t *testing.T) {
		h := newWireTestHandler(newITXTestAPI(t, &fakeITX{writeStatus: http.StatusBadRequest, writeBody: `{"message":"invalid If-Match"}`}))

		rec := wireRequest(h, http.MethodPut, path, body, "*")

		assert.Equal(t, http.StatusBadRequest, rec.Code, "response body: %s", rec.Body.String())
	})
}
