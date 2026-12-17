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
)
