package main

import (
	"encoding/json"
	"io"
	"path/filepath"
	"strings"
	"syscall"

	"gelt/internal/accounting"
)

const fillCorrectionUsage = "fill-correction-audit FIXTURE.json"

func runFillCorrectionAudit(args []string, out io.Writer) error {
	if len(args) != 1 {
		return accounting.ErrFillCorrectionHold
	}
	path := args[0]
	absolute, err := filepath.Abs(path)
	if err != nil || strings.Contains(strings.ToLower(absolute), "sealed-holdout-") {
		return accounting.ErrFillCorrectionHold
	}
	// Relative opens use the physical cwd even if PWD names an alias.
	if !filepath.IsAbs(path) {
		cwd, err := syscall.Getwd()
		if err != nil || strings.Contains(strings.ToLower(cwd), "sealed-holdout-") {
			return accounting.ErrFillCorrectionHold
		}
	}
	raw, err := makerFixture(path)
	var f accounting.FillCorrectionFixture
	var events []json.RawMessage
	if err != nil || !driftObject(raw, map[string]any{
		"synthetic": &f.Synthetic, "tier3_locked": &f.Tier3Locked, "events": &events,
	}, nil) {
		return accounting.ErrFillCorrectionHold
	}
	for _, event := range events {
		var e accounting.FillEvent
		var settled json.RawMessage
		if !driftObject(event, map[string]any{
			"kind": &e.Kind, "id": &e.ID, "qty": &e.Qty, "price": &e.Price,
		}, map[string]any{"replaces": &e.Replaces, "settled_qty": &settled}) {
			return accounting.ErrFillCorrectionHold
		}
		if settled != nil && (e.Kind != "fill" || json.Unmarshal(settled, &e.SettledQty) != nil) {
			return accounting.ErrFillCorrectionHold
		}
		f.Events = append(f.Events, e)
	}
	report, err := accounting.ReconcileFillCorrections(f)
	if err != nil {
		return err
	}
	return json.NewEncoder(out).Encode(report)
}
