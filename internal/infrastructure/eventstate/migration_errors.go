// Copyright The Linux Foundation and each contributor to LFX.
// SPDX-License-Identifier: MIT

package eventstate

import "errors"

// MigrationFailureCategory returns only allowlisted operator-safe categories,
// never raw database/transport errors, credentials, keys or source values.
func MigrationFailureCategory(err error) string {
	switch {
	case errors.Is(err, ErrImportBusy):
		return "import_busy"
	case errors.Is(err, ErrAlreadyVerified):
		return "already_verified"
	case errors.Is(err, ErrEmptySource):
		return "empty_source"
	case errors.Is(err, ErrInvalidSourceState):
		return "invalid_source_state"
	case errors.Is(err, ErrAmbiguousSourceState):
		return "ambiguous_source_state"
	case errors.Is(err, ErrTargetConflict):
		return "target_conflict"
	case errors.Is(err, ErrScanIncomplete), errors.Is(err, ErrScanStalled):
		return "scan_incomplete"
	case errors.Is(err, ErrSourceChanged):
		return "source_changed"
	case errors.Is(err, ErrTargetExtraRows):
		return "target_extra_rows"
	}
	return "infrastructure_failure"
}
