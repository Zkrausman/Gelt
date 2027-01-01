package portfolio

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"strings"

	"gelt/internal/money"
)

var errAfterTaxCarry = errors.New("invalid synthetic after-tax carry fixture")

// AfterTaxCarryReport compares a synthetic USD sweep with one BIL or SGOV
// scenario. BreakevenDays is the exact crossing, or nil for no payback.
type AfterTaxCarryReport struct {
	Tier3Locked   bool          `json:"tier3_locked"`
	HoldDays      int64         `json:"hold_days"`
	Sweep         CarryReturn   `json:"sweep"`
	TBill         CarryReturn   `json:"tbill"`
	RoundTripUSD  money.Decimal `json:"round_trip_usd"`
	BreakevenDays *string       `json:"breakeven_days"`
	Winner        string        `json:"winner"`
}

// CarryReturn annualizes the net holding-period return linearly on ACT/365.
type CarryReturn struct {
	NetCarryUSD money.Decimal `json:"net_carry_usd"`
	NetAPY      money.Decimal `json:"annualized_net_apy"`
}

type afterTaxInput struct {
	principal, sweep, yield, expense, bps money.Decimal
	federal, state, exempt                money.Decimal
	days                                  int64
	locked                                bool
}

// Consume each required key exactly once. Decode directly into exact decimals
// so neither numeric nor quoted rates ever pass through float64.
func decodeAfterTax(raw []byte) (afterTaxInput, error) {
	var in afterTaxInput
	fields := map[string]any{
		"principal_usd": &in.principal, "sweep_apy": &in.sweep, "tbill_yield": &in.yield,
		"tbill_expense_ratio": &in.expense, "round_trip_bps": &in.bps,
		"federal_tax_rate": &in.federal, "state_tax_rate": &in.state,
		"treasury_exempt_pct": &in.exempt, "hold_days": &in.days, "tier3_locked": &in.locked,
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	if tok, err := dec.Token(); err != nil || tok != json.Delim('{') {
		return in, errAfterTaxCarry
	}
	for dec.More() {
		key, err := dec.Token()
		name, ok := key.(string)
		if err != nil || !ok || fields[name] == nil || dec.Decode(fields[name]) != nil {
			return in, errAfterTaxCarry
		}
		delete(fields, name)
	}
	if tok, err := dec.Token(); err != nil || tok != json.Delim('}') || len(fields) != 0 {
		return in, errAfterTaxCarry
	}
	if _, err := dec.Token(); err != io.EOF || !in.locked || in.days <= 0 || in.principal.Sign() <= 0 {
		return in, errAfterTaxCarry
	}
	for _, d := range []money.Decimal{in.principal, in.bps, in.sweep, in.yield, in.expense, in.federal, in.state, in.exempt} {
		if d.Sign() < 0 || len(d.String()) > 128 || strings.Contains(d.String(), "/") {
			return in, errAfterTaxCarry
		}
	}
	one := money.Int(1)
	if in.bps.Cmp(money.Int(10000)) > 0 || in.sweep.Cmp(one) > 0 || in.yield.Cmp(one) > 0 ||
		in.expense.Cmp(one) > 0 || in.federal.Cmp(one) > 0 || in.state.Cmp(one) > 0 || in.exempt.Cmp(one) > 0 {
		return in, errAfterTaxCarry
	}
	return in, nil
}

// Tax positive income only. Add the two assumed marginal rates up to
// 100% of income. An expense shortfall earns no synthetic tax credit.
func afterTaxRate(income, federal, state money.Decimal) money.Decimal {
	if income.Sign() <= 0 {
		return income
	}
	retained := money.Int(1).Sub(federal).Sub(state)
	if retained.Sign() <= 0 {
		return money.Decimal{}
	}
	return income.Mul(retained)
}

// CompareAfterTaxCarry evaluates only the supplied assumptions. Expense
// reduces annual yield before tax. Round-trip cost is a single after-tax
// debit, independent of holding time and excluded from the daily spread.
func CompareAfterTaxCarry(raw []byte) (AfterTaxCarryReport, error) {
	if len(raw) > 256<<10 {
		return AfterTaxCarryReport{}, errAfterTaxCarry
	}
	in, err := decodeAfterTax(raw)
	if err != nil {
		return AfterTaxCarryReport{}, err
	}
	sweep := afterTaxRate(in.sweep, in.federal, in.state)
	billState := in.state.Mul(money.Int(1).Sub(in.exempt))
	bill := afterTaxRate(in.yield.Sub(in.expense), in.federal, billState)
	cost := in.bps.Quo(money.Int(10000))
	years := money.Int(in.days).Quo(money.Int(365))
	net := func(rate, drag money.Decimal) CarryReturn {
		gain := rate.Mul(years).Sub(drag)
		return CarryReturn{NetCarryUSD: in.principal.Mul(gain), NetAPY: gain.Quo(years)}
	}
	r := AfterTaxCarryReport{
		Tier3Locked: true, HoldDays: in.days, Winner: "tie",
		Sweep: net(sweep, money.Decimal{}), TBill: net(bill, cost),
		RoundTripUSD: in.principal.Mul(cost),
	}
	spread := bill.Sub(sweep)
	// A tiny positive spread can put the day count beyond the magnitude
	// allowed for journal amounts. Keep this duration as exact decimal or
	// fraction text without widening the money wire format.
	if spread.Sign() > 0 {
		days := cost.Mul(money.Int(365)).Quo(spread).String()
		r.BreakevenDays = &days
	} else if spread.IsZero() && cost.IsZero() {
		zero := "0"
		r.BreakevenDays = &zero
	}
	switch r.TBill.NetCarryUSD.Cmp(r.Sweep.NetCarryUSD) {
	case -1:
		r.Winner = "sweep"
	case 1:
		r.Winner = "tbill"
	}
	return r, nil
}
