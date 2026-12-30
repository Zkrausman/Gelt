//go:build legacy_batches

package main

import (
	"fmt"
	"io"
	"strings"

	"gelt/internal/barbell500"
)

const batch46Flag = "-batch46-dd-scale"

func batch46Requested(args []string) bool {
	return dailyRequested(args, batch46Flag)
}

func batch46(args []string) int {
	return runDailyManifest(args, batch46Flag, 46, barbell500.DDScaleScreen, writeBatch46)
}

func writeBatch46(w io.Writer, report barbell500.DDScaleReport, markdown bool) error {
	return writeDailyReceipt(w, report, markdown, renderBatch46)
}

func renderBatch46(w io.Writer, report barbell500.DDScaleReport) error {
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
		values, err := dailyMetrics(46, m.Calmar, m.Net, d.Net, m.DD, d.DD, m.Fees, d.Fees)
		if err != nil {
			return err
		}
		fmt.Fprintf(&b, "| %s | %d× | %s | %s | %s | %s | %s | %s | %d | %d | %s | %s | %d | %d | %d | %d | %d |\n",
			name, row.Stress, labels[row.ID], values[0], values[1], values[2], values[3], values[6], m.Switches, m.Rotations, values[4], values[5], row.Episodes, row.Restores, row.Trims, row.Refused, m.Trips)
	}
	_, err := io.WriteString(w, b.String())
	return err
}
