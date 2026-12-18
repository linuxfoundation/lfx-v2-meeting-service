// Copyright The Linux Foundation and each contributor to LFX.
// SPDX-License-Identifier: MIT

package constants

import "time"

// The per-caller limit on fetching files to read as text, shared by the past
// meeting transcript route and the attachment text routes: one budget per caller
// across them. A request answered without fetching (from a cache, or refused
// before the fetch) does not count. It is kept per replica, in memory.
const (
	// TextFetchRateLimit is the number of fetching requests a caller may make per
	// TextFetchRateWindow (environment: TEXT_FETCH_RATE_LIMIT; 0 turns it off).
	TextFetchRateLimit = 10
	// TextFetchRateWindow is the sliding window the limit counts over.
	TextFetchRateWindow = time.Minute
	// TextFetchMaxConcurrent is the number of requests, across all callers, that
	// may fetch and parse files at once on one replica (environment:
	// TEXT_FETCH_MAX_CONCURRENT; 0 sets no bound). It bounds the memory those
	// requests hold together: for one TRANSCRIPT file at its 5 MiB cap, parsing
	// allocates about 36 MiB on top of the bytes read, and the turns keep about
	// 5 MiB until the page is built (BenchmarkParseAtCap in internal/webvtt).
	TextFetchMaxConcurrent = 4
)
