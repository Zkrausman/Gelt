package main

import (
	"encoding/json"
	"fmt"
	"io"
	"math/big"
	"os"
	"strings"

	"gelt/internal/barbell500"
)

const batch45Flag = "-batch45-efficiency-veto"

// Intercept malformed invocations before legacy packet dispatch.
func batch45Requested(args []string) bool {
	for _, arg := range args {
		key, _, _ := strings.Cut(arg, "=")
		if key == batch45Flag || key == "-"+batch45Flag {
			return true
		}
	}
	return false
}

func batch45(args []string) int {
	markdown := len(args) == 8 && args[7] == "-markdown"
	if markdown {
		args = args[:7]
	}
	if len(args) != 7 || args[0] != batch45Flag {
		return 2
	}
	var etf, cb, ap string
	paths := map[string]*string{"-etf-tape": &etf, "-coinbase-crypto-tape": &cb, "-alpaca-crypto-tape": &ap}
	for k := 1; k < len(args); k += 2 {
		dst := paths[args[k]]
		if dst == nil || *dst != "" || args[k+1] == "" {
			return 2
		}
		*dst = args[k+1]
	}
	report, err := barbell500.EfficiencyVetoScreen(etf, cb, ap)
	if err != nil {
		fmt.Fprintln(os.Stderr, "Batch 45 refused input or replay")
		return 2
	}
	if writeBatch45(os.Stdout, report, markdown) != nil {
		return 2
	}
	return 0
}

func writeBatch45(w io.Writer, report barbell500.EfficiencyReport, markdown bool) error {
	if !markdown {
		return json.NewEncoder(w).Encode(report)
	}
	var b strings.Builder
	b.WriteString("# Batch 45 · Does an ER(20) entry veto improve capped core?\n\n")
	fmt.Fprintf(&b, "**%s · %s · tier3_locked: %t**\n\n", report.Status, report.Route, report.Locked)
	if report.Synthetic {
		b.WriteString("Synthetic fixtures only.\n\n")
	}
	net, dd, trips, bear, combined := 0, 0, 0, 0, 0
	for _, p := range report.Concordance {
		if p.Net {
			net++
		}
		if p.DD {
			dd++
		}
	}
	for _, row := range report.Rows {
		trips += row.Metrics.Trips
		if row.Delta.Net != "0" && !strings.HasPrefix(row.Delta.Net, "-") {
			if row.Window == "bear_2022" {
				bear++
			} else {
				combined++
			}
		}
	}
	fmt.Fprintf(&b, "The veto raised net return in %d/9 ETF-only comparisons in 2022 and %d/18 Train+Val comparisons. The breaker tripped in %d/36 accounts.\n\n", bear, combined, trips)
	fmt.Fprintf(&b, "Coinbase and Alpaca agreed on the direction of the net change in %d/9 matched comparisons and the drawdown change in %d/9. Ties agree only with ties. The venues share one ETF history. No selection or qualification.\n\n", net, dd)
	b.WriteString("Train+Val covers 2023-03-05 through 2025-09-10 UTC. Each $500 account reserves $50. Base fees per side are 5 bp for ETFs and 25 bp for crypto. A new ETF must meet the indicated minimum on 20 completed changes or the book parks in 0% cash. Continuing holdings remain subject to the SPY defense.\n\n")
	b.WriteString("Changes are versus the matched control. Net and maximum drawdown cover the whole account. Calmar is annualized and undefined at zero drawdown. ETF switches include cash, rotations exclude it, and fees include resizes. Vetoes count rejected candidate opens. See the [protocol](../specs/FLEET-836.md) and [exact results](batch45-efficiency-veto.json).\n\n")
	b.WriteString("| Window | Cost | Minimum ER | Net % | Δ net pp | DD % | Δ DD pp | Calmar | Switches | Rotations | ETF fees $ | Δ fees $ | Vetoes | Trips |\n")
	b.WriteString("|---|---:|---:|---:|---:|---:|---:|---:|---:|---:|---:|---:|---:|---:|\n")
	labels := map[string]string{}
	for _, rule := range report.Rules {
		label := rule.Minimum.Fixed(2)
		if rule.Minimum.IsZero() {
			label = "control"
		}
		labels[rule.ID] = label
	}
	for _, row := range report.Rows {
		name := row.Venue
		if name == "etf_only" {
			name = "2022"
		}
		m, d := row.Metrics, row.Delta
		values := []string{m.Net, d.Net, m.DD, d.DD, m.Fees, d.Fees}
		if m.Calmar != nil {
			values = append(values, *m.Calmar)
		}
		for i, s := range values {
			v, ok := new(big.Rat).SetString(s)
			if !ok {
				return fmt.Errorf("invalid Batch 45 metric")
			}
			values[i] = v.FloatString(6)
		}
		if m.Calmar == nil {
			values = append(values, "—")
		}
		fmt.Fprintf(&b, "| %s | %d× | %s | %s | %s | %s | %s | %s | %d | %d | %s | %s | %d | %d |\n",
			name, row.Stress, labels[row.ID], values[0], values[1], values[2], values[3], values[6], m.Switches, m.Rotations, values[4], values[5], row.Vetoes, m.Trips)
	}
	_, err := io.WriteString(w, b.String())
	return err
}
