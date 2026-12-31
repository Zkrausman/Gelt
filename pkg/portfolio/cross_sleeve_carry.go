package portfolio

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"strings"

	"gelt/internal/money"
)

const (
	sweepMode  = "broker_usd_sweep"
	billMode   = "tbill_etf_carry"
	sectorMode = "bounded_sector_diversion"
)

var errCarry = errors.New("invalid synthetic cross-sleeve carry fixture")

// CarryReceipt compares the three target books at the same synthetic mark.
// The owner inventory is outside every USD book, even on a breaker bar.
type CarryReceipt struct {
	Tier3Locked     bool         `json:"tier3_locked"`
	OwnerBTCFloor   string       `json:"owner_btc_floor"`
	Segregated      bool         `json:"owner_btc_floor_segregated"`
	Equity          string       `json:"total_equity_usd"`
	Reserve         string       `json:"reserve_usd"`
	Options         string       `json:"options_usd"`
	Halted          bool         `json:"account_halted"`
	Conserved       bool         `json:"conservation_ok"`
	APY             string       `json:"sweep_apy_pct"`
	Available       string       `json:"opening_settled_idle_usd"`
	CryptoAvailable string       `json:"settled_crypto_idle_usd"`
	Required        string       `json:"crypto_entry_required_usd"`
	Reclaim         string       `json:"scheduled_reclaim_usd"`
	Latency         int          `json:"reclaim_latency_bars"`
	Selected        CarryRoute   `json:"selected"`
	Comparison      []CarryRoute `json:"mode_comparison"`
}

// CarryRoute uses gross capital budgets, not executions. Pending is a
// non-spendable subset of Free. Crypto and options are subsets of Allocated.
type CarryRoute struct {
	Mode       string `json:"mode"`
	Action     string `json:"action"`
	Allocated  string `json:"allocated_usd"`
	Crypto     string `json:"crypto_budget_usd"`
	Diverted   string `json:"diverted_usd"`
	Parked     string `json:"tbill_parked_usd"`
	Free       string `json:"free_cash_usd"`
	Pending    string `json:"unsettled_usd"`
	Sweep      string `json:"sweep_principal_usd"`
	Daily      string `json:"daily_sweep_accrual_usd"`
	Bill       string `json:"tbill_etf"`
	PerSide    int64  `json:"tbill_bps_per_side"`
	SwitchCost string `json:"tbill_switch_drag_usd"`
	RoundTrip  string `json:"tbill_round_trip_drag_usd"`
}

type carryBook struct {
	core, options, reserve, free, pending, diverted, parked, crypto money.Decimal
}

type carryInput struct {
	mode, bill         string
	active, eligible   bool
	equity, apy, ratio money.Decimal
	bps, held, minimum int64
	book               carryBook
}

func (b carryBook) allocated() money.Decimal { return b.core.Add(b.options).Add(b.crypto) }
func (b carryBook) settled() money.Decimal   { return b.free.Sub(b.pending) }

func (b carryBook) conserved(equity money.Decimal) bool {
	return b.settled().Sign() >= 0 &&
		b.allocated().Add(b.diverted).Add(b.parked).Add(b.reserve).Add(b.free) == equity
}

// Reject case aliases, duplicate or missing keys, nulls and trailing data.
// The fixture is flat. Only plain bounded decimal strings are monetary inputs.
func decodeCarry(raw []byte) (carryInput, error) {
	var in carryInput
	var schema string
	var locked, segregated bool
	b := &in.book
	fields := map[string]any{
		"schema": &schema, "tier3_locked": &locked, "owner_btc_floor_segregated": &segregated,
		"mode": &in.mode, "tbill_etf": &in.bill, "tbill_bps_per_side": &in.bps,
		"held_sessions": &in.held, "min_hold_sessions": &in.minimum,
		"crypto_active": &in.active, "uncorrelated_defensive_sector": &in.eligible,
		"total_equity_usd": &in.equity, "sweep_apy_pct": &in.apy, "max_diversion_ratio": &in.ratio,
		"core_usd": &b.core, "options_usd": &b.options, "reserve_usd": &b.reserve,
		"free_cash_usd": &b.free, "unsettled_usd": &b.pending,
		"diverted_usd": &b.diverted, "tbill_parked_usd": &b.parked,
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	if token, err := dec.Token(); err != nil || token != json.Delim('{') {
		return carryInput{}, errCarry
	}
	for dec.More() {
		key, err := dec.Token()
		name, ok := key.(string)
		if err != nil || !ok || fields[name] == nil || !decodeCarryField(dec, fields[name]) {
			return carryInput{}, errCarry
		}
		delete(fields, name)
	}
	if end, err := dec.Token(); err != nil || end != json.Delim('}') || len(fields) != 0 {
		return carryInput{}, errCarry
	}
	if _, err := dec.Token(); err != io.EOF || schema != "gelt.synthetic.cross_sleeve_carry.v1" ||
		!locked || !segregated || !in.valid() {
		return carryInput{}, errCarry
	}
	return in, nil
}

func decodeCarryField(dec *json.Decoder, dst any) bool {
	if amount, ok := dst.(*money.Decimal); ok {
		var wire money.WireDecimal
		if dec.Decode(&wire) != nil {
			return false
		}
		value, err := money.Parse(wire.String())
		*amount = value
		return err == nil && value.Sign() >= 0
	}
	var raw json.RawMessage
	return dec.Decode(&raw) == nil && string(raw) != "null" && json.Unmarshal(raw, dst) == nil
}

// Split deployable capital equally after reserve and existing options.
func (in carryInput) cryptoCap() money.Decimal {
	return in.equity.Sub(in.book.reserve).Sub(in.book.options).Quo(money.Int(2))
}

// If the core is partly in cash, protect its unused share before sizing
// any crypto-sleeve move. Pending USD cannot cover that liquid buffer.
func (in carryInput) cryptoIdle() money.Decimal {
	b := in.book
	unused := in.cryptoCap().Sub(b.core)
	if unused.Sign() <= 0 {
		return b.settled()
	}
	if unused.Cmp(b.settled()) >= 0 {
		return money.Decimal{}
	}
	return b.settled().Sub(unused)
}

func (in carryInput) valid() bool {
	b := in.book
	if !b.conserved(in.equity) || in.equity.Cmp(money.Int(50)) >= 0 && b.reserve != money.Int(50) ||
		in.equity.Cmp(money.Int(2500)) < 0 && !b.options.IsZero() {
		return false
	}
	if in.mode != sweepMode && in.mode != billMode && in.mode != sectorMode ||
		in.bill != "BIL" && in.bill != "SGOV" || in.bps != 5 && in.bps != 10 && in.bps != 15 ||
		in.minimum < 1 || in.held < 0 || in.ratio.Cmp(money.MustParse("0.50")) > 0 {
		return false
	}
	switch in.apy.String() {
	case "0", "3.5", "4.25":
	default:
		return false
	}
	// A breaker needs no tradability assumptions. Otherwise even exits
	// must clear the venue minimum. Existing marks can fall below entry size.
	if in.halted() {
		return true
	}
	for _, leg := range []money.Decimal{b.diverted, b.parked} {
		if leg.Sign() > 0 && leg.Cmp(money.Int(10)) < 0 {
			return false
		}
	}
	// A tighter cap cannot strand a prior holding on reactivation.
	if in.active {
		return true
	}
	// Sector diversion requires the remainder to be liquid, never parked.
	if b.diverted.IsZero() {
		return b.parked.Cmp(in.cryptoCap()) <= 0
	}
	return b.parked.IsZero() &&
		b.diverted.Cmp(in.cryptoIdle().Add(b.diverted).Mul(in.ratio)) <= 0
}

func (in carryInput) halted() bool { return in.equity.Cmp(money.Int(425)) <= 0 }

// Exiting a leg moves its gross mark to pending cash. Only a new fixture
// with independent settlement evidence can make it available again.
func (b *carryBook) release(amount money.Decimal) {
	b.free = b.free.Add(amount)
	b.pending = b.pending.Add(amount)
}

func (in carryInput) target(mode string, required money.Decimal) (carryBook, string) {
	b := in.book
	if in.halted() {
		b.release(b.allocated().Add(b.diverted).Add(b.parked))
		b.core, b.options, b.diverted, b.parked = money.Decimal{}, money.Decimal{}, money.Decimal{}, money.Decimal{}
		return b, "FLATTEN_TO_ZERO"
	}
	idle := in.cryptoIdle()
	if in.active {
		b.release(b.diverted.Add(b.parked))
		b.diverted, b.parked = money.Decimal{}, money.Decimal{}
		if idle.Cmp(required) < 0 {
			return b, "DEFER_CRYPTO"
		}
		b.crypto = idle
		b.free = b.free.Sub(idle)
		return b, "BUDGET_CRYPTO"
	}
	// Close incompatible legs before any fresh entry. A voluntary bill
	// switch waits out the minimum hold. Reclaim and breaker never wait.
	if !b.diverted.IsZero() && (mode != sectorMode || !in.eligible) {
		b.release(b.diverted)
		b.diverted = money.Decimal{}
	}
	if !b.parked.IsZero() && mode != billMode {
		if in.held < in.minimum {
			return b, "HOLD_TBILL"
		}
		b.release(b.parked)
		b.parked = money.Decimal{}
	}
	if b.pending != in.book.pending {
		return b, "EXIT_TO_PENDING"
	}
	switch mode {
	case billMode:
		if !b.parked.IsZero() {
			return b, "HOLD_TBILL"
		}
		if idle.Cmp(money.Int(100)) >= 0 {
			b.parked = idle
			b.free = b.free.Sub(idle)
			return b, "PARK_TBILL"
		}
	case sectorMode:
		if !b.diverted.IsZero() {
			return b, "HOLD_SECTOR"
		}
		capacity := idle.Mul(in.ratio)
		if in.eligible && capacity.Cmp(money.Int(100)) >= 0 {
			b.diverted = capacity
			b.free = b.free.Sub(capacity)
			return b, "DIVERT_DEFENSIVE"
		}
	}
	return b, "SWEEP"
}

// Keep sub-cent residuals and recurring ACT/365 quotients lossless.
func carryUSD(v money.Decimal) string {
	s := v.String()
	_, fraction, _ := strings.Cut(s, ".")
	if strings.Contains(s, "/") || len(fraction) > 2 {
		return s
	}
	return v.Fixed(2)
}

func (in carryInput) comparison(mode string, required money.Decimal) (CarryRoute, error) {
	b, action := in.target(mode, required)
	if !b.conserved(in.equity) {
		return CarryRoute{}, errCarry
	}
	principal := b.settled()
	if in.halted() {
		principal = money.Decimal{}
	}
	r := CarryRoute{
		Mode: mode, Action: action, Allocated: carryUSD(b.allocated()), Crypto: carryUSD(b.crypto),
		Diverted: carryUSD(b.diverted), Parked: carryUSD(b.parked), Free: carryUSD(b.free),
		Pending: carryUSD(b.pending), Sweep: carryUSD(principal),
		Daily:      carryUSD(principal.Mul(in.apy).Quo(money.Int(36500))),
		SwitchCost: "0.00", RoundTrip: "0.00",
	}
	if mode == billMode || !in.book.parked.IsZero() {
		r.Bill, r.PerSide = in.bill, in.bps
		rate := money.Int(in.bps).Quo(money.Int(10000))
		r.SwitchCost = carryUSD(b.parked.Sub(in.book.parked).Abs().Mul(rate))
		r.RoundTrip = carryUSD(b.parked.Mul(rate).Mul(money.Int(2)))
	}
	return r, nil
}

// RouteCrossSleeveCarry evaluates one synthetic bar. Accrual and switch
// friction are comparisons only. Neither is booked as a fill or a cash flow.
func RouteCrossSleeveCarry(raw []byte) (CarryReceipt, error) {
	if len(raw) > 256<<10 {
		return CarryReceipt{}, errCarry
	}
	in, err := decodeCarry(raw)
	if err != nil {
		return CarryReceipt{}, err
	}
	// Test the minimum crypto entry with a synthetic 50 bps cost cushion.
	required := money.Int(150).Mul(money.MustParse("1.005"))
	r := CarryReceipt{
		Tier3Locked: true, OwnerBTCFloor: "0.000207247", Segregated: true,
		Equity: carryUSD(in.equity), Reserve: carryUSD(in.book.reserve), Options: carryUSD(in.book.options),
		Halted: in.halted(), APY: in.apy.Fixed(2), Available: carryUSD(in.book.settled()),
		CryptoAvailable: carryUSD(in.cryptoIdle()), Required: carryUSD(required), Reclaim: "0.00",
	}
	if in.active && !r.Halted {
		reclaim := in.book.diverted.Add(in.book.parked)
		if !reclaim.IsZero() {
			r.Latency, r.Reclaim = 1, carryUSD(reclaim)
		}
	}
	for _, mode := range []string{sweepMode, billMode, sectorMode} {
		row, err := in.comparison(mode, required)
		if err != nil {
			return CarryReceipt{}, err
		}
		if mode == in.mode {
			r.Selected = row
		}
		r.Comparison = append(r.Comparison, row)
	}
	r.Conserved = true
	return r, nil
}
