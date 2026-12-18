// Copyright The Linux Foundation and each contributor to LFX.
// SPDX-License-Identifier: MIT

package ratelimit

import (
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
)

func newTestLimiter(limit int, window time.Duration) (*Limiter, *time.Time) {
	l := New(limit, window)
	now := time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)
	l.now = func() time.Time { return now }
	return l, &now
}

func TestLimiter_Allow(t *testing.T) {
	t.Run("allows the limit per key in a window, then refuses until the oldest leaves it", func(t *testing.T) {
		l, now := newTestLimiter(3, time.Minute)
		for i := 0; i < 3; i++ {
			assert.True(t, l.Allow("alice"), "request %d", i+1)
			*now = now.Add(10 * time.Second)
		}
		assert.False(t, l.Allow("alice"), "a fourth within the minute")
		assert.True(t, l.Allow("bob"), "another key has its own budget")

		*now = now.Add(31 * time.Second) // the first request is now over a minute old
		assert.True(t, l.Allow("alice"))
		assert.False(t, l.Allow("alice"))
	})

	t.Run("a refused request learns how long until the oldest request leaves the window", func(t *testing.T) {
		l, now := newTestLimiter(2, time.Minute)
		ok, wait := l.Try("alice")
		assert.True(t, ok)
		assert.Zero(t, wait)
		*now = now.Add(20 * time.Second)
		l.Try("alice")
		*now = now.Add(5 * time.Second)
		ok, wait = l.Try("alice")
		assert.False(t, ok)
		assert.Equal(t, 35*time.Second, wait)
		*now = now.Add(wait)
		assert.True(t, l.Allow("alice"), "allowed once the wait has passed")
		assert.False(t, l.Allow("alice"))
	})

	t.Run("a refused request is not counted", func(t *testing.T) {
		l, now := newTestLimiter(1, time.Minute)
		assert.True(t, l.Allow("alice"))
		for i := 0; i < 5; i++ {
			*now = now.Add(10 * time.Second)
			assert.False(t, l.Allow("alice"))
		}
		*now = now.Add(11 * time.Second)
		assert.True(t, l.Allow("alice"), "a minute after the one allowed request")
	})

	t.Run("a nil limiter or a limit of zero allows everything", func(t *testing.T) {
		var nilLimiter *Limiter
		assert.True(t, nilLimiter.Allow("alice"))
		l, _ := newTestLimiter(0, time.Minute)
		for i := 0; i < 100; i++ {
			assert.True(t, l.Allow("alice"))
		}
	})

	t.Run("callers with no request left in the window are dropped", func(t *testing.T) {
		l, now := newTestLimiter(2, time.Minute)
		l.Allow("alice")
		l.Allow("bob")
		assert.Equal(t, 2, l.keys())
		*now = now.Add(2 * time.Minute)
		l.Allow("carol")
		assert.Equal(t, 1, l.keys())
	})

	t.Run("concurrent requests never exceed the limit", func(t *testing.T) {
		l := New(10, time.Minute)
		var wg sync.WaitGroup
		var mu sync.Mutex
		allowed := 0
		for i := 0; i < 50; i++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				if l.Allow("alice") {
					mu.Lock()
					allowed++
					mu.Unlock()
				}
			}()
		}
		wg.Wait()
		assert.Equal(t, 10, allowed)
	})
}
