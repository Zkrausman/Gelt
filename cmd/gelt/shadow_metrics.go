package main

import (
	"errors"
	"fmt"
	"io"
	"math"
	"path/filepath"
	"strings"

	"gelt/pkg/shadow"
)

const shadowMetricsMaxBytes = 8 * 1024 * 1024

const shadowMetricsHelp = "Usage: gelt shadow-metrics JOURNAL.json\n" +
	"Read an explicitly supplied local shadow journal (up to 8 MiB and 4096 rows, regular file on Linux).\n" +
	"Reports recorded simulated slippage where supported; unavailable metrics are N/A.\n" +
	"A matching .observations.json sidecar is counted separately from trade metrics.\n" +
	"No provider, account, execution, promotion or full marked-equity claim.\n"

func runShadowMetrics(args []string, stdout, stderr io.Writer) int {
	fail := func(code string) int {
		if stderr != nil {
			_, _ = fmt.Fprintln(stderr, "shadow-metrics: "+code)
		}
		return 1
	}
	if len(args) != 1 {
		return fail("invalid_arguments")
	}
	if stdout == nil {
		return fail("output_error")
	}
	// Reuse the offline Linux descriptor admission, avoiding FIFO blocking or
	// a separate path check. The file is only ever opened for reading.
	f, err := openOfflineCSV(args[0])
	if err != nil {
		return fail("input_file")
	}
	data, readErr := io.ReadAll(io.LimitReader(f, shadowMetricsMaxBytes+1))
	closeErr := f.Close()
	if readErr != nil || closeErr != nil {
		return fail("input_file")
	}
	if len(data) > shadowMetricsMaxBytes {
		return fail("resource_limit")
	}
	entries, err := shadow.ReplayRecordedStatus(data)
	if errors.Is(err, shadow.ErrRecordedReplayLimit) {
		return fail("resource_limit")
	}
	if err != nil {
		return fail("invalid_journal")
	}
	tradeJournalPath, err := filepath.Abs(args[0])
	if err != nil {
		return fail("input_file")
	}
	observations, err := shadow.NewStore(tradeJournalPath, "").LoadShadowObservations()
	if err != nil {
		return fail("invalid_observation_journal")
	}
	observationSummary := shadow.SummarizeShadowObservations(observations)
	var out strings.Builder
	fmt.Fprintln(&out, "RETROSPECTIVE SHADOW JOURNAL (RECORDED SIMULATION ONLY; NOT LIVE)")
	fmt.Fprintln(&out, "Supplied rows; origin, benchmark completeness and account attribution unverified.")
	fmt.Fprintf(&out, "Recorded entries: %d\n", len(entries))
	fmt.Fprintf(&out, "Supplied analytical observations (not trade metrics): %d (risk within_limits=%d limit_exceeded=%d unavailable=%d; circuit clear=%d halted=%d unavailable=%d)\n",
		observationSummary.Count, observationSummary.RiskWithinLimitsCount, observationSummary.RiskLimitExceededCount,
		observationSummary.RiskUnavailableCount, observationSummary.CircuitBreakerClearCount,
		observationSummary.CircuitBreakerHaltedCount, observationSummary.CircuitBreakerUnavailableCount)
	known := 0
	var sum float64
	for _, entry := range entries {
		value := "N/A"
		if entry.RecordedSlippageUSD != nil {
			known++
			sum += *entry.RecordedSlippageUSD
			value = fmt.Sprintf("%g", *entry.RecordedSlippageUSD)
		}
		fmt.Fprintf(&out, "  id=%q status=%s recorded_simulated_slippage_usd=%s\n", entry.ID, entry.Status, value)
	}
	total := "N/A"
	if known > 0 && known == len(entries) && !math.IsInf(sum, 0) && !math.IsNaN(sum) {
		total = fmt.Sprintf("%g", sum)
	}
	fmt.Fprintf(&out, "Recorded simulated slippage row sum (USD): %s (%d/%d supported)\n", total, known, len(entries))
	fmt.Fprintln(&out, "Observed marked-equity drawdown: N/A (no compatible marked equity and cashflow series in journal)")
	fmt.Fprintln(&out, "Observed buying-power reduction: N/A (no comparable account capacity snapshots in journal)")
	fmt.Fprintln(&out, "Row sum is not account slippage, fees, package attribution, or a performance measure.")
	if n, err := io.WriteString(stdout, out.String()); err != nil || n != out.Len() {
		return fail("output_error")
	}
	return 0
}
