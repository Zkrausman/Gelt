//go:build legacy_batches

package main

import (
	"encoding/json"
	"fmt"
	"os"
	"strings"

	"gelt/internal/barbell500"
)

const sizingFlag = "-crypto-sizing-screen"

// Keep malformed selectors out of the positional packet reader too.
func sizingRequested(args []string) bool {
	for _, arg := range args {
		key, _, _ := strings.Cut(arg, "=")
		if key == sizingFlag || key == "-"+sizingFlag {
			return true
		}
	}
	return false
}

func cryptoSizing(args []string) int {
	md := len(args) == 8 && args[7] == "-markdown"
	if md {
		args = args[:7]
	}
	if len(args) != 7 || args[0] != sizingFlag {
		return 2
	}
	var macro, cb, ap string
	flags := map[string]*string{"-etf-tape": &macro, "-coinbase-crypto-tape": &cb, "-alpaca-crypto-tape": &ap}
	for i := 1; i < len(args); i += 2 {
		dst := flags[args[i]]
		if dst == nil || *dst != "" || args[i+1] == "" {
			return 2
		}
		*dst = args[i+1]
	}
	report, err := barbell500.CryptoSizingScreen(macro, cb, ap)
	if err != nil {
		fmt.Fprintln(os.Stderr, "crypto sizing refused Train+Val inputs or replay")
		return 2
	}
	if md {
		_, err = fmt.Fprint(os.Stdout, sizingMarkdown(report))
	} else {
		err = json.NewEncoder(os.Stdout).Encode(report)
	}
	if err != nil {
		return 2
	}
	return 0
}

func sizingMarkdown(report barbell500.CryptoSizingReport) string {
	var b, table strings.Builder
	b.WriteString("# Batch 44 · Crypto volatility sizing and ETH relative strength\n\n")
	fmt.Fprintf(&b, "**%s · %s · tier3_locked: %t**\n\n", report.Status, report.Route, report.Locked)
	if report.Synthetic {
		b.WriteString("Synthetic fixtures only.\n\n")
	}
	fmt.Fprintf(&b, "Train+Val, %s through %s UTC. Four preregistered rules per venue and fee tier. "+
		"Each account starts with $500, including $50 in reserve. The ETF plan stays fixed. "+
		"Base costs per side are 5 bp for ETFs and 25 bp for crypto.\n\n", report.First, report.Last)
	table.WriteString("| Venue | Cost | Rule | Net % | Δ net pp | Max DD % | Δ DD pp | ETF fees $ | Crypto fees $ | Δ crypto fees $ | Exits | High days | Trims / adds | Blocked trims / adds | ETH vetoes | Breakers |\n")
	table.WriteString("|---|---:|---|---:|---:|---:|---:|---:|---:|---:|---:|---:|---:|---:|---:|---:|\n")
	var wins [4]int
	var trips int
	for i, row := range report.Rows {
		m := row.Metrics
		if row.Improved {
			wins[i%4]++
		}
		trips += row.Trips
		fmt.Fprintf(&table, "| %s | %d× | %s | %s | %s | %s | %s | %s | %s | %s | %d | %d | %d / %d | %d / %d | %d | %d |\n",
			row.Venue, row.Stress, row.ID, m["net_pct"], m["delta_net_pp"], m["max_dd_pct"], m["delta_dd_pp"],
			m["etf_fees_usd"], m["crypto_fees_usd"], m["delta_crypto_fees_usd"], row.Exits, row.High,
			row.Trims, row.Adds, row.BlockedTrims, row.BlockedAdds, row.Vetoes, row.Trips)
	}
	fmt.Fprintf(&b, "Against the matched control, both net return and maximum drawdown improved in "+
		"%d/6 comparisons for RV sizing, %d/6 for the ETH gate and %d/6 for the joint rule. "+
		"Breaker trips across all 24 accounts totaled %d. Ties are excluded.\n\n", wins[1], wins[2], wins[3], trips)
	b.WriteString("Positive net deltas and negative drawdown deltas favor the alternative. " +
		"High days count continuing positions above 80% annualized RV in the sizing rules. " +
		"Trims target $150 gross. Restorations toward $225 retain the $150 minimum buy. " +
		"The relative gate vetoes a new ETH winner unless ETH/BTC rose over 20 completed days.\n\n")
	b.WriteString(table.String())
	b.WriteString("\nThe venues share the ETF history and fee tiers repeat the same dates. " +
		"These descriptive comparisons confer no selection or qualification. " +
		"See the [frozen protocol](../specs/FLEET-826.md) and [exact receipt](batch44-crypto-sizing.json).\n")
	return b.String()
}
