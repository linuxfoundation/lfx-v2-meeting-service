// Copyright The Linux Foundation and each contributor to LFX.
// SPDX-License-Identifier: MIT

// Package extractproc runs textextract on untrusted files in a child process of
// the service's own binary, so that a hostile file cannot take the service down
// or hold its capacity.
//
// The parent (Runner) writes the fetched file to a temporary file on local disk,
// starts the binary again in a hidden mode (ChildArg) with an empty environment
// and the file's path, and reads one JSON result from its stdout. The child
// (ChildMain) sets a hard limit on its own memory and lowers its CPU priority
// before it opens the file, which it reads at random, so it never needs the whole
// file in memory. The temporary file is removed when the extraction ends, however
// it ends, and leftovers of an earlier process are removed when a Runner starts. The
// parent kills it when the time budget is spent; past its memory limit the
// child dies by itself. Either way the request gets an answer, and the slot the
// extraction held comes back once the process has been reaped: a slot is never
// held past the budget plus the time the kernel takes to reap a killed process.
//
// At most Concurrency extractions run at once, each from the fetch of its file to
// the reaping of its child, so there are never more than Concurrency temporary
// files; a request that finds no free slot within SlotWait gets ErrBusy.
package extractproc

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/linuxfoundation/lfx-v2-meeting-service/internal/textextract"
)

// ChildArg is the first argument that starts the binary in extraction mode.
const ChildArg = "__extract-text"

// tempPrefix starts the name of every temporary file a Runner writes, so that a
// starting Runner removes only its own leftovers.
const tempPrefix = "extract-"

// ErrBusy means no extraction slot came free within the slot wait.
var ErrBusy = errors.New("no text extraction slot free")

// ErrUnavailable means the extraction could not run: the child did not start,
// refused to read the file without its memory limit, or failed on its own
// input or output. It is a fault of the deployment, not of the file.
var ErrUnavailable = errors.New("text extraction could not run")

// ErrFailed means the extraction did not finish: the child was killed at the
// time budget, died (past its memory limit, among others) or answered nothing
// usable. The error carries nothing of the file.
var ErrFailed = errors.New("text extraction did not finish")

// Config configures a Runner.
type Config struct {
	// Executable is the binary started in extraction mode; empty means this
	// process's own binary (os.Executable).
	Executable string
	// Env is the child's whole environment. The child needs none: nil gives it an
	// empty one, so no secret of the service reaches it. Tests set a marker here.
	Env []string
	// Concurrency is the number of extractions that may run at once (default 2).
	Concurrency int
	// SlotWait is how long a request waits for a free slot (default 5 s).
	SlotWait time.Duration
	// Budget is the wall-clock time an extraction may take, process start to exit
	// (default 20 s).
	Budget time.Duration
	// MemoryLimitBytes is the memory the child may add beyond its starting data
	// segment, a hard limit on Linux (default 128 MiB).
	MemoryLimitBytes int64
	// Limits bound the extraction inside the child.
	Limits textextract.Limits
	// TempDir holds the temporary files, one per running extraction (default
	// attachment-text under the system's temporary directory). It is created when
	// missing, and New removes the files an earlier process left there.
	TempDir string
}

// Runner runs extractions in child processes. It is safe for concurrent use.
type Runner struct {
	cfg   Config
	slots chan struct{}
}

// New returns a Runner. Zero fields of cfg take their defaults.
func New(cfg Config) (*Runner, error) {
	if cfg.Executable == "" {
		exe, err := os.Executable()
		if err != nil {
			return nil, fmt.Errorf("locate own executable for text extraction: %w", err)
		}
		cfg.Executable = exe
	}
	if cfg.Concurrency <= 0 {
		cfg.Concurrency = 2
	}
	if cfg.SlotWait <= 0 {
		cfg.SlotWait = 5 * time.Second
	}
	if cfg.Budget <= 0 {
		cfg.Budget = 20 * time.Second
	}
	if cfg.MemoryLimitBytes <= 0 {
		cfg.MemoryLimitBytes = 128 << 20
	}
	if cfg.TempDir == "" {
		cfg.TempDir = filepath.Join(os.TempDir(), "attachment-text")
	}
	if err := os.MkdirAll(cfg.TempDir, 0o700); err != nil {
		return nil, fmt.Errorf("create the text extraction directory: %w", err)
	}
	if err := clearLeftovers(cfg.TempDir); err != nil {
		return nil, fmt.Errorf("clear the text extraction directory: %w", err)
	}
	return &Runner{cfg: cfg, slots: make(chan struct{}, cfg.Concurrency)}, nil
}

// clearLeftovers removes the temporary files a process that ended without
// cleaning up (a crash, a kill) left in dir.
func clearLeftovers(dir string) error {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return err
	}
	for _, e := range entries {
		if e.Type().IsRegular() && strings.HasPrefix(e.Name(), tempPrefix) {
			if err := os.Remove(filepath.Join(dir, e.Name())); err != nil && !errors.Is(err, os.ErrNotExist) {
				return err
			}
		}
	}
	return nil
}

// childRequest is the configuration the parent passes to the child, as its
// second argument.
type childRequest struct {
	File             string             `json:"file"`
	Format           textextract.Format `json:"format"`
	MemoryLimitBytes int64              `json:"memory_limit_bytes"`
	Limits           textextract.Limits `json:"limits"`
}

// childResult is the child's one line of output.
type childResult struct {
	Text      string `json:"text"`
	PageCount int    `json:"page_count"`
	Truncated bool   `json:"truncated"`
	// Error is "" on success, else one of the child error codes below.
	Error string `json:"error,omitempty"`
}

// The child's error codes, one per textextract error.
const (
	errNoText      = "no_text"
	errUnsupported = "unsupported"
	errEncrypted   = "encrypted"
	errDamaged     = "damaged"
	errTooComplex  = "too_complex"
)

// childErrors maps each child error code to its textextract error.
var childErrors = map[string]error{
	errNoText:      textextract.ErrNoText,
	errUnsupported: textextract.ErrUnsupported,
	errEncrypted:   textextract.ErrEncrypted,
	errDamaged:     textextract.ErrDamaged,
	errTooComplex:  textextract.ErrTooComplex,
}

// FetchFunc writes the file to extract to dst. Its errors are returned as they are.
type FetchFunc func(ctx context.Context, dst io.Writer) error

// Extract takes a slot, fetches the file with fetch into a temporary file and
// extracts its text, read as format, in a child process. The slot covers the
// fetch, so the temporary files are bounded by the slots; fetch bounds its own
// time and size. The temporary file is removed before Extract returns, whatever
// the outcome. Extract returns fetch's error; the textextract error the child
// reports (ErrNoText, ErrUnsupported, ErrEncrypted, ErrDamaged, ErrTooComplex);
// ErrBusy when no slot came free; ErrFailed when the child did not finish within
// its budget or died at its memory limit; and ErrUnavailable when the extraction
// could not run. ctx bounds the wait for a slot, the fetch and the extraction:
// cancelling it kills the child.
func (r *Runner) Extract(ctx context.Context, format textextract.Format, fetch FetchFunc) (textextract.Result, error) {
	if err := r.acquire(ctx); err != nil {
		return textextract.Result{}, err
	}
	defer r.release()

	file, err := os.CreateTemp(r.cfg.TempDir, tempPrefix+"*")
	if err != nil {
		return textextract.Result{}, fmt.Errorf("%w: temporary file: %v", ErrUnavailable, err)
	}
	path := file.Name()
	// Removed once the child has been reaped (run waits for it), on every path.
	defer func() { _ = os.Remove(path) }()

	fetchErr := fetch(ctx, file)
	closeErr := file.Close()
	if fetchErr != nil {
		return textextract.Result{}, fetchErr
	}
	if closeErr != nil {
		return textextract.Result{}, fmt.Errorf("%w: temporary file: %v", ErrUnavailable, closeErr)
	}
	return r.run(ctx, format, path)
}

// run extracts the file at path in a child process, under the time budget, and
// returns once the child has been reaped.
func (r *Runner) run(ctx context.Context, format textextract.Format, path string) (textextract.Result, error) {
	ctx, cancel := context.WithTimeout(ctx, r.cfg.Budget)
	defer cancel()

	req, err := json.Marshal(childRequest{File: path, Format: format, MemoryLimitBytes: r.cfg.MemoryLimitBytes, Limits: r.cfg.Limits})
	if err != nil {
		return textextract.Result{}, fmt.Errorf("%w: %v", ErrUnavailable, err)
	}
	cmd := exec.CommandContext(ctx, r.cfg.Executable, ChildArg, string(req)) // #nosec G204 -- own binary, fixed arguments
	// A non-nil Env replaces the parent's environment: empty unless a test sets a marker.
	cmd.Env = append([]string{}, r.cfg.Env...)
	cmd.Stdin = nil
	cmd.Stderr = nil // discarded: a crash message may quote the file
	// After a kill, stop waiting for output after a second.
	cmd.WaitDelay = time.Second
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return textextract.Result{}, fmt.Errorf("%w: %v", ErrUnavailable, err)
	}
	if err := cmd.Start(); err != nil {
		return textextract.Result{}, fmt.Errorf("%w: start: %v", ErrUnavailable, err)
	}

	// Decode while the child writes; the reader stops at a bound the child's
	// capped output cannot reach legitimately.
	var res childResult
	decodeErr := json.NewDecoder(io.LimitReader(stdout, r.maxOutputBytes())).Decode(&res)
	_, _ = io.Copy(io.Discard, stdout)
	waitErr := cmd.Wait() // the process is reaped here: only then is the slot released

	switch {
	case ctx.Err() != nil:
		return textextract.Result{}, fmt.Errorf("%w: %s", ErrFailed, ctxReason(ctx))
	case waitErr != nil && childRefused(waitErr):
		return textextract.Result{}, fmt.Errorf("%w: child exited: %s", ErrUnavailable, exitReason(waitErr))
	case waitErr != nil:
		// A kill, or a Go runtime fatal error (exit status 2), which is how the
		// child dies at its memory limit.
		return textextract.Result{}, fmt.Errorf("%w: child exited: %s", ErrFailed, exitReason(waitErr))
	case decodeErr != nil:
		return textextract.Result{}, fmt.Errorf("%w: unreadable child output", ErrFailed)
	}
	if res.Error == "" {
		return textextract.Result{Text: res.Text, PageCount: res.PageCount, Truncated: res.Truncated}, nil
	}
	if known, ok := childErrors[res.Error]; ok {
		return textextract.Result{}, known
	}
	return textextract.Result{}, fmt.Errorf("%w: unknown child error", ErrUnavailable)
}

// maxOutputBytes bounds what the parent reads from a child: the JSON escaping
// of at most MaxChars characters (6 bytes for the worst escape) plus room for
// the fields.
func (r *Runner) maxOutputBytes() int64 {
	if r.cfg.Limits.MaxChars <= 0 {
		return 64 << 20
	}
	return int64(r.cfg.Limits.MaxChars)*6 + 1<<16
}

// acquire takes a slot, waiting at most SlotWait or until ctx ends.
func (r *Runner) acquire(ctx context.Context) error {
	select {
	case r.slots <- struct{}{}:
		return nil
	default:
	}
	timer := time.NewTimer(r.cfg.SlotWait)
	defer timer.Stop()
	select {
	case r.slots <- struct{}{}:
		return nil
	case <-timer.C:
		return ErrBusy
	case <-ctx.Done():
		return ErrBusy
	}
}

func (r *Runner) release() { <-r.slots }

func ctxReason(ctx context.Context) string {
	if errors.Is(ctx.Err(), context.DeadlineExceeded) {
		return "killed at the time budget"
	}
	return "cancelled"
}

// childRefused reports whether the child exited with one of its own failure
// statuses (see RunChild) rather than dying or being killed.
func childRefused(err error) bool {
	var exitErr *exec.ExitError
	if !errors.As(err, &exitErr) {
		return false
	}
	switch exitErr.ExitCode() {
	case exitNoLimit, exitBadRequest, exitIO:
		return true
	}
	return false
}

// exitReason names how the child ended, without its output.
func exitReason(err error) string {
	var exitErr *exec.ExitError
	if errors.As(err, &exitErr) {
		return exitErr.String()
	}
	return "wait failed"
}
