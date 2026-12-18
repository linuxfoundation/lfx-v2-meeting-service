// Copyright The Linux Foundation and each contributor to LFX.
// SPDX-License-Identifier: MIT

package itx

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/linuxfoundation/lfx-v2-meeting-service/internal/domain"
	"github.com/linuxfoundation/lfx-v2-meeting-service/internal/ratelimit"
)

func TestEnterFetch(t *testing.T) {
	busy := errors.New("busy")
	full := func(g *ratelimit.Gate) bool {
		leave, ok := g.TryEnter()
		if ok {
			leave()
		}
		return !ok
	}

	t.Run("a full gate refuses with busy and spends none of the caller's budget", func(t *testing.T) {
		gate := ratelimit.NewGate(1)
		limiter := ratelimit.New(1, time.Minute)
		leave, _ := gate.TryEnter()
		_, err := enterFetch(context.Background(), gate, limiter, busy)
		assert.ErrorIs(t, err, busy)
		leave()
		_, err = enterFetch(context.Background(), gate, limiter, busy)
		assert.NoError(t, err, "the caller's one request is still there")
	})

	t.Run("a caller over its limit gives the place back", func(t *testing.T) {
		gate := ratelimit.NewGate(1)
		limiter := ratelimit.New(1, time.Minute)
		require.True(t, limiter.Allow(""))
		_, err := enterFetch(context.Background(), gate, limiter, busy)
		assert.Equal(t, domain.ErrorTypeTooManyRequests, domain.GetErrorType(err))
		assert.False(t, full(gate))
	})

	t.Run("a request that ran no load gives its place back in done", func(t *testing.T) {
		gate := ratelimit.NewGate(1)
		place, err := enterFetch(context.Background(), gate, nil, busy)
		require.NoError(t, err)
		assert.True(t, full(gate))
		place.done()
		assert.False(t, full(gate))
		place.done() // a second call changes nothing
		assert.False(t, full(gate))
	})

	t.Run("a load takes the request's place over and keeps it past the request", func(t *testing.T) {
		gate := ratelimit.NewGate(1)
		place, err := enterFetch(context.Background(), gate, nil, busy)
		require.NoError(t, err)
		leave, err := place.forLoad(gate, busy)
		require.NoError(t, err)
		place.done() // the request returns while the load runs
		assert.True(t, full(gate), "the load still holds the place")
		leave()
		assert.False(t, full(gate))
	})

	t.Run("a load with no place of its request takes one from the gate, or is refused", func(t *testing.T) {
		gate := ratelimit.NewGate(1)
		var none *fetchPlace // the request expected the cache to answer
		leave, err := none.forLoad(gate, busy)
		require.NoError(t, err)
		_, err = none.forLoad(gate, busy)
		assert.ErrorIs(t, err, busy, "no load fetches without a place")
		leave()
		none.done() // nothing to give back
		assert.False(t, full(gate))
	})

	t.Run("a load starting after its request gave the place back takes a new one", func(t *testing.T) {
		gate := ratelimit.NewGate(2)
		place, err := enterFetch(context.Background(), gate, nil, busy)
		require.NoError(t, err)
		place.done()
		leave, err := place.forLoad(gate, busy)
		require.NoError(t, err)
		leave2, ok := gate.TryEnter()
		require.True(t, ok)
		assert.True(t, full(gate), "the load holds a place of its own")
		leave()
		leave2()
	})
}
