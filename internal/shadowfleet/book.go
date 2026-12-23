package shadowfleet

import (
	"errors"
	"math/big"
	"slices"
	"time"

	"gelt/pkg/rules"
)

type allocationSignal func([]rules.HourV5, time.Time) ([]rules.AllocationV51, error)

// The forward book indexes its pending targets by leg at the next open.
// V52 sorts output rows, but the numerator of a pair must remain first.
func allocationV52(rule rules.V52) allocationSignal {
	state, symbols := rule.NewState(), rule.Symbols()
	return func(frame []rules.HourV5, at time.Time) ([]rules.AllocationV51, error) {
		rows, err := state.Observe(frame, at)
		if err != nil {
			return nil, err
		}
		if len(rows) != len(symbols) {
			return nil, errInvariant
		}
		targets := make([]rules.AllocationV51, len(symbols))
		for _, row := range rows {
			i := slices.Index(symbols, row.Symbol)
			if i < 0 || targets[i].Symbol != "" {
				return nil, errInvariant
			}
			targets[i] = rules.AllocationV51{Symbol: row.Symbol, Weight: row.Weight, Stopped: row.Stopped}
		}
		return targets, nil
	}
}

type position struct {
	Symbol, Regime                                                        string
	Initial, Cash, Qty, Basis, Realized, Unrealized, Fees, Turnover, Mark *big.Rat
}

type State struct {
	ID                              string `json:"strategy_id"`
	Mode                            string `json:"mode"`
	Config                          string
	TradeFrom                       time.Time `json:"trade_from"`
	Last                            time.Time `json:"bar_ts"`
	Initial, Equity, Peak, Drawdown *big.Rat
	Legs                            []position
	Bars                            int
	Freshness                       string
}

type book struct {
	State
	fee, slip int64
	signals   []signal
	halted    bool
}

type fill struct {
	Symbol, Side                                    string
	Price, Qty, Gross, FeeUSD, SlippageUSD, DustUSD *big.Rat
}

func mul(x, y *big.Rat) *big.Rat { return new(big.Rat).Mul(x, y) }
func add(x, y *big.Rat) *big.Rat { return new(big.Rat).Add(x, y) }
func sub(x, y *big.Rat) *big.Rat { return new(big.Rat).Sub(x, y) }
func floor(x *big.Rat, scale int64) *big.Rat {
	n := new(big.Int).Mul(x.Num(), big.NewInt(scale))
	return new(big.Rat).SetFrac(n.Quo(n, x.Denom()), big.NewInt(scale))
}
func (p position) value() *big.Rat { return add(p.Cash, mul(p.Qty, p.Mark)) }
func (p position) valid() bool {
	return p.Cash.Sign() >= 0 && p.Qty.Sign() >= 0 && p.Basis.Sign() >= 0 &&
		add(p.Cash, p.Basis).Cmp(add(p.Initial, p.Realized)) == 0 &&
		p.value().Cmp(add(add(p.Initial, p.Realized), p.Unrealized)) == 0
}

var errInvariant = errors.New("conservation failure")

// All-in or flat. Fees come from receipts, with separate rounding dust.
func (p *position) trade(long bool, open *big.Rat, fee, slip int64) (*fill, error) {
	minUSD := big.NewRat(10, 1)
	f := &fill{Symbol: p.Symbol}
	before := add(p.Cash, mul(p.Qty, open))
	if long {
		if p.Cash.Cmp(minUSD) < 0 {
			return nil, nil
		}
		f.Side = "buy"
		f.Price = mul(open, big.NewRat(10000+slip, 10000))
		f.Gross = p.Cash
		f.FeeUSD = mul(f.Gross, big.NewRat(fee, 10000))
		net := sub(f.Gross, f.FeeUSD)
		f.Qty = floor(new(big.Rat).Quo(net, f.Price), 1e9)
		if f.Qty.Sign() == 0 {
			return nil, nil
		}
		f.DustUSD = sub(net, mul(f.Qty, f.Price))
		p.Cash = new(big.Rat)
		p.Basis = add(p.Basis, f.Gross)
		p.Qty = add(p.Qty, f.Qty)
	} else {
		f.Side = "sell"
		f.Price = mul(open, big.NewRat(10000-slip, 10000))
		f.Qty = p.Qty
		f.Gross = mul(f.Qty, f.Price)
		if f.Gross.Cmp(minUSD) < 0 {
			return nil, nil
		}
		f.FeeUSD = mul(f.Gross, big.NewRat(fee, 10000))
		net := sub(f.Gross, f.FeeUSD)
		receipt := floor(net, 1e6)
		f.DustUSD = sub(net, receipt)
		p.Cash = add(p.Cash, receipt)
		p.Realized = add(p.Realized, sub(receipt, p.Basis))
		p.Qty = new(big.Rat)
		p.Basis = new(big.Rat)
	}
	f.SlippageUSD = mul(f.Qty, new(big.Rat).Abs(sub(open, f.Price)))
	p.Fees = add(p.Fees, f.FeeUSD)
	p.Turnover = add(p.Turnover, f.Gross)
	after := add(p.Cash, mul(p.Qty, open))
	if sub(before, after).Cmp(add(add(f.FeeUSD, f.DustUSD), f.SlippageUSD)) != 0 {
		return nil, errInvariant
	}
	return f, nil
}

func (s State) check() error {
	equity, initial := new(big.Rat), new(big.Rat)
	for _, p := range s.Legs {
		if !p.valid() {
			return errInvariant
		}
		equity.Add(equity, p.value())
		initial.Add(initial, p.Initial)
	}
	if equity.Cmp(s.Equity) != 0 || initial.Cmp(s.Initial) != 0 || s.Peak.Cmp(equity) < 0 {
		return errInvariant
	}
	return nil
}

func (b *book) step(bars []Bar) (State, []fill, error) {
	next := b.State
	if len(bars) != len(b.Legs) || b.check() != nil {
		return State{}, nil, errInvariant
	}
	next.Legs = append([]position(nil), b.Legs...)
	next.Last = bars[0].T
	next.Bars++
	next.Equity = new(big.Rat)
	next.Freshness = "current"
	var fills []fill
	for i, bar := range bars {
		p := &next.Legs[i]
		if !bar.validFor(b.interval()) || bar.Symbol != p.Symbol || !bar.T.Equal(next.Last) || !b.next().Equal(bar.T) {
			return State{}, nil, errors.New("invalid bar sequence")
		}
		long, regime, err := b.signals[i].observe(bar)
		if err != nil {
			return State{}, nil, err
		}
		p.Regime = regime
		f, err := p.trade(long && !bar.T.Before(b.TradeFrom), number(bar.O), b.fee, b.slip)
		if err != nil {
			return State{}, nil, err
		}
		// A v5 entry/exit changes its hold and cooldown latches. Never
		// continue with a simulated position that the ledger could not fill.
		if b.signals[i].v5 != nil && long != (p.Qty.Sign() > 0) {
			return State{}, nil, errors.New("hourly transition below execution minimum")
		}
		if f != nil {
			fills = append(fills, *f)
		}
		p.Mark = number(bar.C)
		p.Unrealized = sub(mul(p.Qty, p.Mark), p.Basis)
		next.Equity.Add(next.Equity, p.value())
	}
	if next.Equity.Cmp(next.Peak) > 0 {
		next.Peak = next.Equity
	}
	dd := new(big.Rat).Quo(sub(next.Peak, next.Equity), next.Peak)
	if dd.Cmp(next.Drawdown) > 0 {
		next.Drawdown = dd
	}
	return next, fills, next.check()
}
