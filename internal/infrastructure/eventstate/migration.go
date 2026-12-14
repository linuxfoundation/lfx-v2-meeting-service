// Copyright The Linux Foundation and each contributor to LFX.
// SPDX-License-Identifier: MIT

package eventstate

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log/slog"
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
	return s.runImport(ctx, natsStateSource{stream: stream}, bucket, apply)
}

// DefaultLegacyBucket is the legacy mappings bucket used unless overridden.
const DefaultLegacyBucket = "v1-mappings"

// scanEntry is the latest stream message of one KV key.
type scanEntry struct {
	Subject  string
	Sequence uint64
	Header   nats.Header
	Data     []byte
}

// stateSource reads the legacy bucket. LastPerSubject delivers the latest
// message of every subject matching filter, which is the current KV state
// (deletes and purges arrive as markers), so the cost is proportional to the
// number of live keys and not to the size or sparseness of the stream.
type stateSource interface {
	Info(context.Context) (*jetstream.StreamInfo, error)
	LastPerSubject(ctx context.Context, filter string, fn func(scanEntry) error) error
}

type natsStateSource struct {
	stream jetstream.Stream
}

const (
	scanBatchSize   = 1000
	scanFetchWait   = 30 * time.Second
	scanMaxIdle     = 4
	scanConsumerTTL = 10 * time.Minute
)

var (
	// ErrScanStalled reports a scan that stopped receiving entries before the
	// consumer's pending count reached zero.
	ErrScanStalled = errors.New("legacy source scan stalled before completing")
	// ErrScanIncomplete reports a scan that did not deliver every entry the
	// consumer announced, so the result must not be certified.
	ErrScanIncomplete = errors.New("legacy source scan did not deliver every entry; cutover is not verified")
)

func (s natsStateSource) Info(ctx context.Context) (*jetstream.StreamInfo, error) {
	return s.stream.Info(ctx)
}

// LastPerSubject uses a short-lived, in-memory, ack-less pull consumer. It is
// deleted afterwards and expires on its own if this process dies, and it never
// alters the stream or any existing consumer. Reads are served by the consumer
// leader, so a follower cannot return stale state.
func (s natsStateSource) LastPerSubject(ctx context.Context, filter string, fn func(scanEntry) error) error {
	cons, err := s.stream.CreateConsumer(ctx, jetstream.ConsumerConfig{
		FilterSubject:     filter,
		DeliverPolicy:     jetstream.DeliverLastPerSubjectPolicy,
		AckPolicy:         jetstream.AckNonePolicy,
		MemoryStorage:     true,
		Replicas:          1,
		InactiveThreshold: scanConsumerTTL,
	})
	if err != nil {
		return err
	}
	name := cons.CachedInfo().Name
	defer func() {
		cleanup, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		_ = s.stream.DeleteConsumer(cleanup, name)
	}()
	return drainConsumer(ctx, cons, fn)
}

// pullConsumer is the part of a JetStream pull consumer the scan needs.
type pullConsumer interface {
	CachedInfo() *jetstream.ConsumerInfo
	Fetch(batch int, opts ...jetstream.FetchOpt) (jetstream.MessageBatch, error)
}

// drainConsumer delivers every entry the consumer announced.
func drainConsumer(ctx context.Context, cons pullConsumer, fn func(scanEntry) error) error {
	// The consumer is ack-less, so the server never redelivers a message the
	// client misses (for example across a brief disconnect). Completeness is
	// therefore checked explicitly: every delivery must lower the pending count
	// by exactly one, and the total delivered must equal the count announced when
	// the consumer was created.
	expected := cons.CachedInfo().NumPending
	remaining := expected
	delivered := uint64(0)
	idle := 0
	for remaining > 0 {
		if err := ctx.Err(); err != nil {
			return err
		}
		// Ask for exactly what is pending (up to a batch), so the last batch
		// completes immediately instead of waiting for the fetch timeout.
		batch, err := cons.Fetch(int(min(remaining, scanBatchSize)), jetstream.FetchMaxWait(scanFetchWait))
		if err != nil {
			return err
		}
		got := 0
		for msg := range batch.Messages() {
			md, err := msg.Metadata()
			if err != nil {
				return jetstream.ErrInvalidJetStreamResponse
			}
			got++
			delivered++
			if remaining == 0 || md.NumPending != remaining-1 {
				return ErrScanIncomplete
			}
			remaining = md.NumPending
			if err := fn(scanEntry{Subject: msg.Subject(), Sequence: md.Sequence.Stream, Header: msg.Headers(), Data: msg.Data()}); err != nil {
				return err
			}
		}
		if err := batch.Error(); err != nil && !errors.Is(err, nats.ErrTimeout) {
			return err
		}
		if got == 0 {
			if idle++; idle >= scanMaxIdle {
				return ErrScanStalled
			}
			continue
		}
		idle = 0
	}
	if delivered != expected {
		return ErrScanIncomplete
	}
	return nil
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
		scanned, started := 0, time.Now()
		err := source.LastPerSubject(ctx, subjectPrefix+prefix+">", func(msg scanEntry) error {
			scanned++
			if msg.Sequence > before.State.LastSeq {
				return nil
			}
			key := strings.TrimPrefix(msg.Subject, subjectPrefix)
			if isDeleteMessage(msg.Header) {
				delete(latest, key)
				return nil
			}
			latest[key] = sourceEntry{bytes.Clone(msg.Data), msg.Sequence}
			return nil
		})
		if err != nil {
			return 0, nil, err
		}
		slog.InfoContext(ctx, "scanned legacy prefix", "prefix", prefix, "entries", scanned, "elapsed", time.Since(started).Round(time.Millisecond).String())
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
