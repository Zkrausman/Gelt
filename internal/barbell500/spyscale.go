package barbell500

import (
	"slices"
	"time"

	"gelt/internal/money"
)

const spyHistory = 252

type spyDecision struct {
	symbol  string
	divisor int64 // full, half or quarter of the fee-inclusive budget
}

// Ranking population variances is equivalent to ranking their square roots.
// The sorted sample contains only windows strictly before the current one.
func spyDivisor(current money.Decimal, prior []money.Decimal) int64 {
	if len(prior) == spyHistory {
		if current.Cmp(prior[249]) > 0 {
			return 4
		}
		if current.Cmp(prior[226]) > 0 {
			return 2
		}
	}
	return 1
}

// spyPlan runs once over the validated ETF calendar, including warm-up.
// At open i the latest return ends at close i-1. Neither the current
// observation nor the decision day's close can change the reference ranks.
func spyPlan(p panel) []spyDecision {
	rows := p.rows["SPY"]
	plan := make([]spyDecision, len(rows))
	var history [spyHistory]money.Decimal
	ordered := make([]money.Decimal, 0, spyHistory)
	for i := range rows {
		plan[i] = spyDecision{lowVolWinner(p, i), 1}
		if i < 21 {
			continue
		}
		var sum, squares money.Decimal
		previous := rows[i-21].close
		for _, r := range rows[i-20 : i] {
			change := r.close.Quo(previous).Sub(one)
			sum = sum.Add(change)
			squares = squares.Add(change.Mul(change))
			previous = r.close
		}
		v := money.Int(20).Mul(squares).Sub(sum.Mul(sum)).Quo(money.Int(400))
		plan[i].divisor = spyDivisor(v, ordered)
		slot := (i - 21) % spyHistory
		if len(ordered) == spyHistory {
			j, _ := slices.BinarySearchFunc(ordered, history[slot], money.Decimal.Cmp)
			ordered = slices.Delete(ordered, j, j+1)
		}
		history[slot] = v
		j, _ := slices.BinarySearchFunc(ordered, v, money.Decimal.Cmp)
		ordered = slices.Insert(ordered, j, v)
	}
	return plan
}

type spyFund struct {
	*sleeve
	divisor int64
	refused int
}

func (f *spyFund) sellGross(i int, gross money.Decimal) error {
	price := f.rows[f.held][i].open
	if i <= f.entered || gross.Cmp(money.Int(10)) < 0 || gross.Cmp(f.units.Mul(price)) > 0 {
		return errInvalid
	}
	fee := gross.Mul(f.sell)
	f.cash = f.cash.Add(gross).Sub(fee)
	f.fees = f.fees.Add(fee)
	f.units = f.units.Sub(gross.Quo(price))
	if f.units.IsZero() {
		f.held = ""
	}
	f.sides++
	return nil
}

// rebalance implements Batch 19 Fund.step. A change of weight can trade
// without changing symbols. Price drift alone never triggers a resize.
func (f *spyFund) rebalance(i int, d spyDecision, cap money.Decimal) error {
	if d.divisor != 1 && d.divisor != 2 && d.divisor != 4 {
		return errInvalid
	}
	before, oldFees, old := f.value(i), f.fees, f.held
	target := cap.Quo(money.Int(d.divisor)).Quo(one.Add(f.buy))
	if d.symbol != "" && target.Cmp(f.floor) < 0 {
		d.symbol = ""
		f.refused++
	}
	if old != "" && old != d.symbol {
		if err := f.sellGross(i, before.Sub(f.cash)); err != nil {
			return err
		}
	}
	if d.symbol != "" && (f.held == "" || f.divisor != d.divisor) {
		gross := f.value(i).Sub(f.cash)
		if f.held != "" && d.divisor > f.divisor {
			if excess := gross.Sub(target); excess.Cmp(f.band) > 0 {
				if err := f.sellGross(i, excess); err != nil {
					return err
				}
			}
		} else if gross.Cmp(target) < 0 {
			size := target.Sub(gross)
			if available := f.cash.Quo(one.Add(f.buy)); size.Cmp(available) > 0 {
				size = available
			}
			if size.Cmp(f.floor) >= 0 {
				fee := size.Mul(f.buy)
				f.units = f.units.Add(size.Quo(f.rows[d.symbol][i].open))
				f.held, f.entered = d.symbol, i
				f.cash = f.cash.Sub(size).Sub(fee)
				f.fees = f.fees.Add(fee)
				f.sides++
			} else {
				f.refused++
			}
		}
	}
	f.divisor = d.divisor
	if old != f.held {
		f.switches++
	}
	f.mark = f.value(i)
	if f.cash.Sign() < 0 || f.units.Sign() < 0 || !f.mark.Valid() || !f.fees.Valid() ||
		f.mark.Add(f.fees.Sub(oldFees)) != before {
		return errInvalid
	}
	return nil
}

// ReplayWithSPYScale is a shadow-only mechanics bench. Batch 20 rejected
// scaling as an improvement to the combined account.
func ReplayWithSPYScale(etf, crypto Tape, mode Mode) (Result, error) {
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
	c.volCap = true
	plan := spyPlan(e)
	result := Result{Tier3Locked: true, Route: Route, Source: crypto.Source, MinHoldSessions: 1}
	for stress := int64(1); stress <= 3; stress++ {
		left := spyFund{sleeve: book(e, stress), divisor: 1}
		right := book(c, stress)
		a := audit{Run: Run{Stress: stress, Hard: []string{}, Peak: []string{}}}
		for ts := int64(start); ts < end; ts += day {
			oldETF, oldCrypto := left.held, right.held
			if i, ok := left.index[ts]; ok {
				d := plan[i]
				if a.Halted || ts == left.lastOpen {
					d.symbol = ""
				}
				if err := left.rebalance(i, d, capUSD); err != nil {
					return Result{}, err
				}
			}
			if err := right.step(ts, a.Halted); err != nil {
				return Result{}, err
			}
			if a.Halted {
				for j, b := range []*sleeve{left.sleeve, right} {
					old := [2]string{oldETF, oldCrypto}[j]
					if old != "" && b.held == "" {
						if a.Flattened == nil {
							a.Flattened = make(map[string]string)
						}
						a.Flattened[old] = time.Unix(ts, 0).UTC().Format(time.DateOnly)
					}
				}
			}
			if err := a.record(ts, money.Int(50).Add(left.mark).Add(right.mark)); err != nil {
				return Result{}, err
			}
			if mode == EnforceBreaker && (a.hard || a.peak) {
				a.Halted = true
			}
		}
		for i, b := range []*sleeve{left.sleeve, right} {
			// Partial trims and top-ups can leave an odd ETF side count.
			if b.held != "" || !b.units.IsZero() || b.mark != b.cash || (b.spot && b.sides%2 != 0) {
				return Result{}, errInvalid
			}
			a.Sides[i], a.Switches[i], a.Fees[i] = b.sides, b.switches, b.fees
		}
		result.Runs = append(result.Runs, a.Run)
	}
	return result, nil
}
