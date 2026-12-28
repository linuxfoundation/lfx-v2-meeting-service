// Copyright The Linux Foundation and each contributor to LFX.
// SPDX-License-Identifier: MIT

//go:build !linux

package extractproc

// limitProcess has no hard memory limit outside Linux, where the service runs:
// only the runtime's soft limit (set by the caller) applies. A local build on
// another system extracts without the hard bound.
func limitProcess(int64) error { return nil }
