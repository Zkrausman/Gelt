package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"

	"gelt/internal/execsim"
)

const feeAuditUsage = "tier3-fee-audit --profiles FILE.json [--format json|md]"

var errFeeFixture = errors.New("expected a locked, synthetic local fee profile fixture")

func decodeFeeAudit(data []byte) (execsim.FeeAudit, error) {
	var schema string
	var locked, synthetic bool
	var rows []json.RawMessage
	if !driftObject(data, map[string]any{
		"schema": &schema, "tier3_locked": &locked, "synthetic": &synthetic, "profiles": &rows,
	}, nil) || schema != "gelt.synthetic.tier3_fee_audit.v1" || !locked || !synthetic {
		return execsim.FeeAudit{}, errFeeFixture
	}
	profiles := make([]execsim.FeeProfile, len(rows))
	for i, raw := range rows {
		p := &profiles[i]
		if !driftObject(raw, map[string]any{
			"id": &p.ID, "asset": &p.Asset, "unit_usd": &p.UnitUSD, "lot_step": &p.LotStep,
			"minimum_usd": &p.MinimumUSD, "spread_bps": &p.SpreadBPS, "maker_bps": &p.MakerBPS,
			"taker_bps": &p.TakerBPS, "contracts_per_unit": &p.ContractsPerUnit, "contract_fee_usd": &p.ContractFeeUSD,
		}, nil) {
			return execsim.FeeAudit{}, errFeeFixture
		}
	}
	return execsim.AuditTier3Fees(locked, synthetic, profiles)
}

func runTier3FeeAudit(args []string, out io.Writer) error {
	var path, format string
	usage := errors.New("usage: gelt-execsim " + feeAuditUsage)
	for len(args) >= 2 {
		switch {
		case args[0] == "--profiles" && path == "" && args[1] != "":
			path = args[1]
		case args[0] == "--format" && format == "" && (args[1] == "json" || args[1] == "md"):
			format = args[1]
		default:
			return usage
		}
		args = args[2:]
	}
	if path == "" || len(args) != 0 {
		return usage
	}
	// Share the local-only, bounded, no-link fixture reader. Never echo paths.
	data, err := makerFixture(path)
	if err != nil {
		return errFeeFixture
	}
	report, err := decodeFeeAudit(data)
	if err != nil {
		return errFeeFixture
	}
	if format != "md" {
		return json.NewEncoder(out).Encode(report)
	}
	var b strings.Builder
	fmt.Fprintf(&b, "# Synthetic fee audit · %s · %s\n\ntier3_locked: %t · synthetic: %t\n\n", report.Status, report.Route, report.Locked, report.Synthetic)
	fmt.Fprintf(&b, "Account $%s · reserve $%s · breaker $%s · owner floor %s BTC\n\n", report.AccountUSD, report.ReserveUSD, report.BreakerUSD, report.Floor)
	b.WriteString("Fixture assumptions only. Each target is an independent gross notional. Fees are for two sides at a flat price. Both paths pay one full spread. Breakeven includes the exit fee on the gain.\n")
	for _, comparison := range report.Comparisons {
		p := comparison.Profile
		fmt.Fprintf(&b, "\n## %s · %s\n\nUnit $%s · lot %s · minimum $%s · spread %s bps · maker/taker %s/%s bps per side · %d contracts per unit at $%s each per side\n\n",
			p.ID, p.Asset, p.UnitUSD, p.LotStep, p.MinimumUSD, p.SpreadBPS, p.MakerBPS, p.TakerBPS, p.ContractsPerUnit, p.ContractFeeUSD)
		b.WriteString("| Target USD | Qty | Notional USD | Dust USD | Path | Fees USD | Spread USD | Total USD | Breakeven bps |\n|---:|---:|---:|---:|---|---:|---:|---:|---:|\n")
		for _, row := range comparison.Rows {
			prefix := fmt.Sprintf("| %s | %s | %s | %s |", row.TargetUSD, row.Quantity, row.NotionalUSD, row.DustUSD)
			if row.Maker == nil {
				fmt.Fprintf(&b, "%s %s | — | — | — | — |\n", prefix, row.Status)
				continue
			}
			for i, trip := range []*execsim.FeeRoundTrip{row.Maker, row.Taker} {
				fmt.Fprintf(&b, "%s %s | %s | %s | %s | %s |\n", prefix, []string{"maker", "taker"}[i],
					trip.FeesUSD, trip.SpreadUSD, trip.TotalUSD, trip.BreakevenBPS)
			}
		}
	}
	_, err = io.WriteString(out, b.String())
	return err
}
