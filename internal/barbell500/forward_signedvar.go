package barbell500

import (
	"sort"
	"time"

	"gelt/internal/money"
)

// SimulateForwardSignedVar trades the uncapped breakout behind the rolling
// BTC gate. Both allocation modes pay 25 bp on each crypto side at 1x.
func SimulateForwardSignedVar(etf ForwardETF, crypto Tape, use120d, inverse bool) (Forward, error) {
	return simulateForwardSignedVar(etf, crypto, use120d, inverse, nil)
}

// SimulateForwardSignedVarWithEpisodes derives the episodes from the same
// unrounded post-cost marks as the open-ended forward account.
func SimulateForwardSignedVarWithEpisodes(etf ForwardETF, crypto Tape, use120d, inverse bool) (Forward, []money.Decimal, []DrawdownEpisode, error) {
	marks := make([]money.Decimal, len(crypto.Sessions))
	f, err := simulateForwardSignedVar(etf, crypto, use120d, inverse, marks)
	if err != nil {
		return Forward{}, nil, nil, err
	}
	episodes, err := ComputeDrawdownEpisodes(crypto.Sessions, marks)
	if err != nil {
		return Forward{}, nil, nil, err
	}
	return f, marks, episodes, nil
}

// The control tracks its own signal, independent of traded fills. Unlike
// historical settlement it can carry an unsaleable holding to the next open.
func (ctrl *manifestControl) stepSignedForward(index [2]int, etf string, active, atHigh bool, policy pathPolicy) (bool, error) {
	resize := index[0] >= 0 && len(ctrl.marks[0]) > policy.window && atHigh
	if resize {
		ctrl.limits = invSplit(policy.variance(ctrl.marks[0]), policy.variance(ctrl.marks[1]))
	}
	if active {
		ctrl.signal = policy.choose(ctrl.books[1].panel, index[1], ctrl.signal)
	}
	if err := ctrl.books.executeForward(index, [2]string{etf, ctrl.signal}, invLimits{capUSD, capUSD}, false); err != nil {
		return false, err
	}
	for k, b := range ctrl.books {
		ctrl.marks[k] = append(ctrl.marks[k], b.mark)
	}
	return resize, nil
}

func simulateForwardSignedVar(etf ForwardETF, crypto Tape, use120d, inverse bool, marks []money.Decimal) (Forward, error) {
	days := crypto.Sessions
	if !validDates(days, true) || (crypto.Source != "coinbase" && crypto.Source != "synthetic") {
		return Forward{}, errInvalid
	}
	c, err := parseRows(crypto, true)
	if err != nil {
		return Forward{}, err
	}
	through := time.Unix(days[len(days)-1]+day, 0).UTC()
	e, dates, err := forwardETF(etf, through)
	if err != nil {
		return Forward{}, err
	}
	var plan []string
	if use120d {
		plan = forwardPlan120d(e, etf.Sessions, dates, days[0], through)
	}
	policy := pathPolicy{window: 20, gate: btcSignedGate(c.rows["BTC/USD"])}
	books := invPair(e, c, 1)
	ctrl := manifestControl{limits: invLimits{capUSD, capUSD}}
	if inverse {
		ctrl.books = invPair(e, c, 1)
	}
	a := audit{high: money.Int(500)}
	f := Forward{
		AsOf: through, State: "warmup", Reserve: money.Int(50),
		CryptoFirstDate:  time.Unix(days[0], 0).UTC(),
		ETFFirstDate:     dates[0].UTC().Truncate(24 * time.Hour),
		ETFBarsProcessed: sort.Search(len(dates), func(i int) bool { return dates[i].Unix() >= days[0] }),
	}
	for i, ts := range days {
		j, session := e.index[ts]
		if !session {
			j = -1
		}
		index := [2]int{j, i}
		var targets [2]string
		active := f.State == "active"
		if active {
			if session && use120d {
				targets[0] = plan[j]
			} else if session {
				targets[0] = lowVolWinner(e, j)
			}
			targets[1] = policy.choose(c, i, books[1].held)
		}
		resize := false
		if inverse && !a.Halted {
			// Freeze caps before sizing any other trade on a blocked exit.
			atHigh := a.Final == a.high && books.equity(index).Cmp(a.high) >= 0 &&
				books.saleableTargets(index, targets) == targets
			resize, err = ctrl.stepSignedForward(index, targets[0], active, atHigh, policy)
			if err != nil {
				return Forward{}, err
			}
		}
		if err := books.executeForward(index, targets, ctrl.limits, resize); err != nil {
			return Forward{}, err
		}
		if err := a.record(ts, books.equity(index)); err != nil {
			return Forward{}, err
		}
		if marks != nil {
			marks[i] = a.Final
		}
		if session {
			f.ETFBarsProcessed++
		}
		f.BarsProcessed++
		if a.hard || a.peak {
			a.Halted = true
		}
		if a.Halted {
			f.State, f.BreakerTrips = "breaker_halted", 1
		} else if ForwardReady(f.ETFBarsProcessed, f.BarsProcessed, use120d) {
			f.State = "active"
		}
	}
	f.Equity, f.MaxDDPct = a.Final, a.MaxDD.Mul(money.Int(100))
	f.ETFCap, f.CryptoCap = ctrl.limits[0], ctrl.limits[1]
	f.ETFHeld, f.CryptoHeld = books[0].held, books[1].held
	return f, nil
}
