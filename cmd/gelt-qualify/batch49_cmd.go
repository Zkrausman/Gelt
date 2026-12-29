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

const batch49Flag = "-batch49-crypto-deadband"

// Intercept malformed invocations before legacy packet dispatch.
func batch49Requested(args []string) bool {
	for _, arg := range args {
		key, _, _ := strings.Cut(arg, "=")
		if key == batch49Flag || key == "-"+batch49Flag {
			return true
		}
	}
	return false
}

func batch49(args []string) int {
	markdown := len(args) == 8 && args[7] == "-markdown"
	if markdown {
		args = args[:7]
	}
	if len(args) != 7 || args[0] != batch49Flag {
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
	report, err := barbell500.CryptoDeadbandScreen(etf, cb, ap)
	if err != nil {
		fmt.Fprintln(os.Stderr, "Batch 49 refused input or replay")
		return 2
	}
	if writeBatch49(os.Stdout, report, markdown) != nil {
		return 2
	}
	return 0
}

func writeBatch49(w io.Writer, report barbell500.CryptoDeadbandReport, markdown bool) error {
	if !markdown {
		return json.NewEncoder(w).Encode(report)
	}
	var b strings.Builder
	b.WriteString("# Batch 49 · Can crypto turnover controls reduce fees?\n\n")
	fmt.Fprintf(&b, "**%s · %s · tier3_locked: %t**\n\n", report.Status, report.Route, report.Locked)
	if report.Synthetic {
		b.WriteString("Synthetic fixtures only.\n\n")
	}
	b.WriteString("Crypto stress for 2022 is unavailable. The first three rows show the ETF reference with $275 idle. Both crypto histories cover 2023-03-05 through 2025-09-10. Every account starts at $500 with $50 reserved. Base fees are 5 bp per ETF side and 25 bp per spot side.\n\n")
	b.WriteString("Switches include cash. Resizes change the size of the held coin. Deferrals count blocked voluntary trades. Risk exits always take priority. Net and drawdown changes use the same venue and costs. Calmar is annualized and undefined at zero drawdown. Only display values are rounded. See the [protocol](../specs/FLEET-851.md) and [exact results](batch49-crypto-deadband.json).\n\n")
	b.WriteString("| Window | Cost | Rule | Net % | Δ net pp | DD % | Δ DD pp | Calmar | Spot switches | Resizes | Deferred | Spot fees $ | Δ spot fees $ | Total fees $ | Trips |\n")
	b.WriteString("|---|---:|---|---:|---:|---:|---:|---:|---:|---:|---:|---:|---:|---:|---:|\n")
	for _, row := range append(report.Bear, report.Rows...) {
		name := row.Venue
		if name == "etf_only" {
			name = "2022 ETF"
		}
		m, d := row.Metrics, row.Delta
		values := []string{m.Net, d.Net, m.DD, d.DD, m.Fees, d.Fees, m.TotalFees}
		if m.Calmar != nil {
			values = append(values, *m.Calmar)
		}
		for i, s := range values {
			v, ok := new(big.Rat).SetString(s)
			if !ok {
				return fmt.Errorf("invalid Batch 49 metric")
			}
			values[i] = v.FloatString(6)
		}
		if m.Calmar == nil {
			values = append(values, "—")
		}
		fmt.Fprintf(&b, "| %s | %d× | %s | %s | %s | %s | %s | %s | %d | %d | %d | %s | %s | %s | %d |\n",
			name, row.Stress, row.ID, values[0], values[1], values[2], values[3], values[7], m.Switches, m.Resizes, row.Blocked, values[4], values[5], values[6], m.Trips)
	}
	b.WriteString("\nVenue agreement compares directions against control at each cost. Ties agree only with ties. Neither venue is an independent replication.\n\n")
	b.WriteString("| Rule | Fewer spot sides | Lower spot fees | Higher net | Tied net | All criteria | Net agreement | DD agreement |\n|---|---:|---:|---:|---:|---:|---:|---:|\n")
	for _, rule := range report.Rules[1:] {
		var counts [7]int
		for _, row := range report.Rows {
			if row.ID != rule {
				continue
			}
			d := row.Delta
			fewer, cheaper := d.Sides < 0, strings.HasPrefix(d.Fees, "-")
			better := d.Net != "0" && !strings.HasPrefix(d.Net, "-")
			pass := fewer && cheaper && better && (d.DD == "0" || strings.HasPrefix(d.DD, "-")) && row.Metrics.Trips == 0
			for k, yes := range []bool{fewer, cheaper, better, d.Net == "0", pass} {
				if yes {
					counts[k]++
				}
			}
		}
		for _, p := range report.Concordance {
			if p.ID == string(rule) {
				if p.Net {
					counts[5]++
				}
				if p.DD {
					counts[6]++
				}
			}
		}
		fmt.Fprintf(&b, "| %s | %d/6 | %d/6 | %d/6 | %d/6 | %d/6 | %d/3 | %d/3 |\n", rule, counts[0], counts[1], counts[2], counts[3], counts[4], counts[5], counts[6])
	}
	b.WriteString("\nAll six comparisons must show fewer sides, lower spot fees, higher net, no deeper drawdown and no breaker trips. This screen cannot qualify a strategy.\n")
	_, err := io.WriteString(w, b.String())
	return err
}
