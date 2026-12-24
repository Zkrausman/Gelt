package barbell500

import (
	"time"

	"gelt/internal/money"
)

type invLimits [2]money.Decimal // ETF, crypto

// For positive volatilities, ETF cents x fit the inverse-SD target iff
// x² * var(ETF) <= (45000-x)² * var(crypto). Search whole cents and
// give the remainder to crypto. The lower bound applies even at zero.
func invSplit(etf, crypto money.Decimal) invLimits {
	if etf == crypto {
		return invLimits{capUSD, capUSD}
	}
	lo, hi := int64(15000), int64(30001)
	for hi-lo > 1 {
		x := (lo + hi) / 2
		y := 45000 - x
		if etf.Mul(money.Int(x*x)).Cmp(crypto.Mul(money.Int(y*y))) <= 0 {
			lo = x
		} else {
			hi = x
		}
	}
	return invLimits{money.Int(lo).Quo(money.Int(100)), money.Int(45000 - lo).Quo(money.Int(100))}
}

// The common 1/400 factor in both population variances cancels.
// The last 21 completed control marks include cash days and ETF closures.
func invVariance(marks []money.Decimal) money.Decimal {
	window := marks[len(marks)-21:]
	var sum, squares money.Decimal
	for j, mark := range window[1:] {
		if mark == window[j] {
			continue
		}
		change := mark.Quo(window[j]).Sub(one)
		sum = sum.Add(change)
		squares = squares.Add(change.Mul(change))
	}
	return money.Int(20).Mul(squares).Sub(sum.Mul(sum))
}

type invBooks [2]*sleeve

func invPair(e, c panel, stress int64) invBooks {
	books := invBooks{book(e, stress), book(c, stress)}
	// Batch 23 charges 25 bp on BOTH crypto sides, including the
	// matched control. Do not change the older bench's 15 bp entry.
	books[1].buy = books[1].sell
	return books
}

// A negative ETF index denotes a closed market. Its mark is carried intact.
func (books invBooks) equity(index [2]int) money.Decimal {
	total := money.Int(50)
	for j, b := range books {
		if index[j] < 0 {
			total = total.Add(b.mark)
		} else {
			total = total.Add(b.value(index[j]))
		}
	}
	return total
}

// After sales, only idle surplus may move. Neither positions nor reserve
// dollars can fund a transfer. At most one direction can have a shortfall.
func (books invBooks) transfer(index [2]int, limits invLimits) {
	for i, donor := range books {
		j := 1 - i
		receiver := books[j]
		excess := donor.value(index[i]).Sub(limits[i])
		gap := limits[j].Sub(receiver.value(index[j]))
		amount := donor.cash
		if excess.Cmp(amount) < 0 {
			amount = excess
		}
		if gap.Cmp(amount) < 0 {
			amount = gap
		}
		if amount.Sign() > 0 {
			donor.cash = donor.cash.Sub(amount)
			receiver.cash = receiver.cash.Add(amount)
			return
		}
	}
}

func invBuy(b *sleeve, i int, target string, limit money.Decimal) {
	budget := limit.Sub(b.value(i).Sub(b.cash))
	if budget.Cmp(b.cash) > 0 {
		budget = b.cash
	}
	if budget.Sign() <= 0 {
		return
	}
	gross := budget.Quo(one.Add(b.buy))
	if gross.Cmp(b.band) <= 0 || gross.Cmp(b.floor) < 0 {
		return
	}
	b.units = b.units.Add(gross.Quo(b.rows[target][i].open))
	b.held, b.entered = target, i
	b.cash = b.cash.Sub(budget)
	b.fees = b.fees.Add(gross.Mul(b.buy))
	b.sides++
}

// Sells precede transfers and buys. A freeze preserves existing caps and
// blocks resizing, but it cannot prevent a normal exit, switch or entry.
func (books invBooks) execute(index [2]int, targets [2]string, limits invLimits, resize bool) error {
	before := books.equity(index)
	oldFees := books[0].fees.Add(books[1].fees)
	old := [2]string{books[0].held, books[1].held}
	for j, b := range books {
		i := index[j]
		if i < 0 || b.held == "" {
			continue
		}
		gross := b.value(i).Sub(b.cash)
		if b.held == targets[j] {
			gross = gross.Sub(limits[j])
			if !resize || gross.Cmp(b.band) <= 0 {
				continue
			}
		}
		if err := (&spyFund{sleeve: b}).sellGross(i, gross); err != nil {
			return err
		}
	}
	if resize {
		books.transfer(index, limits)
	}
	for j, b := range books {
		i := index[j]
		if i < 0 {
			continue
		}
		if targets[j] != "" && (b.held == "" || resize) {
			invBuy(b, i, targets[j], limits[j])
		}
		if old[j] != b.held {
			b.switches++
		}
		b.mark = b.value(i)
		if !b.cash.Valid() || b.cash.Sign() < 0 || !b.units.Valid() || b.units.Sign() < 0 ||
			(b.held == "") != b.units.IsZero() || !b.mark.Valid() || !b.fees.Valid() {
			return errInvalid
		}
	}
	fees := books[0].fees.Add(books[1].fees).Sub(oldFees)
	if fees.Sign() < 0 || books.equity(index).Add(fees) != before {
		return errInvalid
	}
	return nil
}

// ReplayWithInvVol runs the Batch 23 center at the next available open.
// The extra-session lag exists only for comparison with the matched research
// cases. The compiled bench has no timing or parameter overrides.
func ReplayWithInvVol(etf, crypto Tape, mode Mode) (Result, error) {
	return replayInvVol(etf, crypto, mode, 0)
}

func replayInvVol(etf, crypto Tape, mode Mode, lag int) (Result, error) {
	if (mode != Audit && mode != EnforceBreaker) || (lag != 0 && lag != 1) ||
		((etf.Source != "macro" || (crypto.Source != "coinbase" && crypto.Source != "alpaca")) &&
			(etf.Source != "synthetic" || crypto.Source != "synthetic")) {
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
	c.volCap = true
	// Delay ETF decisions on its own traded calendar. The first common
	// open cannot inherit a decision made before the replay started.
	plan := make([]string, len(etf.Sessions))
	for _, i := range e.index {
		if i >= lag && etf.Sessions[i-lag] >= start {
			plan[i] = lowVolWinner(e, i-lag)
		}
	}
	result := Result{Tier3Locked: true, Route: Route, Source: crypto.Source, MinHoldSessions: 1}
	for stress := int64(1); stress <= 3; stress++ {
		run, err := invRun(e, c, plan, stress, mode, lag)
		if err != nil {
			return Result{}, err
		}
		result.Runs = append(result.Runs, run)
	}
	return result, nil
}

func invRun(e, c panel, plan []string, stress int64, mode Mode, lag int) (Run, error) {
	control, books := invPair(e, c, stress), invPair(e, c, stress)
	equal := invLimits{capUSD, capUSD}
	limits := equal
	var history [2][]money.Decimal
	var controlSignal string
	a := audit{Run: Run{Stress: stress, Hard: []string{}, Peak: []string{}}}
	var highs []bool
	for ts := int64(start); ts < end; ts += day {
		i := c.index[ts]
		j, session := e.index[ts]
		if !session {
			j = -1
		}
		index := [2]int{j, i}
		last := ts == end-day
		decision := i - lag
		var targets [2]string
		resize := false
		if !a.Halted && !last {
			if session {
				targets[0] = plan[j]
			}
			targets[1] = c.choose(decision, books[1].held)
			if session && decision > 20 && highs[decision-1] && highs[i-1] && books.equity(index).Cmp(a.high) >= 0 {
				limits = invSplit(invVariance(history[0][:decision]), invVariance(history[1][:decision]))
				resize = true
			}
			// Control signals evolve independently of candidate holdings.
			// Record today's post-cost control mark only after sizing.
			controlSignal = c.choose(decision, controlSignal)
			if err := control.execute(index, [2]string{targets[0], controlSignal}, equal, false); err != nil {
				return Run{}, err
			}
			for k, b := range control {
				history[k] = append(history[k], b.mark)
			}
		}
		held := [2]string{books[0].held, books[1].held}
		if err := books.execute(index, targets, limits, resize); err != nil {
			return Run{}, err
		}
		if a.Halted {
			for k, b := range books {
				if held[k] != "" && b.held == "" {
					if a.Flattened == nil {
						a.Flattened = make(map[string]string)
					}
					a.Flattened[held[k]] = time.Unix(ts, 0).UTC().Format(time.DateOnly)
				}
			}
		}
		if err := a.record(ts, money.Int(50).Add(books[0].mark).Add(books[1].mark)); err != nil {
			return Run{}, err
		}
		highs = append(highs, a.Final == a.high)
		if mode == EnforceBreaker && (a.hard || a.peak) {
			a.Halted = true
		}
	}
	for k, b := range books {
		// Trims and adds can leave an odd side count on either sleeve.
		if b.held != "" || !b.units.IsZero() || b.mark != b.cash {
			return Run{}, errInvalid
		}
		a.Sides[k], a.Switches[k], a.Fees[k] = b.sides, b.switches, b.fees
	}
	return a.Run, nil
}
