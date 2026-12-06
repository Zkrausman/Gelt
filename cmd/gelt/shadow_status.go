package main

import (
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"strings"

	"gelt/pkg/shadow"
)

func runShadowStatus(args []string, stdout, stderr io.Writer) int {
	if len(args) != 0 {
		fmt.Fprintln(stderr, "Usage: gelt shadow-status")
		return 1
	}
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		fmt.Fprintln(stderr, "shadow-status: home directory unavailable")
		return 1
	}
	return writeShadowStatus(shadow.NewStore(filepath.Join(home, ".gelt", "journals", "shadow_journal.json"), ""), stdout, stderr)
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
