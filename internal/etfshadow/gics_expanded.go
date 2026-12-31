package etfshadow

import (
	"time"

	"gelt/internal/money"
)

func ExpandedGICSSymbols() []string {
	return []string{"XLB", "XLC", "XLE", "XLF", "XLI", "XLK", "XLP", "XLRE", "XLU", "XLV", "XLY", "GLD", "IEF", "TLT", "BIL", "SGOV", "SPY"}
}

type ExpandedBar struct {
	Bar
	High money.Decimal `json:"h"`
	Low  money.Decimal `json:"l"`
}

type ExpandedFixture struct {
	Source      string                   `json:"source"`
	Route       string                   `json:"route"`
	Tier3Locked bool                     `json:"tier3_locked"`
	MinHold     int                      `json:"min_hold"`
	CashPark    string                   `json:"cash_park"`
	Bars        map[string][]ExpandedBar `json:"bars"`
}

type ExpandedDecision struct {
	Decision
	Veto   bool `json:"spy_veto"`
	Halted bool `json:"breaker_halted"`
}

type ExpandedBook struct {
	Source      string             `json:"source"`
	Route       string             `json:"route"`
	Tier3Locked bool               `json:"tier3_locked"`
	Status      string             `json:"status"`
	MinHold     int                `json:"min_hold"`
	CashPark    string             `json:"cash_park"`
	Sleeve      money.Decimal      `json:"etf_cap_usd"`
	Reserve     money.Decimal      `json:"reserve_usd"`
	Breaker     money.Decimal      `json:"breaker_usd"`
	BPS         int64              `json:"bps"`
	Decisions   []ExpandedDecision `json:"decisions"`
	Equity      money.Decimal      `json:"etf_equity_usd"`
}

// Synthetic weekdays, not the forward collector's exchange calendar. Verify
// the entire panel, including warmup and unused parks, before scoring.
func (f ExpandedFixture) panel() (Tape, error) {
	spy := f.Bars["SPY"]
	symbols := ExpandedGICSSymbols()
	if f.Source != "synthetic" || f.Route != Route || !f.Tier3Locked || f.MinHold < 0 ||
		(f.CashPark != "" && f.CashPark != "BIL" && f.CashPark != "SGOV") ||
		len(f.Bars) != len(symbols) || len(spy) < 200 {
		return Tape{}, errTape
	}
	cutoff := time.Date(2025, 9, 11, 0, 0, 0, 0, time.UTC)
	next := spy[0].At.UTC()
	if next.IsZero() || next.Year() < 1 || next != next.Truncate(24*time.Hour) || next.Weekday() == time.Saturday || next.Weekday() == time.Sunday {
		return Tape{}, errTape
	}
	t := Tape{Bars: make(map[string][]Bar), Route: Route, Tier3Locked: true}
	for _, s := range symbols {
		if len(f.Bars[s]) != len(spy) {
			return Tape{}, errTape
		}
		t.Bars[s] = make([]Bar, len(spy))
	}
	for i := range spy {
		if !next.Before(cutoff) {
			return Tape{}, errTape
		}
		for _, s := range symbols {
			r := f.Bars[s][i]
			if !r.At.Equal(next) || !r.Open.Valid() || !r.Close.Valid() || !r.High.Valid() || !r.Low.Valid() ||
				r.Low.Sign() <= 0 || r.Low.Cmp(r.Open) > 0 || r.Low.Cmp(r.Close) > 0 ||
				r.High.Cmp(r.Open) < 0 || r.High.Cmp(r.Close) < 0 {
				return Tape{}, errTape
			}
			t.Bars[s][i] = Bar{At: next, Open: r.Open, Close: r.Close}
		}
		next = next.AddDate(0, 0, 1)
		if next.Weekday() == time.Saturday {
			next = next.AddDate(0, 0, 2)
		}
	}
	return t, nil
}

func (t Tape) expandedWinner(i int) string {
	var best money.Decimal
	var target string
	for _, s := range ExpandedGICSSymbols() {
		if s == "SPY" || s == "BIL" || s == "SGOV" {
			continue
		}
		score := lowVolScore(t.Bars[s], i)
		if score.Cmp(best) > 0 || score == best && s < target {
			best, target = score, s
		}
	}
	return target
}

// SimulateExpandedLowVol keeps the reserve and the other $225 sleeve outside
// position.cash. Neither can fund a purchase, fees or recovery from losses.
func SimulateExpandedLowVol(f ExpandedFixture) (ExpandedBook, error) {
	t, err := f.panel()
	if err != nil {
		return ExpandedBook{}, err
	}
	b := ExpandedBook{
		Source: f.Source, Route: Route, Tier3Locked: true, Status: "NOT_QUALIFIED",
		MinHold: f.MinHold, CashPark: f.CashPark, Sleeve: money.Int(225),
		Reserve: money.Int(50), Breaker: money.Int(425), BPS: 10,
	}
	rate := money.Int(b.BPS).Quo(money.Int(10000))
	p := position{cash: b.Sleeve}
	peak, halted := money.Int(500), false
	outside := b.Reserve.Add(money.Int(225))
	threshold := money.MustParse("0.85")
	mark := func(equity money.Decimal) {
		nav := outside.Add(equity)
		if nav.Cmp(peak) > 0 {
			peak = nav
		}
		halted = halted || nav.Cmp(b.Breaker) <= 0 || nav.Cmp(peak.Mul(threshold)) <= 0
	}
	spy := t.Bars["SPY"]
	var sum money.Decimal
	for i, bar := range spy {
		sum = sum.Add(bar.Close)
		if i >= 200 {
			sum = sum.Sub(spy[i-200].Close)
		}
		if i < 199 {
			continue
		}
		b.Equity = p.cash
		if p.held != "" {
			b.Equity = b.Equity.Add(p.shares.Mul(t.Bars[p.held][i].Close))
		}
		if !b.Equity.Valid() {
			return ExpandedBook{}, errTape
		}
		mark(b.Equity)
		d := ExpandedDecision{Veto: bar.Close.Mul(money.Int(200)).Cmp(sum) <= 0}
		d.Signal = bar.At
		if !halted {
			if d.Veto {
				d.Target = f.CashPark
			} else {
				d.Target = t.expandedWinner(i)
				if d.Target != "" && p.held != "" && p.held != f.CashPark && i+1-p.entered < f.MinHold {
					d.Target = p.held
				}
			}
		}
		if j := i + 1; j < len(spy) {
			d.Execution = &spy[j].At
			before := p.cash
			// An opening gap or exit fee can trip the breaker before a
			// replacement buy. Preserve the original close signal in Target.
			if p.held != "" {
				mark(p.cash.Add(p.shares.Mul(t.Bars[p.held][j].Open)))
				if halted || p.held != d.Target {
					var exit Decision
					p.fill(t, j, b.Sleeve, rate, &exit)
					d.Sold, d.Fees = exit.Sold, exit.Fees
					mark(p.cash)
				}
			}
			if !halted && p.held == "" && d.Target != "" {
				entry := Decision{Target: d.Target}
				// Stage the buy so its fee cannot open exposure across a halt.
				proposed := p
				proposed.fill(t, j, b.Sleeve, rate, &entry)
				mark(proposed.cash.Add(entry.Bought))
				if !halted {
					p = proposed
					d.Bought, d.Fees = entry.Bought, d.Fees.Add(entry.Fees)
				}
			}
			if !p.cash.Valid() || !p.shares.Valid() || !d.Sold.Valid() || !d.Fees.Valid() ||
				p.cash.Sign() < 0 || p.shares.Sign() < 0 || d.Bought.Cmp(b.Sleeve) > 0 ||
				before.Add(d.Sold).Sub(d.Bought).Sub(d.Fees) != p.cash || d.Sold.Add(d.Bought).Mul(rate) != d.Fees {
				return ExpandedBook{}, errTape
			}
		}
		d.Cash, d.Shares, d.Held, d.Halted = p.cash, p.shares, p.held, halted
		b.Decisions = append(b.Decisions, d)
	}
	return b, nil
}
