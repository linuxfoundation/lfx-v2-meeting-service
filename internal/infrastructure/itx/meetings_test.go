// Copyright The Linux Foundation and each contributor to LFX.
// SPDX-License-Identifier: MIT

package itx

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.opentelemetry.io/contrib/instrumentation/net/http/otelhttp"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"

	"github.com/linuxfoundation/lfx-v2-meeting-service/internal/domain"
	"github.com/linuxfoundation/lfx-v2-meeting-service/pkg/models/itx"
	"github.com/linuxfoundation/lfx-v2-meeting-service/pkg/utils"
)

func TestClient_DeleteZoomMeeting_Body(t *testing.T) {
	t.Parallel()

	type captured struct {
		path        string
		contentType string
		body        []byte
	}
	newServer := func(t *testing.T) (*Client, func() captured) {
		t.Helper()
		var got captured
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			got.path, got.contentType = r.URL.Path, r.Header.Get("Content-Type")
			got.body, _ = io.ReadAll(r.Body)
			w.WriteHeader(http.StatusNoContent)
		}))
		t.Cleanup(server.Close)
		return NewClientWithHTTPClient(Config{BaseURL: server.URL}, server.Client()), func() captured { return got }
	}

	t.Run("a nil request sends no body", func(t *testing.T) {
		t.Parallel()
		client, got := newServer(t)

		require.NoError(t, client.DeleteZoomMeeting(context.Background(), "mtg-1", nil))

		assert.Equal(t, "/v2/zoom/meetings/mtg-1", got().path)
		assert.Empty(t, got().body, `a nil request must not be sent as "null"`)
		assert.Empty(t, got().contentType)
	})

	t.Run("a note is sent with updated_by", func(t *testing.T) {
		t.Parallel()
		client, got := newServer(t)

		err := client.DeleteZoomMeeting(context.Background(), "mtg-1", &itx.DeleteMeetingRequest{
			Note:      "Series ended",
			UpdatedBy: &itx.User{Username: "alice"},
		})
		require.NoError(t, err)
		assert.Equal(t, "application/json", got().contentType)
		assert.JSONEq(t, `{"note":"Series ended","updated_by":{"id":"","username":"alice","name":"","email":""}}`, string(got().body))
	})
}

// ifMatchServer answers every request with the given status, ETag header and JSON body, and records the
// If-Match header of the last request and whether the request carried one.
func ifMatchServer(t *testing.T, status int, etag, body string) (*Client, func() (ifMatch string, sent bool)) {
	t.Helper()
	var gotIfMatch string
	var gotSent bool
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, gotSent = r.Header["If-Match"]
		gotIfMatch = r.Header.Get("If-Match")
		if etag != "" {
			w.Header().Set("ETag", etag)
		}
		if body != "" {
			w.Header().Set("Content-Type", "application/json")
		}
		w.WriteHeader(status)
		_, _ = w.Write([]byte(body))
	}))
	t.Cleanup(server.Close)
	return NewClientWithHTTPClient(Config{BaseURL: server.URL}, server.Client()), func() (string, bool) { return gotIfMatch, gotSent }
}

func TestClient_GetZoomMeeting_ETag(t *testing.T) {
	t.Parallel()

	t.Run("the ETag response header is returned with the meeting and kept out of the body", func(t *testing.T) {
		t.Parallel()
		client, _ := ifMatchServer(t, http.StatusOK, "7", `{"id":"mtg-1","topic":"Weekly"}`)

		meeting, err := client.GetZoomMeeting(context.Background(), "mtg-1")

		require.NoError(t, err)
		assert.Equal(t, "7", meeting.ETag)
		assert.Equal(t, "Weekly", meeting.Topic)
		out, err := json.Marshal(meeting)
		require.NoError(t, err)
		assert.NotContains(t, string(out), "ETag", "the revision is transport metadata, not part of the resource")
	})

	t.Run("a response without an ETag leaves it empty", func(t *testing.T) {
		t.Parallel()
		client, _ := ifMatchServer(t, http.StatusOK, "", `{"id":"mtg-1"}`)

		meeting, err := client.GetZoomMeeting(context.Background(), "mtg-1")

		require.NoError(t, err)
		assert.Empty(t, meeting.ETag)
	})
}

func TestClient_UpdateZoomMeeting_IfMatch(t *testing.T) {
	t.Parallel()

	t.Run("a set precondition is sent as the If-Match header and not in the body", func(t *testing.T) {
		t.Parallel()
		client, got := ifMatchServer(t, http.StatusNoContent, "", "")

		err := client.UpdateZoomMeeting(context.Background(), "mtg-1", &itx.CreateZoomMeetingRequest{ID: "mtg-1", IfMatch: "7"})

		require.NoError(t, err)
		ifMatch, sent := got()
		assert.True(t, sent)
		assert.Equal(t, "7", ifMatch)
		body, err := json.Marshal(&itx.CreateZoomMeetingRequest{IfMatch: "7"})
		require.NoError(t, err)
		assert.NotContains(t, string(body), "7", "If-Match is transport metadata, never part of the request body")
	})

	t.Run("without a precondition no If-Match header is sent", func(t *testing.T) {
		t.Parallel()
		client, got := ifMatchServer(t, http.StatusNoContent, "", "")

		require.NoError(t, client.UpdateZoomMeeting(context.Background(), "mtg-1", &itx.CreateZoomMeetingRequest{ID: "mtg-1"}))

		_, sent := got()
		assert.False(t, sent)
	})

	t.Run("a stale precondition from ITX is a precondition failed error", func(t *testing.T) {
		t.Parallel()
		client, _ := ifMatchServer(t, http.StatusPreconditionFailed, "", `{"message":"this meeting was changed by someone else since you read it"}`)

		err := client.UpdateZoomMeeting(context.Background(), "mtg-1", &itx.CreateZoomMeetingRequest{IfMatch: "3"})

		require.Error(t, err)
		assert.Equal(t, domain.ErrorTypePreconditionFailed, domain.GetErrorType(err))
	})
}

func TestClient_UpdateOccurrence_IfMatch(t *testing.T) {
	t.Parallel()

	t.Run("a set precondition is sent as the If-Match header", func(t *testing.T) {
		t.Parallel()
		client, got := ifMatchServer(t, http.StatusNoContent, "", "")

		require.NoError(t, client.UpdateOccurrence(context.Background(), "mtg-1", "1640995200", &itx.UpdateOccurrenceRequest{Topic: "Moved", IfMatch: "7"}))

		ifMatch, sent := got()
		assert.True(t, sent)
		assert.Equal(t, "7", ifMatch)
	})

	t.Run("without a precondition no If-Match header is sent", func(t *testing.T) {
		t.Parallel()
		client, got := ifMatchServer(t, http.StatusNoContent, "", "")

		require.NoError(t, client.UpdateOccurrence(context.Background(), "mtg-1", "1640995200", &itx.UpdateOccurrenceRequest{Topic: "Moved"}))

		_, sent := got()
		assert.False(t, sent)
	})
}

func TestClient_GetMeetingJoinLink_Spans(t *testing.T) {
	t.Parallel()

	var sent url.Values
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		sent = r.URL.Query()
		_, _ = w.Write([]byte(`{"link":"https://example.com/join"}`))
	}))
	t.Cleanup(server.Close)

	recorder := tracetest.NewSpanRecorder()
	provider := sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(recorder))
	client := NewClientWithHTTPClient(Config{BaseURL: server.URL}, &http.Client{
		Transport: utils.NewTracedTransport(nil, nil, otelhttp.WithTracerProvider(provider)),
	})

	_, err := client.GetMeetingJoinLink(context.Background(), &itx.GetJoinLinkRequest{
		MeetingID: "mtg-1",
		UserID:    "marker-user-id",
		Name:      "Marker Name",
		Email:     "marker@example.com",
	})
	require.NoError(t, err)

	assert.Equal(t, "marker-user-id", sent.Get("user_id"))
	assert.Equal(t, "Marker Name", sent.Get("name"))
	assert.Equal(t, "marker@example.com", sent.Get("email"))

	spans := recorder.Ended()
	require.Len(t, spans, 1)
	recorded := fmt.Sprintf("%s %v %v %v", spans[0].Name(), spans[0].Attributes(), spans[0].Events(), spans[0].Status())
	assert.Contains(t, recorded, "email=REDACTED")
	assert.NotContains(t, strings.ToLower(recorded), "marker")
}
