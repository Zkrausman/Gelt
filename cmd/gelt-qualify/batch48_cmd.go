//go:build legacy_batches

package main

import (
	"fmt"
	"io"
	"strings"

	"gelt/internal/barbell500"
)

const batch48Flag = "-batch48-rank-buffer"

func batch48Requested(args []string) bool {
	return dailyRequested(args, batch48Flag)
}

func batch48(args []string) int {
	return runDailyManifest(args, batch48Flag, 48, barbell500.RankBufferScreen, writeBatch48)
}

func writeBatch48(w io.Writer, report barbell500.RankBufferReport, markdown bool) error {
	return writeDailyReceipt(w, report, markdown, renderBatch48)
}

func renderBatch48(w io.Writer, report barbell500.RankBufferReport) error {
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
		values, err := dailyMetrics(48, m.Calmar, m.Net, d.Net, m.DD, d.DD, m.Fees, d.Fees, m.TotalFees)
		if err != nil {
			return err
		}
		fmt.Fprintf(&b, "| %s | %d× | %s | %s | %s | %s | %s | %s | %d | %d | %s | %s | %s | %d |\n",
			name, row.Stress, row.ID, values[0], values[1], values[2], values[3], values[7], m.Switches, m.Rotations, values[4], values[5], values[6], m.Trips)
	}
	_, err := io.WriteString(w, b.String())
	return err
}
