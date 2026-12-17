// Copyright The Linux Foundation and each contributor to LFX.
// SPDX-License-Identifier: MIT

//go:build linux

package extractproc

import (
	"bytes"
	"errors"
	"os"
	"strconv"
	"syscall"
)

// childNice is the CPU priority the child lowers itself to, so a long
// extraction yields the CPU to the service's request and event handling.
const childNice = 10

// limitProcess sets the hard data-segment limit (RLIMIT_DATA, which counts the
// private writable mappings the Go heap and stacks live in) of the calling
// process to its current data segment plus memoryLimitBytes, and lowers its CPU
// priority. Past the limit an allocation fails and the Go runtime ends the
// process. The limit counts from the current size because a Go binary starts
// with tens of MiB of writable mappings that are mostly reserved, not resident
// (the heap index, the zeroed static data, thread stacks): memoryLimitBytes is
// what the extraction may add. On Linux a nice value belongs to a thread, so
// it is set on every thread the process has; threads started later inherit it
// from the thread that starts them.
func limitProcess(memoryLimitBytes int64) error {
	// The priority first: reading the thread list allocates, and nothing should
	// allocate past the limit but the extraction. A failure to lower the priority
	// is not a reason to refuse the work.
	_ = syscall.Setpriority(syscall.PRIO_PROCESS, 0, childNice)
	if tasks, err := os.ReadDir("/proc/self/task"); err == nil {
		for _, task := range tasks {
			if tid, err := strconv.Atoi(task.Name()); err == nil {
				_ = syscall.Setpriority(syscall.PRIO_PROCESS, tid, childNice)
			}
		}
	}
	current, err := dataSegmentBytes()
	if err != nil {
		return err
	}
	limit := current + uint64(memoryLimitBytes) // #nosec G115 -- positive, checked by the caller
	return syscall.Setrlimit(syscall.RLIMIT_DATA, &syscall.Rlimit{Cur: limit, Max: limit})
}

// dataSegmentBytes returns the process's data segment (VmData, the size
// RLIMIT_DATA is checked against) from /proc/self/status.
func dataSegmentBytes() (uint64, error) {
	status, err := os.ReadFile("/proc/self/status")
	if err != nil {
		return 0, err
	}
	for _, line := range bytes.Split(status, []byte("\n")) {
		value, ok := bytes.CutPrefix(line, []byte("VmData:"))
		if !ok {
			continue
		}
		kb, err := strconv.ParseUint(string(bytes.TrimSuffix(bytes.TrimSpace(value), []byte(" kB"))), 10, 64)
		if err != nil {
			return 0, err
		}
		return kb << 10, nil
	}
	return 0, errors.New("no VmData in /proc/self/status")
}
