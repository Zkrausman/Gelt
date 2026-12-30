package main

import (
	"encoding/json"
	"errors"
	"io"

	"gelt/internal/execsim"
)

const matrixUsage = "tier3-breakeven-matrix --profiles FILE.json"

func runTier3BreakevenMatrix(args []string, out io.Writer) error {
	if len(args) != 2 || args[0] != "--profiles" || args[1] == "" {
		return errors.New("usage: gelt-execsim " + matrixUsage)
	}
	data, err := makerFixture(args[1])
	if err != nil {
		return errFeeFixture
	}
	var f execsim.BreakevenFixture
	var schema string
	var profiles []json.RawMessage
	if !driftObject(data, map[string]any{
		"schema": &schema, "synthetic": &f.Synthetic, "tier3_locked": &f.Tier3Locked,
		"shadow_only": &f.ShadowOnly, "options_live_unlock_usd": &f.OptionsLiveUnlockUSD,
		"profiles": &profiles,
	}, nil) || schema != "gelt.synthetic.tier3_breakeven_matrix.v1" {
		return errFeeFixture
	}
	for _, raw := range profiles {
		var p execsim.BreakevenProfile
		if !driftObject(raw, map[string]any{
			"id": &p.ID, "market": &p.Market, "notional_usd": &p.NotionalUSD,
			"spread_bps": &p.SpreadBPS, "maker_offset_bps": &p.MakerOffsetBPS,
			"maker_bps": &p.MakerBPS, "taker_bps": &p.TakerBPS, "contract_fee_usd": &p.ContractFeeUSD,
		}, nil) {
			return errFeeFixture
		}
		f.Profiles = append(f.Profiles, p)
	}
	report, err := execsim.Tier3BreakevenMatrix(f)
	if err != nil {
		return errFeeFixture
	}
	return json.NewEncoder(out).Encode(report)
}
