package main

import (
	"encoding/json"
	"fmt"
	"io"
	"strings"

	"gelt/internal/barbell500"
	"gelt/internal/money"
)

const tbillFlag = "-tbill-carry-screen"

func tbillRequested(args []string) bool {
	for _, arg := range args {
		key, _, _ := strings.Cut(arg, "=")
		if key == tbillFlag || key == "-"+tbillFlag || key == "-tbill-tape" || key == "--tbill-tape" {
			return true
		}
	}
	return false
}

func tbillCarry(args []string, w io.Writer) int {
	if len(args) == 0 || args[0] != tbillFlag {
		return 2
	}
	var bills, etf, cb, ap string
	paths := map[string]*string{"-tbill-tape": &bills, "-etf-tape": &etf, "-coinbase-crypto-tape": &cb, "-alpaca-crypto-tape": &ap}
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
	if bills == "" || etf == "" || cb == "" || ap == "" {
		return 2
	}
	r, err := barbell500.TBillCarryScreen(bills, etf, cb, ap)
	if err != nil {
		return 2
	}
	if markdown {
		err = writeTBillMarkdown(w, r)
	} else {
		err = json.NewEncoder(w).Encode(r)
	}
	if err != nil {
		return 2
	}
	return 0
}

func writeTBillMarkdown(w io.Writer, r barbell500.TBillReport) error {
	var b strings.Builder
	b.WriteString("# Batch 51 · Does BIL or SGOV improve on idle cash?\n\n")
	fmt.Fprintf(&b, "**%s · %s** · tier3_locked: %t · holdout_materialized: %t · synthetic: %t\n\n", r.Status, r.Route, r.Locked, r.Holdout, r.Synthetic)
	fmt.Fprintf(&b, "The adjusted daily bill feed is %s. The %d aligned NYSE sessions include warmup. The 2022 stress uses 251 ETF opens and parks eligible idle crypto cash without simulating coins. Each Train+Val venue covers 921 days from 2023-03-05 through 2025-09-10, including 632 ETF opens. Only the ETF sleeve can park in that window.\n\n", r.Feed, r.Sessions)
	b.WriteString("Each account starts at $500 with $50 reserved. Costs multiply 5 bp per ETF side and 25 bp per crypto side. Changes use the matching cash control. Trips count completed bill positions across sleeves. Idle cash includes the reserve. Calmar is annualized and undefined at zero drawdown.\n\n")
	fmt.Fprintf(&b, "%s See the [protocol](../specs/FLEET-913.md) and [receipt](batch51-tbill-carry.json).\n\n", r.DSR)
	b.WriteString("| Window | Cost | Rule | Net % | Δ net pp | DD % | Calmar | Trips | Bill fees $ | Idle % | Breakers |\n|---|---:|---|---:|---:|---:|---:|---:|---:|---:|---:|\n")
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
		fmt.Fprintf(&b, "| %s | %d× | %s | %s | %s | %s | %s | %d | %s | %s | %d |\n", label, row.Stress, row.ID, short(row.Net), short(row.Delta), short(row.DD), calmar, row.Trips, short(row.Fees), short(row.Idle), row.Breaker)
	}
	_, err := io.WriteString(w, b.String())
	return err
}
