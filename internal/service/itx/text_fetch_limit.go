// Copyright The Linux Foundation and each contributor to LFX.
// SPDX-License-Identifier: MIT

package itx

import (
	"context"
	"log/slog"
	"sync/atomic"

	"github.com/linuxfoundation/lfx-v2-meeting-service/internal/domain"
	"github.com/linuxfoundation/lfx-v2-meeting-service/internal/ratelimit"
	"github.com/linuxfoundation/lfx-v2-meeting-service/pkg/constants"
)

// msgTooManyRequests is the client message when a caller is over its fetch limit.
const msgTooManyRequests = "too many requests; please try again shortly"

// allowFetch counts a request about to fetch a file against the caller's limit,
// keyed on the principal the gateway passed (set on ctx by the auth handler). It
// returns the 429 error when the caller is over the limit.
func allowFetch(ctx context.Context, limiter *ratelimit.Limiter) error {
	principal, _ := ctx.Value(constants.PrincipalContextID).(string)
	ok, wait := limiter.Try(principal)
	if ok {
		return nil
	}
	slog.WarnContext(ctx, "caller over the text fetch limit")
	return domain.NewTooManyRequestsError(msgTooManyRequests).WithRetryAfter(wait)
}

// enterFetch admits a request about to fetch a file: it takes a place in the
// gate, waiting a short time for one when the service already runs as many
// fetches as the gate allows (refused with busy when none frees in time, when as
// many requests as the gate allows are already waiting, or when the request
// ends first), then counts the request against the caller's limit. The gate
// comes first, so a request refused as busy spends none of the caller's budget.
// A waiting request has fetched nothing yet: it holds no file data.
//
// The place goes to whichever load does the fetch: the load calls forLoad as it
// starts, and the request calls done when it returns. A load that outlives its
// request (the cache runs it on a context detached from the request) keeps the
// place until it ends; a request that ran no load (it joined another request's,
// or found the value cached) gives its place back in done.
func enterFetch(ctx context.Context, gate *ratelimit.Gate, limiter *ratelimit.Limiter, busy error) (*fetchPlace, error) {
	leave, ok := gate.Enter(ctx)
	if !ok {
		slog.WarnContext(ctx, "text fetch refused: too many fetches at once")
		return nil, busy
	}
	if err := allowFetch(ctx, limiter); err != nil {
		leave()
		return nil, err
	}
	return &fetchPlace{gate: gate, leave: leave}, nil
}

// The states of a fetchPlace.
const (
	placeHeld  int32 = iota // taken by the request, not yet handed on
	placeLoad               // handed to the load, which gives it back when it ends
	placeFreed              // given back by the request
)

// fetchPlace is a place in the gate, taken by a request and handed to the load
// that fetches. A nil fetchPlace (a request the cache was expected to answer)
// holds none.
type fetchPlace struct {
	gate  *ratelimit.Gate
	leave func()
	state atomic.Int32
}

// forLoad gives the load that is starting its place: the request's, when the
// request still holds it, else a new one from the gate (refused with busy when
// the gate is full, so no load fetches without a place). The load calls the
// returned function when it ends.
func (p *fetchPlace) forLoad(gate *ratelimit.Gate, busy error) (func(), error) {
	if p != nil && p.state.CompareAndSwap(placeHeld, placeLoad) {
		return p.leave, nil
	}
	leave, ok := gate.TryEnter()
	if !ok {
		return nil, busy
	}
	return leave, nil
}

// done gives the place back if no load took it. The request calls it when it
// returns.
func (p *fetchPlace) done() {
	if p != nil && p.state.CompareAndSwap(placeHeld, placeFreed) {
		p.leave()
	}
}
