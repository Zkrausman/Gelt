// Package barbell500 replays the fixed Batch 9 combined shadow account.
// It has no clock, inventory source, execution adapter or network client.
package barbell500

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"time"

	"gelt/internal/money"
)

const (
	Route = "ROUTE_SHADOW_ONLY"
	start = 1677974400
	end   = 1757548800
	day   = 86400
	// Batch 8 SESSION_PIN includes the canonical JSON trailing newline.
	macroPin = "e23a50e1dacba71c99d59689fa6a3b4a2072da4dc29ab6d1eddeba37f3a15bbd"
)

var (
	errInvalid = errors.New("invalid barbell replay")
	price      = regexp.MustCompile(`^(0|[1-9][0-9]{0,17})(\.[0-9]{1,18})?$`)
	funds      = []string{"GLD", "QQQ", "SMH", "SPY", "TLT", "XLE"}
	pair       = []string{"BTC/USD", "ETH/USD"}
	one        = money.Int(1)
	capUSD     = money.Int(225)
)

// Tape stores [open, close] pairs aligned by index to one UTC calendar.
type Tape struct {
	Tier3Locked bool                  `json:"tier3_locked"`
	Route       string                `json:"route"`
	Source      string                `json:"source"`
	Sessions    []int64               `json:"sessions"`
	Bars        map[string][][]string `json:"bars"`
}

type Result struct {
	Tier3Locked     bool   `json:"tier3_locked"`
	Route           string `json:"route"`
	Source          string `json:"source"`
	MinHoldSessions int    `json:"min_hold_sessions"`
	Runs            []Run  `json:"runs"`
}

// Mode changes only the response to a breach. Audit remains the default.
type Mode uint8

const (
	Audit Mode = iota
	EnforceBreaker
)

type Run struct {
	Stress    int64             `json:"stress"`
	Final     money.Decimal     `json:"final_equity"`
	MaxDD     money.Decimal     `json:"max_dd"`
	Sides     [2]int            `json:"sides"`
	Switches  [2]int            `json:"switches"`
	Fees      [2]money.Decimal  `json:"fees_usd"`
	Hard      []string          `json:"hard"`
	Peak      []string          `json:"peak"`
	Dust      int               `json:"dust"`
	Halted    bool              `json:"halted,omitempty"`
	Flattened map[string]string `json:"flattened,omitempty"`
}

type bar struct{ open, close money.Decimal }
type panel struct {
	symbols []string
	rows    map[string][]bar
	index   map[int64]int
	anchor  int
	spot    bool
	volCap  bool
}

func calendarOK(ts []int64, spot, synthetic bool) bool {
	if spot {
		if len(ts) != (end-start)/day {
			return false
		}
		for i, t := range ts {
			if t != start+int64(i)*day {
				return false
			}
		}
		return true
	}
	if !synthetic {
		if len(ts) != 1288 {
			return false
		}
		data, err := json.Marshal(ts)
		return err == nil && fmt.Sprintf("%x", sha256.Sum256(append(data, '\n'))) == macroPin
	}
	// Invented fixtures use every weekday starting Monday 2021-01-04.
	var expected []int64
	for t := int64(1609718400); t < end; t += day {
		wd := time.Unix(t, 0).UTC().Weekday()
		if wd != time.Saturday && wd != time.Sunday {
			expected = append(expected, t)
		}
	}
	return slices.Equal(ts, expected)
}

func parse(t Tape, spot bool) (panel, error) {
	if !calendarOK(t.Sessions, spot, t.Source == "synthetic") {
		return panel{}, errInvalid
	}
	return parseRows(t, spot)
}

// parseRows shares the price, universe and lock checks across validated calendars.
func parseRows(t Tape, spot bool) (panel, error) {
	p := panel{symbols: funds, spot: spot, rows: map[string][]bar{}, index: map[int64]int{}, anchor: -1}
	if spot {
		p.symbols = pair
	}
	if !t.Tier3Locked || t.Route != Route || len(t.Bars) != len(p.symbols) {
		return panel{}, errInvalid
	}
	for i, ts := range t.Sessions {
		if p.anchor < 0 && time.Unix(ts, 0).UTC().Year() == 2021 {
			p.anchor = i
		}
		if ts >= start {
			p.index[ts] = i
		}
	}
	if !spot && p.anchor < 0 {
		return panel{}, errInvalid
	}
	for _, s := range p.symbols {
		rows := t.Bars[s]
		if len(rows) != len(t.Sessions) {
			return panel{}, errInvalid
		}
		for _, r := range rows {
			if len(r) != 2 || !price.MatchString(r[0]) || !price.MatchString(r[1]) {
				return panel{}, errInvalid
			}
			o, e1 := money.Parse(r[0])
			c, e2 := money.Parse(r[1])
			if e1 != nil || e2 != nil || o.Sign() <= 0 || c.Sign() <= 0 {
				return panel{}, errInvalid
			}
			p.rows[s] = append(p.rows[s], bar{o, c})
		}
	}
	return p, nil
}

// choose uses only completed closes. Sorted symbols settle equal scores.
func (p panel) choose(i int, held string) string {
	if p.spot {
		if i < 56 {
			return ""
		}
		if held != "" {
			rows := p.rows[held]
			for _, r := range rows[i-21 : i-1] {
				if rows[i-1].close.Cmp(r.close) >= 0 {
					return held
				}
			}
			return ""
		}
	} else {
		if (i-p.anchor)%5 != 0 {
			return held
		}
		if i <= 120 {
			return ""
		}
	}
	best, score := "", one
	for _, s := range p.symbols {
		if s == "SPY" {
			continue
		}
		rows := p.rows[s]
		var base money.Decimal
		if p.spot {
			for _, r := range rows[i-56 : i-1] {
				if r.close.Cmp(base) > 0 {
					base = r.close
				}
			}
		} else {
			base = rows[i-121].close
		}
		ratio := rows[i-1].close.Quo(base)
		if ratio.Cmp(score) > 0 {
			best, score = s, ratio
		}
	}
	// Held crypto positions returned above. Never substitute a runner-up.
	if p.spot && p.volCap && best != "" && !quiet(p.rows[best], i) {
		return ""
	}
	return best
}

type sleeve struct {
	panel
	buy, sell, floor, band   money.Decimal
	cash, mark, units, fees  money.Decimal
	held                     string
	entered, sides, switches int
	lastOpen                 int64
}

func book(p panel, stress int64) *sleeve {
	b := &sleeve{panel: p, lastOpen: end - day, cash: capUSD, mark: capUSD, floor: money.Int(100), band: money.Int(25)}
	entry, exit := int64(5), int64(5)
	if p.spot {
		entry, exit, b.floor, b.band = 15, 25, money.Int(150), money.Int(50)
	}
	b.buy = money.Int(stress * entry).Quo(money.Int(10000))
	b.sell = money.Int(stress * exit).Quo(money.Int(10000))
	return b
}

func (b *sleeve) value(i int) money.Decimal {
	if b.held == "" {
		return b.cash
	}
	return b.cash.Add(b.units.Mul(b.rows[b.held][i].open))
}

func (b *sleeve) step(ts int64, halted bool) error {
	i, ok := b.index[ts]
	if !ok {
		return nil
	} // Carry the last ETF mark on closed dates.
	old, want := b.held, ""
	if !halted && ts != b.lastOpen {
		want = b.choose(i, old)
	}
	before := b.value(i)
	var fee money.Decimal
	if old != "" && old != want {
		gross := before.Sub(b.cash)
		if i <= b.entered || gross.Cmp(money.Int(10)) < 0 {
			return errInvalid
		}
		fee = gross.Mul(b.sell)
		b.cash = before.Sub(fee)
		b.held = ""
		b.units = money.Decimal{}
		b.sides++
	}
	if want != "" && b.held == "" {
		budget := b.cash
		if budget.Cmp(capUSD) > 0 {
			budget = capUSD
		}
		size := budget.Quo(one.Add(b.buy))
		if size.Cmp(b.floor) >= 0 && size.Cmp(b.band) > 0 {
			b.units = size.Quo(b.rows[want][i].open)
			fee = fee.Add(size.Mul(b.buy))
			b.cash = b.cash.Sub(budget)
			b.held, b.entered = want, i
			b.sides++
		}
	}
	if old != b.held {
		b.switches++
	}
	b.mark = b.value(i)
	b.fees = b.fees.Add(fee)
	if b.cash.Sign() < 0 || b.mark.Add(fee) != before || !b.mark.Valid() || !b.fees.Valid() {
		return errInvalid
	}
	return nil
}

type audit struct {
	Run
	high       money.Decimal
	hard, peak bool
}

// Count entries into each breach independently in both modes.
func (a *audit) record(ts int64, equity money.Decimal) error {
	if !equity.Valid() || equity.Cmp(money.Int(50)) < 0 || (ts == start && equity != money.Int(500)) {
		return errInvalid
	}
	if equity.Cmp(a.high) > 0 {
		a.high = equity
	}
	dd := one.Sub(equity.Quo(a.high))
	if !dd.Valid() {
		return errInvalid
	}
	if dd.Cmp(a.MaxDD) > 0 {
		a.MaxDD = dd
	}
	hard, peak := equity.Cmp(money.Int(425)) <= 0, dd.Cmp(money.MustParse("0.15")) >= 0
	if hard && !a.hard {
		a.Hard = append(a.Hard, time.Unix(ts, 0).UTC().Format(time.DateOnly))
	}
	if peak && !a.peak {
		a.Peak = append(a.Peak, time.Unix(ts, 0).UTC().Format(time.DateOnly))
	}
	a.hard, a.peak, a.Final = hard, peak, equity
	return nil
}

// Replay runs exactly the locked combined allocation at all three fee tiers.
func Replay(etf, crypto Tape) (Result, error) {
	return ReplayWithMode(etf, crypto, Audit)
}

// advance applies yesterday's latch to both sleeves before testing today's
// combined post-cost mark. A closed sleeve keeps its position and last mark
// until its first available open. Recovery never clears the latch.
func (a *audit) advance(ts int64, left, right *sleeve, mode Mode) error {
	for _, b := range []*sleeve{left, right} {
		held := b.held
		if err := b.step(ts, a.Halted); err != nil {
			return err
		}
		if a.Halted && held != "" && b.held == "" {
			if a.Flattened == nil {
				a.Flattened = make(map[string]string)
			}
			a.Flattened[held] = time.Unix(ts, 0).UTC().Format(time.DateOnly)
		}
	}
	if err := a.record(ts, money.Int(50).Add(left.mark).Add(right.mark)); err != nil {
		return err
	}
	if mode == EnforceBreaker && (a.hard || a.peak) {
		a.Halted = true
	}
	return nil
}

// ReplayWithMode applies an independent breaker to each cost tier. A
// successful run always ends flat, including on a terminal-day crossing.
func ReplayWithMode(etf, crypto Tape, mode Mode) (Result, error) {
	return replay(etf, crypto, mode, false)
}

func replay(etf, crypto Tape, mode Mode, volCap bool) (Result, error) {
	if mode != Audit && mode != EnforceBreaker {
		return Result{}, errInvalid
	}
	if (etf.Source != "macro" || (crypto.Source != "coinbase" && crypto.Source != "alpaca")) &&
		(etf.Source != "synthetic" || crypto.Source != "synthetic") {
		return Result{}, errInvalid
	}
	e, err := parse(etf, false)
	if err != nil {
		return Result{}, err
	}
	c, err := parse(crypto, true)
	if err != nil {
		return Result{}, err
	}
	c.volCap = volCap
	result := Result{Tier3Locked: true, Route: Route, Source: crypto.Source, MinHoldSessions: 1}
	for stress := int64(1); stress <= 3; stress++ {
		left, right := book(e, stress), book(c, stress)
		a := audit{Run: Run{Stress: stress, Hard: []string{}, Peak: []string{}}}
		for ts := int64(start); ts < end; ts += day {
			if a.advance(ts, left, right, mode) != nil {
				return Result{}, errInvalid
			}
		}
		for i, b := range []*sleeve{left, right} {
			if b.held != "" || !b.units.IsZero() || b.mark != b.cash || b.sides%2 != 0 {
				return Result{}, errInvalid
			}
			a.Sides[i], a.Switches[i], a.Fees[i] = b.sides, b.switches, b.fees
		}
		result.Runs = append(result.Runs, a.Run)
	}
	return result, nil
}
