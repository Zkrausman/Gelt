package main

import (
	"encoding/json"
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"strings"

	"gelt/pkg/shadow"
)

func runShadowStatus(args []string, stdout, stderr io.Writer) int {
	jsonOutput := len(args) == 1 && args[0] == "--json"
	if len(args) != 0 && !jsonOutput {
		writeDiagnostic(stderr, "Usage: gelt shadow-status [--json]\n")
		return 1
	}
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		writeDiagnostic(stderr, "shadow-status: home directory unavailable\n")
		return 1
	}
	store := shadow.NewStore(filepath.Join(home, ".gelt", "journals", "shadow_journal.json"), "")
	if jsonOutput {
		return writeShadowStatusJSON(store, stdout, stderr)
	}
	return writeShadowStatus(store, stdout, stderr)
}

type shadowStatusJSON struct {
	DataBasis                             string   `json:"data_basis"`
	EntryCount                            int      `json:"entry_count"`
	OpenCount                             int      `json:"open_count"`
	ClosedCount                           int      `json:"closed_count"`
	OpenSimulatedPnLUSD                   *float64 `json:"open_simulated_pnl_usd"`
	OpenPnLKnownCount                     int      `json:"open_pnl_known_count"`
	ClosedSimulatedPnLUSD                 *float64 `json:"closed_simulated_pnl_usd"`
	ClosedPnLKnownCount                   int      `json:"closed_pnl_known_count"`
	AnalyticalObservations                int      `json:"analytical_observation_count"`
	RiskWithinLimitsObservations          int      `json:"supplied_risk_within_limits_count"`
	RiskLimitExceededObservations         int      `json:"supplied_risk_limit_exceeded_count"`
	RiskUnavailableObservations           int      `json:"supplied_risk_unavailable_count"`
	CircuitBreakerClearObservations       int      `json:"supplied_circuit_breaker_clear_count"`
	CircuitBreakerHaltedObservations      int      `json:"supplied_circuit_breaker_halted_count"`
	CircuitBreakerUnavailableObservations int      `json:"supplied_circuit_breaker_unavailable_count"`
}

func writeShadowStatusJSON(store *shadow.Store, stdout, stderr io.Writer) int {
	fail := func() int {
		writeDiagnostic(stderr, "shadow-status: journal replay unavailable\n")
		return 1
	}
	if stdout == nil {
		writeDiagnostic(stderr, "shadow-status: output unavailable\n")
		return 1
	}
	entries, err := store.LoadRecordedStatusForReport()
	if err != nil {
		return fail()
	}
	observations, err := store.LoadShadowObservations()
	if err != nil {
		return fail()
	}
	observationSummary := shadow.SummarizeShadowObservations(observations)
	var summary shadowStatusJSON
	summary.DataBasis = "recorded_simulation_only"
	summary.EntryCount = len(entries)
	summary.AnalyticalObservations = observationSummary.Count
	summary.RiskWithinLimitsObservations = observationSummary.RiskWithinLimitsCount
	summary.RiskLimitExceededObservations = observationSummary.RiskLimitExceededCount
	summary.RiskUnavailableObservations = observationSummary.RiskUnavailableCount
	summary.CircuitBreakerClearObservations = observationSummary.CircuitBreakerClearCount
	summary.CircuitBreakerHaltedObservations = observationSummary.CircuitBreakerHaltedCount
	summary.CircuitBreakerUnavailableObservations = observationSummary.CircuitBreakerUnavailableCount
	var openPnL, closedPnL float64
	for _, entry := range entries {
		if entry.Status == "OPEN" {
			summary.OpenCount++
			if entry.RecordedPnLUSD != nil {
				summary.OpenPnLKnownCount++
				openPnL += *entry.RecordedPnLUSD
			}
		} else {
			summary.ClosedCount++
			if entry.RecordedPnLUSD != nil {
				summary.ClosedPnLKnownCount++
				closedPnL += *entry.RecordedPnLUSD
			}
		}
	}
	if summary.OpenCount > 0 && summary.OpenPnLKnownCount == summary.OpenCount && !math.IsInf(openPnL, 0) && !math.IsNaN(openPnL) {
		summary.OpenSimulatedPnLUSD = &openPnL
	}
	if summary.ClosedCount > 0 && summary.ClosedPnLKnownCount == summary.ClosedCount && !math.IsInf(closedPnL, 0) && !math.IsNaN(closedPnL) {
		summary.ClosedSimulatedPnLUSD = &closedPnL
	}
	body, err := json.Marshal(summary)
	if err != nil {
		return fail()
	}
	body = append(body, '\n')
	if n, err := stdout.Write(body); err != nil || n != len(body) {
		writeDiagnostic(stderr, "shadow-status: output unavailable\n")
		return 1
	}
	return 0
}

func writeShadowStatus(store *shadow.Store, stdout, stderr io.Writer) int {
	entries, err := store.LoadRecordedStatus()
	if err != nil {
		writeDiagnostic(stderr, "shadow-status: journal replay unavailable\n")
		return 1
	}
	observations, err := store.LoadShadowObservations()
	if err != nil {
		writeDiagnostic(stderr, "shadow-status: journal replay unavailable\n")
		return 1
	}
	observationSummary := shadow.SummarizeShadowObservations(observations)
	var out strings.Builder
	var open, closed, openKnown, closedKnown int
	var openPnL, closedPnL float64
	fmt.Fprintln(&out, "GELT SHADOW STATUS (RECORDED SIMULATION ONLY; NOT LIVE)")
	fmt.Fprintln(&out, "Journal rows only; no market refresh, account or capital-integrity assertion.")
	fmt.Fprintf(&out, "Supplied analytical observations (not trades): %d (risk within_limits=%d limit_exceeded=%d unavailable=%d; circuit clear=%d halted=%d unavailable=%d)\n",
		observationSummary.Count, observationSummary.RiskWithinLimitsCount, observationSummary.RiskLimitExceededCount,
		observationSummary.RiskUnavailableCount, observationSummary.CircuitBreakerClearCount,
		observationSummary.CircuitBreakerHaltedCount, observationSummary.CircuitBreakerUnavailableCount)
	for _, e := range entries {
		if e.Status == "OPEN" {
			open++
			fmt.Fprintf(&out, "  OPEN id=%q plan=%q symbol=%q simulated_pnl_usd=%s\n", e.ID, e.PlanName, e.Symbol, formatRecordedPnL(e.RecordedPnLUSD))
			if e.RecordedPnLUSD != nil {
				openKnown++
				openPnL += *e.RecordedPnLUSD
			}
		} else {
			closed++
			if e.RecordedPnLUSD != nil {
				closedKnown++
				closedPnL += *e.RecordedPnLUSD
			}
		}
	}
	fmt.Fprintf(&out, "Recorded entries: %d (open=%d closed=%d)\n", len(entries), open, closed)
	fmt.Fprintf(&out, "Recorded open simulated P&L (USD): %s (%d/%d known)\n", formatRecordedTotal(openPnL, openKnown, open), openKnown, open)
	fmt.Fprintf(&out, "Recorded closed simulated P&L (USD): %s (%d/%d known)\n", formatRecordedTotal(closedPnL, closedKnown, closed), closedKnown, closed)
	if n, err := io.WriteString(stdout, out.String()); err != nil || n != out.Len() {
		writeDiagnostic(stderr, "shadow-status: output unavailable\n")
		return 1
	}
	return 0
}

func formatRecordedPnL(pnl *float64) string {
	if pnl == nil || math.IsNaN(*pnl) || math.IsInf(*pnl, 0) {
		return "unknown"
	}
	return fmt.Sprintf("%g", *pnl)
}

func formatRecordedTotal(total float64, known, count int) string {
	if known == 0 || known != count {
		return "unknown"
	}
	return formatRecordedPnL(&total)
}
