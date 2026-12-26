package barbell500

import (
	"time"

	"gelt/internal/money"
)

// ForwardReady preserves the joint forward warmup. A fully pre-rolled 120d
// ETF can also trade while crypto accumulates its own breakout history, as
// in the historical replay. The initial account mark is always $500.
func ForwardReady(etfBars, cryptoBars int, use120d bool) bool {
	return etfBars >= 60 && cryptoBars >= 55 || use120d && etfBars >= 121 && cryptoBars > 0
}

// Anchor to the first 2021 session when present, otherwise to the start of
// the supplied exchange calendar. A missing prefix of observed bars must
// not shift the five-session clock. Pre-roll provides closes, not positions.
func forwardPlan120d(e panel, calendar, dates []time.Time, first int64, through time.Time) []string {
	for i, at := range calendar {
		if at.UTC().Year() == 2021 {
			e.anchor = i
			break
		}
	}
	e.anchor -= len(calendar) - len(dates)
	sessions := make([]int64, len(dates))
	for i, at := range dates {
		ts := at.UTC().Truncate(24 * time.Hour).Unix()
		if ts >= first && at.Before(through) {
			sessions[i] = ts
		}
	}
	return plan120d(e, sessions)
}

// SimulateForward120d leaves the last mark open at 1x costs. The ETF
// follows the five-session momentum plan and crypto uses the capped breakout.
func SimulateForward120d(etf ForwardETF, crypto Tape, inverse bool) (Forward, error) {
	return simulateForward(etf, crypto, inverse, true, nil)
}

// SimulateForward120dWithEpisodes captures the exact post-cost marks and
// their drawdowns in the same simulation that produces the summary.
func SimulateForward120dWithEpisodes(etf ForwardETF, crypto Tape, inverse bool) (Forward, []money.Decimal, []DrawdownEpisode, error) {
	marks := make([]money.Decimal, len(crypto.Sessions))
	f, err := simulateForward(etf, crypto, inverse, true, marks)
	if err != nil {
		return Forward{}, nil, nil, err
	}
	episodes, err := ComputeDrawdownEpisodes(crypto.Sessions, marks)
	if err != nil {
		return Forward{}, nil, nil, err
	}
	return f, marks, episodes, nil
}
