// Copyright The Linux Foundation and each contributor to LFX.
// SPDX-License-Identifier: MIT

//go:build linux

package extractproc

import (
	"os"
	"strconv"
	"syscall"
)

// childNice is the CPU priority the child lowers itself to, so a long
// extraction yields the CPU to the service's request and event handling.
const childNice = 10

// limitProcess sets the hard data-segment limit (RLIMIT_DATA, which counts the
// private writable mappings the Go heap and stacks live in) of the calling
// process and lowers its CPU priority. Past the limit an allocation fails and
// the Go runtime ends the process. On Linux a nice value belongs to a thread, so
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
	limit := uint64(memoryLimitBytes) // #nosec G115 -- positive, checked by the caller
	return syscall.Setrlimit(syscall.RLIMIT_DATA, &syscall.Rlimit{Cur: limit, Max: limit})
}
