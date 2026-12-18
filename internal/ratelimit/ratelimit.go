// Copyright The Linux Foundation and each contributor to LFX.
// SPDX-License-Identifier: MIT

// Package ratelimit bounds requests in the memory of one process, so a service
// with several replicas applies each bound per replica: a Limiter counts requests
// per caller over a sliding window, and a Gate bounds how many run at once across
// all callers.
package ratelimit

import (
	"sync"
	"time"
)

// Limiter allows at most a number of requests per key in any window of time. It
// is safe for concurrent use. A nil Limiter, or one with a limit of zero or less,
// allows every request.
type Limiter struct {
	mu        sync.Mutex
	limit     int
	window    time.Duration
	now       func() time.Time
	hits      map[string][]time.Time // per key, the times of the requests allowed in the window, oldest first
	lastSweep time.Time
}

// New returns a Limiter that allows limit requests per key in any window.
func New(limit int, window time.Duration) *Limiter {
	return &Limiter{limit: limit, window: window, now: time.Now, hits: map[string][]time.Time{}}
}

// Allow records a request for key and reports whether it is within the limit. A
// request over the limit is not recorded, so it does not extend the wait.
func (l *Limiter) Allow(key string) bool {
	ok, _ := l.Try(key)
	return ok
}

// Try is Allow that also says, for a request over the limit, how long until the
// key's next request is allowed: until its oldest request in the window leaves
// it.
func (l *Limiter) Try(key string) (bool, time.Duration) {
	if l == nil || l.limit <= 0 {
		return true, 0
	}
	l.mu.Lock()
	defer l.mu.Unlock()

	now := l.now()
	l.sweep(now)
	cutoff := now.Add(-l.window)
	hits := l.hits[key]
	first := 0
	for first < len(hits) && !hits[first].After(cutoff) {
		first++
	}
	hits = hits[first:]
	if len(hits) >= l.limit {
		l.hits[key] = hits
		return false, hits[0].Sub(cutoff)
	}
	l.hits[key] = append(hits, now)
	return true, 0
}

// sweep drops, once per window, the keys with no request left in the window, so
// the map holds only recent callers.
func (l *Limiter) sweep(now time.Time) {
	if now.Sub(l.lastSweep) < l.window {
		return
	}
	l.lastSweep = now
	cutoff := now.Add(-l.window)
	for key, hits := range l.hits {
		if len(hits) == 0 || !hits[len(hits)-1].After(cutoff) {
			delete(l.hits, key)
		}
	}
}

// keys returns the number of keys held, for tests.
func (l *Limiter) keys() int {
	l.mu.Lock()
	defer l.mu.Unlock()
	return len(l.hits)
}
