package barbell500

// ReplayWith120dVolCapInvVol applies the bounded Batch 23 allocation to
// the original five-session ETF clock and the volatility-capped breakout.
func ReplayWith120dVolCapInvVol(etf, crypto Tape, mode Mode) (Result, error) {
	return replay120dInvVol(etf, crypto, mode, true)
}

// ReplayWith120dDonchianInvVol leaves the 55/20 breakout uncapped.
func ReplayWith120dDonchianInvVol(etf, crypto Tape, mode Mode) (Result, error) {
	return replay120dInvVol(etf, crypto, mode, false)
}

// The full ETF calendar fixes the 2021 anchor. Start the account flat
// and carry each completed-close decision across the four intervening
// sessions. Both the control and traded books receive the same signal.
func plan120d(e panel, sessions []int64) []string {
	plan := make([]string, len(sessions))
	var target string
	for i, ts := range sessions {
		if ts >= start {
			target = e.choose(i, target)
			plan[i] = target
		}
	}
	return plan
}

func replay120dInvVol(etf, crypto Tape, mode Mode, volCap bool) (Result, error) {
	if (mode != Audit && mode != EnforceBreaker) ||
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
	c.volCap = volCap
	plan := plan120d(e, etf.Sessions)
	result := Result{Tier3Locked: true, Route: Route, Source: crypto.Source, MinHoldSessions: 1}
	for stress := int64(1); stress <= 3; stress++ {
		r, err := invRun(e, c, plan, stress, mode, 0)
		if err != nil {
			return Result{}, err
		}
		result.Runs = append(result.Runs, r)
	}
	return result, nil
}
