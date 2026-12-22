//go:build linux

package bench

import (
	"encoding/json"
	"fmt"
	"os"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
)

type result struct {
	Name       string  `json:"name"`
	Iterations int     `json:"iterations"`
	Units      int     `json:"units_per_iteration"`
	Unit       string  `json:"unit"`
	Step       string  `json:"latency_step"`
	Rate       float64 `json:"units_per_second"`
	P50        int64   `json:"p50_ns"`
	P95        int64   `json:"p95_ns"`
	P99        int64   `json:"p99_ns"`
	Bytes      float64 `json:"heap_bytes_per_unit"`
	Allocs     float64 `json:"allocs_per_unit"`
	Peak       uint64  `json:"sampled_peak_rss_bytes"`
	Start      uint64  `json:"heap_before_gc_settled_bytes"`
	End        uint64  `json:"heap_after_gc_settled_bytes"`
}

var results []result
var full = os.Getenv("GELT_BENCH_FULL") == "1"

func TestMain(m *testing.M) {
	code := m.Run()
	if code == 0 && len(results) > 0 {
		summary := struct {
			Schema  int      `json:"schema"`
			Full    bool     `json:"full"`
			Go      string   `json:"go"`
			CPUs    int      `json:"gomaxprocs"`
			Results []result `json:"results"`
		}{1, full, runtime.Version(), runtime.GOMAXPROCS(0), results}
		raw, err := json.MarshalIndent(summary, "", "  ")
		if err == nil {
			err = os.WriteFile("latest.json", append(raw, '\n'), 0600)
		}
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			code = 1
		}
	}
	os.Exit(code)
}

func rss() uint64 {
	data, err := os.ReadFile("/proc/self/statm")
	fields := strings.Fields(string(data))
	if err != nil || len(fields) < 2 {
		return 0
	}
	pages, err := strconv.ParseUint(fields[1], 10, 64)
	if err != nil {
		return 0
	}
	return pages * uint64(os.Getpagesize()) // #nosec G115 -- Linux page size is positive.
}

type samples struct {
	times []int64
	n     int
}

func (s *samples) record(start time.Time) {
	ns := time.Since(start).Nanoseconds()
	if s.n < len(s.times) {
		s.times[s.n] = ns
	} else {
		s.times = append(s.times, ns)
	}
	s.n = (s.n + 1) % 4096
}

func measure(b *testing.B, units int, unit, step string, workers int, run func([]samples)) {
	b.Helper()
	measureWarm(b, units, unit, step, workers, run, run)
}

func measureWarm(b *testing.B, units int, unit, step string, workers int, warmup, run func([]samples)) {
	b.Helper()
	traces := make([]samples, workers)
	warmup(traces) // one untimed warmup, retaining only sample buffers
	for i := range traces {
		traces[i] = samples{times: traces[i].times[:0]}
	}
	stop := make(chan struct{})
	peak := make(chan uint64, 1)
	go func(stop <-chan struct{}) {
		ticker := time.NewTicker(20 * time.Millisecond)
		defer ticker.Stop()
		high := rss()
		for {
			select {
			case <-ticker.C:
				high = max(high, rss())
			case <-stop:
				peak <- max(high, rss())
				return
			}
		}
	}(stop)
	defer func() {
		if stop != nil {
			close(stop)
		}
	}()
	var before, after runtime.MemStats
	runtime.GC()
	runtime.ReadMemStats(&before)
	for b.Loop() {
		run(traces)
	}
	runtime.ReadMemStats(&after)
	// Stop sampling before collecting the final live heap.
	close(stop)
	stop = nil
	runtime.GC()
	var settled runtime.MemStats
	runtime.ReadMemStats(&settled)
	var times []int64
	for _, s := range traces {
		times = append(times, s.times...)
	}
	slices.Sort(times)
	percentile := func(p int) int64 { return times[(len(times)*p-1)/100] }
	total := float64(units) * float64(b.N)
	rate := total / b.Elapsed().Seconds()
	b.ReportMetric(rate, unit+"/s")
	b.ReportMetric(float64(percentile(99)), "p99-ns")
	results = append(results, result{b.Name(), b.N, units, unit, step, rate, percentile(50), percentile(95), percentile(99),
		float64(after.TotalAlloc-before.TotalAlloc) / total, float64(after.Mallocs-before.Mallocs) / total, <-peak, before.HeapAlloc, settled.HeapAlloc})
}
