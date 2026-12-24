package barbell500

import "gelt/internal/money"

// lowVolScore returns zero for ineligible candidates. Batch 14's
// macro6_lowvol_60 uses a 120-session gain despite the strategy name.
func lowVolScore(rows []bar, i int) money.Decimal {
	const horizon, days = 120, 20
	if i <= horizon || i > len(rows) {
		return money.Decimal{}
	}
	history := rows[i-horizon-1 : i]
	for _, row := range history {
		if !row.close.Valid() || row.close.Sign() <= 0 {
			return money.Decimal{}
		}
	}
	gain := history[horizon].close.Quo(history[0].close).Sub(one)
	if gain.Sign() <= 0 {
		return money.Decimal{}
	}

	previous := history[horizon-days].close
	var sum, squares money.Decimal
	for _, row := range history[horizon-days+1:] {
		r := row.close.Quo(previous).Sub(one)
		sum = sum.Add(r)
		squares = squares.Add(r.Mul(r))
		previous = row.close
	}
	variance := money.Int(days).Mul(squares).Sub(sum.Mul(sum)).Quo(money.Int(days * days))
	if variance.Sign() <= 0 {
		return money.Decimal{}
	}
	return gain.Mul(gain).Quo(variance)
}

// lowVolWinner considers the fixed ascending universe. Strict improvement
// keeps the alphabetically first symbol on an exact tie.
func lowVolWinner(p panel, i int) string {
	best := ""
	var score money.Decimal
	for _, s := range funds {
		if s == "SPY" {
			continue
		}
		if v := lowVolScore(p.rows[s], i); v.Cmp(score) > 0 {
			best, score = s, v
		}
	}
	return best
}

// ReplayWithLowVol pairs daily macro6_lowvol_60 with crypto_55_20_volcap.
// It shares the existing books, execution rules and combined breaker.
func ReplayWithLowVol(etf, crypto Tape, mode Mode) (Result, error) {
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

	// Targets depend only on completed closes, independent of fee tier.
	plan := make([][]string, len(etf.Sessions))
	for _, i := range e.index {
		if s := lowVolWinner(e, i); s != "" {
			plan[i] = []string{s}
		}
	}
	result := Result{Tier3Locked: true, Route: Route, Source: crypto.Source, MinHoldSessions: 1}
	for stress := int64(1); stress <= 3; stress++ {
		left, right := book(e, stress), book(c, stress)
		a := audit{Run: Run{Stress: stress, Hard: []string{}, Peak: []string{}}}
		for ts := int64(start); ts < end; ts += day {
			if i, ok := left.index[ts]; ok {
				// Make this open a rebalance in the local book. choose
				// rechecks positive gain on the sole winner (nil means cash).
				left.anchor, left.symbols = i, plan[i]
			}
			if err := a.advance(ts, left, right, mode); err != nil {
				return Result{}, err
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
