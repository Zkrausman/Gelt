package barbell500

import (
	"sort"
	"time"

	"gelt/internal/money"
)

// SimulateForwardCappedCore leaves the last mark open at 1x costs.
func SimulateForwardCappedCore(etf ForwardETF, crypto Tape, inverse bool) (Forward, error) {
	return simulateForwardCappedCore(etf, crypto, inverse, nil)
}

// SimulateForwardCappedCoreWithEpisodes uses the exact post-cost marks
// from the same pass as the summary, before any wire rounding.
func SimulateForwardCappedCoreWithEpisodes(etf ForwardETF, crypto Tape, inverse bool) (Forward, []money.Decimal, []DrawdownEpisode, error) {
	marks := make([]money.Decimal, len(crypto.Sessions))
	f, err := simulateForwardCappedCore(etf, crypto, inverse, marks)
	if err != nil {
		return Forward{}, nil, nil, err
	}
	episodes, err := ComputeDrawdownEpisodes(crypto.Sessions, marks)
	if err != nil {
		return Forward{}, nil, nil, err
	}
	return f, marks, episodes, nil
}

func simulateForwardCappedCore(etf ForwardETF, crypto Tape, inverse bool, marks []money.Decimal) (Forward, error) {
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
	b := newConjunction(e, c, 1, inverse)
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
		if err := b.advanceCappedCore(ts, [2]int{j, i}, f.State == "active"); err != nil {
			return Forward{}, err
		}
		if marks != nil {
			marks[i] = b.audit.Final
		}
		if session {
			f.ETFBarsProcessed++
		}
		f.BarsProcessed++
		if b.audit.Halted {
			f.State, f.BreakerTrips = "breaker_halted", 1
		} else if ForwardReady(f.ETFBarsProcessed, f.BarsProcessed, true) {
			// LowVol also has a 120-session gain horizon. With 121
			// completed closes it can trade while crypto warms up.
			// The breakout still enforces its own history minimum.
			f.State = "active"
		}
	}
	f.Equity, f.MaxDDPct = b.audit.Final, b.audit.MaxDD.Mul(money.Int(100))
	f.ETFCap, f.CryptoCap = b.control.limits[0], b.control.limits[1]
	f.ETFHeld, f.CryptoHeld = b.books[0].held, b.books[1].held
	return f, nil
}

// Use the same independent fixed control as the conjunction strategy.
// Clamp the budget before sales, transfers or buys, leaving any excess
// idle as in manifestControl.step. Existing positions may appreciate.
func (b *conjunctionAccount) advanceCappedCore(ts int64, index [2]int, active bool) error {
	a := &b.audit
	var targets [2]string
	if active && !a.Halted {
		if j := index[0]; j >= 0 {
			e := b.books[0].panel
			winner := lowVolWinner(e, j)
			if !equityVeto(winner, e.rows["SPY"], j) {
				targets[0] = winner
			}
		}
		targets[1] = b.policy.choose(b.books[1].panel, index[1], b.books[1].held)
	}
	ctrl := &b.control
	resize := false
	if !a.Halted && ctrl.books[0] != nil {
		atHigh := a.Final == a.high && b.books.equity(index).Cmp(a.high) >= 0 &&
			b.books.saleableTargets(index, targets) == targets
		var err error
		resize, err = ctrl.stepSignedForward(index, targets[0], active, atHigh, b.policy)
		if err != nil {
			return err
		}
		if ctrl.limits[0].Cmp(capUSD) > 0 {
			ctrl.limits[0] = capUSD
		}
	}
	if err := b.books.executeForward(index, targets, ctrl.limits, resize); err != nil {
		return err
	}
	if err := a.record(ts, b.books.equity(index)); err != nil {
		return err
	}
	a.Halted = a.Halted || a.hard || a.peak
	return nil
}
