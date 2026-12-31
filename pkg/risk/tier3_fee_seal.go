package risk

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"

	"gelt/internal/money"
)

var errFeeSeal = errors.New("invalid synthetic Tier 3 fee audit seal")

type feeEvidence struct {
	Schema               string      `json:"schema"`
	Synthetic            bool        `json:"synthetic"`
	Tier3Locked          bool        `json:"tier3_locked"`
	OptionsLiveUnlockUSD string      `json:"options_live_unlock_usd"`
	Route                string      `json:"route"`
	Status               string      `json:"status"`
	LiveAllocated        string      `json:"live_allocated"`
	OwnerBTCFloor        string      `json:"owner_btc_floor"`
	ReserveUSD           string      `json:"small500_reserve_usd"`
	BreakerUSD           string      `json:"small500_breaker_usd"`
	Options              packageCost `json:"fixed_options_comparison"`
	Maker                feeScenario `json:"maker"`
	Taker                feeScenario `json:"taker"`
	Carry                []carryEdge `json:"carry"`
}

type packageCost struct {
	DebitUSD         string `json:"debit_usd"`
	ContractsPerSide int    `json:"contracts_per_side"`
	FeeUSD           string `json:"fee_per_contract_usd"`
	SpreadBPS        string `json:"round_trip_spread_bps"`
	CostUSD          string `json:"round_trip_cost_usd"`
	BreakevenBPS     string `json:"breakeven_bps"`
}

type feeScenario struct {
	Venue        VenueFeeReport `json:"venue"`
	CryptoFeeBPS string         `json:"crypto_fee_bps_per_side"`
	EqualCostUSD string         `json:"equal_cost_equity_usd"`
	Scaling      []feeScale     `json:"scaling"`
}

type feeScale struct {
	EquityUSD    string `json:"equity_usd"`
	SleeveUSD    string `json:"per_sleeve_usd"`
	CostUSD      string `json:"barbell_round_trip_usd"`
	NetUSD       string `json:"barbell_net_return_basis_usd"`
	BreakevenBPS string `json:"barbell_breakeven_bps"`
	BarbellBPS   string `json:"barbell_cost_bps_of_equity"`
	OptionsBPS   string `json:"fixed_options_cost_bps_of_equity"`
	GapUSD       string `json:"options_minus_barbell_usd"`
}

type carryEdge struct {
	CashUSD    string `json:"cash_usd"`
	Days       int64  `json:"hold_days"`
	SweepBPS   string `json:"sweep_annual_bps"`
	BillBPS    string `json:"tbill_net_annual_bps"`
	CostBPS    string `json:"cost_bps_per_side"`
	Difference string `json:"net_difference_usd_x365"`
	Preferred  string `json:"preferred"`
}

// GenerateTier3FeeSeal rebuilds the fixed synthetic comparison. Its digest
// covers the compact evidence object, including locks and schema, before the
// sha256 field is appended. No account or caller-supplied terms are trusted.
func GenerateTier3FeeSeal() ([]byte, error) {
	e := feeEvidence{
		Schema: "gelt.synthetic.tier3_fee_audit.seal.v1", Synthetic: true,
		Tier3Locked: true, OptionsLiveUnlockUSD: "2500.00",
		Route: "ROUTE_SHADOW_ONLY", Status: "NOT_QUALIFIED", LiveAllocated: "0.00",
		OwnerBTCFloor: "0.000207247", ReserveUSD: "50.00", BreakerUSD: "425.00",
	}
	// One fixed FLEET-875 debit package at every equity. This is a fee
	// comparison only. No contract selection, pricing or sizing takes place.
	debit, fee, spread := money.Int(105), money.MustParse("0.65"), money.Int(20)
	scale := money.Int(10000)
	cost := fee.Mul(money.Int(4)).Add(debit.Mul(spread).Quo(scale))
	e.Options = packageCost{debit.String(), 2, fee.String(), spread.String(),
		cost.String(), cost.Mul(scale).Quo(debit).String()}
	var err error
	if e.Maker, err = e.scenario(12, 10, cost); err != nil {
		return nil, err
	}
	if e.Taker, err = e.scenario(27, 25, cost); err != nil {
		return nil, err
	}
	for _, days := range []int64{72, 73, 74} {
		e.Carry = append(e.Carry, feeCarry(days))
	}
	return e.seal()
}

func (e feeEvidence) seal() ([]byte, error) {
	body, err := json.Marshal(e)
	if err != nil {
		return nil, err
	}
	sum := sha256.Sum256(body)
	return json.Marshal(struct {
		feeEvidence
		Digest string `json:"sha256"`
	}{e, hex.EncodeToString(sum[:])})
}

// VerifyTier3FeeSeal requires the entire regenerated canonical document, not
// just a self-consistent hash. Only the CLI's optional final LF may differ.
func VerifyTier3FeeSeal(raw []byte) error {
	if len(raw) == 0 || len(raw) > Tier3FixtureLimit {
		return errFeeSeal
	}
	want, err := GenerateTier3FeeSeal()
	if err != nil || !bytes.Equal(bytes.TrimSuffix(raw, []byte("\n")), want) {
		return errFeeSeal
	}
	return nil
}

func (e feeEvidence) scenario(current, candidate int64, fixed money.Decimal) (feeScenario, error) {
	// Probe boundary exits with the actual FLEET-904 gate. The candidate
	// spreads are half the round-trip charge, and ETF commission is zero.
	profile := func(rate int64) string {
		return fmt.Sprintf(`{"tier3_locked":%t,"owner_btc_floor":%q,"account_drawdown_halt_usd":%q,"cash_reserve_usd":%q,
			"crypto":{"fee_bps":"%d","spread_bps":"2","min_order_usd":"10","settlement_days":0},
			"etf":{"fee_bps":"0","spread_bps":"1","min_order_usd":"1","settlement_days":1}}`,
			e.Tier3Locked, e.OwnerBTCFloor, e.BreakerUSD, e.ReserveUSD, rate)
	}
	input := `{"schema":"gelt.synthetic.venue_fee_regression.v1","crypto_exit_usd":"10","etf_exit_usd":"1","current":` +
		profile(current) + `,"candidate":` + profile(candidate) + `}`
	v := EvaluateVenueFeeRegression([]byte(input))
	if v.Status != "PASS" || !v.Tier3Locked || v.Crypto == nil || v.ETF == nil {
		return feeScenario{}, errFeeSeal
	}
	crypto, err := money.Parse(v.Crypto.Candidate.DragBPS)
	if err != nil {
		return feeScenario{}, errFeeSeal
	}
	etf, err := money.Parse(v.ETF.Candidate.DragBPS)
	if err != nil || crypto.Add(etf).Sign() <= 0 {
		return feeScenario{}, errFeeSeal
	}
	scale, rate := money.Int(10000), money.Int(candidate)
	// FLEET-904 prices both fees and spread on each gross exit. With the
	// same return on both sleeves, all one-way drag grows with that move.
	exitDrag := crypto.Add(etf).Quo(scale)
	roundTrip := exitDrag.Mul(money.Int(2))
	equal := fixed.Mul(money.Int(500)).Quo(money.Int(225).Mul(roundTrip))
	s := feeScenario{Venue: v, CryptoFeeBPS: rate.String(), EqualCostUSD: equal.String()}
	for n := int64(1); n <= 5; n++ {
		equity, sleeve := money.Int(500*n), money.Int(225*n)
		cost := sleeve.Mul(roundTrip)
		net := sleeve.Mul(money.Int(2).Sub(exitDrag))
		s.Scaling = append(s.Scaling, feeScale{
			EquityUSD: equity.String(), SleeveUSD: sleeve.String(), CostUSD: cost.String(), NetUSD: net.String(),
			BreakevenBPS: cost.Mul(scale).Quo(net).String(), BarbellBPS: cost.Mul(scale).Quo(equity).String(),
			OptionsBPS: fixed.Mul(scale).Quo(equity).String(), GapUSD: fixed.Sub(cost).String(),
		})
	}
	return s, nil
}

// FLEET-919 uses simple ACT/365 and charges each side on the same cash.
// Retain the common denominator so a sub-cent advantage survives a tie.
func feeCarry(days int64) carryEdge {
	cash, sweep, bill, side := money.Int(50), money.Int(350), money.Int(450), money.Int(10)
	delta := bill.Sub(sweep).Mul(money.Int(days)).Sub(side.Mul(money.Int(2 * 365)))
	edge := cash.Mul(delta).Quo(money.Int(10000))
	preferred := "broker_usd_sweep"
	if edge.Sign() > 0 {
		preferred = "tbill_etf"
	}
	return carryEdge{cash.String(), days, sweep.String(), bill.String(), side.String(), edge.String(), preferred}
}
