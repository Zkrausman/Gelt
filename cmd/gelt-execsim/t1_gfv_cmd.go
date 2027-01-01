package main

import (
	"encoding/json"
	"errors"
	"io"
	"path/filepath"
	"strings"
	"syscall"

	"gelt/internal/guard"
	_ "gelt/pkg/notify" // Bind guard's existing alerts port. The audit never dispatches alerts.
)

var errT1Fixture = errors.New("expected one local synthetic T+1 fixture")

func readT1Fixture(path string) (guard.T1Fixture, error) {
	var f guard.T1Fixture
	// Check both the logical and physical working directory for relative paths.
	// makerFixture additionally rejects traversal, links and non-regular files.
	absolute, err := filepath.Abs(path)
	if err != nil || strings.Contains(strings.ToLower(absolute), "sealed-holdout-") {
		return f, errT1Fixture
	}
	if !filepath.IsAbs(path) {
		cwd, err := syscall.Getwd()
		if err != nil || strings.Contains(strings.ToLower(cwd), "sealed-holdout-") {
			return f, errT1Fixture
		}
	}
	raw, err := makerFixture(path)
	var trades []json.RawMessage
	if err != nil || !driftObject(raw, map[string]any{
		"synthetic": &f.Synthetic, "tier3_locked": &f.Tier3Locked, "as_of": &f.AsOf,
		"opening_settled_usd": &f.OpeningUSD, "nyse_holidays": &f.NYSEHolidays, "trades": &trades,
	}, nil) {
		return guard.T1Fixture{}, errT1Fixture
	}
	for _, row := range trades {
		var t guard.T1Trade
		if !driftObject(row, map[string]any{
			"id": &t.ID, "at": &t.At, "asset": &t.Asset, "symbol": &t.Symbol,
			"side": &t.Side, "qty": &t.Qty, "net_usd": &t.NetUSD,
		}, map[string]any{"buy_id": &t.BuyID}) {
			return guard.T1Fixture{}, errT1Fixture
		}
		f.Trades = append(f.Trades, t)
	}
	return f, nil
}

func runT1Audit(args []string, out io.Writer) error {
	if len(args) != 1 {
		return errT1Fixture
	}
	f, err := readT1Fixture(args[0])
	if err != nil {
		return err
	}
	report, err := guard.AuditT1(f)
	if err != nil {
		return err
	}
	if err := json.NewEncoder(out).Encode(report); err != nil {
		return err
	}
	if len(report.Findings) != 0 {
		return errors.New("synthetic GFV detected")
	}
	return nil
}
