// Copyright The Linux Foundation and each contributor to LFX.
// SPDX-License-Identifier: MIT

//go:build race

package extractproc

// raceEnabled is true in a binary built with the race detector, whose shadow
// memory alone exceeds any useful hard data limit. Only test binaries are built
// so; the service binary is not.
const raceEnabled = true
