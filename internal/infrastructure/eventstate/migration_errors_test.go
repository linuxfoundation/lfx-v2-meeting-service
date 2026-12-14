// Copyright The Linux Foundation and each contributor to LFX.
// SPDX-License-Identifier: MIT

package eventstate

import (
	"errors"
	"fmt"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestMigrationFailureCategory(t *testing.T) {
	for want, cause := range map[string]error{
		"import_busy":            ErrImportBusy,
		"already_verified":       ErrAlreadyVerified,
		"empty_source":           ErrEmptySource,
		"invalid_source_state":   ErrInvalidSourceState,
		"target_conflict":        ErrTargetConflict,
		"target_extra_rows":      fmt.Errorf("%w: meeting_invitation_guards", ErrTargetExtraRows),
		"source_changed":         ErrSourceChanged,
		"scan_incomplete":        ErrScanIncomplete,
		"ambiguous_source_state": ErrAmbiguousSourceState,
		"infrastructure_failure": errors.New("private-driver-details"),
	} {
		t.Run(want, func(t *testing.T) {
			require.Equal(t, want, MigrationFailureCategory(fmt.Errorf("wrapped: %w", cause)))
		})
	}
}
