package barbell500

import (
	"math/big"

	"gelt/internal/money"
)

// Initial dollars, including fees. The lead starts equally split and
// retains its frozen internal InvVol rule. No transfers to/from a bench.
type overlayAllocation struct {
	ID      string `json:"id"`
	Lead    int64  `json:"lead_usd"`
	Defense int64  `json:"gld_uup_usd"`
	Washout int64  `json:"btc_5_usd"`
}

var overlayAllocations = [...]overlayAllocation{
	{"lead_100", 450, 0, 0},
	{"lead_67_glduup_33", 300, 150, 0},
	{"lead_67_btc5_33", 300, 0, 150},
	{"lead_50_glduup_50", 225, 225, 0},
	{"equal_three", 300, 150, 0},
}

type overlayMarket struct {
	e, c, d panel
	dates   []int64
	first   int // bear window offset into pre-rolled ETF sessions
	policy  pathPolicy
	idle    []bool
}

// Books are partitions of one account. Only the lead pair may transfer
// surplus on a resize. The reserve is counted exactly once, never traded.
type overlayAccount struct {
	lead, defense      invBooks
	wash               *sleeve
	ctrl               manifestControl
	audit              audit
	limits             invLimits
	scale              money.Decimal
	defensive          bool
	washBudget         money.Decimal
	opened             bool
	deferred           [5]int
	cashSum, equitySum money.Decimal
}

func newOverlay(m overlayMarket, r overlayAllocation, stress int64) *overlayAccount {
	a := &overlayAccount{
		lead: invPair(m.e, m.c, stress), defense: invBooks{book(m.d, stress), book(m.d, stress)},
		wash: book(m.c, stress), scale: money.Int(r.Lead).Quo(money.Int(450)),
		defensive: r.Defense > 0, washBudget: money.Int(r.Washout),
		ctrl:  manifestControl{books: invPair(m.e, m.c, stress), limits: invLimits{capUSD, capUSD}},
		audit: audit{high: money.Int(500)},
	}
	a.wash.buy = a.wash.sell
	half := money.Int(r.Lead).Quo(money.Int(2))
	a.limits = invLimits{half, half}
	split := money.Int(r.Defense).Quo(money.Int(2))
	for j, b := range a.books() {
		budget := [5]money.Decimal{half, half, split, split, a.washBudget}[j]
		b.cash, b.mark = budget, budget
	}
	return a
}

func (a *overlayAccount) books() [5]*sleeve {
	return [5]*sleeve{a.lead[0], a.lead[1], a.defense[0], a.defense[1], a.wash}
}

// A closed market carries its last mark. Cash includes the reserve.
// Opening value before execution must equal the new mark plus new fees.
func (a *overlayAccount) totals(index [5]int) (value, cash, fees money.Decimal) {
	value, cash = money.Int(50), money.Int(50)
	for k, b := range a.books() {
		mark := b.mark
		if index[k] >= 0 {
			mark = b.value(index[k])
		}
		value = value.Add(mark)
		cash = cash.Add(b.cash)
		fees = fees.Add(b.fees)
	}
	return
}

// The two static legs get one entry attempt each. A failed $75 leg
// cannot be pooled with the other leg or retried every day.
func (a *overlayAccount) benches(m overlayMarket, k, i int, flat bool) error {
	if k >= 0 && a.defensive {
		for j, b := range a.defense {
			switch {
			case flat && b.held != "":
				if err := (&spyFund{sleeve: b}).sellGross(k, b.units.Mul(b.rows[b.held][k].open)); err != nil {
					return err
				}
			case !flat && !a.opened:
				invBuy(b, k, [2]string{"GLD", "UUP"}[j], b.cash)
				if b.held == "" {
					a.deferred[2+j]++
				}
			}
			b.mark = b.value(k)
		}
		a.opened = true
	}
	if i < 0 || a.washBudget.IsZero() {
		return nil
	}
	b := a.wash
	if b.held != "" {
		if flat || !m.idle[i] || i-b.entered >= 5 {
			if err := (&spyFund{sleeve: b}).sellGross(i, b.units.Mul(b.rows["BTC/USD"][i].open)); err != nil {
				return err
			}
		}
	} else if !flat && m.idle[i] && exhausted(m.c.rows["BTC/USD"], i) {
		invBuy(b, i, "BTC/USD", a.washBudget)
		if b.held == "" {
			a.deferred[4]++
		}
	}
	b.mark = b.value(i)
	return nil
}

func (a *overlayAccount) advance(m overlayMarket, n int) error {
	ts := m.dates[n]
	if ts >= end || ts%day != 0 || n > 0 && ts <= m.dates[n-1] {
		return errCutoff
	}
	j, session := m.e.index[ts]
	i := -1
	if m.first >= 0 {
		j = m.first + n
	} else {
		if !session {
			j = -1
		}
		var ok bool
		if i, ok = m.c.index[ts]; !ok || i != n {
			return errInvalid
		}
	}
	k, open := m.d.index[ts]
	if !open {
		k = -1
	}
	index := [5]int{j, i, k, k, i}
	before, _, priorFees := a.totals(index)
	if n == 0 && before != money.Int(500) {
		return errInvalid
	}
	flat := a.audit.Halted || n == len(m.dates)-1
	var targets [2]string
	resize := false
	if !flat {
		if j >= 0 {
			targets[0] = m.policy.defense.symbols[j]
		}
		if i >= 0 {
			targets[1] = m.policy.choose(m.c, i, a.lead[1].held)
			atHigh := a.audit.Final == a.audit.high && before.Cmp(a.audit.high) >= 0
			var err error
			resize, err = a.ctrl.step([2]int{j, i}, targets[0], atHigh, m.policy)
			if err != nil {
				return err
			}
			if resize {
				for l, v := range a.ctrl.limits {
					a.limits[l] = v.Mul(a.scale)
				}
			}
		}
	}
	if a.limits[0].Add(a.limits[1]).Cmp(a.scale.Mul(money.Int(450))) > 0 {
		return errInvalid
	}
	if err := a.lead.execute([2]int{j, i}, targets, a.limits, resize); err != nil {
		return err
	}
	for l, symbol := range targets {
		if symbol != "" && a.lead[l].held == "" {
			a.deferred[l]++
		}
	}
	if err := a.benches(m, k, i, flat); err != nil {
		return err
	}
	value, cash, fees := a.totals(index)
	if cash.Cmp(money.Int(50)) < 0 || fees.Cmp(priorFees) < 0 || value.Add(fees.Sub(priorFees)) != before {
		return errInvalid
	}
	for _, b := range a.books() {
		if !b.cash.Valid() || b.cash.Sign() < 0 || !b.fees.Valid() || !b.units.Valid() || b.units.Sign() < 0 || !b.mark.Valid() || (b.held == "") != b.units.IsZero() {
			return errInvalid
		}
	}
	if err := a.audit.record(ts, value); err != nil {
		return err
	}
	a.audit.Halted = a.audit.Halted || a.audit.hard || a.audit.peak
	a.cashSum = a.cashSum.Add(cash)
	a.equitySum = a.equitySum.Add(value)
	return nil
}

// Calmar = ((final/500)^(365/days)-1) / DD. The 2022 window is one
// calendar year. For fractional powers isolate the 30-place root by
// integer comparison. No projected statistic feeds back into the replay.
func overlayCalmar(final, dd money.Decimal, days int64) (money.Decimal, bool) {
	if dd.IsZero() {
		return money.Decimal{}, false
	}
	growth := final.Quo(money.Int(500))
	if days != 365 {
		q, ok := new(big.Rat).SetString(growth.String())
		if !ok || days <= 0 {
			return money.Decimal{}, false
		}
		pow := func(x *big.Int, n int64) *big.Int { return new(big.Int).Exp(x, big.NewInt(n), nil) }
		scale := pow(big.NewInt(10), 30)
		target := pow(q.Num(), 365)
		target.Mul(target, pow(scale, days)).Quo(target, pow(q.Denom(), 365))
		lo := new(big.Int)
		for bit := (target.BitLen() - 1) / int(days); bit >= 0; bit-- {
			lo.SetBit(lo, bit, 1)
			if pow(lo, days).Cmp(target) > 0 {
				lo.SetBit(lo, bit, 0)
			}
		}
		growth = money.MustParse(new(big.Rat).SetFrac(lo, scale).FloatString(30))
	}
	return growth.Sub(one).Quo(dd), true
}

// Check both the opening mark and projected fees before committing a
// rotation. The full-size lead has two funded books and no bench orders.
// If costs alone would breach, restore the pre-trade books and settle flat
// at this same open. The control is never consulted after the halt.
func weeklyOpen(a *overlayAccount, m overlayMarket, n, j, i int) error {
	opening := a.lead.equity([2]int{j, i})
	if opening.Cmp(money.Int(425)) <= 0 || opening.Cmp(a.audit.high.Mul(money.MustParse("0.85"))) <= 0 {
		a.audit.Halted = true
	}
	before := *a
	left, right := *a.lead[0], *a.lead[1]
	if err := a.advance(m, n); err != nil {
		return err
	}
	if !before.audit.Halted && a.audit.Halted && (j >= 0 && a.lead[0].held != "" || i >= 0 && a.lead[1].held != "") {
		*a = before
		*a.lead[0], *a.lead[1] = left, right
		a.audit.Halted = true
		return a.advance(m, n)
	}
	return nil
}
