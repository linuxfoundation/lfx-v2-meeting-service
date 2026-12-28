// Copyright The Linux Foundation and each contributor to LFX.
// SPDX-License-Identifier: MIT

package extractproc

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/linuxfoundation/lfx-v2-meeting-service/internal/textextract"
	"github.com/linuxfoundation/lfx-v2-meeting-service/internal/textextract/textextracttest"
)

// childEnv marks the test binary started as an extraction child.
const childEnv = "EXTRACTPROC_TEST_CHILD=1"

// formatSpin stands for a file whose parsing never finishes: the test child
// spins on the CPU until it is killed.
const formatSpin textextract.Format = "spin"

// formatEnv makes the test child return its environment as the text.
const formatEnv textextract.Format = "env"

// formatRefuse makes the test child exit as when its memory limit cannot be set.
const formatRefuse textextract.Format = "refuse"

// formatAlloc makes the test child allocate and touch as many MiB as the file
// holds bytes, then return.
const formatAlloc textextract.Format = "alloc"

// TestMain runs the test binary as the extraction child when the parent started
// it so, with the real extraction for every format but formatSpin.
func TestMain(m *testing.M) {
	if os.Getenv("EXTRACTPROC_TEST_CHILD") == "1" && IsChild(os.Args) {
		os.Exit(RunChild(os.Args[2:], os.Stdout, func(f textextract.Format, r io.ReaderAt, size int64, l textextract.Limits) (textextract.Result, error) {
			if f == formatRefuse {
				os.Exit(exitNoLimit)
			}
			if f == formatAlloc {
				block := make([]byte, size<<20)
				for i := 0; i < len(block); i += 4096 {
					block[i] = 1
				}
				return textextract.Result{Text: strconv.Itoa(len(block) >> 20)}, nil
			}
			if f == formatEnv {
				return textextract.Result{Text: strings.Join(os.Environ(), "\n")}, nil
			}
			if f == formatSpin {
				for n := 0; ; n++ {
					_ = n
				}
			}
			return textextract.Extract(f, r, size, l)
		}))
	}
	os.Exit(m.Run())
}

var testLimits = textextract.Limits{MaxChars: 2_000_000, MaxZipEntries: 5000, MaxZipBytes: 100 << 20}

// bytesOf is a fetch that writes data.
func bytesOf(data []byte) FetchFunc {
	return func(_ context.Context, dst io.Writer) error {
		_, err := dst.Write(data)
		return err
	}
}

// assertNoTempFiles checks that the runner's temporary directory is empty.
func assertNoTempFiles(t *testing.T, r *Runner) {
	t.Helper()
	entries, err := os.ReadDir(r.cfg.TempDir)
	require.NoError(t, err)
	assert.Empty(t, entries, "temporary files left behind")
}

func newTestRunner(t *testing.T, cfg Config) *Runner {
	t.Helper()
	if cfg.Executable == "" {
		exe, err := os.Executable()
		require.NoError(t, err)
		cfg.Executable = exe
	}
	cfg.Env = []string{childEnv}
	if cfg.TempDir == "" {
		cfg.TempDir = t.TempDir()
	}
	if cfg.Limits == (textextract.Limits{}) {
		cfg.Limits = testLimits
	}
	r, err := New(cfg)
	require.NoError(t, err)
	return r
}

func TestRunner_Extract(t *testing.T) {
	t.Run("returns the child's text", func(t *testing.T) {
		r := newTestRunner(t, Config{})
		res, err := r.Extract(context.Background(), textextract.FormatPDF, bytesOf(textextracttest.PDF("Hello from page one")))
		require.NoError(t, err)
		assert.Contains(t, res.Text, "[page 1]")
		assert.Contains(t, res.Text, "Hello from page one")
		assert.Equal(t, 1, res.PageCount)
	})

	t.Run("the memory limit counts from the child's start: it may add up to the limit", func(t *testing.T) {
		if runtime.GOOS != "linux" || raceEnabled {
			t.Skip("the hard limit applies on Linux, without the race detector")
		}
		// A Go binary starts with tens of MiB of writable mappings, so 64 MiB more
		// fits under a 96 MiB allowance only when the allowance counts from there.
		r := newTestRunner(t, Config{MemoryLimitBytes: 96 << 20})
		res, err := r.Extract(context.Background(), formatAlloc, bytesOf(make([]byte, 64)))
		require.NoError(t, err)
		assert.Equal(t, "64", res.Text)

		_, err = r.Extract(context.Background(), formatAlloc, bytesOf(make([]byte, 160)))
		assert.ErrorIs(t, err, ErrFailed, "160 MiB more is past the allowance")
	})

	t.Run("a child that cannot start or refuses to run is unavailable, not a failed file", func(t *testing.T) {
		r := newTestRunner(t, Config{})
		_, err := r.Extract(context.Background(), formatRefuse, bytesOf([]byte("x")))
		assert.ErrorIs(t, err, ErrUnavailable)
		assert.NotErrorIs(t, err, ErrFailed)

		missing := newTestRunner(t, Config{Executable: filepath.Join(t.TempDir(), "missing")})
		_, err = missing.Extract(context.Background(), textextract.FormatPlain, bytesOf([]byte("x")))
		assert.ErrorIs(t, err, ErrUnavailable)
	})

	t.Run("the child gets none of the parent's environment", func(t *testing.T) {
		t.Setenv("PARENT_ONLY_SETTING", "must-not-reach-the-child")
		r := newTestRunner(t, Config{})
		res, err := r.Extract(context.Background(), formatEnv, bytesOf([]byte("x")))
		require.NoError(t, err)
		assert.Equal(t, childEnv, res.Text, "only the test's own marker")
	})

	t.Run("reports each kind of unreadable file as the child does", func(t *testing.T) {
		r := newTestRunner(t, Config{})
		cases := []struct {
			format textextract.Format
			data   []byte
			want   error
		}{
			{textextract.FormatPDF, textextracttest.PDF(""), textextract.ErrNoText},
			{textextract.FormatPDF, []byte("not a pdf"), textextract.ErrDamaged},
			{textextract.FormatPDF, textextracttest.EncryptedPDF(), textextract.ErrEncrypted},
			{textextract.FormatDOCX, textextracttest.EncryptedOffice(), textextract.ErrEncrypted},
			{textextract.FormatUnknown, []byte("x"), textextract.ErrUnsupported},
		}
		for _, c := range cases {
			_, err := r.Extract(context.Background(), c.format, bytesOf(c.data))
			assert.ErrorIs(t, err, c.want, string(c.format))
		}
		assertNoTempFiles(t, r)
	})

	t.Run("the temporary file is removed after a success, a kill and a cancel", func(t *testing.T) {
		r := newTestRunner(t, Config{Budget: 2 * time.Second})
		_, err := r.Extract(context.Background(), textextract.FormatPlain, bytesOf([]byte("text")))
		require.NoError(t, err)
		assertNoTempFiles(t, r)

		_, err = r.Extract(context.Background(), formatSpin, bytesOf([]byte("x")))
		require.ErrorIs(t, err, ErrFailed)
		assertNoTempFiles(t, r)

		ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
		defer cancel()
		_, err = r.Extract(ctx, formatSpin, bytesOf([]byte("x")))
		require.ErrorIs(t, err, ErrFailed)
		assertNoTempFiles(t, r)
	})

	t.Run("a starting runner removes what an earlier process left, and nothing else", func(t *testing.T) {
		dir := t.TempDir()
		require.NoError(t, os.WriteFile(filepath.Join(dir, tempPrefix+"left-by-a-crash"), []byte("x"), 0o600))
		require.NoError(t, os.WriteFile(filepath.Join(dir, "not-ours"), []byte("x"), 0o600))
		newTestRunner(t, Config{TempDir: dir})
		_, err := os.Stat(filepath.Join(dir, tempPrefix+"left-by-a-crash"))
		assert.ErrorIs(t, err, os.ErrNotExist)
		_, err = os.Stat(filepath.Join(dir, "not-ours"))
		assert.NoError(t, err)
	})

	t.Run("the child reads the file from disk, not from the parent's memory", func(t *testing.T) {
		r := newTestRunner(t, Config{})
		var seen string
		res, err := r.Extract(context.Background(), textextract.FormatPlain, func(_ context.Context, dst io.Writer) error {
			f, ok := dst.(*os.File)
			require.True(t, ok, "the fetch writes to a file")
			seen = f.Name()
			_, err := io.WriteString(dst, "on disk")
			return err
		})
		require.NoError(t, err)
		assert.Equal(t, "on disk", res.Text)
		assert.Equal(t, r.cfg.TempDir, filepath.Dir(seen))
		assertNoTempFiles(t, r)
	})

	t.Run("a parse that never finishes is killed at the budget and its slot comes back", func(t *testing.T) {
		// The budget leaves room for a race-detector child to start.
		r := newTestRunner(t, Config{Concurrency: 1, Budget: 3 * time.Second, SlotWait: 50 * time.Millisecond})

		start := time.Now()
		_, err := r.Extract(context.Background(), formatSpin, bytesOf([]byte("x")))
		elapsed := time.Since(start)
		assert.ErrorIs(t, err, ErrFailed)
		assert.GreaterOrEqual(t, elapsed, 3*time.Second, "it ran until the budget")
		assert.Less(t, elapsed, 5*time.Second, "the request answers soon after the budget")

		// With one slot and a 50 ms slot wait, a second extraction succeeds only if
		// the killed one gave its slot back.
		res, err := r.Extract(context.Background(), textextract.FormatPlain, bytesOf([]byte("next")))
		require.NoError(t, err)
		assert.Equal(t, "next", res.Text)
	})

	t.Run("a decompression bomb dies at the child's memory limit, the parent stays bounded", func(t *testing.T) {
		if runtime.GOOS != "linux" {
			t.Skip("the hard memory limit is Linux's (where the service runs)")
		}
		if raceEnabled {
			t.Skip("a race-detector binary runs the child without the hard limit; CI's go test ./... runs this without -race")
		}
		bomb := textextracttest.FlateBombPDF(256 << 20) // 256 MiB of content from a file of a few hundred KiB
		require.Less(t, len(bomb), 1<<20)
		r := newTestRunner(t, Config{Concurrency: 1, Budget: 20 * time.Second, MemoryLimitBytes: 96 << 20, SlotWait: 50 * time.Millisecond})

		var before runtime.MemStats
		runtime.GC()
		runtime.ReadMemStats(&before)

		start := time.Now()
		_, err := r.Extract(context.Background(), textextract.FormatPDF, bytesOf(bomb))
		assert.ErrorIs(t, err, ErrFailed, "the child does not survive expanding 256 MiB under a 96 MiB limit")
		assert.Less(t, time.Since(start), 20*time.Second, "it dies at the memory limit, before the budget")

		var after runtime.MemStats
		runtime.ReadMemStats(&after)
		assert.Less(t, int64(after.HeapAlloc)-int64(before.HeapAlloc), int64(32<<20), "the expansion happened in the child, not here")

		// The same limit leaves an ordinary file readable, so the bomb died of its
		// expansion, not of the limit itself; and the slot came back.
		res, err := r.Extract(context.Background(), textextract.FormatPDF, bytesOf(textextracttest.PDF("Ordinary page")))
		require.NoError(t, err)
		assert.Contains(t, res.Text, "Ordinary page")
	})

	t.Run("with every slot taken, a request answers busy after the slot wait", func(t *testing.T) {
		r := newTestRunner(t, Config{Concurrency: 1, Budget: 2 * time.Second, SlotWait: 100 * time.Millisecond})
		done := make(chan struct{})
		go func() {
			defer close(done)
			_, _ = r.Extract(context.Background(), formatSpin, bytesOf([]byte("x")))
		}()
		require.Eventually(t, func() bool { return len(r.slots) == 1 }, time.Second, 5*time.Millisecond)

		start := time.Now()
		_, err := r.Extract(context.Background(), textextract.FormatPlain, bytesOf([]byte("y")))
		assert.ErrorIs(t, err, ErrBusy)
		assert.Less(t, time.Since(start), time.Second)
		<-done
	})

	t.Run("cancelling the request kills the child", func(t *testing.T) {
		r := newTestRunner(t, Config{Concurrency: 1, Budget: time.Minute})
		ctx, cancel := context.WithTimeout(context.Background(), 300*time.Millisecond)
		defer cancel()
		start := time.Now()
		_, err := r.Extract(ctx, formatSpin, bytesOf([]byte("x")))
		assert.ErrorIs(t, err, ErrFailed)
		assert.Less(t, time.Since(start), 3*time.Second)
		assert.Equal(t, 0, len(r.slots))
	})
}

func TestRunner_ExtractFetchesUnderTheSlot(t *testing.T) {
	t.Run("the fetch runs while the slot is held, and its error is returned", func(t *testing.T) {
		r := newTestRunner(t, Config{Concurrency: 1})
		boom := errors.New("fetch failed")
		_, err := r.Extract(context.Background(), textextract.FormatPlain, func(context.Context, io.Writer) error {
			assert.Equal(t, 1, len(r.slots), "the slot is taken before the file is fetched")
			return boom
		})
		assert.ErrorIs(t, err, boom)
		assert.Equal(t, 0, len(r.slots))
		assertNoTempFiles(t, r)
	})
}

func TestRunChild_OwnFailuresAvoidTheRuntimeStatus(t *testing.T) {
	assert.Equal(t, exitBadRequest, RunChild(nil, io.Discard, textextract.Extract))
	assert.Equal(t, exitBadRequest, RunChild([]string{"not json"}, io.Discard, textextract.Extract))
	assert.Equal(t, exitIO, RunChild([]string{`{"file":"/nonexistent/file","format":"text/plain"}`}, io.Discard, textextract.Extract))
}

func TestIsChild(t *testing.T) {
	assert.True(t, IsChild([]string{"/cmd/meeting-api", ChildArg, "{}"}))
	assert.False(t, IsChild([]string{"/cmd/meeting-api"}))
	assert.False(t, IsChild([]string{"/cmd/meeting-api", "-p", "8080"}))
}
