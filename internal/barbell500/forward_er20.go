package barbell500

import (
	"sort"
	"time"

	"gelt/internal/money"
)

// SimulateForwardER20 leaves the final position open, including on a
// partial history. The fixed companion uses the same signals at equal caps.
func SimulateForwardER20(etf ForwardETF, crypto Tape, inverse bool) (Forward, error) {
	f, _, _, err := SimulateForwardER20WithEpisodes(etf, crypto, inverse)
	return f, err
}

// SimulateForwardER20WithEpisodes reuses Batch 45's er20_020 rule at
// 1x costs. Only the calendar and already completed bars drive the clock.
func SimulateForwardER20WithEpisodes(etf ForwardETF, crypto Tape, inverse bool) (Forward, []money.Decimal, []DrawdownEpisode, error) {
	days := crypto.Sessions
	if !validDates(days, true) || (crypto.Source != "coinbase" && crypto.Source != "synthetic") {
		return Forward{}, nil, nil, errInvalid
	}
	c, err := parseRows(crypto, true)
	if err != nil {
		return Forward{}, nil, nil, err
	}
	through := time.Unix(days[len(days)-1]+day, 0).UTC()
	e, dates, err := forwardETF(etf, through)
	if err != nil {
		return Forward{}, nil, nil, err
	}
	b := newConjunction(e, c, 1, inverse)
	f := Forward{
		AsOf: through, State: "warmup", Reserve: money.Int(50),
		CryptoFirstDate:  time.Unix(days[0], 0).UTC(),
		ETFFirstDate:     dates[0].UTC().Truncate(24 * time.Hour),
		ETFBarsProcessed: sort.Search(len(dates), func(i int) bool { return dates[i].Unix() >= days[0] }),
	}
	// Batch 45 can enter on the first open with full ETF pre-roll.
	if f.ETFBarsProcessed >= 121 {
		f.State = "active"
	}
	marks := make([]money.Decimal, len(days))
	for i, ts := range days {
		j, session := e.index[ts]
		if !session {
			j = -1
		}
		if err := b.advanceER20(ts, [2]int{j, i}, f.State == "active"); err != nil {
			return Forward{}, nil, nil, err
		}
		marks[i] = b.audit.Final
		if session {
			f.ETFBarsProcessed++
		}
		f.BarsProcessed++
		if b.audit.Halted {
			f.State, f.BreakerTrips = "breaker_halted", 1
		} else if ForwardReady(f.ETFBarsProcessed, f.BarsProcessed, true) {
			f.State = "active"
		}
	}
	episodes, err := er20Episodes(days, marks)
	if err != nil {
		return Forward{}, nil, nil, err
	}
	f.Equity, f.MaxDDPct = b.audit.Final, b.audit.MaxDD.Mul(money.Int(100))
	f.ETFCap, f.CryptoCap = b.control.limits[0], b.control.limits[1]
	f.ETFHeld, f.CryptoHeld = b.books[0].held, b.books[1].held
	return f, marks, episodes, nil
}

// Match weeklyOpen's two checks without imposing historical terminal
// settlement. A fee-induced trip discards the tentative trades and exits
// from the original positions. Closed and sub-minimum sales remain marked.
func (b *conjunctionAccount) advanceER20(ts int64, index [2]int, active bool) error {
	a := &b.audit
	breached := func(value money.Decimal) bool {
		return value.Cmp(money.Int(425)) <= 0 || value.Cmp(a.high.Mul(money.MustParse("0.85"))) <= 0
	}
	opening := b.books.equity(index)
	a.Halted = a.Halted || breached(opening)
	ctrl := &b.control
	var targets [2]string
	resize := false
	if !a.Halted {
		if active {
			if j := index[0]; j >= 0 {
				e := b.books[0].panel
				winner := lowVolWinner(e, j)
				if !equityVeto(winner, e.rows["SPY"], j) {
					targets[0], _ = efficiencyRules[1].target(e, j, b.books[0].held, winner)
				}
			}
			targets[1] = b.policy.choose(b.books[1].panel, index[1], b.books[1].held)
		}
		if ctrl.books[0] != nil {
			atHigh := a.Final == a.high && opening.Cmp(a.high) >= 0 && b.books.saleableTargets(index, targets) == targets
			var err error
			resize, err = ctrl.stepSignedForward(index, targets[0], active, atHigh, b.policy)
			if err != nil {
				return err
			}
			if ctrl.limits[0].Cmp(capUSD) > 0 {
				ctrl.limits[0] = capUSD
			}
		}
	}
	left, right := *b.books[0], *b.books[1]
	if err := b.books.executeForward(index, targets, ctrl.limits, resize); err != nil {
		return err
	}
	if !a.Halted && breached(b.books.equity(index)) &&
		(index[0] >= 0 && b.books[0].held != "" || b.books[1].held != "") {
		*b.books[0], *b.books[1] = left, right
		a.Halted = true
		if err := b.books.executeForward(index, [2]string{}, ctrl.limits, false); err != nil {
			return err
		}
	}
	if err := a.record(ts, b.books.equity(index)); err != nil {
		return err
	}
	a.Halted = a.Halted || a.hard || a.peak
	return nil
}

// Opening fees can draw down the initial cash before the first daily mark.
// Give the opening balance a separate slot for the shared episode scan,
// then anchor it to the same session without adding an observation.
func er20Episodes(days []int64, marks []money.Decimal) ([]DrawdownEpisode, error) {
	initial := money.Int(500)
	if marks[0] == initial {
		return ComputeDrawdownEpisodes(days, marks)
	}
	episodes, err := ComputeDrawdownEpisodes(append([]int64{days[0] - day}, days...), append([]money.Decimal{initial}, marks...))
	if err != nil || len(episodes) == 0 {
		return nil, errInvalid
	}
	episodes[0].PeakDate = time.Unix(days[0], 0).UTC().Format(time.DateOnly)
	episodes[0].PeakToTroughSessions--
	episodes[0].DurationSessions--
	return episodes, nil
}
