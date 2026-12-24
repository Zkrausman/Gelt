package etfshadow

import (
	"time"

	"gelt/internal/money"
)

// lowVolScore includes the signal close at i. The corresponding barbell
// decision is at the following open, i+1. Simulate validates every bar.
func lowVolScore(rows []Bar, i int) money.Decimal {
	const horizon, days = 120, 20
	if i < horizon || i >= len(rows) {
		return money.Decimal{}
	}
	one := money.Int(1)
	gain := rows[i].Close.Quo(rows[i-horizon].Close).Sub(one)
	if gain.Sign() <= 0 {
		return money.Decimal{}
	}
	var sum, squares money.Decimal
	for j := i - days + 1; j <= i; j++ {
		r := rows[j].Close.Quo(rows[j-1].Close).Sub(one)
		sum = sum.Add(r)
		squares = squares.Add(r.Mul(r))
	}
	variance := money.Int(days).Mul(squares).Sub(sum.Mul(sum)).Quo(money.Int(days * days))
	if variance.Sign() <= 0 {
		return money.Decimal{}
	}
	return gain.Mul(gain).Quo(variance)
}

func (t Tape) lowVolWinner(i int) string {
	var best money.Decimal
	var target string
	for _, symbol := range Symbols() {
		if symbol == "SPY" {
			continue
		}
		score := lowVolScore(t.Bars[symbol], i)
		if score.Cmp(best) > 0 || score == best && symbol < target {
			best, target = score, symbol
		}
	}
	return target
}

// SimulateLowVol runs the macro6_lowvol_60 companion. Simulate owns the
// Sessions calendar checks, fee grid, rebalance dates and SPY benchmark.
// Retain only that schedule and benchmark, never its trades or balances.
func SimulateLowVol(t Tape, now time.Time) ([]Book, error) {
	books, err := Simulate(t, now)
	if err != nil {
		return nil, err
	}
	targets := make([]string, len(books[0].Decisions))
	for j := range targets {
		targets[j] = t.lowVolWinner(120 + 5*j)
	}
	for k := range books {
		b := &books[k]
		p := position{cash: b.Sleeve}
		rate := money.Int(b.BPS).Quo(money.Int(10000))
		for j, prior := range b.Decisions {
			d := Decision{Signal: prior.Signal, Execution: prior.Execution, Target: targets[j]}
			if d.Execution != nil {
				cash := p.cash
				p.fill(t, 121+5*j, b.Sleeve, rate, &d)
				if p.cash.Sign() < 0 || p.shares.Sign() < 0 || !p.cash.Valid() || !p.shares.Valid() ||
					cash.Add(d.Sold).Sub(d.Bought).Sub(d.Fees) != p.cash || d.Fees != d.Sold.Add(d.Bought).Mul(rate) {
					return nil, errTape
				}
			}
			d.Cash, d.Shares, d.Held = p.cash, p.shares, p.held
			b.Decisions[j] = d
		}
		b.Equity = p.cash
		if p.held != "" {
			rows := t.Bars[p.held]
			b.Equity = b.Equity.Add(p.shares.Mul(rows[len(rows)-1].Close))
		}
		if !b.Equity.Valid() || !b.SPYEquity.Valid() {
			return nil, errTape
		}
	}
	return books, nil
}
