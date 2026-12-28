package barbell500

import (
	"time"

	"gelt/internal/money"
)

// QualifyCappedCore fixes the LowVol/SPY200 plan, signed variance with
// entry-only VolCap, and capped InvVol. Keep the existing qualification
// calendars, coverage checks and strict gates. No owner inventory enters
// either synthetic starting book.
func QualifyCappedCore(etf, crypto Tape) (Qualification, error) {
	if (etf.Source == "synthetic") != (crypto.Source == "synthetic") {
		return Qualification{}, errInvalid
	}
	return qualify(etf, crypto, qualifyCappedCoreWindow)
}

func qualifyCappedCoreWindow(label string, independent bool, e, c panel, from, until int64, sessions []int64) (Window, error) {
	w := Window{Label: label, Independent: independent, Start: time.Unix(from, 0).UTC(), End: time.Unix(until, 0).UTC(),
		CalendarDays: (until - from) / day, ETFSessions: len(sessions)}
	lastETF := sessions[len(sessions)-1]
	for tier := range w.Runs {
		// Each window starts flat. Only prior completed signal history
		// crosses the boundary, never risk marks, cash, positions or halts.
		b := newConjunction(e, c, int64(tier+1), true)
		b.policy.defense = &defensePlan{variant: cappedCore}
		for ts := from; ts < until; ts += day {
			j, session := e.index[ts]
			if !session {
				j = -1
			}
			index := [2]int{j, c.index[ts]}
			if err := b.settleCappedCore(ts, index, lastETF, until-day); err != nil {
				return Window{}, err
			}
		}
		a := b.audit
		r := QualificationRun{Stress: a.Stress, Final: a.Final, Net: a.Final.Quo(money.Int(500)).Sub(one), MaxDD: a.MaxDD,
			Hard: a.Hard, Peak: a.Peak, Halted: a.Halted, Flattened: a.Flattened, Dust: a.Dust}
		cash := money.Int(50)
		for k, sleeve := range b.books {
			if sleeve.held != "" || !sleeve.units.IsZero() || sleeve.mark != sleeve.cash {
				return Window{}, errInvalid
			}
			cash = cash.Add(sleeve.cash)
			r.Sides[k], r.Switches[k], r.Fees[k] = sleeve.sides, sleeve.switches, sleeve.fees
		}
		if !r.Net.Valid() || r.Final != cash {
			return Window{}, errInvalid
		}
		w.Runs[tier] = r
	}
	return w, nil
}

// Use the ablation's historical control and execution for both books.
// An open-ended forward run can wait for a sub-$10 exit to recover.
// Qualification must reject that path at the first blocked sale.
func (b *conjunctionAccount) settleCappedCore(ts int64, index [2]int, lastETF, lastCrypto int64) error {
	a := &b.audit
	if a.Halted || ts == lastCrypto {
		// Preserve the conjunction's liquidation dates, but never defer
		// an unsaleable exit at an open. Closed markets carry their mark.
		if b.books.saleableTargets(index, [2]string{}) != [2]string{} {
			return errInvalid
		}
		return b.advance(ts, index, "", false, true)
	}
	var etf string
	if j := index[0]; j >= 0 && ts < lastETF {
		e := b.books[0].panel
		if winner := lowVolWinner(e, j); !equityVeto(winner, e.rows["SPY"], j) {
			etf = winner
		}
	}
	crypto := b.books[1]
	targets := [2]string{etf, b.policy.choose(crypto.panel, index[1], crypto.held)}
	atHigh := a.Final == a.high && b.books.equity(index).Cmp(a.high) >= 0
	resize, err := b.control.step(index, etf, atHigh, b.policy)
	if err != nil {
		return err
	}
	if err := b.books.execute(index, targets, b.control.limits, resize); err != nil {
		return err
	}
	if err := a.record(ts, b.books.equity(index)); err != nil {
		return err
	}
	a.Halted = a.hard || a.peak
	return nil
}
