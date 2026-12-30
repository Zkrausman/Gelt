//go:build legacy_batches

package main

import (
	"fmt"
	"io"
	"strings"

	"gelt/internal/barbell500"
)

const batch49Flag = "-batch49-crypto-deadband"

func batch49Requested(args []string) bool {
	return dailyRequested(args, batch49Flag)
}

func batch49(args []string) int {
	return runDailyManifest(args, batch49Flag, 49, barbell500.CryptoDeadbandScreen, writeBatch49)
}

func writeBatch49(w io.Writer, report barbell500.CryptoDeadbandReport, markdown bool) error {
	return writeDailyReceipt(w, report, markdown, renderBatch49)
}

func renderBatch49(w io.Writer, report barbell500.CryptoDeadbandReport) error {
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
		values, err := dailyMetrics(49, m.Calmar, m.Net, d.Net, m.DD, d.DD, m.Fees, d.Fees, m.TotalFees)
		if err != nil {
			return err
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
