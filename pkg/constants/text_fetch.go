// Copyright The Linux Foundation and each contributor to LFX.
// SPDX-License-Identifier: MIT

package constants

import "time"

// The per-caller limit on fetching files to read as text, shared by every route
// that does (the past meeting transcript route): one budget per caller across
// them. A request answered without fetching (from the cache, or refused before
// the fetch) does not count. It is kept per replica, in memory.
const (
	// TextFetchRateLimit is the number of fetching requests a caller may make per
	// TextFetchRateWindow (environment: TEXT_FETCH_RATE_LIMIT; 0 turns it off).
	// The bound on fetches at once (TextFetchMaxConcurrent, sized to memory)
	// protects the service's memory; this limit shares the fetches between
	// callers. At about a second per fetch a replica does a few hundred fetches a
	// minute, so 10 keeps one caller to a small share while letting an agent read
	// a few meetings a minute; the pages after the first come from the cache.
	TextFetchRateLimit = 10
	// TextFetchRateWindow is the sliding window the limit counts over.
	TextFetchRateWindow = time.Minute
	// TextFetchRetryAfterBusy is the wait a refused request is told to take
	// (Retry-After) when the replica is already running as many fetching
	// requests as it allows: about one fetch's time.
	TextFetchRetryAfterBusy = 5 * time.Second
)

// The bound on requests that fetch and parse files at once, across all callers,
// on one replica, and the memory it is sized from.
const (
	// TextFetchMaxConcurrent is the most fetching requests a replica runs at once
	// (environment: TEXT_FETCH_MAX_CONCURRENT; 0 sets no ceiling). It is a
	// ceiling: at startup the bound is lowered to the number of reads of
	// TextFetchServiceBytes that fit in the container's memory limit beside
	// TextServiceReserveBytes and the text cache, and never below 1.
	TextFetchMaxConcurrent = 5
	// TextFetchGateWait is how long a request finding every place taken waits for
	// one before it is refused as busy. A waiting request has fetched nothing.
	TextFetchGateWait = 2 * time.Second
	// TextFetchWaitersPerPlace bounds how many requests may wait for a place at
	// once, per place in the bound; past it a request is refused at once.
	TextFetchWaitersPerPlace = 2
	// TextFetchServiceBytes is what one fetching request may hold at its peak:
	// the turns of a record's transcript files at their per-record bound
	// (PastMeetingTranscriptMaxRecordBytes, 8 MiB), with what parsing holds
	// beside them. Reading a 5 MiB file line by line holds under 9 MiB live at
	// the peak, about 4 MiB of it the turns kept (BenchmarkParseAtCap in
	// internal/webvtt).
	TextFetchServiceBytes int64 = 16 << 20
	// TextServiceReserveBytes is the memory kept for the rest of the service when
	// the text routes' bounds are sized from the container's memory limit
	// (environment: TEXT_SERVICE_RESERVE_MB, in MiB).
	TextServiceReserveBytes int64 = 128 << 20
)

// The shared in-memory text cache (internal/textcache): the parsed turns of a
// transcript, kept per pod for a short time.
const (
	// TextCacheTTL is how long a cached text lives from its load; reads do not renew it.
	TextCacheTTL = 15 * time.Minute

	// TextCacheMaxBytes bounds the cache's total size (environment:
	// TEXT_CACHE_MAX_MB, in MiB). It is lowered to an eighth of the container's
	// memory limit when that is smaller.
	TextCacheMaxBytes int64 = 32 << 20

	// TextCacheMaxEntryBytes is the largest entry the cache keeps; a larger text is
	// served but not kept. A transcript at its per-record bound fits.
	TextCacheMaxEntryBytes int64 = 10 << 20
)
