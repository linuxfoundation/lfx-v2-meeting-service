// Copyright The Linux Foundation and each contributor to LFX.
// SPDX-License-Identifier: MIT

package extractproc

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestSlotsFor(t *testing.T) {
	const mib = int64(1) << 20
	// The defaults: 3 fetch places shared with the transcript route, 16 MiB for each
	// transcript read beside the extractions.
	needs := Needs{ReserveBytes: 128 * mib, CacheBytes: 32 * mib, SlotBytes: 152 * mib,
		FetchPlaces: 3, FetchBytes: 16 * mib, MinCPUMillicores: 250}
	cases := []struct {
		name       string
		memory     int64
		cpu        int64
		want, slot int
		reason     bool
	}{
		{"no limits: as configured", 0, 0, 2, 2, false},
		{"the chart's default limits hold two", 512 * mib, 500, 2, 2, false},
		{"both slots' worth exactly", 480 * mib, 0, 2, 2, false},
		{"a byte below both: one", 480*mib - 1, 500, 2, 1, true},
		{"a 256 MiB pod holds none: off", 256 * mib, 500, 2, 0, true},
		{"64 MiB holds none: off", 64 * mib, 0, 2, 0, true},
		{"just one slot's worth, with two transcript reads beside it", 344 * mib, 0, 2, 1, true},
		{"below one slot's worth by a byte: off", 344*mib - 1, 0, 2, 0, true},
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

	t.Run("no fetch bound counts nothing for the other fetches", func(t *testing.T) {
		unbounded := needs
		unbounded.FetchPlaces = 0
		got, _ := SlotsFor(464*mib, 0, unbounded, 2)
		assert.Equal(t, 2, got, "reserve, cache and two slots only")
	})

	t.Run("fewer fetch places than slots counts no other fetch", func(t *testing.T) {
		few := needs
		few.FetchPlaces = 1
		got, _ := SlotsFor(464*mib, 0, few, 2)
		assert.Equal(t, 2, got)
	})
}
