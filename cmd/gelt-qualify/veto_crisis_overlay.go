//go:build legacy_batches

package main

import (
	"encoding/json"
	"fmt"
	"math/big"
	"os"
	"strings"

	"gelt/internal/barbell500"
)

const vetoCrisisFlag = "-veto-crisis-overlay-screen"

// Reserve even malformed invocations before positional packet reads.
func vetoCrisisRequested(args []string) bool {
	for _, arg := range args {
		key, _, _ := strings.Cut(arg, "=")
		if key == vetoCrisisFlag || key == "-"+vetoCrisisFlag {
			return true
		}
	}
	return false
}

func vetoCrisisScreen(args []string) int {
	md := len(args) == 10 && args[9] == "-markdown"
	if md {
		args = args[:9]
	}
	if len(args) != 9 || args[0] != vetoCrisisFlag {
		return 2
	}
	var crisis, macro, cb, ap string
	flags := map[string]*string{"-crisis-etf-tape": &crisis, "-etf-tape": &macro, "-coinbase-crypto-tape": &cb, "-alpaca-crypto-tape": &ap}
	for i := 1; i < len(args); i += 2 {
		dst := flags[args[i]]
		if dst == nil || *dst != "" || args[i+1] == "" {
			return 2
		}
		*dst = args[i+1]
	}
	report, err := barbell500.VetoCrisisOverlay(crisis, macro, cb, ap)
	if err != nil {
		fmt.Fprintln(os.Stderr, "veto crisis overlay refused inputs or replay")
		return 2
	}
	if md {
		_, err = fmt.Fprint(os.Stdout, vetoCrisisMarkdown(report))
	} else {
		err = json.NewEncoder(os.Stdout).Encode(report)
	}
	if err != nil {
		return 2
	}
	return 0
}

func vetoCrisisMarkdown(report barbell500.VetoCrisisReport) string {
	var b, table strings.Builder
	b.WriteString("# Batch 43 · Does defensive parking beat cash during SPY vetoes?\n\n")
	fmt.Fprintf(&b, "**%s · %s · tier3_locked: %t**\n\n", report.Status, report.Route, report.Locked)
	if report.Synthetic {
		b.WriteString("Synthetic fixtures only.\n\n")
	}
	var wins, shallower, lowCorr [2]int
	trips := 0
	for i, row := range report.Rows {
		metric := func(key string) *big.Rat {
			q := row.Exact[key]
			v, _ := new(big.Rat).SetString(q[0] + "/" + q[1])
			return v
		}
		delta, dd := metric("delta_net_pp"), metric("delta_dd_pp")
		group, label := 1, row.Venue
		if row.Window == "bear_2022" {
			group, label = 0, "2022"
		}
		if i%4 != 0 {
			if delta.Sign() > 0 {
				wins[group]++
			}
			if dd.Sign() < 0 {
				shallower[group]++
			}
			if row.BelowLimit {
				lowCorr[group]++
			}
		}
		trips += row.Trips
		show := func(value *string) string {
			if value == nil {
				return "—"
			}
			return *value
		}
		fmt.Fprintf(&table, "| %s | %d× | %s | %d | %d/%d | %s | %s | %s | %s | %d | %s | %s | %s | %s | %d |\n",
			label, row.Stress, row.ID, row.Vetoes, row.Gold, row.Dollar, metric("net_pct").FloatString(6),
			delta.FloatString(6), metric("max_dd_pct").FloatString(6), dd.FloatString(6), row.Switches,
			metric("etf_entry_fees_usd").FloatString(4), metric("etf_exit_fees_usd").FloatString(4),
			show(row.Correlation), show(row.LocalDSR), row.Trips)
	}
	fmt.Fprintf(&b, "In 2022, parking raised net return in %d of 9 matched comparisons and reduced maximum drawdown in %d. "+
		"Across both Train+Val venues, it raised net return in %d of 18 and reduced drawdown in %d. "+
		"The account breaker tripped in %d of 36 runs.\n\n", wins[0], shallower[0], wins[1], shallower[1], trips)
	fmt.Fprintf(&b, "Drawdown correlation fell below 0.35 in %d of 9 bear comparisons and %d of 18 Train+Val comparisons. "+
		"Both venues share one ETF history. Repeated fee tiers and venues provide no independent veto episodes. "+
		"Cumulative DSR is unknown. Keep the cash control and make no selection.\n\n", lowCorr[0], lowCorr[1])
	b.WriteString("## Matched $500 accounts\n\n" +
		"The 2022 stress leaves crypto idle. Train+Val runs from 2023-03-05 through 2025-09-10. " +
		"Each fixed $225 book pays 5 bp per ETF side or 25 bp per crypto side times the tier. The $50 reserve stays in cash. " +
		"Only a vetoed equity winner permits parking. The momentum rule requires a positive 60-session return.\n\n" +
		"Δ columns measure percentage points versus cash. G/U counts veto opens holding GLD/UUP. Switches count changes directly between ETFs. " +
		"Buy and sell fees include all ETF trades. ρ compares drawdown depths on days below the cash control peak. " +
		"DSR uses four local trials. A dash means unavailable. See the [protocol](../specs/FLEET-820.md) and [exact results](batch43-veto-crisis-overlay.json).\n\n" +
		"| Window | Cost | Rule | Vetoes | G/U | Net % | Δ net | DD % | Δ DD | Switches | Buy $ | Sell $ | ρ | DSR | Trips |\n" +
		"|---|---:|---|---:|---:|---:|---:|---:|---:|---:|---:|---:|---:|---:|---:|\n")
	b.WriteString(table.String())
	return b.String()
}
