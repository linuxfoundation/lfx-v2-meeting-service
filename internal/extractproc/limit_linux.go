// Copyright The Linux Foundation and each contributor to LFX.
// SPDX-License-Identifier: MIT

//go:build linux

package extractproc

import "syscall"

// childNice is the CPU priority the child lowers itself to, so a long
// extraction yields the CPU to the service's request and event handling.
const childNice = 10

// limitProcess sets the hard data-segment limit (RLIMIT_DATA, which counts the
// private writable mappings the Go heap and stacks live in) of the calling
// process and lowers its CPU priority. Past the limit an allocation fails and
// the Go runtime ends the process.
func limitProcess(memoryLimitBytes int64) error {
	limit := uint64(memoryLimitBytes) // #nosec G115 -- positive, checked by the caller
	if err := syscall.Setrlimit(syscall.RLIMIT_DATA, &syscall.Rlimit{Cur: limit, Max: limit}); err != nil {
		return err
	}
	// A failure to lower the priority is not a reason to refuse the work.
	_ = syscall.Setpriority(syscall.PRIO_PROCESS, 0, childNice)
	return nil
}
