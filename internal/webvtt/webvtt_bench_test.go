// Copyright The Linux Foundation and each contributor to LFX.
// SPDX-License-Identifier: MIT

package webvtt

import (
	"bytes"
	"fmt"
	"io"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// capBytes is the byte cap of one TRANSCRIPT file (constants.PastMeetingTranscriptMaxBytes).
const capBytes = 5 << 20

// transcriptAtCap builds a WebVTT transcript of size bytes, shaped like a
// meeting's: short cues, a few speakers taking turns of three cues.
func transcriptAtCap(size int) []byte {
	var b strings.Builder
	b.Grow(size + 200)
	b.WriteString("WEBVTT\n\n")
	for i := 0; b.Len() < size; i++ {
		fmt.Fprintf(&b, "%d\n%02d:%02d:%02d.000 --> %02d:%02d:%02d.500\nTest User %d: and that is what we said about item %d of the agenda today\n\n",
			i+1, i/3600, i/60%60, i%60, i/3600, i/60%60, i%60, i/3%4, i)
	}
	return []byte(b.String()[:size])
}

// BenchmarkParseAtCap measures what one TRANSCRIPT file at the byte cap costs
// the transcript route, for the line-by-line parser the route uses (ReadTurns,
// reading the body as it arrives) and, for comparison, the whole-body parser it
// replaced (webvtt_reference_test.go, which held the body, its string copy and
// its blocks at once). B/op is what parsing allocates, retained-MiB/op is what
// the turns keep alive until the page is built, and peak-live-MiB/op is the most
// that reading and parsing the body hold live at once, sampled by forcing
// collections while it runs. The route's bound on fetches at once
// (constants.TextFetchMaxConcurrent) and the memory counted per fetch place
// (constants.TextFetchServiceBytes) are sized from the line-by-line figures. Run
// it with: go test -run '^$' -bench ParseAtCap ./internal/webvtt/
func BenchmarkParseAtCap(b *testing.B) {
	data := transcriptAtCap(capBytes)
	// The body the provider sends: one byte past the cap, as the fetcher reads it.
	body := append(append([]byte{}, data...), '\n')
	parsers := []struct {
		name  string
		parse func() []Turn
	}{
		{"line-by-line", func() []Turn {
			r := &capReader{r: bytes.NewReader(body), left: capBytes}
			turns, err := ReadTurns(r, r.truncated, 40000)
			if err != nil {
				b.Fatal(err)
			}
			return turns
		}},
		{"whole-body", func() []Turn {
			read, _ := io.ReadAll(io.LimitReader(bytes.NewReader(body), capBytes+1))
			cues, err := refParse(read[:min(len(read), capBytes)], len(read) > capBytes)
			if err != nil {
				b.Fatal(err)
			}
			return refTurns(cues, 40000)
		}},
	}
	for _, p := range parsers {
		b.Run(p.name, func(b *testing.B) {
			b.ReportAllocs()
			b.SetBytes(int64(len(data)))
			for b.Loop() {
				benchTurns = p.parse()
			}
			b.StopTimer()
			benchTurns = nil

			var before, after runtime.MemStats
			runtime.GC()
			runtime.ReadMemStats(&before)
			turns := p.parse()
			runtime.GC()
			runtime.ReadMemStats(&after)
			b.ReportMetric(float64(int64(after.HeapAlloc)-int64(before.HeapAlloc))/(1<<20), "retained-MiB/op")
			runtime.KeepAlive(turns)
			turns = nil

			b.ReportMetric(float64(peakLive(func() { benchTurns = p.parse() }))/(1<<20), "peak-live-MiB/op")
			benchTurns = nil
			runtime.KeepAlive(turns)
		})
	}
	// body stays alive through every reading, so it is never counted.
	runtime.KeepAlive(body)
}

// capReader gives at most left bytes of r, as the fetcher cuts a body at its cap,
// and reports once it is exhausted whether r had more.
type capReader struct {
	r    io.Reader
	left int64
	more bool
}

func (c *capReader) Read(p []byte) (int, error) {
	if c.left <= 0 {
		var one [1]byte
		n, _ := c.r.Read(one[:])
		c.more = c.more || n > 0
		return 0, io.EOF
	}
	if int64(len(p)) > c.left {
		p = p[:c.left]
	}
	n, err := c.r.Read(p)
	c.left -= int64(n)
	return n, err
}

func (c *capReader) truncated() bool { return c.more }

// peakLive runs work and returns the most heap it held live above what was live
// before it started, sampled by forcing a collection about every millisecond.
func peakLive(work func()) int64 {
	var base runtime.MemStats
	runtime.GC()
	runtime.ReadMemStats(&base)
	var peak atomic.Int64
	stop, stopped := make(chan struct{}), make(chan struct{})
	go func() {
		defer close(stopped)
		for {
			var m runtime.MemStats
			runtime.GC()
			runtime.ReadMemStats(&m)
			if live := int64(m.HeapAlloc) - int64(base.HeapAlloc); live > peak.Load() {
				peak.Store(live)
			}
			select {
			case <-stop:
				return
			case <-time.After(time.Millisecond):
			}
		}
	}()
	for range 3 {
		work()
	}
	close(stop)
	<-stopped
	return peak.Load()
}

// benchTurns keeps the benchmark loop's result, so the work is not optimised away.
var benchTurns []Turn

// TestTranscriptAtCap pins that the benchmark's fixture is a transcript at the
// cap that parses into turns, so the figure it reports is for the real case.
func TestTranscriptAtCap(t *testing.T) {
	data := transcriptAtCap(capBytes)
	if len(data) != capBytes {
		t.Fatalf("fixture is %d bytes, want %d", len(data), capBytes)
	}
	cues, err := Parse(data, true)
	if err != nil {
		t.Fatal(err)
	}
	if turns := Turns(cues, 40000); len(cues) < 40000 || len(turns) < len(cues)/4 {
		t.Fatalf("fixture parsed into %d cues and %d turns", len(cues), len(turns))
	}
}
