//go:build legacy_batches

package main

import (
	"fmt"
	"io"
	"strings"

	"gelt/internal/barbell500"
)

const batch50Flag = "-batch50-washout"

func batch50Requested(args []string) bool {
	return dailyRequested(args, batch50Flag)
}

func batch50(args []string) int {
	return runDailyManifest(args, batch50Flag, 50, barbell500.WashoutPlateauScreen, writeBatch50)
}

func writeBatch50(w io.Writer, r barbell500.WashoutPlateauReport, markdown bool) error {
	return writeDailyReceipt(w, r, markdown, renderBatch50)
}

func renderBatch50(w io.Writer, r barbell500.WashoutPlateauReport) error {
	var b strings.Builder
	b.WriteString("# Batch 50 · BTC washout sensitivity\n\n")
	fmt.Fprintf(&b, "**%s · %s · tier3_locked: %t**\n\n", r.Status, r.Route, r.Locked)
	if r.Synthetic {
		b.WriteString("Synthetic fixtures only.\n\n")
	}
	fmt.Fprintf(&b, "**%d of %d neighbors passed the Batch 36 screen.** %d also stayed positive on both venues at 3×. ", r.Screened, r.Width, r.Resilient)
	if r.Plateau {
		b.WriteString("All six met the descriptive plateau test.")
	} else {
		b.WriteString("The full neighborhood did not sustain the result.")
	}
	b.WriteString(" This final daily price-filter check ends the series. No rule is selected or qualified.\n\n")
	fmt.Fprintf(&b, "Both venues cover %d BTC/ETH daily opens from %s through %s UTC. The ETF history has %d sessions from %s through %s. Earlier ETF prices warm up the frozen lead. Neither crypto venue covers 2022.\n\n",
		r.Bars, r.First, r.Last, r.MacroBars, r.MacroFirst, r.MacroLast)
	b.WriteString("Each rule starts with $500 and keeps $275 idle. Buy BTC only when the ungated 55/20 trend is flat. Use a strict low and a three-interval decline on completed closes. Enter at the next open with a $225 cap including fees and a $150 gross minimum. Exit on trend resumption, the time limit, a latched breaker or the last open. Charge 25/50/75 bp per side. The $425 floor and 15% peak drawdown limit apply after costs.\n\n")
	b.WriteString("## Matched results\n\n")
	b.WriteString("Net and maximum drawdown use the full account. Δ compares net percentage points with btc_5. The two agreement columns compare signs across venues, with zero distinct. DD days end below the frozen capped-core lead’s peak. Both correlations use same-day net returns on those days. The original screen requires signed Pearson and Spearman below 0.35 on full and drawdown windows at all fees, no trips, and positive net at 2× on both venues.\n\n")
	b.WriteString("Local DSR uses the six neighbors per venue and fee. The historical control faces the same hurdle. Dashes denote undefined statistics. Repeated dates, overlapping trades and shared signals limit independence. Cumulative DSR is unknown. See the [preregistration](../specs/FLEET-856.md) and [exact results](batch50-washout-plateau.json).\n\n")
	b.WriteString("| Venue | Cost | Rule | Trades | Net % | Δ pp | DD % | Fees $ | Trips | Net agrees | Δ agrees | DD days | Pearson | Spearman | Local DSR |\n|---|---:|---|---:|---:|---:|---:|---:|---:|---|---|---:|---:|---:|---:|\n")
	value := func(s *string) string {
		if s == nil {
			return "—"
		}
		return *s
	}
	for _, row := range r.Rows {
		fmt.Fprintf(&b, "| %s | %d× | %s | %d | %s | %s | %s | %s | %d | %t | %t | %d | %s | %s | %s |\n",
			row.Venue, row.Stress, row.Rule, row.Trades, row.Net.Fixed(6), row.Delta.Fixed(6), row.DD.Fixed(6), row.Fees.Fixed(6),
			row.Trips, row.Agree, row.DeltaAgree, row.Underwater.Days, value(row.Underwater.Pearson), value(row.Underwater.Spearman), value(row.DSR))
	}
	b.WriteString("\n## Omit one btc_5 trade at a time\n\n")
	b.WriteString("Fixed subtracts only the omitted trade’s net contribution. Replay keeps the account flat from that entry through its exit, then recalculates later sizes and risk. Both columns give the remaining account return. Each row is a separate omission. A positive minimum cannot establish resilience to losing two trades together.\n\n")
	b.WriteString("| Venue | Cost | Trades | Original % | Lowest replay % | Nonpositive replays |\n|---|---:|---:|---:|---:|---:|\n")
	for _, row := range r.Rows {
		if row.Worst == nil {
			continue
		}
		failed := 0
		for _, x := range row.Omissions {
			if x.Replay.Sign() <= 0 {
				failed++
			}
		}
		fmt.Fprintf(&b, "| %s | %d× | %d | %s | %s | %d |\n", row.Venue, row.Stress, row.Trades, row.Net.Fixed(6), row.Worst.Fixed(6), failed)
	}
	b.WriteString("\n| Venue | Cost | Entry UTC | Exit UTC | Omitted P&L $ | Fixed % | Replay % |\n|---|---:|---|---|---:|---:|---:|\n")
	for _, row := range r.Rows {
		for _, x := range row.Omissions {
			fmt.Fprintf(&b, "| %s | %d× | %s | %s | %s | %s | %s |\n", row.Venue, row.Stress, x.Entry, x.Exit, x.PnL.Fixed(6), x.Fixed.Fixed(6), x.Replay.Fixed(6))
		}
	}
	_, err := io.WriteString(w, b.String())
	return err
}
