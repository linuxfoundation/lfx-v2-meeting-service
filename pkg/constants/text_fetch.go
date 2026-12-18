// Copyright The Linux Foundation and each contributor to LFX.
// SPDX-License-Identifier: MIT

package constants

import "time"

// The per-caller limit on fetching files to read as text, shared by every route
// that does (the past meeting transcript route): one budget per caller across
// them. A request answered without fetching (from a cache, or refused
// before the fetch) does not count. It is kept per replica, in memory.
const (
	// TextFetchRateLimit is the number of fetching requests a caller may make per
	// TextFetchRateWindow (environment: TEXT_FETCH_RATE_LIMIT; 0 turns it off).
	TextFetchRateLimit = 10
	// TextFetchRateWindow is the sliding window the limit counts over.
	TextFetchRateWindow = time.Minute
	// TextFetchMaxConcurrent is the number of requests, across all callers and
	// every route that fetches files to read as text, that may fetch and parse
	// at once on one replica
	// (environment: TEXT_FETCH_MAX_CONCURRENT; 0 sets no bound). It bounds the
	// memory those requests hold together: for one TRANSCRIPT file at its 5 MiB
	// cap, parsing allocates about 36 MiB on top of the bytes read, about 18 MiB
	// is live at the peak, and the turns keep about 5 MiB until the page is built
	// (BenchmarkParseAtCap in internal/webvtt).
	TextFetchMaxConcurrent = 3
	// TextFetchServiceBytes is what one transcript read holds in the service at
	// its peak at the 5 MiB cap (about 18 MiB measured), with margin for a second
	// file's turns.
	TextFetchServiceBytes = 28 << 20
)

// The shared in-memory text cache (internal/textcache): the parsed turns of a
// transcript, kept per pod for a short time.
const (
	// TextCacheTTL is how long a cached text lives from its load; reads do not renew it.
	TextCacheTTL = 15 * time.Minute

	// TextCacheMaxBytes bounds the cache's total size (environment:
	// TEXT_CACHE_MAX_MB, in MiB). It is lowered to an eighth of the container's
	// memory limit when that is smaller.
	TextCacheMaxBytes int64 = 32 * 1024 * 1024

	// TextCacheMaxEntryBytes is the largest entry the cache keeps; a larger text is
	// served but not kept.
	TextCacheMaxEntryBytes int64 = 10 * 1024 * 1024
)
