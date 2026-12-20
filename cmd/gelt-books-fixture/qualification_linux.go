package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"time"

	"gelt/internal/books"
	"gelt/pkg/backtest"
	"gelt/pkg/rules"
)

const frozenPlan = `{
 "ConfigSHA256":"` + pin + `","Source":"synthetic-contract-fixture","Alias":"BTCUSD","Controls":"CASH+PASSIVE",
 "FrozenAt":"2025-12-01T00:00:00Z","Folds":[{"Start":"2025-12-02T01:00:00Z","End":"2025-12-02T03:00:00Z"}],
 "InitialCash":"10","Costs":{"FixedFee":"0","FeeBps":"0","BuyAdverseBps":"0","SellAdverseBps":"0"},
 "MinSamples":2,"MinNetReturnBps":50,"MaxDrawdownBps":10000,
 "Metadata":{"evidence":"synthetic contract mechanics only"}
}`
const planPin = "bb7209d84cc79afd1c23745f918e4602877b15b309dc1a164f2d91c32d8c9df6"
const tapePin = "5a1d109823e51f3f56c050336bb978a3e306504dad0ad54f9fe4b48073e30cc1"

// Origin describes the required wire shape only. None of these prices are historical.
func syntheticTape() ([]byte, error) {
	var rows []map[string]any
	for i := range 27 {
		at := time.Date(2025, 12, 1, i, 0, 0, 0, time.UTC)
		end := at.Add(time.Hour)
		price := 100
		if i == 24 {
			price = 105
		} else if i > 24 {
			price = 101
		}
		rows = append(rows, map[string]any{"Start": at, "End": end, "known_at": end, "Open": 100, "High": 106, "Low": 99, "Close": price, "Volume": 1})
	}
	return json.Marshal(map[string]any{"Source": "synthetic-contract-fixture", "Origin": "native", "Pair": books.Pair, "Rows": rows, "comment": "invented OHLCV"})
}

func qualifySmoke(packet []byte) (backtest.QualificationReceipt, error) {
	c := new(rules.Registry).Compile(packet)
	if c.Status != rules.Accepted || c.Digest != pin || c.Config.StrategyID != momentum {
		return backtest.QualificationReceipt{}, books.ErrHold
	}
	tape, err := syntheticTape()
	if err != nil {
		return backtest.QualificationReceipt{}, err
	}
	return backtest.Qualify(packet, []byte(frozenPlan), planPin, tapePin, bytes.NewReader(tape)), nil
}

func smokePlan(packet []byte, r backtest.QualificationReceipt) (books.Plan, error) {
	if r.Status != "PASS" || r.ConfigSHA256 != pin || r.PlanSHA256 != planPin || r.DatasetSHA256 != tapePin ||
		r.Source != "synthetic-contract-fixture" || r.Pair != books.Pair || r.ScoredBars != 2 || len(r.Folds) != 1 || len(r.Folds[0].Fills) != 1 {
		return books.Plan{}, fmt.Errorf("qualification %s %s: %w", r.Status, r.Reason, books.ErrHold)
	}
	fill := r.Folds[0].Fills[0]
	if fill.EvaluationBarIndex != 24 || fill.BarIndex != 25 {
		return books.Plan{}, books.ErrHold
	}
	raw, err := json.Marshal(r)
	if err != nil {
		return books.Plan{}, err
	}
	proof := books.Evidence{Strategy: momentum, ConfigSHA256: r.ConfigSHA256, ReceiptID: fmt.Sprintf("%x", sha256.Sum256(raw)), Status: r.Status, Synthetic: true}
	p := planWithProof(packet, proof)
	fixed := approval(books.Fixed, books.FixedDigest, nil, 50_000_000)
	p.Approvals = append(p.Approvals, fixed)
	policy := p.Policies[momentum]
	policy.ConfigSHA256, policy.ReceiptID = books.FixedDigest, fixed.Proof.ReceiptID
	p.Policies[books.Fixed] = policy
	p.Cap = 4 * books.Ticket
	return p, nil
}
