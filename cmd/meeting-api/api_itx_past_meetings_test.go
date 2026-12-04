// Copyright The Linux Foundation and each contributor to LFX.
// SPDX-License-Identifier: MIT

package main

import (
	"encoding/json"
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const (
	wirePastMeetingPath = "/itx/past_meetings/pm-1"
	wirePastMeetingBody = `{"title":"Moved"}`
)

func TestItxPastMeetingETagWireBehavior(t *testing.T) {
	t.Run("GET returns the ETag as a header and not in the body", func(t *testing.T) {
		h := newWireTestHandler(newITXTestAPI(t, &fakeITX{etag: "7"}))

		rec := wireRequest(h, http.MethodGet, wirePastMeetingPath, "", "")

		require.Equal(t, http.StatusOK, rec.Code, "response body: %s", rec.Body.String())
		assert.Equal(t, "7", rec.Header().Get("ETag"))
		var body map[string]any
		require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &body))
		assert.Equal(t, "pm-1", body["id"])
		assert.NotContains(t, body, "etag", "the ETag travels in the header only")
	})

	t.Run("GET has no ETag header when ITX sent none", func(t *testing.T) {
		h := newWireTestHandler(newITXTestAPI(t, &fakeITX{}))

		rec := wireRequest(h, http.MethodGet, wirePastMeetingPath, "", "")

		require.Equal(t, http.StatusOK, rec.Code)
		assert.Empty(t, rec.Header().Values("ETag"))
	})

	t.Run("PUT forwards If-Match to ITX and answers 204 with no body or ETag", func(t *testing.T) {
		itx := &fakeITX{writeStatus: http.StatusNoContent}
		h := newWireTestHandler(newITXTestAPI(t, itx))

		rec := wireRequest(h, http.MethodPut, wirePastMeetingPath, wirePastMeetingBody, "7")

		require.Equal(t, http.StatusNoContent, rec.Code, "response body: %s", rec.Body.String())
		ifMatch, sent := itx.lastWrite()
		assert.True(t, sent)
		assert.Equal(t, "7", ifMatch)
		assert.Empty(t, rec.Body.String())
		assert.Empty(t, rec.Header().Get("ETag"), "an update does not return an ETag; the client reads the past meeting again")
	})

	t.Run("PUT without If-Match is unconditional", func(t *testing.T) {
		itx := &fakeITX{writeStatus: http.StatusNoContent}
		h := newWireTestHandler(newITXTestAPI(t, itx))

		rec := wireRequest(h, http.MethodPut, wirePastMeetingPath, wirePastMeetingBody, "")

		require.Equal(t, http.StatusNoContent, rec.Code, "response body: %s", rec.Body.String())
		_, sent := itx.lastWrite()
		assert.False(t, sent)
	})

	t.Run("PUT with a stale If-Match is answered 412", func(t *testing.T) {
		h := newWireTestHandler(newITXTestAPI(t, &fakeITX{writeStatus: http.StatusPreconditionFailed, writeBody: staleBody}))

		rec := wireRequest(h, http.MethodPut, wirePastMeetingPath, wirePastMeetingBody, "3")

		require.Equal(t, http.StatusPreconditionFailed, rec.Code, "response body: %s", rec.Body.String())
		var body map[string]any
		require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &body))
		assert.Equal(t, "412", body["code"])
	})

	t.Run("PUT with a malformed If-Match is answered 400 by ITX", func(t *testing.T) {
		h := newWireTestHandler(newITXTestAPI(t, &fakeITX{writeStatus: http.StatusBadRequest, writeBody: `{"message":"invalid If-Match"}`}))

		rec := wireRequest(h, http.MethodPut, wirePastMeetingPath, wirePastMeetingBody, "*")

		assert.Equal(t, http.StatusBadRequest, rec.Code, "response body: %s", rec.Body.String())
	})
}
