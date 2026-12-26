package barbell500

import "gelt/internal/money"

// Each entry at i governs the open of i for BOTH coins. The 28 returns
// end at close i-1 and need 29 closes. Maintain exact positive and
// negative sums so removing yesterday's oldest return loses no precision.
func btcSignedGate(rows []bar) []bool {
	const days = 28
	gate := make([]bool, len(rows))
	var ring [days]money.Decimal
	var up, down money.Decimal
	for i := 2; i < len(rows); i++ {
		slot := i % days
		old := ring[slot]
		if old.Sign() < 0 {
			down = down.Add(old)
		} else {
			up = up.Sub(old)
		}
		r := rows[i-1].close.Quo(rows[i-2].close).Sub(one)
		ring[slot] = r.Mul(r.Abs())
		if r.Sign() < 0 {
			down = down.Sub(ring[slot])
		} else {
			up = up.Add(ring[slot])
		}
		// (up-down)/(up+down) >= 0 iff up >= down for positive mass.
		gate[i] = i > days && up.Sign() > 0 && up.Cmp(down) >= 0
	}
	return gate
}

// Signed variance replaces the entry-only VolCap filter. Closing the
// gate also exits a held position, including in the equal-budget control.
func signedReplay(targets func(panel, []int64) []string, allocator string) replayFunc {
	return func(etf, crypto Tape, mode Mode) (Result, error) {
		e, c, err := skewPanels(etf, crypto, mode)
		if err != nil {
			return Result{}, err
		}
		c.volCap = false
		plan := targets(e, etf.Sessions)
		policy := pathPolicy{window: 20, gate: btcSignedGate(c.rows["BTC/USD"])}
		result := Result{Tier3Locked: true, Route: Route, Source: crypto.Source, MinHoldSessions: 1}
		for stress := int64(1); stress <= 3; stress++ {
			_, run, err := policy.path(e, c, plan, nil, allocator, mode, stress)
			if err != nil {
				return Result{}, err
			}
			result.Runs = append(result.Runs, run)
		}
		return result, nil
	}
}
