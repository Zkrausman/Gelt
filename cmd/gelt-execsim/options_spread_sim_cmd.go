package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"

	"gelt/internal/execsim"
)

const spreadUsage = "options-spread-sim --fixture FILE.json [--format json|md]"

var errSpreadInput = errors.New("expected a locked synthetic debit vertical fixture")

func decodeSpreadFixture(raw []byte) (execsim.OptionsSpreadReport, error) {
	var f execsim.OptionsSpreadFixture
	var schema string
	var frames []json.RawMessage
	if !driftObject(raw, map[string]any{
		"schema": &schema, "synthetic": &f.Synthetic, "tier3_locked": &f.Tier3Locked,
		"shadow_only": &f.ShadowOnly, "options_live_unlock_usd": &f.OptionsLiveUnlockUSD,
		"long_occ": &f.LongOCC, "short_occ": &f.ShortOCC, "contracts": &f.Contracts, "close_dte": &f.CloseDTE,
		"commission_per_contract_usd": &f.Commission, "regulatory_per_contract_usd": &f.Regulatory,
		"frames": &frames,
	}, nil) || schema != "gelt.synthetic.options_spread.v1" {
		return execsim.OptionsSpreadReport{}, errSpreadInput
	}
	for _, row := range frames {
		var q execsim.OptionsSpreadFrame
		if !driftObject(row, map[string]any{
			"utc_date": &q.Date, "long_bid": &q.LongBid, "long_ask": &q.LongAsk,
			"short_bid": &q.ShortBid, "short_ask": &q.ShortAsk,
		}, nil) {
			return execsim.OptionsSpreadReport{}, errSpreadInput
		}
		f.Frames = append(f.Frames, q)
	}
	return execsim.SimulateOptionsSpread(f)
}

func runOptionsSpread(args []string, out io.Writer) error {
	var path, format string
	usage := errors.New("usage: gelt-execsim " + spreadUsage)
	for len(args) >= 2 {
		switch {
		case args[0] == "--fixture" && path == "" && args[1] != "":
			path = args[1]
		case args[0] == "--format" && format == "" && (args[1] == "json" || args[1] == "md"):
			format = args[1]
		default:
			return usage
		}
		args = args[2:]
	}
	if len(args) != 0 || path == "" {
		return usage
	}
	data, err := makerFixture(path)
	if err != nil {
		return errSpreadInput
	}
	r, err := decodeSpreadFixture(data)
	if err != nil {
		return errSpreadInput
	}
	if format != "md" {
		return json.NewEncoder(out).Encode(r)
	}
	var b strings.Builder
	fmt.Fprintf(&b, "# Synthetic debit vertical · %s · %s\n\ntier3_locked: %t · shadow_only: %t · options_live_unlock_usd: %s\n\n",
		r.Status, r.Route, r.Tier3Locked, r.ShadowOnly, r.OptionsLiveUnlockUSD)
	fmt.Fprintf(&b, "Long %s · Short %s · %d contracts per leg · close_dte %d · %s\n\n", r.LongOCC, r.ShortOCC, r.Contracts, r.CloseDTE, r.CloseReason)
	b.WriteString("Invented quotes only. No executable prices or trading authority.\n\n")
	fmt.Fprintf(&b, "- Entry %s (%d DTE) · long ask $%s − short bid $%s · debit $%s\n", r.Entry.Date, r.Entry.DTE, r.Entry.LongUSD, r.Entry.ShortUSD, r.Entry.TotalUSD)
	fmt.Fprintf(&b, "- Exit %s (%d DTE) · long bid $%s − short ask $%s · credit $%s\n", r.Exit.Date, r.Exit.DTE, r.Exit.LongUSD, r.Exit.ShortUSD, r.Exit.TotalUSD)
	fmt.Fprintf(&b, "- Gross P&L $%s\n\n", r.GrossPnL)
	b.WriteString("| Stress | Commission USD | Regulatory USD | Total fees USD | Max loss USD | Max profit USD | Net P&L USD |\n|---|---:|---:|---:|---:|---:|---:|\n")
	for _, tier := range r.Tiers {
		fmt.Fprintf(&b, "| %dx | %s | %s | %s | %s | %s | %s |\n", tier.Multiplier, tier.Commission, tier.Regulatory, tier.Fees, tier.MaxLoss, tier.MaxProfit, tier.NetPnL)
	}
	_, err = io.WriteString(out, b.String())
	return err
}
