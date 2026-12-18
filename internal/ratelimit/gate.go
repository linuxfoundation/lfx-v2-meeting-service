// Copyright The Linux Foundation and each contributor to LFX.
// SPDX-License-Identifier: MIT

package ratelimit

// Gate bounds how many requests run a section at once, across all callers, in
// the memory of one process. It is safe for concurrent use. A nil Gate admits
// every request.
type Gate struct {
	slots chan struct{}
}

// NewGate returns a Gate that admits at most n requests at once, or nil (no
// bound) when n is zero or less.
func NewGate(n int) *Gate {
	if n <= 0 {
		return nil
	}
	return &Gate{slots: make(chan struct{}, n)}
}

// TryEnter takes a place without waiting. It reports false when the gate is
// full; otherwise the caller must call leave once, when it is done.
func (g *Gate) TryEnter() (leave func(), ok bool) {
	if g == nil {
		return func() {}, true
	}
	select {
	case g.slots <- struct{}{}:
		return func() { <-g.slots }, true
	default:
		return nil, false
	}
}
