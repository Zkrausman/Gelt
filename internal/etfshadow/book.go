package etfshadow

import (
	"time"

	"gelt/internal/money"
)

const Route = "ROUTE_SHADOW_ONLY"

func Symbols() []string { return []string{"GLD", "QQQ", "SMH", "TLT", "XLE", "SPY"} }

type Bar struct {
	At    time.Time     `json:"t"`
	Open  money.Decimal `json:"o"`
	Close money.Decimal `json:"c"`
}

type Tape struct {
	Calendar    string           `json:"calendar"`
	AsOf        time.Time        `json:"as_of"`
	Tier3Locked bool             `json:"tier3_locked"`
	Route       string           `json:"route"`
	Bars        map[string][]Bar `json:"bars"`
}

type Decision struct {
	Signal    time.Time     `json:"signal_session"`
	Target    string        `json:"target"`
	Execution *time.Time    `json:"execution_session,omitempty"`
	Sold      money.Decimal `json:"sold_notional"`
	Bought    money.Decimal `json:"bought_notional"`
	Fees      money.Decimal `json:"fees"`
	Cash      money.Decimal `json:"cash"`
	Shares    money.Decimal `json:"shares"`
	Held      string        `json:"held"`
}

type Book struct {
	Sleeve    money.Decimal `json:"sleeve"`
	BPS       int64         `json:"bps"`
	Decisions []Decision    `json:"decisions"`
	Equity    money.Decimal `json:"equity"`
	SPYEquity money.Decimal `json:"spy_equity"`
}

func Simulate(t Tape, now time.Time) ([]Book, error) {
	dates, err := Sessions(t.AsOf)
	if err != nil || t.AsOf.After(now) || t.Calendar != Calendar || !t.Tier3Locked || t.Route != Route || len(t.Bars) != len(Symbols()) {
		return nil, errTape
	}
	for _, s := range Symbols() {
		rows := t.Bars[s]
		if len(rows) != len(dates) {
			return nil, errTape
		}
		for i, row := range rows {
			if !row.At.Equal(dates[i]) || !row.Open.Valid() || !row.Close.Valid() || row.Open.Sign() <= 0 || row.Close.Sign() <= 0 {
				return nil, errTape
			}
		}
	}
	var books []Book
	for _, cap := range []int64{225, 450} {
		for _, bps := range []int64{5, 10, 15} {
			books = append(books, t.replay(dates, money.Int(cap), bps))
		}
	}
	return books, nil
}

func (t Tape) winner(i int) string {
	best := money.Int(1)
	target := ""
	for _, symbol := range Symbols() {
		if symbol == "SPY" {
			continue
		}
		rows := t.Bars[symbol]
		ratio := rows[i].Close.Quo(rows[i-120].Close)
		if ratio.Cmp(best) > 0 || ratio == best && symbol < target {
			best, target = ratio, symbol
		}
	}
	return target
}

type position struct {
	cash, shares money.Decimal
	held         string
	entered      int
}

// Never resize a retained winner or block a liquidation with entry limits.
func (p *position) fill(t Tape, i int, cap, rate money.Decimal, d *Decision) {
	if p.held == d.Target || p.held != "" && i-p.entered < 1 {
		return
	}
	if p.held != "" {
		d.Sold = p.shares.Mul(t.Bars[p.held][i].Open)
		d.Fees = d.Sold.Mul(rate)
		p.cash = p.cash.Add(d.Sold).Sub(d.Fees)
		p.held, p.shares = "", money.Int(0)
	}
	if d.Target == "" {
		return
	}
	budget := p.cash
	if budget.Cmp(cap) > 0 {
		budget = cap
	}
	notional := budget.Quo(money.Int(1).Add(rate))
	if !entryAllowed(notional, p.shares.Mul(t.Bars[d.Target][i].Open)) {
		return
	}
	d.Bought = notional
	d.Fees = d.Fees.Add(notional.Mul(rate))
	p.cash = p.cash.Sub(budget)
	p.held, p.shares, p.entered = d.Target, notional.Quo(t.Bars[d.Target][i].Open), i
}

func entryAllowed(target, current money.Decimal) bool {
	return target.Cmp(money.Int(100)) >= 0 && target.Sub(current).Cmp(money.Int(25)) >= 0
}

func (t Tape) replay(dates []time.Time, cap money.Decimal, bps int64) Book {
	b := Book{Sleeve: cap, BPS: bps, SPYEquity: cap}
	rate := money.Int(bps).Quo(money.Int(10000))
	p := position{cash: cap}
	last := len(dates) - 1
	for i := 120; i <= last; i += 5 {
		d := Decision{Signal: dates[i], Target: t.winner(i)}
		if i < last {
			d.Execution = &dates[i+1]
			p.fill(t, i+1, cap, rate, &d)
		}
		d.Cash, d.Shares, d.Held = p.cash, p.shares, p.held
		b.Decisions = append(b.Decisions, d)
	}
	b.Equity = p.cash
	if p.held != "" {
		b.Equity = b.Equity.Add(p.shares.Mul(t.Bars[p.held][last].Close))
	}
	if last >= 121 {
		spy := t.Bars["SPY"]
		b.SPYEquity = cap.Mul(spy[last].Close).Quo(spy[121].Open)
	}
	return b
}
