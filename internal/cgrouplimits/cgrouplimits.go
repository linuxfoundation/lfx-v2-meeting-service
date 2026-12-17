// Copyright The Linux Foundation and each contributor to LFX.
// SPDX-License-Identifier: MIT

// Package cgrouplimits reads the memory and CPU limits of the container the
// process runs in, from its cgroup (v2, else v1).
package cgrouplimits

import (
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// DefaultRoot is where the container's cgroup is mounted.
const DefaultRoot = "/sys/fs/cgroup"

// unlimitedV1 is the smallest value cgroup v1 reports for "no memory limit" (the
// page-rounded maximum of a 64-bit counter); anything at or above it is no limit.
const unlimitedV1 = int64(1) << 60

// Limits are a container's limits. Zero means no limit, or none could be read.
type Limits struct {
	MemoryBytes   int64
	CPUMillicores int64
}

// Read returns the limits found under root (DefaultRoot in production). A missing
// file is no limit: outside a container, or on a system without cgroups, Read
// returns zero limits and no error. A file that exists but does not parse is an
// error.
func Read(root string) (Limits, error) {
	var l Limits
	var err error
	if l.MemoryBytes, err = readMemory(root); err != nil {
		return Limits{}, err
	}
	if l.CPUMillicores, err = readCPU(root); err != nil {
		return Limits{}, err
	}
	return l, nil
}

func readMemory(root string) (int64, error) {
	if raw, ok, err := readTrimmed(filepath.Join(root, "memory.max")); err != nil || ok {
		if err != nil || raw == "max" {
			return 0, err
		}
		return parsePositive(raw)
	}
	raw, ok, err := readTrimmed(filepath.Join(root, "memory", "memory.limit_in_bytes"))
	if err != nil || !ok {
		return 0, err
	}
	n, err := strconv.ParseInt(raw, 10, 64)
	if err != nil {
		return 0, errors.New("cgroup v1 memory limit does not parse")
	}
	if n <= 0 || n >= unlimitedV1 {
		return 0, nil
	}
	return n, nil
}

func readCPU(root string) (int64, error) {
	if raw, ok, err := readTrimmed(filepath.Join(root, "cpu.max")); err != nil || ok {
		if err != nil {
			return 0, err
		}
		// "<quota> <period>" in microseconds, or "max <period>".
		fields := strings.Fields(raw)
		if len(fields) != 2 {
			return 0, errors.New("cgroup v2 cpu limit does not parse")
		}
		if fields[0] == "max" {
			return 0, nil
		}
		return millicores(fields[0], fields[1])
	}
	quota, ok, err := readTrimmed(filepath.Join(root, "cpu", "cpu.cfs_quota_us"))
	if err != nil || !ok || strings.HasPrefix(quota, "-") {
		return 0, err
	}
	period, ok, err := readTrimmed(filepath.Join(root, "cpu", "cpu.cfs_period_us"))
	if err != nil || !ok {
		return 0, err
	}
	return millicores(quota, period)
}

func millicores(quota, period string) (int64, error) {
	q, err := parsePositive(quota)
	if err != nil {
		return 0, err
	}
	p, err := parsePositive(period)
	if err != nil {
		return 0, err
	}
	return q * 1000 / p, nil
}

func parsePositive(raw string) (int64, error) {
	n, err := strconv.ParseInt(raw, 10, 64)
	if err != nil || n <= 0 {
		return 0, errors.New("cgroup limit does not parse")
	}
	return n, nil
}

// readTrimmed returns the file's content trimmed, and whether the file exists.
func readTrimmed(path string) (string, bool, error) {
	data, err := os.ReadFile(path) // #nosec G304 -- fixed cgroup paths under the given root
	if errors.Is(err, os.ErrNotExist) {
		return "", false, nil
	}
	if err != nil {
		return "", false, err
	}
	return strings.TrimSpace(string(data)), true, nil
}
