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
// the transcript route: B/op is what Parse and Turns allocate for it,
// retained-MiB/op is what its turns keep alive until the page is built, and
// peak-live-MiB/op is the most that reading the body (as the fetcher does) and
// parsing it hold live at once, sampled by forcing collections while it runs. The
// route's bound on fetches at once (constants.TextFetchMaxConcurrent) and what
// the startup check counts per fetch place (constants.TextFetchServiceBytes) are
// sized from these. Run it with: go test -run '^$' -bench ParseAtCap ./internal/webvtt/
func BenchmarkParseAtCap(b *testing.B) {
	data := transcriptAtCap(capBytes)
	b.ReportAllocs()
	b.SetBytes(int64(len(data)))
	for b.Loop() {
		cues, err := Parse(data, true)
		if err != nil {
			b.Fatal(err)
		}
		benchTurns = Turns(cues, 40000)
	}
	b.StopTimer()

	benchTurns = nil
	var before, after runtime.MemStats
	runtime.GC()
	runtime.ReadMemStats(&before)
	cues, _ := Parse(data, true)
	turns := Turns(cues, 40000)
	cues = nil
	runtime.GC()
	runtime.ReadMemStats(&after)
	b.ReportMetric(float64(int64(after.HeapAlloc)-int64(before.HeapAlloc))/(1<<20), "retained-MiB/op")
	// data stays alive through both readings, so only the turns are counted.
	runtime.KeepAlive(data)
	runtime.KeepAlive(turns)
	runtime.KeepAlive(cues)
	turns = nil

	b.ReportMetric(float64(peakLive(func() {
		body, _ := io.ReadAll(io.LimitReader(bytes.NewReader(data), capBytes+1))
		cues, _ := Parse(body, len(body) > capBytes)
		benchTurns = Turns(cues, 40000)
	}))/(1<<20), "peak-live-MiB/op")
	benchTurns = nil
	runtime.KeepAlive(turns)
}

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
