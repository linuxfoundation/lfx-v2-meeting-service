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
				map[string]any{"_source": map[string]any{"object_id": "no-flags", "data": map[string]any{
					"meeting_and_occurrence_id": "500-600", "username": "dave"}}},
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

	// alice has both records (the indexed host document is only her invitee side); carol has none
	// cross-referenced, so only her document's own record is re-put.
	mappings := fakeXrefState{
		"v1_participant_by_meeting_user.invitee.100-200.alice":  "inv-listed",
		"v1_participant_by_meeting_user.attendee.100-200.alice": "att-listed",
	}

	// Dry run (reindex=false): processed counts the keys that would be re-put.
	processed, failed, skipped, _, _, err := reindexType(context.Background(), osServer.Client(), nil, mappings,
		osServer.URL, participantType, nil, false, pairs)

	require.NoError(t, err)
	assert.Equal(t, 3, processed, "alice's invitee and attendee records and carol's own record are re-put")
	assert.Equal(t, 0, failed)
	assert.Equal(t, 3, skipped, "documents for another user or meeting, and one with no resolvable record, are skipped")
	assert.Contains(t, searchBody, `"data.host":true`, "a pairs-file run only scans host documents")
	assert.Equal(t, []unmatchedPair{{"500-600", 3}}, pairs.unmatched(), "a listed pair that was not re-put is reported by line")
}

// fakeXrefState serves cross-reference lookups from a map; every other method is unused.
type fakeXrefState map[string]string

func (f fakeXrefState) Get(_ context.Context, key string) (jetstream.KeyValueEntry, error) {
	v, ok := f[key]
	if !ok {
		return nil, jetstream.ErrKeyNotFound
	}
	return fakeXrefEntry{value: []byte(v)}, nil
}
func (fakeXrefState) Put(context.Context, string, []byte) (uint64, error) { return 0, nil }
func (fakeXrefState) Create(context.Context, string, []byte, ...jetstream.KVCreateOpt) (uint64, error) {
	return 0, nil
}
func (fakeXrefState) Update(context.Context, string, []byte, uint64) (uint64, error) { return 0, nil }
func (fakeXrefState) Delete(context.Context, string, ...jetstream.KVDeleteOpt) error { return nil }

type fakeXrefEntry struct {
	jetstream.KeyValueEntry
	value []byte
}

func (e fakeXrefEntry) Value() []byte    { return e.value }
func (e fakeXrefEntry) Revision() uint64 { return 1 }

func TestResolveParticipantKeys_BothSides(t *testing.T) {
	mappings := fakeXrefState{
		"v1_participant_by_meeting_user.invitee.100-200.alice":  "inv-1",
		"v1_participant_by_meeting_user.attendee.100-200.alice": "att-1",
	}
	hit := osHit{}
	hit.Source.ObjectID = "inv-1"
	hit.Source.Data.IsInvited = true
	hit.Source.Data.Username = "alice"
	hit.Source.Data.MeetingAndOccurrenceID = "100-200"

	t.Run("an invited-only document keeps its own record by default", func(t *testing.T) {
		assert.Equal(t, []string{"itx-zoom-past-meetings-invitees.inv-1"}, keysOf(resolveParticipantKeys(context.Background(), mappings, hit, false)))
	})

	t.Run("a pairs-file run resolves both records from the cross-references", func(t *testing.T) {
		assert.Equal(t,
			[]string{"itx-zoom-past-meetings-invitees.inv-1", "itx-zoom-past-meetings-attendees.att-1"},
			keysOf(resolveParticipantKeys(context.Background(), mappings, hit, true)))
	})

	t.Run("a document with both flags set gets no guessed fallback key", func(t *testing.T) {
		both := hit
		both.Source.Data.IsAttended = true

		assert.Empty(t, keysOf(resolveParticipantKeys(context.Background(), fakeXrefState{}, both, true)))
	})

	t.Run("a deleted record's tombstone is not turned into a key", func(t *testing.T) {
		deleted := fakeXrefState{
			"v1_participant_by_meeting_user.invitee.100-200.alice":  "inv-1",
			"v1_participant_by_meeting_user.attendee.100-200.alice": "!del",
		}

		assert.Equal(t, []string{"itx-zoom-past-meetings-invitees.inv-1"}, keysOf(resolveParticipantKeys(context.Background(), deleted, hit, true)))
	})
}

// multiKV is a jetstream.KeyValue with a fixed set of readable keys; Update records the writes.
type multiKV struct {
	jetstream.KeyValue
	values  map[string]string
	updated []string
}

func (f *multiKV) Get(_ context.Context, key string) (jetstream.KeyValueEntry, error) {
	v, ok := f.values[key]
	if !ok {
		return nil, jetstream.ErrKeyNotFound
	}
	return fakeXrefEntry{value: []byte(v)}, nil
}

func (f *multiKV) Update(_ context.Context, key string, _ []byte, _ uint64) (uint64, error) {
	f.updated = append(f.updated, key)
	return 1, nil
}

// TestReindexType_PairsFile_Writes checks that a listed pair counts as matched only when a record
// was actually re-put: a pair whose keys are all missing from the KV bucket stays unmatched.
func TestReindexType_PairsFile_Writes(t *testing.T) {
	hit := func(objectID, meetingID, username string) map[string]any {
		return map[string]any{"_source": map[string]any{
			"object_id": objectID,
			"data":      map[string]any{"is_invited": true, "meeting_and_occurrence_id": meetingID, "username": username},
		}}
	}
	osServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		hits := []any{}
		if strings.HasPrefix(r.URL.Path, "/resources/_search") {
			hits = []any{hit("inv-present", "100-200", "alice"), hit("inv-missing", "300-400", "bob")}
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"_scroll_id": "s1", "hits": map[string]any{"hits": hits}})
	}))
	defer osServer.Close()

	pairs, err := parsePairs(strings.NewReader("100-200,alice\n300-400,bob\n"))
	require.NoError(t, err)
	kv := &multiKV{values: map[string]string{"itx-zoom-past-meetings-invitees.inv-present": "{}"}}

	processed, _, _, notFound, _, err := reindexType(context.Background(), osServer.Client(), kv, fakeXrefState{},
		osServer.URL, participantType, nil, true, pairs)

	require.NoError(t, err)
	assert.Equal(t, 1, processed)
	assert.Equal(t, 1, notFound)
	assert.Equal(t, []string{"itx-zoom-past-meetings-invitees.inv-present"}, kv.updated)
	assert.Equal(t, []unmatchedPair{{"300-400", 2}}, pairs.unmatched(), "the pair whose record was missing is still reported")
}

func keysOf(keys []string, _ bool) []string { return keys }

// errXrefState fails every cross-reference lookup with a non-NotFound error.
type errXrefState struct{ fakeXrefState }

func (errXrefState) Get(context.Context, string) (jetstream.KeyValueEntry, error) {
	return nil, errors.New("timeout")
}

func TestResolveParticipantKeys_LookupFailure(t *testing.T) {
	hit := osHit{}
	hit.Source.ObjectID = "inv-1"
	hit.Source.Data.IsInvited = true
	hit.Source.Data.Username = "alice"
	hit.Source.Data.MeetingAndOccurrenceID = "100-200"

	keys, failed := resolveParticipantKeys(context.Background(), errXrefState{}, hit, true)

	assert.True(t, failed, "a cross-reference lookup error is reported, not swallowed")
	assert.Equal(t, []string{"itx-zoom-past-meetings-invitees.inv-1"}, keys, "the document's own record is still re-put")
}
