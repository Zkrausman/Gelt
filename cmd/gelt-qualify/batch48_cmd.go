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

const batch48Flag = "-batch48-rank-buffer"

// Intercept malformed invocations before legacy packet dispatch.
func batch48Requested(args []string) bool {
	for _, arg := range args {
		key, _, _ := strings.Cut(arg, "=")
		if key == batch48Flag || key == "-"+batch48Flag {
			return true
		}
	}
	return false
}

func batch48(args []string) int {
	markdown := len(args) == 8 && args[7] == "-markdown"
	if markdown {
		args = args[:7]
	}
	if len(args) != 7 || args[0] != batch48Flag {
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
	report, err := barbell500.RankBufferScreen(etf, cb, ap)
	if err != nil {
		fmt.Fprintln(os.Stderr, "Batch 48 refused input or replay")
		return 2
	}
	if writeBatch48(os.Stdout, report, markdown) != nil {
		return 2
	}
	return 0
}

func writeBatch48(w io.Writer, report barbell500.RankBufferReport, markdown bool) error {
	if !markdown {
		return json.NewEncoder(w).Encode(report)
	}
	var b strings.Builder
	b.WriteString("# Batch 48 · Can slower ETF rotation improve returns?\n\n")
	fmt.Fprintf(&b, "**%s · %s · tier3_locked: %t**\n\n", report.Status, report.Route, report.Locked)
	if report.Synthetic {
		b.WriteString("Synthetic fixtures only.\n\n")
	}
	b.WriteString("The buffers keep the held ETF while it ranks in the top two or three. Consensus requires the 60- and 120-session leaders to agree before a purchase. The SPY defense and cash exits take priority. See the [protocol](../specs/FLEET-845.md) and [exact results](batch48-rank-buffer.json).\n\n")
	b.WriteString("Each rule faces nine matched controls. The last two columns compare signs of net and drawdown changes between venues at each cost. Ties agree only with ties. The venues share one ETF history. No selection or qualification.\n\n")
	b.WriteString("| Rule | Fewer rotations | Lower ETF fees | Higher net | Tied net | Lower DD | Net agreement | DD agreement |\n|---|---:|---:|---:|---:|---:|---:|---:|\n")
	for _, rule := range report.Rules[1:] {
		rotations, fees, net, ties, dd, netPairs, ddPairs := 0, 0, 0, 0, 0, 0, 0
		for _, row := range report.Rows {
			if row.ID != rule {
				continue
			}
			d := row.Delta
			if d.Rotations < 0 {
				rotations++
			}
			if strings.HasPrefix(d.Fees, "-") {
				fees++
			}
			if d.Net == "0" {
				ties++
			} else if !strings.HasPrefix(d.Net, "-") {
				net++
			}
			if strings.HasPrefix(d.DD, "-") {
				dd++
			}
		}
		for _, pair := range report.Concordance {
			if pair.ID == string(rule) {
				if pair.Net {
					netPairs++
				}
				if pair.DD {
					ddPairs++
				}
			}
		}
		fmt.Fprintf(&b, "| %s | %d/9 | %d/9 | %d/9 | %d/9 | %d/9 | %d/3 | %d/3 |\n", rule, rotations, fees, net, ties, dd, netPairs, ddPairs)
	}
	b.WriteString("\nIn 2022 only the ETF sleeve trades. Train+Val runs from 2023-03-05 through 2025-09-10. Each $500 account reserves $50. Base fees per side are 5 bp for ETFs and 25 bp for crypto. Switches include cash, rotations exclude it, and fees include resizes. Total fees include crypto.\n\n")
	b.WriteString("Net and maximum drawdown cover the whole account. Changes are against the same window, venue and cost. Calmar is annualized and undefined at zero drawdown. Values are rounded only for display.\n\n")
	b.WriteString("| Window | Cost | Rule | Net % | Δ net pp | DD % | Δ DD pp | Calmar | Switches | Rotations | ETF fees $ | Δ ETF fees $ | Total fees $ | Trips |\n")
	b.WriteString("|---|---:|---|---:|---:|---:|---:|---:|---:|---:|---:|---:|---:|---:|\n")
	for _, row := range report.Rows {
		name := row.Venue
		if name == "etf_only" {
			name = "2022"
		}
		m, d := row.Metrics, row.Delta
		values := []string{m.Net, d.Net, m.DD, d.DD, m.Fees, d.Fees, m.TotalFees}
		if m.Calmar != nil {
			values = append(values, *m.Calmar)
		}
		for i, s := range values {
			v, ok := new(big.Rat).SetString(s)
			if !ok {
				return fmt.Errorf("invalid Batch 48 metric")
			}
			values[i] = v.FloatString(6)
		}
		if m.Calmar == nil {
			values = append(values, "—")
		}
		fmt.Fprintf(&b, "| %s | %d× | %s | %s | %s | %s | %s | %s | %d | %d | %s | %s | %s | %d |\n",
			name, row.Stress, row.ID, values[0], values[1], values[2], values[3], values[7], m.Switches, m.Rotations, values[4], values[5], values[6], m.Trips)
	}
	_, err := io.WriteString(w, b.String())
	return err
}
