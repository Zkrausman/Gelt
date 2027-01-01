package main

import (
	"encoding/json"
	"fmt"
	"io"
	"strings"

	"gelt/internal/barbell500"
	"gelt/internal/money"
)

const sweepFlag = "-usd-sweep-carry-screen"

func sweepCarry(args []string, w io.Writer) int {
	if len(args) == 0 || args[0] != sweepFlag {
		return 2
	}
	var etf, cb, ap string
	paths := map[string]*string{"-etf-tape": &etf, "-coinbase-crypto-tape": &cb, "-alpaca-crypto-tape": &ap}
	markdown := false
	for i := 1; i < len(args); i++ {
		if args[i] == "-markdown" && !markdown {
			markdown = true
			continue
		}
		dst := paths[args[i]]
		i++
		if dst == nil || *dst != "" || i >= len(args) || args[i] == "" || strings.HasPrefix(args[i], "-") {
			return 2
		}
		*dst = args[i]
	}
	if etf == "" || cb == "" || ap == "" {
		return 2
	}
	r, err := barbell500.SweepCarryScreen(etf, cb, ap)
	if err != nil {
		return 2
	}
	if markdown {
		err = writeSweepMarkdown(w, r)
	} else {
		err = json.NewEncoder(w).Encode(r)
	}
	if err != nil {
		return 2
	}
	return 0
}

func writeSweepMarkdown(w io.Writer, r barbell500.SweepReport) error {
	var b strings.Builder
	b.WriteString("# Batch 53 · Native USD sweep on Batch 51 idle cash\n\n")
	fmt.Fprintf(&b, "**%s · %s** · tier3_locked: %t · holdout_materialized: %t · synthetic: %t\n\n", r.Status, r.Route, r.Locked, r.Holdout, r.Synthetic)
	fmt.Fprintf(&b, "%s. These are hypothetical rates. No sweep trades, switching fees or exit delay. The underlying $500 account keeps its original trades, breaker and 5 bp ETF and 25 bp crypto side costs multiplied by the indicated tier.\n\n", r.Convention)
	b.WriteString("Calendar 2022 has no coin replay. Each venue restarts on 2023-03-05 and ends on 2025-09-10 UTC. Net and drawdown include unposted interest. Settled net excludes it. Δ measures percentage points above matched 0% cash. Posted credits stay outside strategy budgets.\n\n")
	fmt.Fprintf(&b, "%s See the [protocol](../specs/FLEET-929.md) and [receipt](batch53-usd-sweep-carry.json).\n\n", r.DSR)
	b.WriteString("| Window | Cost | APY % | Net % | Δ net pp | Settled net % | Posted $ | Unposted $ | DD % | Calmar | Breakers |\n|---|---:|---:|---:|---:|---:|---:|---:|---:|---:|---:|\n")
	short := func(s string) string { return money.MustParse(s).Fixed(6) }
	for _, row := range r.Rows {
		label := row.Venue
		if label == "etf_only" {
			label = "2022"
		}
		calmar := "—"
		if row.Calmar != nil {
			calmar = short(*row.Calmar)
		}
		fmt.Fprintf(&b, "| %s | %d× | %s | %s | %s | %s | %s | %s | %s | %s | %d |\n",
			label, row.Stress, row.APY, short(row.Net), short(row.Delta), short(row.SettledNet),
			short(row.Posted), short(row.Pending), short(row.DD), calmar, row.Breaker)
	}
	_, err := io.WriteString(w, b.String())
	return err
}
