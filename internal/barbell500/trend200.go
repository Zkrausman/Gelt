package barbell500

import "gelt/internal/money"

// trend200Winner gates the daily Batch 18 winner, never a runner-up.
// At open i, the last completed close is also the last term of the SMA.
func trend200Winner(e panel, i int) string {
	const window = 200
	if i < window {
		return ""
	}
	winner := lowVolWinner(e, i)
	if winner == "" {
		return ""
	}
	rows := e.rows[winner][i-window : i]
	var sum money.Decimal
	for _, row := range rows {
		sum = sum.Add(row.close)
	}
	if rows[window-1].close.Mul(money.Int(window)).Cmp(sum) <= 0 {
		return ""
	}
	return winner
}

// ReplayWithTrend200Fixed applies the ETF trend gate with fixed $225 books
// and the legacy 15/25 bp crypto entry/exit profile.
func ReplayWithTrend200Fixed(etf, crypto Tape, mode Mode) (Result, error) {
	return replayTrend200(etf, crypto, mode, false)
}

// ReplayWithTrend200InvVol applies the same gate to both the traded book
// and the lagged sizing control, with Batch 23's 25/25 bp crypto fees.
func ReplayWithTrend200InvVol(etf, crypto Tape, mode Mode) (Result, error) {
	return replayTrend200(etf, crypto, mode, true)
}

func replayTrend200(etf, crypto Tape, mode Mode, invVol bool) (Result, error) {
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

	// Full ETF history supplies warmup. Only opens in the common window
	// receive targets, shared across cost tiers and independent of fills.
	plan := make([]string, len(etf.Sessions))
	for _, i := range e.index {
		plan[i] = trend200Winner(e, i)
	}
	result := Result{Tier3Locked: true, Route: Route, Source: crypto.Source, MinHoldSessions: 1}
	for stress := int64(1); stress <= 3; stress++ {
		var run Run
		if invVol {
			run, err = invRun(e, c, plan, stress, mode, 0)
		} else {
			run, err = trend200FixedRun(e, c, plan, stress, mode)
		}
		if err != nil {
			return Result{}, err
		}
		result.Runs = append(result.Runs, run)
	}
	return result, nil
}

func trend200FixedRun(e, c panel, plan []string, stress int64, mode Mode) (Run, error) {
	left, right := book(e, stress), book(c, stress)
	a := audit{Run: Run{Stress: stress, Hard: []string{}, Peak: []string{}}}
	for ts := int64(start); ts < end; ts += day {
		if i, ok := left.index[ts]; ok {
			// As in ReplayWithLowVol, turn each session into a decision
			// on the sole eligible symbol. An empty list requires cash.
			left.anchor, left.symbols = i, nil
			if plan[i] != "" {
				left.symbols = plan[i : i+1]
			}
		}
		if err := a.advance(ts, left, right, mode); err != nil {
			return Run{}, err
		}
	}
	for i, b := range []*sleeve{left, right} {
		if b.held != "" || !b.units.IsZero() || b.mark != b.cash || b.sides%2 != 0 {
			return Run{}, errInvalid
		}
		a.Sides[i], a.Switches[i], a.Fees[i] = b.sides, b.switches, b.fees
	}
	return a.Run, nil
}
