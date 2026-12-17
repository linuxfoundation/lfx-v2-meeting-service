// Copyright The Linux Foundation and each contributor to LFX.
// SPDX-License-Identifier: MIT

//go:build !race

package extractproc

// raceEnabled is true in a binary built with the race detector (see race_on.go).
const raceEnabled = false
