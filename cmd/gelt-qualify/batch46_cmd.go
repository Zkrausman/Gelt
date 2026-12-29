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

const batch46Flag = "-batch46-dd-scale"

// Intercept malformed invocations before legacy packet dispatch.
func batch46Requested(args []string) bool {
	for _, arg := range args {
		key, _, _ := strings.Cut(arg, "=")
		if key == batch46Flag || key == "-"+batch46Flag {
			return true
		}
	}
	return false
}

func batch46(args []string) int {
	markdown := len(args) == 8 && args[7] == "-markdown"
	if markdown {
		args = args[:7]
	}
	if len(args) != 7 || args[0] != batch46Flag {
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
	report, err := barbell500.DDScaleScreen(etf, cb, ap)
	if err != nil {
		fmt.Fprintln(os.Stderr, "Batch 46 refused input or replay")
		return 2
	}
	if writeBatch46(os.Stdout, report, markdown) != nil {
		return 2
	}
	return 0
}

func writeBatch46(w io.Writer, report barbell500.DDScaleReport, markdown bool) error {
	if !markdown {
		return json.NewEncoder(w).Encode(report)
	}
	var b strings.Builder
	b.WriteString("# Batch 46 · Does cutting ETF exposure during a drawdown help?\n\n")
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
	fmt.Fprintf(&b, "The reduced cap raised net return in %d/9 ETF-only comparisons in 2022 and %d/18 Train+Val comparisons. The breaker tripped in %d/36 accounts.\n\n", bear, combined, trips)
	fmt.Fprintf(&b, "Coinbase and Alpaca agreed on the direction of the net change in %d/9 matched comparisons and the drawdown change in %d/9. Ties agree only with ties. The venues share one ETF history. No selection or qualification.\n\n", net, dd)
	b.WriteString("Train+Val covers 2023-03-05 through 2025-09-10 UTC. Each $500 account reserves $50. Base fees per side are 5 bp for ETFs and 25 bp for crypto. The ETF cap falls from $225 to $112.50 at the indicated sleeve drawdown. Released cash stays in the ETF book at 0%. Recovery requires a new post-cost sleeve high with SPY above its 200-session mean.\n\n")
	b.WriteString("Changes are versus the matched control. Net and maximum drawdown cover the whole account. Calmar is annualized and undefined at zero drawdown. ETF switches include cash, rotations exclude it, and fees include resizes. Episodes count transitions to half size. Trims count partial sales of continuing holdings under the reduced cap. Floor counts unfunded ETF entries. See the [protocol](../specs/FLEET-840.md) and [exact results](batch46-dd-scale.json).\n\n")
	b.WriteString("| Window | Cost | Step at DD | Net % | Δ net pp | DD % | Δ DD pp | Calmar | Switches | Rotations | ETF fees $ | Δ fees $ | Episodes | Restores | Trims | Floor | Trips |\n")
	b.WriteString("|---|---:|---:|---:|---:|---:|---:|---:|---:|---:|---:|---:|---:|---:|---:|---:|---:|\n")
	labels := map[string]string{}
	for _, rule := range report.Rules {
		label := fmt.Sprintf("−%d%%", rule.Percent)
		if rule.Percent == 0 {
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
				return fmt.Errorf("invalid Batch 46 metric")
			}
			values[i] = v.FloatString(6)
		}
		if m.Calmar == nil {
			values = append(values, "—")
		}
		fmt.Fprintf(&b, "| %s | %d× | %s | %s | %s | %s | %s | %s | %d | %d | %s | %s | %d | %d | %d | %d | %d |\n",
			name, row.Stress, labels[row.ID], values[0], values[1], values[2], values[3], values[6], m.Switches, m.Rotations, values[4], values[5], row.Episodes, row.Restores, row.Trims, row.Refused, m.Trips)
	}
	_, err := io.WriteString(w, b.String())
	return err
}
