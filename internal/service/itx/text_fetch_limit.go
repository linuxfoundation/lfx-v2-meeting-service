// Copyright The Linux Foundation and each contributor to LFX.
// SPDX-License-Identifier: MIT

package itx

import (
	"context"
	"log/slog"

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
	if limiter.Allow(principal) {
		return nil
	}
	slog.WarnContext(ctx, "caller over the text fetch limit")
	return domain.NewTooManyRequestsError(msgTooManyRequests)
}
