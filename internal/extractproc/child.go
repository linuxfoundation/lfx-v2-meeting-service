// Copyright The Linux Foundation and each contributor to LFX.
// SPDX-License-Identifier: MIT

package extractproc

import (
	"encoding/json"
	"errors"
	"io"
	"runtime"
	"runtime/debug"

	"github.com/linuxfoundation/lfx-v2-meeting-service/internal/textextract"
)

// IsChild reports whether args (os.Args) start the binary in extraction mode.
// main checks it before anything else.
func IsChild(args []string) bool {
	return len(args) >= 2 && args[1] == ChildArg
}

// ExtractFunc extracts the text of data, read as format.
type ExtractFunc func(format textextract.Format, data []byte, limits textextract.Limits) (textextract.Result, error)

// The child's own failure statuses. They avoid 2, the status of a Go runtime
// fatal error, which is how the child dies at its memory limit.
const (
	exitNoLimit    = 3 // the memory limit could not be set: the file is not read
	exitBadRequest = 4 // the request argument is missing or malformed
	exitIO         = 5 // the file could not be read or the result written
)

// ChildMain runs the extraction mode: args are os.Args[2:], in carries the file
// and out receives one JSON result. It returns the process exit status.
func ChildMain(args []string, in io.Reader, out io.Writer) int {
	return RunChild(args, in, out, textextract.Extract)
}

// RunChild is ChildMain with the extraction function injected (tests pass one
// that never finishes). It limits the process's own memory and lowers its
// priority before it reads the file.
func RunChild(args []string, in io.Reader, out io.Writer, extract ExtractFunc) int {
	// One CPU for the extraction and its garbage collector. Resizing the scheduler
	// allocates, so it happens before the hard memory limit is set.
	runtime.GOMAXPROCS(1)

	if len(args) != 1 {
		return exitBadRequest
	}
	var req childRequest
	if err := json.Unmarshal([]byte(args[0]), &req); err != nil {
		return exitBadRequest
	}
	if req.MemoryLimitBytes > 0 {
		// The Go runtime collects harder as the heap nears the soft limit; the hard
		// limit (limitProcess) makes an allocation past it fatal instead of letting
		// the process grow.
		debug.SetMemoryLimit(req.MemoryLimitBytes * 3 / 4)
		// A race-detector test binary cannot run under a hard data limit (its
		// shadow memory exceeds it); the service binary is never built so.
		if !raceEnabled {
			if err := limitProcess(req.MemoryLimitBytes); err != nil {
				return exitNoLimit // never parse a hostile file without the limit
			}
		}
	}

	data, err := io.ReadAll(in)
	if err != nil {
		return exitIO
	}
	res, err := extract(req.Format, data, req.Limits)
	result := childResult{Text: res.Text, PageCount: res.PageCount, Truncated: res.Truncated}
	switch {
	case err == nil:
	case errors.Is(err, textextract.ErrUnsupported):
		result = childResult{Error: errUnsupported}
	default:
		result = childResult{Error: errNoText}
	}
	if err := json.NewEncoder(out).Encode(result); err != nil {
		return exitIO
	}
	return 0
}
