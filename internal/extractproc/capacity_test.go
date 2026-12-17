// Copyright The Linux Foundation and each contributor to LFX.
// SPDX-License-Identifier: MIT

package extractproc

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestSlotsFor(t *testing.T) {
	const mib = int64(1) << 20
	needs := Needs{ReserveBytes: 128 * mib, CacheBytes: 32 * mib, SlotBytes: 152 * mib, MinCPUMillicores: 250}
	cases := []struct {
		name       string
		memory     int64
		cpu        int64
		want, slot int
		reason     bool
	}{
		{"no limits: as configured", 0, 0, 2, 2, false},
		{"the chart's default limits hold two", 512 * mib, 500, 2, 2, false},
		{"a smaller limit holds one", 400 * mib, 500, 2, 1, true},
		{"64 MiB holds none: off", 64 * mib, 0, 2, 0, true},
		{"just one slot's worth", 312 * mib, 0, 2, 1, true},
		{"below one slot's worth by a byte: off", 312*mib - 1, 0, 2, 0, true},
		{"CPU below the minimum: off, whatever the memory", 0, 50, 2, 0, true},
		{"CPU at the minimum", 512 * mib, 250, 2, 2, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got, reason := SlotsFor(c.memory, c.cpu, needs, c.want)
			assert.Equal(t, c.slot, got)
			assert.Equal(t, c.reason, reason != "", reason)
		})
	}
}
