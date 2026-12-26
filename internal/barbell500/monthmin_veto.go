package barbell500

// At open i the trailing 21 completed closes end at i-1. An equal
// minimum vetoes the already selected winner. Never promote a runner-up.
func monthMinVeto(rows []bar, i int) bool {
	if i < 21 || i > len(rows) {
		return false
	}
	for _, row := range rows[i-21 : i-1] {
		if rows[i-1].close.Cmp(row.close) > 0 {
			return false
		}
	}
	return true
}

// Count signal decisions once, independently of venues, allocations and
// fees. The terminal open is reserved for liquidation, not selection.
func monthMinPlan(e panel, sessions []int64) (plan []string, winners, vetoes int) {
	plan = make([]string, len(sessions))
	for i, ts := range sessions {
		if ts < start || ts >= end-day {
			continue
		}
		winner := lowVolWinner(e, i)
		if winner == "" {
			continue
		}
		winners++
		if monthMinVeto(e.rows[winner], i) {
			vetoes++
			continue
		}
		plan[i] = winner
	}
	return plan, winners, vetoes
}

// ReplayWithMonthMinFixed uses the same fixed fees as ReplayWithLowVol.
func ReplayWithMonthMinFixed(etf, crypto Tape, mode Mode) (Result, error) {
	return replayMonthMin(etf, crypto, mode, false)
}

// ReplayWithMonthMinInvVol applies the veto to both the traded and sizing books.
func ReplayWithMonthMinInvVol(etf, crypto Tape, mode Mode) (Result, error) {
	return replayMonthMin(etf, crypto, mode, true)
}

func replayMonthMin(etf, crypto Tape, mode Mode, inverse bool) (Result, error) {
	e, c, err := skewPanels(etf, crypto, mode)
	if err != nil {
		return Result{}, err
	}
	plan, _, _ := monthMinPlan(e, etf.Sessions)
	// monthlyRuns consumes targets verbatim. The plan, not this executor,
	// sets the decision frequency. Use the original daily clock and zero lag.
	runs, err := monthlyRuns(e, c, plan, mode, inverse, 0, start, end-day)
	if err != nil {
		return Result{}, err
	}
	return Result{Tier3Locked: true, Route: Route, Source: crypto.Source, MinHoldSessions: 1, Runs: runs}, nil
}
