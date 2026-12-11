// Copyright The Linux Foundation and each contributor to LFX.
// SPDX-License-Identifier: MIT

// reindex_meetings re-triggers the full event processing pipeline for any
// combination of v1 object types by re-putting their NATS KV entries so the
// existing consumer event handler picks them up and re-enriches + re-indexes them.
//
// Usage:
//
//	NATS_URL=nats://localhost:4222 OPENSEARCH_URL=http://localhost:9200 \
//	  go run ./scripts/reindex_meetings/ -types v1_meeting,v1_past_meeting
//
// Optional flags:
//
//	-types   Comma-separated list of object types to reindex (required).
//	         Supported values:
//	           v1_meeting
//	           v1_meeting_registrant
//	           v1_meeting_rsvp
//	           v1_meeting_attachment
//	           v1_past_meeting
//	           v1_past_meeting_participant  (covers both invitees and attendees)
//	           v1_past_meeting_recording
//	           v1_past_meeting_summary
//	           v1_past_meeting_attachment
//	-reindex Actually re-put KV entries and trigger reindexing (default: false,
//	         logs what would be re-put without making any changes). Each re-put
//	         is a compare-and-set on the revision that was read; keys a live
//	         writer changed in between are skipped and counted as superseded.
//	-pairs-file
//	         Path to a file of "past_meeting_id,username" lines (blank lines and
//	         # comments allowed). Re-puts only the v1_past_meeting_participant
//	         records of those pairs. It only scans documents with host=true, so
//	         a pair needs at least one indexed host=true participant document.
//	         Only valid with -types v1_past_meeting_participant, without
//	         -missing-only. Pairs no indexed document matches are logged.
//	-missing-only
//	         Instead of refreshing records that are already indexed, find the
//	         v1-objects records the event handler never indexed (no success
//	         marker in the meeting Postgres state) and re-put only those. Needs no OpenSearch.
//	         Supported for every type above. Dry-run by default, like -reindex.
//
// Environment variables:
//
//	NATS_URL       NATS server URL (default: nats://127.0.0.1:4222)
//	OPENSEARCH_URL OpenSearch base URL (default: http://localhost:9200);
//	               not used with -missing-only
package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/linuxfoundation/lfx-v2-meeting-service/internal/domain"
	"github.com/linuxfoundation/lfx-v2-meeting-service/internal/infrastructure/eventstate"
	"github.com/nats-io/nats.go"
	"github.com/nats-io/nats.go/jetstream"
)

const (
	kvBucketName   = "v1-objects"
	scrollPageSize = 200

	// participantType is the object type whose KV keys are resolved from the invitee and
	// attendee cross-references rather than from a key prefix.
	participantType = "v1_past_meeting_participant"
)

// objectTypeConfig maps an OpenSearch object_type to one or more KV key prefixes.
// v1_past_meeting_participant is handled specially — see resolveParticipantKeys.
var objectTypeConfig = map[string][]string{
	"v1_meeting":                  {"itx-zoom-meetings-v2."},
	"v1_meeting_registrant":       {"itx-zoom-meetings-registrants-v2."},
	"v1_meeting_rsvp":             {"itx-zoom-meetings-invite-responses-v2."},
	"v1_meeting_attachment":       {"itx-zoom-meetings-attachments-v2."},
	"v1_past_meeting":             {"itx-zoom-past-meetings."},
	"v1_past_meeting_participant": nil, // handled specially via resolveParticipantKeys
	"v1_past_meeting_recording":   {"itx-zoom-past-meetings-recordings."},
	"v1_past_meeting_summary":     {"itx-zoom-past-meetings-summaries."},
	"v1_past_meeting_attachment":  {"itx-zoom-past-meetings-attachments."},
}

// osHit holds just enough of each OpenSearch hit to get the object_id and,
// for participants, the flags and username needed to resolve invitee/attendee KV keys.
type osHit struct {
	Source struct {
		ObjectID string `json:"object_id"`
		Data     struct {
			IsInvited              bool   `json:"is_invited"`
			IsAttended             bool   `json:"is_attended"`
			Username               string `json:"username"`
			MeetingAndOccurrenceID string `json:"meeting_and_occurrence_id"`
		} `json:"data"`
	} `json:"_source"`
}

// osScrollResponse is the minimal shape of a scroll API response.
type osScrollResponse struct {
	ScrollID string `json:"_scroll_id"`
	Hits     struct {
		Hits []osHit `json:"hits"`
	} `json:"hits"`
}

func main() {
	typesFlag := flag.String("types", "", "comma-separated list of object types to reindex (required)")
	reindex := flag.Bool("reindex", false, "actually re-put KV entries and trigger reindexing (default: logs only)")
	missingOnly := flag.Bool("missing-only", false, "re-put only the v1-objects records that have no success marker in the meeting Postgres state, i.e. were never indexed (needs no OpenSearch)")
	pairsFile := flag.String("pairs-file", "", "file of past_meeting_id,username lines; re-put only those v1_past_meeting_participant records (needs -types v1_past_meeting_participant)")
	flag.Parse()

	osURL := os.Getenv("OPENSEARCH_URL")
	if osURL == "" {
		osURL = "http://localhost:9200"
	}

	natsURL := os.Getenv("NATS_URL")
	if natsURL == "" {
		natsURL = nats.DefaultURL
	}

	if *typesFlag == "" {
		fmt.Fprintf(os.Stderr, "error: -types is required\nsupported types: %s\n", strings.Join(supportedTypes(), ", "))
		os.Exit(1)
	}

	// Validate and collect requested types.
	requestedTypes := strings.Split(*typesFlag, ",")
	for _, t := range requestedTypes {
		t = strings.TrimSpace(t)
		if ok, supported := typeSupported(t, *missingOnly); !ok {
			slog.Error("unsupported object type", "type", t, "missing_only", *missingOnly)
			fmt.Fprintf(os.Stderr, "supported types: %s\n", strings.Join(supported, ", "))
			os.Exit(1)
		}
	}

	var pairs *pairSet
	if *pairsFile != "" {
		if *missingOnly || len(requestedTypes) != 1 || strings.TrimSpace(requestedTypes[0]) != participantType {
			fmt.Fprintf(os.Stderr, "error: -pairs-file needs -types %s and cannot be combined with -missing-only\n", participantType)
			os.Exit(1)
		}
		f, err := os.Open(*pairsFile)
		if err != nil {
			fmt.Fprintf(os.Stderr, "error: open -pairs-file: %v\n", err)
			os.Exit(1)
		}
		pairs, err = parsePairs(f)
		_ = f.Close()
		if err != nil {
			fmt.Fprintf(os.Stderr, "error: -pairs-file: %v\n", err)
			os.Exit(1)
		}
	}

	ctx := context.Background()

	slog.InfoContext(ctx, "reindex_meetings starting",
		"opensearch_url", osURL,
		"nats_url", natsURL,
		"reindex", *reindex,
		"missing_only", *missingOnly,
		"types", *typesFlag,
		"pairs", pairsCount(pairs),
	)

	// --- NATS + JetStream ---
	nc, err := nats.Connect(natsURL,
		nats.Timeout(10*time.Second),
		nats.MaxReconnects(5),
		nats.ReconnectWait(2*time.Second),
	)
	if err != nil {
		slog.ErrorContext(ctx, "failed to connect to NATS", "error", err)
		os.Exit(1)
	}

	var exitCode int
	if *missingOnly {
		exitCode = runMissing(ctx, nc, requestedTypes, *reindex)
	} else {
		exitCode = run(ctx, nc, natsURL, osURL, requestedTypes, *reindex, pairs)
	}
	nc.Close()
	os.Exit(exitCode)
}

func run(ctx context.Context, nc *nats.Conn, _, osURL string, requestedTypes []string, reindex bool, pairs *pairSet) int {
	js, err := jetstream.New(nc)
	if err != nil {
		slog.ErrorContext(ctx, "failed to create JetStream context", "error", err)
		return 1
	}

	kv, err := js.KeyValue(ctx, kvBucketName)
	if err != nil {
		slog.ErrorContext(ctx, "failed to bind to KV bucket", "bucket", kvBucketName, "error", err)
		return 1
	}

	kvMappings, err := eventstate.Open(ctx, os.Getenv("MEETING_STATE_DATABASE_URL"))
	if err != nil {
		slog.ErrorContext(ctx, "failed to open meeting state database")
		return 1
	}
	defer kvMappings.Close()
	if err := kvMappings.Ready(ctx); err != nil {
		slog.ErrorContext(ctx, "meeting state cutover is not verified")
		return 1
	}

	httpClient := &http.Client{Timeout: 30 * time.Second}

	var totalProcessed, totalFailed, totalSkipped, totalNotFound, totalSuperseded int

	for _, objectType := range requestedTypes {
		objectType = strings.TrimSpace(objectType)
		prefixes := objectTypeConfig[objectType]

		slog.InfoContext(ctx, "processing object type", "object_type", objectType)

		processed, failed, skipped, notFound, superseded, err := reindexType(ctx, httpClient, kv, kvMappings, osURL, objectType, prefixes, reindex, pairs)
		if err != nil {
			slog.ErrorContext(ctx, "fatal error processing type", "object_type", objectType, "error", err)
			return 1
		}

		slog.InfoContext(ctx, "finished object type",
			"object_type", objectType,
			"processed", processed,
			"failed", failed,
			"skipped", skipped,
			"not_found", notFound,
			"superseded", superseded,
		)

		totalProcessed += processed
		totalFailed += failed
		totalSkipped += skipped
		totalNotFound += notFound
		totalSuperseded += superseded
	}

	slog.InfoContext(ctx, "reindex_meetings complete",
		"processed", totalProcessed,
		"failed", totalFailed,
		"skipped", totalSkipped,
		"not_found", totalNotFound,
		"superseded", totalSuperseded,
	)

	if totalFailed > 0 {
		return 1
	}
	return 0
}

// reindexType scrolls OpenSearch for a given object_type, then re-puts each
// matching entry across all KV prefixes for that type.
// For v1_past_meeting_participant, kvMappings is used to resolve the attendee ID cross-reference.
func reindexType(
	ctx context.Context,
	httpClient *http.Client,
	kv jetstream.KeyValue,
	kvMappings domain.EventState,
	osURL, objectType string,
	kvPrefixes []string,
	reindex bool,
	pairs *pairSet,
) (processed, failed, skipped, notFound, superseded int, err error) {
	scrollID, firstPage, err := openScroll(ctx, httpClient, osURL, objectType, scrollPageSize, pairs != nil)
	if err != nil {
		return 0, 0, 0, 0, 0, fmt.Errorf("open scroll: %w", err)
	}
	defer func() {
		if err := deleteScroll(ctx, httpClient, osURL, scrollID); err != nil {
			slog.WarnContext(ctx, "failed to delete scroll context", "error", err)
		}
	}()

	isParticipant := objectType == participantType

	page := firstPage
	for len(page) > 0 {

		for _, hit := range page {
			id := hit.Source.ObjectID
			if id == "" {
				skipped++
				continue
			}

			var kvKeys []string
			var pairKeyFound pairKey
			var lookupFailed bool
			if isParticipant {
				if pairs != nil {
					var listed bool
					pairKeyFound, listed = pairs.find(hit.Source.Data.MeetingAndOccurrenceID, hit.Source.Data.Username)
					if !listed {
						skipped++ // not one of the listed pairs
						continue
					}
				}
				kvKeys, lookupFailed = resolveParticipantKeys(ctx, kvMappings, hit, pairs != nil)
				if lookupFailed {
					failed++ // exit non-zero: a record of this participant was not looked up
					if pairs != nil {
						pairs.markLookupFailed(pairKeyFound)
					}
				}
				if len(kvKeys) == 0 {
					slog.WarnContext(ctx, "skipping participant: no participant KV keys resolved", "object_id", id)
					skipped++
					continue
				}

			} else {
				for _, prefix := range kvPrefixes {
					kvKeys = append(kvKeys, prefix+id)
				}
			}

			handled := false // at least one record was (or, in a dry run, would be) re-put
			for _, kvKey := range kvKeys {
				if !reindex {
					slog.InfoContext(ctx, "[dry-run] would re-put", "key", kvKey)
					processed++
					handled = true
					continue
				}

				switch reputEntry(ctx, kv, kvKey) {
				case reputProcessed:
					processed++
					handled = true
				case reputNotFound:
					notFound++
				case reputSuperseded:
					superseded++
					handled = true // a live writer already refreshed it
				case reputFailed:
					failed++
				}
			}
			if pairs != nil && handled {
				pairs.markMatched(pairKeyFound)
			}
		}

		slog.InfoContext(ctx, "progress",
			"object_type", objectType,
			"processed", processed,
			"failed", failed,
			"skipped", skipped,
			"not_found", notFound,
			"superseded", superseded,
		)

		page, scrollID, err = nextScrollPage(ctx, httpClient, osURL, scrollID)
		if err != nil {
			return processed, failed, skipped, notFound, superseded, fmt.Errorf("scroll page: %w", err)
		}
	}

	if pairs != nil {
		logUnmatchedPairs(ctx, pairs)
	}
	return processed, failed, skipped, notFound, superseded, nil
}

// maxUnmatchedLogged caps how many unmatched pairs are logged individually.
const maxUnmatchedLogged = 50

// logUnmatchedPairs reports the -pairs-file pairs that were never re-put: no host=true document
// matched, or its participant keys did not resolve. Typical causes are a deleted past meeting, a
// username that differs from the indexed one, or a pair whose only indexed document has host=false.
// Pairs are identified by file line, never by username.
func logUnmatchedPairs(ctx context.Context, pairs *pairSet) {
	unmatched := pairs.unmatched()
	slog.InfoContext(ctx, "pairs-file summary",
		"listed", len(pairs.wanted),
		"matched", len(pairs.matched),
		"unmatched", len(unmatched),
	)
	for i, key := range unmatched {
		if i == maxUnmatchedLogged {
			slog.WarnContext(ctx, "more unmatched pairs not shown", "remaining", len(unmatched)-i)
			break
		}
		slog.WarnContext(ctx, "listed pair was not re-put", "past_meeting_id", key.pastMeetingID, "line", key.line)
	}
}

// pairsCount is the number of listed pairs, or 0 when no -pairs-file was given.
func pairsCount(pairs *pairSet) int {
	if pairs == nil {
		return 0
	}
	return len(pairs.wanted)
}

type reputResult int

const (
	reputProcessed reputResult = iota
	reputNotFound
	reputSuperseded
	reputFailed
)

// reputEntry re-writes the current value of kvKey so the consumer reprocesses it.
// The write is a compare-and-set on the revision that was read: if a live writer
// changed or deleted the key in between, the write is rejected and the key is
// skipped, because that newer write already triggers the consumer with current data.
func reputEntry(ctx context.Context, kv jetstream.KeyValue, kvKey string) reputResult {
	return reputEntryChecked(ctx, kv, kvKey, nil)
}

// reputEntryChecked is reputEntry with an optional validation of the value that
// is about to be written. The same read supplies both the value that is checked
// and the revision the write is conditional on, so what is validated is exactly
// what is re-put. A value that fails the check is counted as a failure and is not
// written, because the consumer would reject it and the record would stay missing
// behind a run that looked successful.
func reputEntryChecked(ctx context.Context, kv jetstream.KeyValue, kvKey string, check func([]byte) error) reputResult {
	entry, err := kv.Get(ctx, kvKey)
	if err != nil {
		if errors.Is(err, jetstream.ErrKeyNotFound) {
			slog.WarnContext(ctx, "key not found in KV bucket", "key", kvKey)
			return reputNotFound
		}
		slog.ErrorContext(ctx, "failed to get KV entry", "key", kvKey, "error", err)
		return reputFailed
	}

	if check != nil {
		if err := check(entry.Value()); err != nil {
			slog.ErrorContext(ctx, "record failed validation, not re-putting it", "key", kvKey, "error", err)
			return reputFailed
		}
	}

	if _, err := kv.Update(ctx, kvKey, entry.Value(), entry.Revision()); err != nil {
		// Update reports a revision conflict as ErrKeyRevisionMismatch, which ErrKeyExists
		// does not match on replicated streams.
		if errors.Is(err, jetstream.ErrKeyRevisionMismatch) || errors.Is(err, jetstream.ErrKeyExists) {
			slog.InfoContext(ctx, "skipping: key changed since read; live write wins", "key", kvKey)
			return reputSuperseded
		}
		slog.ErrorContext(ctx, "failed to re-put KV entry", "key", kvKey, "error", err)
		return reputFailed
	}
	return reputProcessed
}

// resolveParticipantKeys returns the KV key(s) to re-put for a v1_past_meeting_participant hit.
//
// In v1, invitees and attendees live in separate KV buckets with separate IDs:
//   - Invitee: itx-zoom-past-meetings-invitees.<invitee_id>
//   - Attendee: itx-zoom-past-meetings-attendees.<attendee_id>
//
// The OpenSearch object_id is the invitee_id when is_invited=true, or the attendee_id
// when is_attended=true only. When both flags are set, the merged document carries the
// invitee_id as object_id; the attendee_id is resolved via the
// v1_participant_by_meeting_user.attendee.<meeting_and_occurrence_id>.<username>
// cross-reference stored in the meeting-owned Postgres state.
func resolveParticipantKeys(ctx context.Context, kvMappings domain.EventState, hit osHit, bothSides bool) (keys []string, lookupFailed bool) {
	id := hit.Source.ObjectID
	isInvited := hit.Source.Data.IsInvited
	isAttended := hit.Source.Data.IsAttended
	username := hit.Source.Data.Username
	meetingAndOccurrenceID := hit.Source.Data.MeetingAndOccurrenceID

	// ownKey is the record the document itself points at, by its indexed presence flags.
	var ownKey string
	switch {
	case isInvited:
		ownKey = "itx-zoom-past-meetings-invitees." + id
	case isAttended:
		ownKey = "itx-zoom-past-meetings-attendees." + id
	}

	if (!isInvited || !isAttended) && !bothSides {
		if ownKey == "" {
			return nil, false
		}
		return []string{ownKey}, false
	}

	// When both flags are set the object_id may be either the invitee or attendee ID, so look
	// up both via the v1_participant_by_meeting_user cross-references. A -pairs-file run does
	// this for every document: it scans only host documents, which can be the invitee side of a
	// participant whose attendee record is indexed with host=false and so is never scanned.
	if username != "" && meetingAndOccurrenceID != "" {
		// The xref key uses the raw lf_sso value without the auth0| prefix that
		// some OpenSearch documents may carry in the username field.
		rawUsername := strings.TrimPrefix(username, "auth0|")
		for _, side := range []struct{ name, kvPrefix string }{
			{"invitee", "itx-zoom-past-meetings-invitees."},
			{"attendee", "itx-zoom-past-meetings-attendees."},
		} {
			xref := fmt.Sprintf("v1_participant_by_meeting_user.%s.%s.%s", side.name, meetingAndOccurrenceID, rawUsername)
			entry, xrefErr := kvMappings.Get(ctx, xref)
			if xrefErr == nil {
				if sideID := string(entry.Value()); sideID != "" && sideID != tombstoneMarker {
					keys = append(keys, side.kvPrefix+sideID)
				}
			} else if !errors.Is(xrefErr, jetstream.ErrKeyNotFound) {
				// The key embeds the username, so log the meeting and side only.
				lookupFailed = true // a record may exist that this run could not find
				slog.WarnContext(ctx, "failed to look up participant cross-reference",
					"side", side.name, "meeting_and_occurrence_id", meetingAndOccurrenceID, "error", xrefErr)
			}
		}
	}
	if bothSides && isInvited != isAttended && !slices.Contains(keys, ownKey) {
		// Fallback for the document's own record. With both flags set object_id may be either
		// ID, so only the cross-references can name the keys then.
		keys = append(keys, ownKey)
	}
	return keys, lookupFailed
}

// scrollQuery selects the documents of objectType, narrowed to host participants when the
// run is limited to a -pairs-file. This couples the flag to host documents: a listed pair is only
// found through a participant document with host=true (for a host who attended, the invitee
// document carries it), which keeps the scroll small instead of walking every participant.
func scrollQuery(objectType string, hostOnly bool) map[string]any {
	typeFilter := map[string]any{"term": map[string]any{"object_type": objectType}}
	if !hostOnly {
		return typeFilter
	}
	return map[string]any{"bool": map[string]any{"filter": []any{
		typeFilter,
		map[string]any{"term": map[string]any{"data.host": true}},
	}}}
}

// openScroll opens an OpenSearch scroll for all documents of the given object_type.
func openScroll(ctx context.Context, client *http.Client, osURL, objectType string, pageSize int, hostOnly bool) (string, []osHit, error) {
	sourceFields := []string{"object_id"}
	if objectType == participantType {
		sourceFields = append(sourceFields, "data.is_invited", "data.is_attended", "data.username", "data.meeting_and_occurrence_id")
	}

	query := map[string]any{
		"query":   scrollQuery(objectType, hostOnly),
		"_source": sourceFields,
		"size":    pageSize,
	}
	body, _ := json.Marshal(query)

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, osURL+"/resources/_search?scroll=2m", bytes.NewReader(body))
	if err != nil {
		return "", nil, err
	}
	req.Header.Set("Content-Type", "application/json")

	resp, err := client.Do(req)
	if err != nil {
		return "", nil, err
	}
	defer resp.Body.Close() //nolint:errcheck

	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		return "", nil, fmt.Errorf("read scroll response body: %w", err)
	}
	if resp.StatusCode >= 400 {
		return "", nil, fmt.Errorf("OpenSearch returned status %d: %s", resp.StatusCode, string(raw))
	}
	var result osScrollResponse
	if err := json.Unmarshal(raw, &result); err != nil {
		return "", nil, fmt.Errorf("unmarshal scroll response: %w", err)
	}
	return result.ScrollID, result.Hits.Hits, nil
}

// nextScrollPage fetches the next page using the scroll ID and returns the updated scroll ID.
func nextScrollPage(ctx context.Context, client *http.Client, osURL, scrollID string) ([]osHit, string, error) {
	payload := map[string]string{"scroll": "2m", "scroll_id": scrollID}
	body, _ := json.Marshal(payload)

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, osURL+"/_search/scroll", bytes.NewReader(body))
	if err != nil {
		return nil, "", err
	}
	req.Header.Set("Content-Type", "application/json")

	resp, err := client.Do(req)
	if err != nil {
		return nil, "", err
	}
	defer resp.Body.Close() //nolint:errcheck

	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, "", fmt.Errorf("read scroll page body: %w", err)
	}
	if resp.StatusCode >= 400 {
		return nil, "", fmt.Errorf("OpenSearch returned status %d: %s", resp.StatusCode, string(raw))
	}
	var result osScrollResponse
	if err := json.Unmarshal(raw, &result); err != nil {
		return nil, "", fmt.Errorf("unmarshal scroll page: %w", err)
	}
	return result.Hits.Hits, result.ScrollID, nil
}

// deleteScroll cleans up the scroll context in OpenSearch.
func deleteScroll(ctx context.Context, client *http.Client, osURL, scrollID string) error {
	payload := map[string]string{"scroll_id": scrollID}
	body, _ := json.Marshal(payload)

	req, err := http.NewRequestWithContext(ctx, http.MethodDelete, osURL+"/_search/scroll", bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")

	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	resp.Body.Close() //nolint:errcheck
	return nil
}

// typeSupported reports whether t can be used in the selected mode, and returns
// the sorted list of types that can, for the error message.
func typeSupported(t string, missingOnly bool) (bool, []string) {
	if missingOnly {
		_, ok := missingMarkerConfig[t]
		return ok, supportedMissingTypes()
	}
	_, ok := objectTypeConfig[t]
	return ok, supportedTypes()
}

// supportedTypes returns the sorted list of valid object type names.
func supportedTypes() []string {
	types := make([]string, 0, len(objectTypeConfig))
	for t := range objectTypeConfig {
		types = append(types, t)
	}
	sort.Strings(types)
	return types
}
