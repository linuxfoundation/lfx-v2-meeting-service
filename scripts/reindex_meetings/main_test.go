// Copyright The Linux Foundation and each contributor to LFX.
// SPDX-License-Identifier: MIT

package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/nats-io/nats.go/jetstream"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type fakeEntry struct {
	jetstream.KeyValueEntry
	value    []byte
	revision uint64
}

func (e fakeEntry) Value() []byte    { return e.value }
func (e fakeEntry) Revision() uint64 { return e.revision }

// fakeKV holds one key. afterGet, when set, runs between Get and Update to
// simulate a live writer racing the script.
type fakeKV struct {
	jetstream.KeyValue
	value     []byte
	revision  uint64
	exists    bool
	afterGet  func(*fakeKV)
	updateErr error
	updates   int
}

func (f *fakeKV) Get(_ context.Context, _ string) (jetstream.KeyValueEntry, error) {
	if !f.exists {
		return nil, jetstream.ErrKeyNotFound
	}
	entry := fakeEntry{value: f.value, revision: f.revision}
	if f.afterGet != nil {
		f.afterGet(f)
	}
	return entry, nil
}

func (f *fakeKV) Update(_ context.Context, _ string, value []byte, revision uint64) (uint64, error) {
	if f.updateErr != nil {
		return 0, f.updateErr
	}
	if !f.exists || revision != f.revision {
		// Shape returned by a replicated stream: wraps ErrKeyRevisionMismatch, not ErrKeyExists.
		return 0, fmt.Errorf("%w: %w", errors.New("wrong last sequence"), jetstream.ErrKeyRevisionMismatch)
	}
	f.updates++
	f.value = value
	f.revision++
	return f.revision, nil
}

func TestReputEntry(t *testing.T) {
	ctx := context.Background()
	const key = "itx-zoom-meetings-registrants-v2.00000000-0000-0000-0000-000000000001"

	t.Run("unchanged key is re-put at the read revision", func(t *testing.T) {
		kv := &fakeKV{value: []byte(`{"username":"alice"}`), revision: 7, exists: true}

		assert.Equal(t, reputProcessed, reputEntry(ctx, kv, key))
		assert.Equal(t, 1, kv.updates)
		assert.Equal(t, uint64(8), kv.revision)
	})

	t.Run("concurrent write is not overwritten with the stale value", func(t *testing.T) {
		kv := &fakeKV{value: []byte(`{"username":"alice"}`), revision: 7, exists: true}
		kv.afterGet = func(f *fakeKV) {
			f.value = []byte(`{"username":"alice","_sdc_deleted_at":"2026-01-01T00:00:00Z"}`)
			f.revision = 8
		}

		assert.Equal(t, reputSuperseded, reputEntry(ctx, kv, key))
		assert.Equal(t, 0, kv.updates)
		assert.JSONEq(t, `{"username":"alice","_sdc_deleted_at":"2026-01-01T00:00:00Z"}`, string(kv.value))
	})

	t.Run("concurrent hard delete is not overwritten", func(t *testing.T) {
		kv := &fakeKV{value: []byte(`{"username":"alice"}`), revision: 7, exists: true}
		kv.afterGet = func(f *fakeKV) {
			f.exists = false
			f.revision = 8
		}

		assert.Equal(t, reputSuperseded, reputEntry(ctx, kv, key))
		assert.Equal(t, 0, kv.updates)
		assert.False(t, kv.exists)
	})

	t.Run("missing key is reported not found", func(t *testing.T) {
		kv := &fakeKV{}

		assert.Equal(t, reputNotFound, reputEntry(ctx, kv, key))
	})

	t.Run("other update error is a failure", func(t *testing.T) {
		kv := &fakeKV{value: []byte(`{}`), revision: 1, exists: true, updateErr: errors.New("timeout")}

		assert.Equal(t, reputFailed, reputEntry(ctx, kv, key))
	})
}

func TestTypeSupported(t *testing.T) {
	ok, _ := typeSupported("v1_past_meeting", true)
	assert.True(t, ok)

	ok, _ = typeSupported("v1_meeting_rsvp", true)
	assert.True(t, ok)

	ok, _ = typeSupported("v1_past_meeting_participant", true)
	assert.True(t, ok)

	ok, listed := typeSupported("not_a_type", true)
	assert.False(t, ok)
	assert.Contains(t, listed, "v1_past_meeting")

	ok, listed = typeSupported("not_a_type", false)
	assert.False(t, ok)
	assert.Contains(t, listed, "v1_past_meeting_participant")
}

func TestReputEntryChecked(t *testing.T) {
	ctx := context.Background()

	t.Run("a nil check behaves like reputEntry", func(t *testing.T) {
		kv := &fakeKV{exists: true, value: []byte("v"), revision: 3}

		assert.Equal(t, reputProcessed, reputEntryChecked(ctx, kv, "k", nil))
		assert.Equal(t, 1, kv.updates)
	})

	t.Run("a value that passes the check is re-put", func(t *testing.T) {
		kv := &fakeKV{exists: true, value: []byte("v"), revision: 3}

		got := reputEntryChecked(ctx, kv, "k", func([]byte) error { return nil })

		assert.Equal(t, reputProcessed, got)
		assert.Equal(t, 1, kv.updates)
	})

	t.Run("a value that fails the check is a failure and is not written", func(t *testing.T) {
		kv := &fakeKV{exists: true, value: []byte("v"), revision: 3}

		got := reputEntryChecked(ctx, kv, "k", func([]byte) error { return errors.New("bad record") })

		assert.Equal(t, reputFailed, got)
		assert.Equal(t, 0, kv.updates)
	})

	t.Run("the check sees the value that is written", func(t *testing.T) {
		kv := &fakeKV{exists: true, value: []byte("read-value"), revision: 3}
		var checked []byte

		reputEntryChecked(ctx, kv, "k", func(v []byte) error { checked = v; return nil })

		assert.Equal(t, []byte("read-value"), checked)
		assert.Equal(t, []byte("read-value"), kv.value)
	})

	t.Run("a missing key is not checked", func(t *testing.T) {
		kv := &fakeKV{}
		called := false

		got := reputEntryChecked(ctx, kv, "k", func([]byte) error { called = true; return nil })

		assert.Equal(t, reputNotFound, got)
		assert.False(t, called)
	})
}

func TestScrollQuery(t *testing.T) {
	t.Run("selects the object type only by default", func(t *testing.T) {
		got := scrollQuery("v1_past_meeting_participant", false)

		assert.Equal(t, map[string]any{"term": map[string]any{"object_type": "v1_past_meeting_participant"}}, got)
	})

	t.Run("narrows to host documents for a pairs-file run", func(t *testing.T) {
		raw, err := json.Marshal(scrollQuery("v1_past_meeting_participant", true))

		require.NoError(t, err)
		assert.JSONEq(t, `{"bool":{"filter":[{"term":{"object_type":"v1_past_meeting_participant"}},{"term":{"data.host":true}}]}}`, string(raw))
	})
}

// TestReindexType_PairsFile runs reindexType against a fake OpenSearch and verifies that a
// -pairs-file run re-puts only the listed participants and asks OpenSearch for host documents.
func TestReindexType_PairsFile(t *testing.T) {
	hit := func(objectID, meetingID, username string) map[string]any {
		return map[string]any{"_source": map[string]any{
			"object_id": objectID,
			"data": map[string]any{
				"is_invited": true, "meeting_and_occurrence_id": meetingID, "username": username,
			},
		}}
	}
	var searchBody string
	osServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodPost && strings.HasPrefix(r.URL.Path, "/resources/_search"):
			raw, _ := io.ReadAll(r.Body)
			searchBody = string(raw)
			_ = json.NewEncoder(w).Encode(map[string]any{"_scroll_id": "s1", "hits": map[string]any{"hits": []any{
				hit("inv-listed", "100-200", "alice"),
				hit("inv-other-user", "100-200", "bob"),
				hit("inv-other-meeting", "999-999", "alice"),
				hit("inv-prefixed", "300-400", "auth0|carol"),
			}}})
		case r.Method == http.MethodPost && r.URL.Path == "/_search/scroll":
			_ = json.NewEncoder(w).Encode(map[string]any{"_scroll_id": "s1", "hits": map[string]any{"hits": []any{}}})
		default:
			w.WriteHeader(http.StatusOK)
		}
	}))
	defer osServer.Close()

	pairs, err := parsePairs(strings.NewReader("100-200,alice\n300-400,carol\n500-600,dave\n"))
	require.NoError(t, err)

	// Dry run (reindex=false): processed counts the keys that would be re-put.
	processed, failed, skipped, _, _, err := reindexType(context.Background(), osServer.Client(), nil, nil,
		osServer.URL, participantType, nil, false, pairs)

	require.NoError(t, err)
	assert.Equal(t, 2, processed, "only the two listed participants are re-put")
	assert.Equal(t, 0, failed)
	assert.Equal(t, 2, skipped, "a document for another user or another meeting is skipped")
	assert.Contains(t, searchBody, `"data.host":true`, "a pairs-file run only scans host documents")
	assert.Equal(t, []unmatchedPair{{"500-600", 3}}, pairs.unmatched(), "a listed pair no document matched is reported by line")
}
