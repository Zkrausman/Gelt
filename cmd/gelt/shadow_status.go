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
		fmt.Fprintln(stderr, "Usage: gelt shadow-status [--json]")
		return 1
	}
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		fmt.Fprintln(stderr, "shadow-status: home directory unavailable")
		return 1
	}
	store := shadow.NewStore(filepath.Join(home, ".gelt", "journals", "shadow_journal.json"), "")
	if jsonOutput {
		return writeShadowStatusJSON(store, stdout, stderr)
	}
	return writeShadowStatus(store, stdout, stderr)
}

type shadowStatusJSON struct {
	DataBasis             string   `json:"data_basis"`
	EntryCount            int      `json:"entry_count"`
	OpenCount             int      `json:"open_count"`
	ClosedCount           int      `json:"closed_count"`
	OpenSimulatedPnLUSD   *float64 `json:"open_simulated_pnl_usd"`
	OpenPnLKnownCount     int      `json:"open_pnl_known_count"`
	ClosedSimulatedPnLUSD *float64 `json:"closed_simulated_pnl_usd"`
	ClosedPnLKnownCount   int      `json:"closed_pnl_known_count"`
}

func writeShadowStatusJSON(store *shadow.Store, stdout, stderr io.Writer) int {
	fail := func() int {
		fmt.Fprintln(stderr, "shadow-status: journal replay unavailable")
		return 1
	}
	if stdout == nil {
		fmt.Fprintln(stderr, "shadow-status: output unavailable")
		return 1
	}
	entries, err := store.LoadRecordedStatus()
	if err != nil {
		return fail()
	}
	if len(entries) > shadow.RecordedReplayMaxEntries {
		return fail()
	}
	var summary shadowStatusJSON
	summary.DataBasis = "recorded_simulation_only"
	summary.EntryCount = len(entries)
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
		fmt.Fprintln(stderr, "shadow-status: output unavailable")
		return 1
	}
	return 0
}

func writeShadowStatus(store *shadow.Store, stdout, stderr io.Writer) int {
	entries, err := store.LoadRecordedStatus()
	if err != nil {
		fmt.Fprintln(stderr, "shadow-status: journal replay unavailable")
		return 1
	}
	var out strings.Builder
	var open, closed, openKnown, closedKnown int
	var openPnL, closedPnL float64
	fmt.Fprintln(&out, "GELT SHADOW STATUS (RECORDED SIMULATION ONLY; NOT LIVE)")
	fmt.Fprintln(&out, "Journal rows only; no market refresh, account or capital-integrity assertion.")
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
		fmt.Fprintln(stderr, "shadow-status: output unavailable")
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
