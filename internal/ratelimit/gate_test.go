// Copyright The Linux Foundation and each contributor to LFX.
// SPDX-License-Identifier: MIT

package ratelimit

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestGate(t *testing.T) {
	t.Run("admits up to n at once, then refuses until one leaves", func(t *testing.T) {
		g := NewGate(2)
		leave1, ok := g.TryEnter()
		require.True(t, ok)
		leave2, ok := g.TryEnter()
		require.True(t, ok)
		_, ok = g.TryEnter()
		assert.False(t, ok, "a third request while two run is refused")

		leave1()
		leave3, ok := g.TryEnter()
		assert.True(t, ok, "a place freed is taken again")
		leave2()
		leave3()
	})

	t.Run("zero or less sets no bound", func(t *testing.T) {
		for _, n := range []int{0, -1} {
			g := NewGate(n)
			assert.Nil(t, g)
			for range 100 {
				leave, ok := g.TryEnter()
				require.True(t, ok)
				leave()
			}
		}
	})
}

func TestGate_Enter(t *testing.T) {
	const wait = 2 * time.Second

	t.Run("a place freed within the wait is taken", func(t *testing.T) {
		g := NewWaitingGate(1, wait, 2)
		leave1, ok := g.Enter(context.Background())
		require.True(t, ok)

		got := make(chan bool, 1)
		go func() {
			leave2, ok := g.Enter(context.Background())
			if ok {
				leave2()
			}
			got <- ok
		}()
		require.Eventually(t, func() bool { return len(g.waiters) == 1 }, time.Second, time.Millisecond)
		leave1()
		select {
		case ok := <-got:
			assert.True(t, ok, "the waiting request takes the place that freed")
		case <-time.After(wait):
			t.Fatal("the waiting request did not take the freed place")
		}
		assert.Empty(t, g.slots, "the place is back once the waiter left")
	})

	t.Run("a request still waiting at the end of the wait is refused, holding nothing", func(t *testing.T) {
		g := NewWaitingGate(1, 50*time.Millisecond, 2)
		leave, ok := g.TryEnter()
		require.True(t, ok)
		defer leave()

		start := time.Now()
		_, ok = g.Enter(context.Background())
		assert.False(t, ok)
		assert.GreaterOrEqual(t, time.Since(start), 50*time.Millisecond, "it waited the whole wait")
		assert.Len(t, g.slots, 1, "only the first request's place is taken")
		assert.Empty(t, g.waiters, "the refused request no longer counts as waiting")
	})

	t.Run("a wait ends when the request's context ends, taking nothing", func(t *testing.T) {
		g := NewWaitingGate(1, time.Minute, 2)
		leave, ok := g.TryEnter()
		require.True(t, ok)

		ctx, cancel := context.WithCancel(context.Background())
		got := make(chan bool, 1)
		go func() {
			_, ok := g.Enter(ctx)
			got <- ok
		}()
		require.Eventually(t, func() bool { return len(g.waiters) == 1 }, time.Second, time.Millisecond)
		cancel()
		select {
		case ok := <-got:
			assert.False(t, ok)
		case <-time.After(time.Second):
			t.Fatal("a cancelled wait did not end")
		}
		assert.Empty(t, g.waiters)
		leave()
		assert.Empty(t, g.slots, "the cancelled request took no place and left none behind")
	})

	t.Run("a request whose context has ended is refused without waiting", func(t *testing.T) {
		g := NewWaitingGate(1, time.Minute, 1)
		leave, ok := g.TryEnter()
		require.True(t, ok)
		defer leave()
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		_, ok = g.Enter(ctx)
		assert.False(t, ok)
		assert.Len(t, g.slots, 1, "only the holder's place is taken")
		assert.Empty(t, g.waiters)
	})

	t.Run("past the bound on waiters a request is refused at once", func(t *testing.T) {
		g := NewWaitingGate(1, time.Minute, 2)
		leave, ok := g.TryEnter()
		require.True(t, ok)

		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		done := make(chan struct{}, 2)
		for range 2 {
			go func() {
				_, _ = g.Enter(ctx)
				done <- struct{}{}
			}()
		}
		require.Eventually(t, func() bool { return len(g.waiters) == 2 }, time.Second, time.Millisecond)

		start := time.Now()
		_, ok = g.Enter(context.Background())
		assert.False(t, ok, "a third waiter is refused")
		assert.Less(t, time.Since(start), 100*time.Millisecond, "refused without waiting")

		cancel()
		<-done
		<-done
		leave()
		assert.Empty(t, g.slots)
		assert.Empty(t, g.waiters)
	})

	t.Run("a gate made without a wait refuses at once", func(t *testing.T) {
		g := NewGate(1)
		leave, ok := g.Enter(context.Background())
		require.True(t, ok)
		defer leave()
		start := time.Now()
		_, ok = g.Enter(context.Background())
		assert.False(t, ok)
		assert.Less(t, time.Since(start), 100*time.Millisecond)
	})

	t.Run("a nil gate admits every request", func(t *testing.T) {
		var g *Gate
		for range 10 {
			leave, ok := g.Enter(context.Background())
			require.True(t, ok)
			leave()
		}
	})
}
