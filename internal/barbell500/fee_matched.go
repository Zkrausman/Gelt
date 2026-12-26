package barbell500

// ReplayWith120dVolCapFixed25bp holds both budgets at $225, retaining
// Batch 29's ETF clock, VolCap selection and Batch 23's two-sided fees.
func ReplayWith120dVolCapFixed25bp(etf, crypto Tape, mode Mode) (Result, error) {
	return replayFixed25bp(etf, crypto, mode, plan120d)
}

// ReplayWithLowVolFixed25bp is the equal-budget control for ReplayWithInvVol.
func ReplayWithLowVolFixed25bp(etf, crypto Tape, mode Mode) (Result, error) {
	return replayFixed25bp(etf, crypto, mode, dailyLowVolPlan)
}

func dailyLowVolPlan(e panel, sessions []int64) []string {
	plan := make([]string, len(sessions))
	for _, i := range e.index {
		plan[i] = lowVolWinner(e, i)
	}
	return plan
}

func replayFixed25bp(etf, crypto Tape, mode Mode, targets func(panel, []int64) []string) (Result, error) {
	e, c, err := skewPanels(etf, crypto, mode)
	if err != nil {
		return Result{}, err
	}
	plan := targets(e, etf.Sessions)
	result := Result{Tier3Locked: true, Route: Route, Source: crypto.Source, MinHoldSessions: 1}
	for stress := int64(1); stress <= 3; stress++ {
		// Use the native account path with fixed limits, no transfers,
		// no resize signals and matching fees on both crypto sides.
		_, run, err := manifestPath(e, c, plan, nil, "fixed_25bp", mode, stress)
		if err != nil {
			return Result{}, err
		}
		result.Runs = append(result.Runs, run)
	}
	return result, nil
}
