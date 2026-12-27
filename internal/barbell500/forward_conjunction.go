package barbell500

import (
	"sort"
	"time"

	"gelt/internal/money"
)

// A fresh account owns both the traded positions and the independent
// equal-budget sizing history. Only the signal panels carry pre-roll.
type conjunctionAccount struct {
	books   invBooks
	control manifestControl
	policy  pathPolicy
	audit   audit
}

func newConjunction(e, c panel, stress int64, inverse bool) *conjunctionAccount {
	c.volCap = true
	b := &conjunctionAccount{
		books:   invPair(e, c, stress),
		control: manifestControl{limits: invLimits{capUSD, capUSD}},
		policy:  pathPolicy{window: 20, gate: btcSignedGate(c.rows["BTC/USD"])},
		audit:   audit{high: money.Int(500), Run: Run{Stress: stress, Hard: []string{}, Peak: []string{}, Flattened: map[string]string{}}},
	}
	if inverse {
		b.control.books = invPair(e, c, stress)
	}
	return b
}

// The signed gate can veto a continuing hold. panel.choose applies VolCap
// only to a new breakout winner. Both books see the same completed closes.
func (b *conjunctionAccount) advance(ts int64, index [2]int, etf string, active, terminal bool) error {
	a := &b.audit
	old := [2]string{b.books[0].held, b.books[1].held}
	var targets [2]string
	resize := false
	if !a.Halted && !terminal {
		if active {
			targets = [2]string{etf, b.policy.choose(b.books[1].panel, index[1], old[1])}
		}
		if b.control.books[0] != nil {
			// A blocked sale cannot finance a transfer, resize or replacement.
			atHigh := a.Final == a.high && b.books.equity(index).Cmp(a.high) >= 0 &&
				b.books.saleableTargets(index, targets) == targets
			var err error
			resize, err = b.control.stepSignedForward(index, targets[0], active, atHigh, b.policy)
			if err != nil {
				return err
			}
		}
	}
	if err := b.books.executeForward(index, targets, b.control.limits, resize); err != nil {
		return err
	}
	if a.Halted {
		for k, s := range b.books {
			if old[k] != "" && s.held == "" {
				a.Flattened[old[k]] = time.Unix(ts, 0).UTC().Format(time.DateOnly)
			}
		}
	}
	if err := a.record(ts, b.books.equity(index)); err != nil {
		return err
	}
	a.Halted = a.Halted || a.hard || a.peak
	return nil
}

// SimulateForwardConjunction leaves the last mark open at 1x costs.
func SimulateForwardConjunction(etf ForwardETF, crypto Tape, use120d, inverse bool) (Forward, error) {
	return simulateForwardConjunction(etf, crypto, use120d, inverse, nil)
}

// SimulateForwardConjunctionWithEpisodes uses the exact post-cost marks
// from the same pass as the summary, before any wire rounding.
func SimulateForwardConjunctionWithEpisodes(etf ForwardETF, crypto Tape, use120d, inverse bool) (Forward, []money.Decimal, []DrawdownEpisode, error) {
	marks := make([]money.Decimal, len(crypto.Sessions))
	f, err := simulateForwardConjunction(etf, crypto, use120d, inverse, marks)
	if err != nil {
		return Forward{}, nil, nil, err
	}
	episodes, err := ComputeDrawdownEpisodes(crypto.Sessions, marks)
	if err != nil {
		return Forward{}, nil, nil, err
	}
	return f, marks, episodes, nil
}

func simulateForwardConjunction(etf ForwardETF, crypto Tape, use120d, inverse bool, marks []money.Decimal) (Forward, error) {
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
	b := newConjunction(e, c, 1, inverse)
	f := Forward{
		AsOf: through, State: "warmup", Reserve: money.Int(50),
		CryptoFirstDate:  time.Unix(days[0], 0).UTC(),
		ETFFirstDate:     dates[0].UTC().Truncate(24 * time.Hour),
		ETFBarsProcessed: sort.Search(len(dates), func(i int) bool { return dates[i].Unix() >= days[0] }),
	}
	for i, ts := range days {
		j, session := e.index[ts]
		var target string
		if !session {
			j = -1
		} else if use120d {
			target = plan[j]
		} else if f.State == "active" {
			target = lowVolWinner(e, j)
		}
		if err := b.advance(ts, [2]int{j, i}, target, f.State == "active", false); err != nil {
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
		} else if ForwardReady(f.ETFBarsProcessed, f.BarsProcessed, use120d) {
			f.State = "active"
		}
	}
	f.Equity, f.MaxDDPct = b.audit.Final, b.audit.MaxDD.Mul(money.Int(100))
	f.ETFCap, f.CryptoCap = b.control.limits[0], b.control.limits[1]
	f.ETFHeld, f.CryptoHeld = b.books[0].held, b.books[1].held
	return f, nil
}
