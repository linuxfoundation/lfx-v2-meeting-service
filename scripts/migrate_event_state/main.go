// Copyright The Linux Foundation and each contributor to LFX.
// SPDX-License-Identifier: MIT

// migrate_event_state is the explicit, offline legacy-to-Postgres migration.
// It creates only short-lived in-memory read consumers (deleted afterwards) and
// never changes streams, existing consumers, or deployed writers.
package main

import (
	"context"
	"errors"
	"flag"
	"log/slog"
	"os"
	"strings"
	"time"

	"github.com/linuxfoundation/lfx-v2-meeting-service/internal/infrastructure/eventstate"
	"github.com/nats-io/nats.go"
	"github.com/nats-io/nats.go/jetstream"
)

// runTimeout bounds the whole run. The apply imports every entry one at a time
// (about 1 ms each on the shared RDS), so a large bucket needs far more than the
// scan alone. A run that hits this limit before the commit starts rolls back and
// must start over. If it hits the limit during the commit, the outcome is
// unknown: check whether the cutover checkpoint exists before rerunning.
const runTimeout = 8 * time.Hour

func run() error {
	apply := flag.Bool("apply", false, "apply schema, import and verify state; all legacy mappings writers must already be stopped")
	flag.Parse()
	natsURL := strings.TrimSpace(os.Getenv("NATS_URL"))
	if natsURL == "" {
		return errors.New("NATS_URL is required")
	}
	ctx, cancel := context.WithTimeout(context.Background(), runTimeout)
	defer cancel()
	store, err := eventstate.Open(ctx, os.Getenv("MEETING_STATE_DATABASE_URL"))
	if err != nil {
		return err
	}
	defer store.Close()
	nc, err := nats.Connect(natsURL, nats.Timeout(10*time.Second))
	if err != nil {
		return err
	}
	defer nc.Close()
	js, err := jetstream.New(nc)
	if err != nil {
		return err
	}
	bucket := strings.TrimSpace(os.Getenv("EVENT_V1_MAPPINGS_BUCKET"))
	if bucket == "" {
		bucket = eventstate.DefaultLegacyBucket
	}
	report, err := store.Import(ctx, js, bucket, *apply)
	count := report.Entries
	const maxReported = 100
	for i, entry := range report.Ambiguous {
		if i == maxReported {
			slog.Warn("more ambiguous legacy principals not listed", "total", len(report.Ambiguous))
			break
		}
		slog.Warn("ambiguous legacy principal needs reconciliation; its username may contain the pipe delimiter", "source_sequence", entry.Sequence, "source_family", entry.Family)
	}
	if err == nil {
		switch {
		case *apply:
			slog.Info("meeting state migration verified", "entries", count)
		case len(report.Ambiguous) > 0:
			slog.Warn("meeting state source validated, but -apply will be refused until ambiguous legacy principals are reconciled; no data written, cutover not verified", "entries", count, "ambiguous_principals", len(report.Ambiguous))
		default:
			slog.Info("meeting state source validation passed; no data written, cutover not verified", "entries", count)
		}
	}
	return err
}

func main() {
	if err := run(); err != nil {
		// Avoid driver errors that can include connection details or source PII.
		attrs := []any{"failure_category", eventstate.MigrationFailureCategory(err)}
		var invalid *eventstate.InvalidSourceError
		if errors.As(err, &invalid) {
			attrs = append(attrs, "source_sequence", invalid.Sequence, "source_family", invalid.Family)
		}
		slog.Error("meeting state migration failed; verify cutover state before retrying", attrs...)
		os.Exit(1)
	}
}
