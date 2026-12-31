package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"

	"gelt/internal/barbell500"
	"gelt/internal/money"
)

const gics11Flag = "-gics11-rotation-screen"

func gics11Rotation(args []string, out, diagnostic io.Writer, screen func() (barbell500.GICS11Report, error)) int {
	if len(args) < 1 || args[0] != gics11Flag || len(args) > 2 || len(args) == 2 && args[1] != "-markdown" {
		return 2
	}
	r, err := screen()
	if err != nil {
		if errors.Is(err, barbell500.ErrGICSUniverse) {
			_, _ = fmt.Fprintln(diagnostic, barbell500.ErrGICSUniverse)
		} else {
			_, _ = fmt.Fprintln(diagnostic, "INVALID_DATASET_OR_REPLAY")
		}
		return 2
	}
	if len(args) == 2 {
		err = writeGICS11Markdown(out, r)
	} else {
		err = json.NewEncoder(out).Encode(r)
	}
	if err != nil {
		return 2
	}
	return 0
}

func writeGICS11Markdown(w io.Writer, r barbell500.GICS11Report) error {
	var b strings.Builder
	b.WriteString("# Batch 52 · Can sector rotation improve on the six-ETF control?\n\n")
	fmt.Fprintf(&b, "**%s · %s** · tier3_locked: %t · holdout_materialized: %t · synthetic: %t\n\n", r.Status, r.Route, r.Locked, r.Holdout, r.Synthetic)
	fmt.Fprintf(&b, "The 16-fund panel (%s) and the separate six-fund macro control (%s) share %d sessions including warmup. Both use timeframe=%s and adjustment=%s. The different feeds limit attribution. The 2022 stress covers 251 opens. Train+Val covers 632 opens across 921 days from 2023-03-05 through 2025-09-10.\n\n", r.Feed, r.ControlFeed, r.Sessions, r.Timeframe, r.Adjustment)
	b.WriteString("Each $500 account trades one $225 ETF sleeve. Idle cash includes the $50 reserve and unused $225 crypto budget. Each side costs 5, 10 or 15 bp. The last column ranks the three most frequently held funds by ETF sessions. Calmar is annualized and undefined at zero drawdown.\n\n")
	fmt.Fprintf(&b, "%s See the [protocol](../specs/FLEET-914.md) and [JSON receipt](batch52-gics11-rotation.json).\n\n", r.DSR)
	b.WriteString("| Window | Cost | Rule | Net % | DD % | Calmar | Sides | Fees $ | Idle % | Breakers | Top holdings |\n|---|---:|---|---:|---:|---:|---:|---:|---:|---:|---|\n")
	short := func(v string) string { return money.MustParse(v).Fixed(6) }
	for _, row := range r.Rows {
		calmar := "—"
		if row.Calmar != nil {
			calmar = short(*row.Calmar)
		}
		fmt.Fprintf(&b, "| %s | %d× | %s | %s | %s | %s | %d | %s | %s | %d | %s |\n", row.Window, row.Stress, row.ID, short(row.Net), short(row.DD), calmar, row.Sides, short(row.Fees), short(row.Idle), row.Breaker, strings.Join(row.Top, ", "))
	}
	_, err := io.WriteString(w, b.String())
	return err
}
