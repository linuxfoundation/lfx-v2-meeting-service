// Copyright The Linux Foundation and each contributor to LFX.
// SPDX-License-Identifier: MIT

package textcache

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// loader returns a LoadFunc that counts its calls and returns value with size.
func loader(calls *atomic.Int32, value any, size int64) LoadFunc {
	return func(context.Context) (any, int64, error) {
		calls.Add(1)
		return value, size, nil
	}
}

func TestCache_GetOrLoad(t *testing.T) {
	ctx := context.Background()

	t.Run("a hit within the ttl does not load again; after the ttl it does", func(t *testing.T) {
		c := New(100, 50, 15*time.Minute)
		now := time.Date(2026, 12, 17, 10, 0, 0, 0, time.UTC)
		c.now = func() time.Time { return now }
		var calls atomic.Int32

		v, err := c.GetOrLoad(ctx, "k", loader(&calls, "text", 10))
		require.NoError(t, err)
		assert.Equal(t, "text", v)

		now = now.Add(14 * time.Minute)
		_, _ = c.GetOrLoad(ctx, "k", loader(&calls, "text", 10))
		assert.EqualValues(t, 1, calls.Load(), "a read does not renew the entry")

		now = now.Add(time.Minute)
		_, _ = c.GetOrLoad(ctx, "k", loader(&calls, "text", 10))
		assert.EqualValues(t, 2, calls.Load(), "15 minutes after the load the entry is gone")
	})

	t.Run("the least recently used entry goes first when the total is over the bound", func(t *testing.T) {
		c := New(30, 20, time.Hour)
		var calls atomic.Int32
		for _, k := range []string{"a", "b", "c"} {
			_, _ = c.GetOrLoad(ctx, k, loader(&calls, k, 10))
		}
		_, _ = c.GetOrLoad(ctx, "a", loader(&calls, "a", 10)) // a is now the most recent
		_, _ = c.GetOrLoad(ctx, "d", loader(&calls, "d", 10)) // evicts b
		assert.EqualValues(t, 4, calls.Load())
		assert.Equal(t, int64(30), c.SizeBytes())

		_, _ = c.GetOrLoad(ctx, "a", loader(&calls, "a", 10))
		_, _ = c.GetOrLoad(ctx, "c", loader(&calls, "c", 10))
		assert.EqualValues(t, 4, calls.Load(), "a and c are still kept")
		_, _ = c.GetOrLoad(ctx, "b", loader(&calls, "b", 10))
		assert.EqualValues(t, 5, calls.Load(), "b was evicted")
	})

	t.Run("an entry over the per-entry cap is returned but not kept", func(t *testing.T) {
		c := New(100, 50, time.Hour)
		var calls atomic.Int32
		v, err := c.GetOrLoad(ctx, "big", loader(&calls, "big", 51))
		require.NoError(t, err)
		assert.Equal(t, "big", v)
		assert.Equal(t, 0, c.Len())
		_, _ = c.GetOrLoad(ctx, "big", loader(&calls, "big", 51))
		assert.EqualValues(t, 2, calls.Load())
	})

	t.Run("a failed load is not kept and its error reaches the caller", func(t *testing.T) {
		c := New(100, 50, time.Hour)
		boom := errors.New("fetch failed")
		var calls atomic.Int32
		failing := func(context.Context) (any, int64, error) { calls.Add(1); return nil, 0, boom }
		_, err := c.GetOrLoad(ctx, "k", failing)
		assert.ErrorIs(t, err, boom)
		_, err = c.GetOrLoad(ctx, "k", failing)
		assert.ErrorIs(t, err, boom)
		assert.EqualValues(t, 2, calls.Load())
		assert.Equal(t, 0, c.Len())
	})

	t.Run("concurrent misses of one key load once", func(t *testing.T) {
		c := New(100, 50, time.Hour)
		var calls atomic.Int32
		release := make(chan struct{})
		slow := func(context.Context) (any, int64, error) {
			calls.Add(1)
			<-release
			return "text", 4, nil
		}
		var wg sync.WaitGroup
		results := make([]any, 8)
		for i := range results {
			wg.Add(1)
			go func(i int) {
				defer wg.Done()
				results[i], _ = c.GetOrLoad(ctx, "k", slow)
			}(i)
		}
		require.Eventually(t, func() bool { return calls.Load() == 1 }, time.Second, time.Millisecond)
		time.Sleep(20 * time.Millisecond) // let the other callers join the flight
		close(release)
		wg.Wait()
		assert.EqualValues(t, 1, calls.Load())
		for _, r := range results {
			assert.Equal(t, "text", r)
		}
	})

	t.Run("a waiter whose request ends returns; the load finishes and is kept", func(t *testing.T) {
		c := New(100, 50, time.Hour)
		release := make(chan struct{})
		var loadCtxErr atomic.Value
		slow := func(lctx context.Context) (any, int64, error) {
			<-release
			loadCtxErr.Store(lctx.Err() == nil)
			return "text", 4, nil
		}
		reqCtx, cancel := context.WithCancel(ctx)
		errCh := make(chan error, 1)
		go func() {
			_, err := c.GetOrLoad(reqCtx, "k", slow)
			errCh <- err
		}()
		time.Sleep(10 * time.Millisecond)
		cancel()
		assert.ErrorIs(t, <-errCh, context.Canceled)

		close(release)
		require.Eventually(t, func() bool { return c.Len() == 1 }, time.Second, time.Millisecond)
		assert.Equal(t, true, loadCtxErr.Load(), "the load ran on a context the request's end does not cancel")
	})

	t.Run("a zero total keeps nothing", func(t *testing.T) {
		c := New(0, 0, time.Hour)
		var calls atomic.Int32
		_, _ = c.GetOrLoad(ctx, "k", loader(&calls, "v", 1))
		_, _ = c.GetOrLoad(ctx, "k", loader(&calls, "v", 1))
		assert.EqualValues(t, 2, calls.Load())
	})
}

func TestCache_Contains(t *testing.T) {
	ctx := context.Background()
	c := New(100, 50, 15*time.Minute)
	now := time.Date(2026, 12, 17, 10, 0, 0, 0, time.UTC)
	c.now = func() time.Time { return now }
	var calls atomic.Int32

	assert.False(t, c.Contains("k"), "nothing loaded yet")
	_, err := c.GetOrLoad(ctx, "k", loader(&calls, "text", 10))
	require.NoError(t, err)
	assert.True(t, c.Contains("k"))

	now = now.Add(15 * time.Minute)
	assert.False(t, c.Contains("k"), "an expired entry is not contained")

	_, err = c.GetOrLoad(ctx, "big", loader(&calls, "text", 60))
	require.NoError(t, err)
	assert.False(t, c.Contains("big"), "an entry over the entry cap is served but not kept")
}
