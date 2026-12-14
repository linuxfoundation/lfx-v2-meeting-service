// Copyright The Linux Foundation and each contributor to LFX.
// SPDX-License-Identifier: MIT

package main

import (
	"bytes"
	"context"
	"go/parser"
	"go/token"
	"log/slog"
	"strconv"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// captureLogs routes slog's default logger into a buffer for the test.
func captureLogs(t *testing.T) *bytes.Buffer {
	t.Helper()
	var buf bytes.Buffer
	prev := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&buf, &slog.HandlerOptions{Level: slog.LevelDebug})))
	t.Cleanup(func() { slog.SetDefault(prev) })
	return &buf
}

// TestStartPreferredEmailResponder_DisabledDoesNotDial pins the switch: with
// NATS_RESPONDERS_ENABLED=false the responder is not started and nothing is
// dialled, even with a NATS URL set. The URL points at a closed port, so a dial
// would fail at once and leave the connection-failure warning in the log.
func TestStartPreferredEmailResponder_DisabledDoesNotDial(t *testing.T) {
	logs := captureLogs(t)
	env := environment{NATSRespondersEnabled: false, UserServiceConfig: userServiceConfig{BaseURL: "https://api-gw.dev.example.com"}}

	responder, nc := startPreferredEmailResponder(context.Background(), env, "nats://127.0.0.1:1")

	assert.Nil(t, responder)
	assert.Nil(t, nc)
	out := logs.String()
	assert.Contains(t, out, "NATS_RESPONDERS_ENABLED=false; preferred_email RPC responder will not start")
	assert.NotContains(t, out, "failed to connect to NATS")
	assert.NotContains(t, out, "preferred_email RPC responder initialized")
}

// TestStartPreferredEmailResponder_EnabledDials pins the complement, so the
// test above cannot pass by the responder never dialling: enabled, the same
// closed-port URL is dialled and the connection failure is logged.
func TestStartPreferredEmailResponder_EnabledDials(t *testing.T) {
	logs := captureLogs(t)
	env := environment{NATSRespondersEnabled: true, UserServiceConfig: userServiceConfig{BaseURL: "https://api-gw.dev.example.com"}}

	responder, nc := startPreferredEmailResponder(context.Background(), env, "nats://127.0.0.1:1")

	require.Nil(t, responder)
	require.Nil(t, nc)
	assert.Contains(t, logs.String(), "failed to connect to NATS for preferred_email responder")
}

// TestMain_ResolvesIANATimezones exercises time.LoadLocation from this package
// specifically (rather than from cmd/meeting-api/eventing, as
// TestOccurrenceCalculator_IANATimezones does), so the test binary links
// main.go's own import list, including the blank `time/tzdata` import. This
// pins lfx-self-serve-ops#2386: meetings whose RRULE carries an IANA zone name
// (e.g. "America/Toronto") must keep resolving once the service runs in the
// production image (cgr.dev/chainguard/static), which ships no
// /usr/share/zoneinfo.
//
// This alone cannot catch an accidental removal of the time/tzdata import:
// every known CI runner and developer machine (this one included) ships its
// own system zoneinfo, so time.LoadLocation keeps succeeding via that
// fallback regardless of whether main.go still imports time/tzdata. See
// TestMainEmbedsTzdata below for the check that actually guards the import
// itself, independent of the host's own zoneinfo.
func TestMain_ResolvesIANATimezones(t *testing.T) {
	for _, tz := range []string{"America/Toronto", "Europe/Rome", "Asia/Shanghai"} {
		t.Run(tz, func(t *testing.T) {
			_, err := time.LoadLocation(tz)
			require.NoError(t, err, "a valid IANA timezone name must resolve via time.LoadLocation")
		})
	}
}

// TestMainEmbedsTzdata guards the actual regression risk flagged on PR #399:
// a test that only calls time.LoadLocation can pass on every normal host
// (CI runners and developer machines all ship system zoneinfo under
// /usr/share/zoneinfo or $GOROOT/lib/time/zoneinfo.zip) even if the
// production-only `time/tzdata` import is deleted from main.go — the failure
// would only surface once the chainguard/static image (which has neither) hit
// production. Go's time package exposes no supported way to disable that
// system/GOROOT fallback from outside package time itself, so instead of a
// flaky or environment-dependent runtime check, this asserts directly and
// deterministically that main.go still blank-imports "time/tzdata".
func TestMainEmbedsTzdata(t *testing.T) {
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, "main.go", nil, parser.ImportsOnly)
	require.NoError(t, err, "parse main.go imports")

	for _, imp := range file.Imports {
		path, err := strconv.Unquote(imp.Path.Value)
		require.NoError(t, err, "unquote import path")
		if path != "time/tzdata" {
			continue
		}
		require.NotNil(t, imp.Name, `time/tzdata must be blank-imported ("_") for its side effect only, not referenced as a regular import`)
		assert.Equal(t, "_", imp.Name.Name, `time/tzdata must be blank-imported ("_") for its side effect only, not referenced as a regular import`)
		return
	}
	t.Fatal(`main.go must blank-import "time/tzdata" so time.LoadLocation resolves IANA zone names in the production image (cgr.dev/chainguard/static), which ships no system zoneinfo; see lfx-self-serve-ops#2386`)
}
