// Copyright The Linux Foundation and each contributor to LFX.
// SPDX-License-Identifier: MIT

package ratelimit

import (
	"context"
	"time"
)

// Gate bounds how many requests run a section at once, across all callers, in
// the memory of one process. A request may wait a short time for a place, and
// the number that may wait is bounded too, so a flood is refused at once. It is
// safe for concurrent use. A nil Gate admits every request.
type Gate struct {
	slots   chan struct{}
	waiters chan struct{} // nil: nobody waits
	wait    time.Duration
}

// NewGate returns a Gate that admits at most n requests at once and makes none
// wait, or nil (no bound) when n is zero or less.
func NewGate(n int) *Gate {
	return NewWaitingGate(n, 0, 0)
}

// NewWaitingGate returns a Gate that admits at most n requests at once, where a
// request finding it full may wait up to wait for a place, and at most
// maxWaiters requests wait at a time. It returns nil (no bound) when n is zero
// or less. With wait or maxWaiters zero or less, nobody waits.
func NewWaitingGate(n int, wait time.Duration, maxWaiters int) *Gate {
	if n <= 0 {
		return nil
	}
	g := &Gate{slots: make(chan struct{}, n)}
	if wait > 0 && maxWaiters > 0 {
		g.waiters = make(chan struct{}, maxWaiters)
		g.wait = wait
	}
	return g
}

// TryEnter takes a place without waiting. It reports false when the gate is
// full; otherwise the caller must call leave once, when it is done.
func (g *Gate) TryEnter() (leave func(), ok bool) {
	if g == nil {
		return func() {}, true
	}
	select {
	case g.slots <- struct{}{}:
		return g.leave, true
	default:
		return nil, false
	}
}

// Enter takes a place, waiting for one up to the gate's wait when the gate is
// full. It reports false, at once, when the gate is full and as many requests
// as the gate allows are already waiting; and after waiting, when no place
// freed within the wait or ctx ended first. A refused request holds nothing.
// Otherwise the caller must call leave once, when it is done.
func (g *Gate) Enter(ctx context.Context) (leave func(), ok bool) {
	if leave, ok := g.TryEnter(); ok || g.waiters == nil {
		return leave, ok
	}
	select {
	case g.waiters <- struct{}{}:
	default:
		return nil, false // as many are waiting as the gate allows
	}
	defer func() { <-g.waiters }()

	timer := time.NewTimer(g.wait)
	defer timer.Stop()
	select {
	case g.slots <- struct{}{}:
		if ctx.Err() != nil {
			// The place freed as the request ended: give it to the next one.
			<-g.slots
			return nil, false
		}
		return g.leave, true
	case <-timer.C:
		return nil, false
	case <-ctx.Done():
		return nil, false
	}
}

func (g *Gate) leave() { <-g.slots }
