package main

import (
	"encoding/json"
	"io"
	"path/filepath"
	"strings"
	"syscall"

	"gelt/internal/accounting"
)

const lateFeeUsage = "late-crypto-fee-audit FIXTURE.json"

func runLateCryptoFeeAudit(args []string, out io.Writer) error {
	if len(args) != 1 {
		return accounting.ErrLateFeeHold
	}
	path := args[0]
	abs, err := filepath.Abs(path)
	if err != nil || strings.Contains(strings.ToLower(abs), "sealed-holdout-") {
		return accounting.ErrLateFeeHold
	}
	if !filepath.IsAbs(path) {
		// PWD can be an alias for the actual working directory.
		cwd, err := syscall.Getwd()
		if err != nil || strings.Contains(strings.ToLower(cwd), "sealed-holdout-") {
			return accounting.ErrLateFeeHold
		}
	}
	raw, err := makerFixture(path)
	var f accounting.LateCryptoFeeFixture
	var fills, debits []json.RawMessage
	if err != nil || !driftObject(raw, map[string]any{
		"synthetic": &f.Synthetic, "tier3_locked": &f.Tier3Locked, "as_of": &f.AsOf,
		"settled_cash_usd": &f.SettledCash, "total_btc": &f.TotalBTC, "tolerance_usd": &f.Tolerance,
		"fills": &fills, "fee_debits": &debits,
	}, nil) {
		return accounting.ErrLateFeeHold
	}
	for _, rawFill := range fills {
		var fill accounting.CryptoFeeFill
		if !driftObject(rawFill, map[string]any{
			"fill_id": &fill.FillID, "symbol": &fill.Symbol, "filled_at": &fill.FilledAt,
			"worst_case_fee_usd": &fill.WorstCase,
		}, map[string]any{"expected_fee_usd": &fill.Expected, "fee_status": &fill.FeeStatus}) {
			return accounting.ErrLateFeeHold
		}
		f.Fills = append(f.Fills, fill)
	}
	for _, rawDebit := range debits {
		var debit accounting.CryptoFeeDebit
		if !driftObject(rawDebit, map[string]any{
			"event_id": &debit.EventID, "fill_id": &debit.FillID,
			"posted_at": &debit.PostedAt, "fee_usd": &debit.Fee,
		}, nil) {
			return accounting.ErrLateFeeHold
		}
		f.Debits = append(f.Debits, debit)
	}
	report, err := accounting.AuditLateCryptoFees(f)
	if err != nil {
		return err
	}
	if err := json.NewEncoder(out).Encode(report); err != nil {
		return err
	}
	if report.Status == "HOLD" {
		return accounting.ErrLateFeeHold
	}
	return nil
}
