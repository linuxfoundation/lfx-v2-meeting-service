// Copyright The Linux Foundation and each contributor to LFX.
// SPDX-License-Identifier: MIT

package extractproc

import "fmt"

// Needs is what the extraction slots need of a container.
type Needs struct {
	// ReserveBytes is kept for everything else the service does.
	ReserveBytes int64
	// CacheBytes is the text cache's bound.
	CacheBytes int64
	// SlotBytes is what one running extraction adds: the child's allowance, what it
	// holds at start, and what the service holds for it.
	SlotBytes int64
	// MinCPUMillicores is the CPU limit below which no extraction runs.
	MinCPUMillicores int64
}

// SlotsFor returns how many of the wanted slots fit under a container's memory and
// CPU limits (zero meaning no limit), and why it is fewer, if it is. Zero slots
// means the extractions are off.
func SlotsFor(memoryLimitBytes, cpuMillicores int64, needs Needs, want int) (int, string) {
	if cpuMillicores > 0 && cpuMillicores < needs.MinCPUMillicores {
		return 0, fmt.Sprintf("CPU limit %dm is below the %dm one extraction needs within its budget", cpuMillicores, needs.MinCPUMillicores)
	}
	if memoryLimitBytes <= 0 || needs.SlotBytes <= 0 {
		return want, ""
	}
	free := memoryLimitBytes - needs.ReserveBytes - needs.CacheBytes
	fit := 0
	if free > 0 {
		fit = int(free / needs.SlotBytes)
	}
	const mib = 1 << 20
	switch {
	case fit <= 0:
		return 0, fmt.Sprintf("memory limit %d MiB is below the %d MiB one extraction needs (service reserve, cache and one slot)",
			memoryLimitBytes/mib, (needs.ReserveBytes+needs.CacheBytes+needs.SlotBytes)/mib)
	case fit < want:
		return fit, fmt.Sprintf("memory limit %d MiB holds %d of the %d extraction slots configured", memoryLimitBytes/mib, fit, want)
	default:
		return want, ""
	}
}
