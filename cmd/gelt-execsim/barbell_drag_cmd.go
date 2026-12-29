package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
	"time"

	"gelt/internal/execsim"
	"gelt/internal/money"
)

const dragUsage = "-barbell-drag-sim FIXTURE [--markdown]"

var errDragFixture = errors.New("expected a regular synthetic barbell drag fixture up to 4 MiB")

func dragQuote(raw json.RawMessage, q *execsim.DragQuote) bool {
	return driftObject(raw, map[string]any{
		"mid_usd": &q.Mid, "spread_bps": &q.SpreadBPS, "size": &q.Size,
		"target_usd": &q.TargetUSD, "fee_bps": &q.FeeBPS,
	}, nil)
}

func decodeDrag(data []byte) ([]execsim.DragBar, money.Decimal, error) {
	var schema string
	var locked bool
	var collar money.Decimal
	var rows []json.RawMessage
	if !driftObject(data, map[string]any{
		"schema": &schema, "tier3_locked": &locked, "collar_bps": &collar, "bars": &rows,
	}, nil) || !locked || schema != "gelt.synthetic.barbell_drag.v1" || len(rows) < 2 || len(rows) > execsim.MaxDragBars {
		return nil, money.Decimal{}, errDragFixture
	}
	bars := make([]execsim.DragBar, len(rows))
	for i, row := range rows {
		var stamp string
		var etf, crypto json.RawMessage
		if !driftObject(row, map[string]any{"ts_utc": &stamp, "etf": &etf, "crypto": &crypto}, nil) ||
			!dragQuote(etf, &bars[i].ETF) || !dragQuote(crypto, &bars[i].Crypto) {
			return nil, money.Decimal{}, errDragFixture
		}
		at, err := time.Parse(time.RFC3339, stamp)
		if err != nil || at.Location() != time.UTC || stamp != at.Format(time.RFC3339) {
			return nil, money.Decimal{}, errDragFixture
		}
		bars[i].At = at
	}
	return bars, collar, nil
}

func dragMetric(v *money.Decimal) string {
	if v == nil {
		return "n/a"
	}
	return v.String()
}

func runBarbellDrag(args []string, out io.Writer) error {
	if len(args) < 1 || len(args) > 2 || args[0] == "" || strings.HasPrefix(args[0], "-") ||
		len(args) == 2 && args[1] != "--markdown" {
		return errors.New("usage: gelt-execsim " + dragUsage)
	}
	// Reuse the O_NOFOLLOW, O_NONBLOCK, descriptor-stat and bounded
	// UTF-8 reader. Never echo the supplied path or fixture on failure.
	raw, err := readFloorReport(args[0])
	if err != nil {
		return errDragFixture
	}
	bars, collar, err := decodeDrag(raw)
	if err != nil {
		return err
	}
	report, err := execsim.SimulateBarbellDrag(bars, collar)
	if err != nil {
		return errDragFixture
	}
	if len(args) == 1 {
		return json.NewEncoder(out).Encode(report)
	}
	var b strings.Builder
	b.WriteString("# Synthetic barbell drag\n\n")
	b.WriteString("| Spread | Fills | Median bps | p95 bps | Max bps | Drag USD | Deferred | Partial | Trips | Within 10 bps |\n")
	b.WriteString("|---|---:|---:|---:|---:|---:|---:|---:|---:|---|\n")
	for _, t := range report.Tiers {
		fmt.Fprintf(&b, "| %dx | %d | %s | %s | %s | %s | %d | %d | %d | %t |\n",
			t.Stress, t.Fills, dragMetric(t.Median), dragMetric(t.P95), dragMetric(t.Max),
			t.Total.String(), t.Deferred, t.Partial, t.Trips, t.Within)
	}
	fmt.Fprintf(&b, "\nTier 3 locked %t · Owner floor %s BTC · $50 reserve\n", report.Locked, report.Floor.String())
	_, err = io.WriteString(out, b.String())
	return err
}
