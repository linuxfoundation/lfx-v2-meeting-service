// Copyright The Linux Foundation and each contributor to LFX.
// SPDX-License-Identifier: MIT

package eventstate

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"sort"
	"strings"
	"time"

	"github.com/nats-io/nats.go"
	"github.com/nats-io/nats.go/jetstream"
)

// Sentinel failures let operators and MigrationFailureCategory classify a
// migration failure without depending on message text.
var (
	ErrImportBusy           = errors.New("another meeting state import is active")
	ErrAlreadyVerified      = errors.New("verified cutover already exists; refusing to overwrite authoritative Postgres state")
	ErrEmptySource          = errors.New("source contains no meeting state; refusing an unproven empty cutover")
	ErrInvalidSourceState   = errors.New("invalid owned source state; manual reconciliation required")
	ErrTargetConflict       = errors.New("target state differs from source; refusing to overwrite")
	ErrAmbiguousSourceState = errors.New("source has ambiguous legacy principals; manual reconciliation required")
	ErrSourceChanged        = errors.New("legacy source changed during import; cutover is not verified")
	ErrTargetExtraRows      = errors.New("target contains unmatched rows; manual reconciliation required")
)

// InvalidSourceError identifies the stream sequence and table family of an owned
// source entry that needs manual reconciliation. It never carries the key,
// payload, or raw decoder error, so it is safe to log.
type InvalidSourceError struct {
	Sequence uint64
	Family   string
}

func (e *InvalidSourceError) Error() string { return ErrInvalidSourceState.Error() }
func (e *InvalidSourceError) Unwrap() error { return ErrInvalidSourceState }

// Import copies only meeting-owned state. All legacy writers must be stopped
// externally; a stable sequence is checked, never manufactured by this tool.
// A verified target is immutable to imports: it may already contain newer PG
// state. The import applies atomically: an error before commit leaves no rows
// behind. If Commit itself fails the outcome is unknown, so check for the
// cutover checkpoint before retrying.
//
// bucket names the legacy mappings KV bucket (normally DefaultLegacyBucket).
func (s *Store) Import(ctx context.Context, js jetstream.JetStream, bucket string, apply bool) (ImportReport, error) {
	stream, err := js.Stream(ctx, "KV_"+bucket)
	if err != nil {
		return ImportReport{}, err
	}
	return s.runImport(ctx, natsStateSource{stream: stream, requester: js.Conn(), apiPrefix: apiPrefix(js.Options())}, bucket, apply)
}

// DefaultLegacyBucket is the legacy mappings bucket used unless overridden.
const DefaultLegacyBucket = "v1-mappings"

// apiPrefix returns the JetStream API prefix actually used for requests.
// jetstream.New leaves JetStreamOptions.APIPrefix empty for the default API, so
// falling back to it blindly would build an invalid ".STREAM.MSG.GET" subject.
func apiPrefix(o jetstream.JetStreamOptions) string {
	switch {
	case o.APIPrefix != "":
		return o.APIPrefix
	case o.Domain != "":
		return "$JS." + o.Domain + ".API."
	}
	return jetstream.DefaultAPIPrefix
}

// stateSource exposes next-by-subject semantics explicitly, so synthetic tests
// exercise the same filtering and sparse-sequence contract as the NATS adapter.
type stateSource interface {
	Info(context.Context) (*jetstream.StreamInfo, error)
	Next(context.Context, uint64, string) (*jetstream.RawStreamMsg, error)
}
type messageRequester interface {
	RequestWithContext(context.Context, string, []byte) (*nats.Msg, error)
}

type natsStateSource struct {
	stream    jetstream.Stream
	requester messageRequester
	apiPrefix string
}

func (s natsStateSource) Info(ctx context.Context) (*jetstream.StreamInfo, error) {
	return s.stream.Info(ctx)
}
func (s natsStateSource) Next(ctx context.Context, seq uint64, subject string) (*jetstream.RawStreamMsg, error) {
	// GetMsg may switch to follower-served direct reads when AllowDirect is
	// enabled. Cutover needs the leader-served API regardless of that setting.
	request, err := json.Marshal(struct {
		Sequence    uint64 `json:"seq"`
		NextSubject string `json:"next_by_subj"`
	}{seq, subject})
	if err != nil {
		return nil, err
	}
	apiSubject := strings.TrimSuffix(s.apiPrefix, ".") + ".STREAM.MSG.GET." + s.stream.CachedInfo().Config.Name
	response, err := s.requester.RequestWithContext(ctx, apiSubject, request)
	if err != nil {
		return nil, err
	}
	var result struct {
		Error   *jetstream.APIError `json:"error"`
		Message *struct {
			Subject  string    `json:"subject"`
			Sequence uint64    `json:"seq"`
			Data     []byte    `json:"data"`
			Headers  []byte    `json:"hdrs"`
			Time     time.Time `json:"time"`
		} `json:"message"`
	}
	if err := json.Unmarshal(response.Data, &result); err != nil {
		return nil, jetstream.ErrInvalidJetStreamResponse
	}
	if result.Error != nil {
		if result.Error.ErrorCode == jetstream.JSErrCodeMessageNotFound {
			return nil, jetstream.ErrMsgNotFound
		}
		return nil, result.Error
	}
	if result.Message == nil {
		return nil, jetstream.ErrInvalidJetStreamResponse
	}
	var headers nats.Header
	if len(result.Message.Headers) > 0 {
		headers, err = nats.DecodeHeadersMsg(result.Message.Headers)
		if err != nil {
			return nil, jetstream.ErrInvalidJetStreamResponse
		}
	}
	return &jetstream.RawStreamMsg{Subject: result.Message.Subject, Sequence: result.Message.Sequence, Data: result.Message.Data, Header: headers, Time: result.Message.Time}, nil
}

func (s *Store) importSource(ctx context.Context, source stateSource, bucket string, apply bool) (int, error) {
	report, err := s.runImport(ctx, source, bucket, apply)
	return report.Entries, err
}

// ImportReport summarizes a validated import. Ambiguous entries are reported in
// a dry run so they can be reconciled; an apply refuses to run while any exist.
type ImportReport struct {
	Entries   int
	Ambiguous []InvalidSourceError
}

// ambiguousLegacyPrincipal reports a legacy pipe-delimited principal
// (uid|username|meeting) with more than two delimiters. Usernames such as
// "auth0|guest" collide with the delimiter, so the split cannot be trusted.
func ambiguousLegacyPrincipal(b binding, value []byte) bool {
	if b.table != "meeting_resource_sync_state" {
		return false
	}
	s := string(value)
	return !strings.HasPrefix(s, "{") && strings.Count(s, "|") > 2
}

func (s *Store) runImport(ctx context.Context, source stateSource, bucket string, apply bool) (ImportReport, error) {
	n, ambiguous, err := s.validateAndImport(ctx, source, bucket, apply)
	return ImportReport{Entries: n, Ambiguous: ambiguous}, err
}

func (s *Store) validateAndImport(ctx context.Context, source stateSource, bucket string, apply bool) (int, []InvalidSourceError, error) {
	var ambiguous []InvalidSourceError
	if apply {
		if err := s.ApplySchema(ctx); err != nil {
			return 0, nil, err
		}
		// Fail fast before the long source scan; the authoritative check is
		// repeated inside the import transaction once the lock is held.
		if err := requireNoCutover(ctx, s.pool); err != nil {
			return 0, nil, err
		}
	}
	infoCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
	before, err := source.Info(infoCtx)
	cancel()
	if err != nil {
		return 0, nil, err
	}
	subjectPrefix := "$KV." + bucket + "."
	type sourceEntry struct {
		data []byte
		seq  uint64
	}
	latest := map[string]sourceEntry{}
	prefixes := []string{"v1-mappings.meeting-mappings.", "v1-mappings.past-meeting-mappings.", "v1-mappings.past-meeting-summaries.", "v1_participant_by_meeting_user.", "v1_meeting_registrant_lfid_invite_sent.", "past_meeting_participant.invitee_id.", "past_meeting_participant.attendee_id.", "past_meeting_participant.participant_to_invitee_id.", "past_meeting_participant.participant_to_attendee_id."}
	for kind := range resourceKinds {
		prefixes = append(prefixes, kind+".")
	}
	for _, prefix := range prefixes {
		for seq := uint64(1); seq <= before.State.LastSeq; {
			opCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
			msg, getErr := source.Next(opCtx, seq, subjectPrefix+prefix+">")
			cancel()
			if errors.Is(getErr, jetstream.ErrMsgNotFound) {
				break
			}
			if getErr != nil {
				return 0, nil, getErr
			}
			if msg.Sequence > before.State.LastSeq {
				break
			}
			seq = msg.Sequence + 1
			key := strings.TrimPrefix(msg.Subject, subjectPrefix)
			if isDeleteMessage(msg.Header) {
				delete(latest, key)
				continue
			}
			latest[key] = sourceEntry{bytes.Clone(msg.Data), msg.Sequence}
		}
	}
	counts := map[string]int{}
	if len(latest) == 0 {
		return 0, nil, ErrEmptySource
	}
	for key, entry := range latest {
		b, err := bind(key)
		if err != nil {
			return 0, nil, &InvalidSourceError{Sequence: entry.seq, Family: "unrecognized"}
		}
		if _, err := b.decode(entry.data); err != nil {
			return 0, nil, &InvalidSourceError{Sequence: entry.seq, Family: b.table}
		}
		if ambiguousLegacyPrincipal(b, entry.data) {
			ambiguous = append(ambiguous, InvalidSourceError{Sequence: entry.seq, Family: b.table})
		}
		counts[b.table]++
	}
	sort.Slice(ambiguous, func(i, j int) bool { return ambiguous[i].Sequence < ambiguous[j].Sequence })
	values := make(map[string][]byte, len(latest))
	for key, entry := range latest {
		values[key] = entry.data
	}
	sourceUnchanged := func() error {
		infoCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
		after, err := source.Info(infoCtx)
		cancel()
		if err != nil {
			return err
		}
		if before.State.FirstSeq != after.State.FirstSeq || before.State.LastSeq != after.State.LastSeq || before.State.Msgs != after.State.Msgs {
			return ErrSourceChanged
		}
		return nil
	}
	if !apply {
		return len(latest), ambiguous, sourceUnchanged()
	}
	if len(ambiguous) > 0 {
		return 0, ambiguous, ErrAmbiguousSourceState
	}
	if err := s.applyImport(ctx, values, counts, before.State.LastSeq, sourceUnchanged); err != nil {
		return 0, nil, err
	}
	return len(latest), nil, nil
}

func requireNoCutover(ctx context.Context, q queryer) error {
	checkCtx, cancel := context.WithTimeout(ctx, operationTimeout)
	defer cancel()
	var ready bool
	if err := q.QueryRow(checkCtx, "SELECT EXISTS (SELECT 1 FROM meeting_event_state_cutover)").Scan(&ready); err != nil {
		return err
	}
	if ready {
		return ErrAlreadyVerified
	}
	return nil
}

// applyImport runs every write, comparison, count and the checkpoint insert in
// one transaction that owns a transaction-scoped advisory lock. A lost
// connection releases the lock and rolls back the uncommitted rows together,
// so a competing importer can never observe or race a half-applied import.
func (s *Store) applyImport(ctx context.Context, latest map[string][]byte, counts map[string]int, lastSeq uint64, sourceUnchanged func() error) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() {
		cleanup, cancel := context.WithTimeout(context.Background(), operationTimeout)
		defer cancel()
		_ = tx.Rollback(cleanup)
	}()
	lockCtx, cancel := context.WithTimeout(ctx, operationTimeout)
	var locked bool
	err = tx.QueryRow(lockCtx, "SELECT pg_try_advisory_xact_lock(1948002)").Scan(&locked)
	cancel()
	if err != nil {
		return err
	}
	if !locked {
		return ErrImportBusy
	}
	if err := requireNoCutover(ctx, tx); err != nil {
		return err
	}
	for key, value := range latest {
		if _, err := s.write(ctx, tx, key, value, "create", 0); err != nil {
			if !errors.Is(err, jetstream.ErrKeyExists) {
				return err
			}
		}
		entry, err := s.get(ctx, tx, key)
		if err != nil {
			return err
		}
		b, _ := bind(key)
		want, _ := b.decode(value)
		got, err := b.decode(entry.Value())
		if err != nil || !reflect.DeepEqual(want, got) {
			return ErrTargetConflict
		}
	}
	for _, table := range []string{"meeting_resource_sync_state", "meeting_committee_associations", "meeting_summary_associations", "meeting_participant_lookup", "meeting_invitation_guards", "meeting_participant_aliases"} {
		opCtx, cancel := context.WithTimeout(ctx, operationTimeout)
		var count int
		err := tx.QueryRow(opCtx, "SELECT count(*) FROM "+table).Scan(&count)
		cancel()
		if err != nil {
			return err
		}
		if count != counts[table] {
			return fmt.Errorf("%w: %s", ErrTargetExtraRows, table)
		}
	}
	if err := sourceUnchanged(); err != nil {
		return err
	}
	opCtx, cancel := context.WithTimeout(ctx, operationTimeout)
	defer cancel()
	if _, err := tx.Exec(opCtx, "INSERT INTO meeting_event_state_cutover(singleton,source_last_sequence) VALUES(true,$1)", lastSeq); err != nil {
		return err
	}
	return tx.Commit(opCtx)
}

// isDeleteMessage mirrors the pinned nats.go KV classification: KV-Operation
// wins, otherwise a subject delete marker (Nats-Marker-Reason) removes the key.
func isDeleteMessage(h nats.Header) bool {
	if op := h.Get("KV-Operation"); op != "" {
		return op == "DEL" || op == "PURGE"
	}
	switch h.Get(jetstream.MarkerReasonHeader) {
	case "MaxAge", "Purge", "Remove":
		return true
	}
	return false
}
