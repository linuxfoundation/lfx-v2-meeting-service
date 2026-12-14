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
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/linuxfoundation/lfx-v2-meeting-service/internal/domain"
	"github.com/linuxfoundation/lfx-v2-meeting-service/pkg/models/itx"
)

func TestClient_DeletePastMeetingArtifacts(t *testing.T) {
	t.Parallel()

	deleters := map[string]struct {
		path string
		call func(c *Client, req *itx.DeletePastMeetingArtifactRequest) error
	}{
		"recording": {"/v2/zoom/past_meetings/pm-1/recording", func(c *Client, req *itx.DeletePastMeetingArtifactRequest) error {
			return c.DeletePastMeetingRecording(context.Background(), "pm-1", req)
		}},
		"transcript": {"/v2/zoom/past_meetings/pm-1/transcript", func(c *Client, req *itx.DeletePastMeetingArtifactRequest) error {
			return c.DeletePastMeetingTranscript(context.Background(), "pm-1", req)
		}},
		"summary": {"/v2/zoom/past_meetings/pm-1/summaries/sum-1", func(c *Client, req *itx.DeletePastMeetingArtifactRequest) error {
			return c.DeletePastMeetingSummary(context.Background(), "pm-1", "sum-1", req)
		}},
	}

	for name, d := range deleters {
		t.Run(name+": sends DELETE with deleted_by in the body", func(t *testing.T) {
			t.Parallel()
			var method, path string
			var body []byte
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				method, path = r.Method, r.URL.Path
				body, _ = io.ReadAll(r.Body)
				w.WriteHeader(http.StatusNoContent)
			}))
			t.Cleanup(server.Close)
			client := NewClientWithHTTPClient(Config{BaseURL: server.URL}, server.Client())

			err := d.call(client, &itx.DeletePastMeetingArtifactRequest{DeletedBy: &itx.User{Username: "alice", Email: "alice@example.com"}})
			require.NoError(t, err)

			assert.Equal(t, http.MethodDelete, method)
			assert.Equal(t, d.path, path)
			var got struct {
				DeletedBy struct {
					Username string `json:"username"`
					Email    string `json:"email"`
				} `json:"deleted_by"`
			}
			require.NoError(t, json.Unmarshal(body, &got), "body: %s", body)
			assert.Equal(t, "alice", got.DeletedBy.Username)
			assert.Equal(t, "alice@example.com", got.DeletedBy.Email)
		})

		t.Run(name+": a 404 from ITX is a not found error", func(t *testing.T) {
			t.Parallel()
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				w.WriteHeader(http.StatusNotFound)
				_, _ = w.Write([]byte(`{"code":"404","message":"not found"}`))
			}))
			t.Cleanup(server.Close)
			client := NewClientWithHTTPClient(Config{BaseURL: server.URL}, server.Client())

			err := d.call(client, &itx.DeletePastMeetingArtifactRequest{DeletedBy: &itx.User{Username: "alice"}})

			require.Error(t, err)
			assert.Equal(t, domain.ErrorTypeNotFound, domain.GetErrorType(err))
		})
	}
}

func TestClient_RestorePastMeetingArtifacts(t *testing.T) {
	t.Parallel()

	restorers := map[string]struct {
		path string
		call func(c *Client, req *itx.RestorePastMeetingArtifactRequest) error
	}{
		"recording": {"/v2/zoom/past_meetings/pm-1/recording/restore", func(c *Client, req *itx.RestorePastMeetingArtifactRequest) error {
			return c.RestorePastMeetingRecording(context.Background(), "pm-1", req)
		}},
		"transcript": {"/v2/zoom/past_meetings/pm-1/transcript/restore", func(c *Client, req *itx.RestorePastMeetingArtifactRequest) error {
			return c.RestorePastMeetingTranscript(context.Background(), "pm-1", req)
		}},
	}

	for name, r := range restorers {
		t.Run(name+": sends POST with restored_by in the body", func(t *testing.T) {
			t.Parallel()
			var method, path string
			var body []byte
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
				method, path = req.Method, req.URL.Path
				body, _ = io.ReadAll(req.Body)
				w.WriteHeader(http.StatusNoContent)
			}))
			t.Cleanup(server.Close)
			client := NewClientWithHTTPClient(Config{BaseURL: server.URL}, server.Client())

			err := r.call(client, &itx.RestorePastMeetingArtifactRequest{RestoredBy: &itx.User{Username: "alice", Name: "Alice"}})
			require.NoError(t, err)

			assert.Equal(t, http.MethodPost, method)
			assert.Equal(t, r.path, path)
			var got struct {
				RestoredBy struct {
					Username string `json:"username"`
					Name     string `json:"name"`
				} `json:"restored_by"`
			}
			require.NoError(t, json.Unmarshal(body, &got), "body: %s", body)
			assert.Equal(t, "alice", got.RestoredBy.Username)
			assert.Equal(t, "Alice", got.RestoredBy.Name)
		})

		for status, want := range map[int]domain.ErrorType{
			http.StatusNotFound: domain.ErrorTypeNotFound,
			http.StatusConflict: domain.ErrorTypeConflict,
		} {
			t.Run(fmt.Sprintf("%s: a %d from ITX maps to its error type", name, status), func(t *testing.T) {
				t.Parallel()
				server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
					w.WriteHeader(status)
					_, _ = w.Write([]byte(`{"code":"x","message":"failed"}`))
				}))
				t.Cleanup(server.Close)
				client := NewClientWithHTTPClient(Config{BaseURL: server.URL}, server.Client())

				err := r.call(client, &itx.RestorePastMeetingArtifactRequest{RestoredBy: &itx.User{Username: "alice"}})

				require.Error(t, err)
				assert.Equal(t, want, domain.GetErrorType(err))
			})
		}
	}
}
