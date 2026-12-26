package lifecycle

import (
	"errors"
	"slices"
	"time"

	"gelt/internal/barbell500"
	"gelt/internal/money"
)

const (
	BarbellShadow   = "SHADOW"
	BarbellDemoted  = "DEMOTED"
	BarbellCooldown = "COOLDOWN"

	barbellDecayDays = 5
	barbellCleanDays = 2
)

// BarbellEvidence joins a verified private forward receipt to its exact
// post-cost replay. Verified comes from the local reader, never a JSON flag.
// Sessions are UTC bucket starts. AsOf is the exclusive end of the last one.
type BarbellEvidence struct {
	Mode         string
	AsOf         time.Time
	Verified     bool
	Tier3Locked  bool
	BreakerTrips int
	Sessions     []int64
	Marks        []money.Decimal
	Episodes     []barbell500.DrawdownEpisode
}

type BarbellTransition struct {
	Date   string `json:"date"`
	From   string `json:"from"`
	To     string `json:"to"`
	Reason string `json:"reason"`
}

type BarbellEvaluation struct {
	Mode        string              `json:"mode"`
	State       string              `json:"state"`
	Transitions []BarbellTransition `json:"transitions"`
}

var errBarbellEvidence = errors.New("missing or inconsistent barbell forward evidence")

// EvaluateBarbell replays the observed prefix only. A later trough or recovery
// cannot change an earlier decision. A hard trip latches for the entire book.
func EvaluateBarbell(e BarbellEvidence, now time.Time) (BarbellEvaluation, error) {
	n := len(e.Sessions)
	if !e.Verified || !e.Tier3Locked || (e.Mode != "fixed" && e.Mode != "invvol") ||
		now.IsZero() || e.AsOf != now.UTC().Truncate(24*time.Hour) ||
		n == 0 || len(e.Marks) != n || e.Episodes == nil || e.Marks[0] != money.Int(500) {
		return BarbellEvaluation{}, errBarbellEvidence
	}
	for i, ts := range e.Sessions {
		if ts != e.AsOf.AddDate(0, 0, i-n).Unix() || !e.Marks[i].Valid() || e.Marks[i].Cmp(money.Int(50)) < 0 {
			return BarbellEvaluation{}, errBarbellEvidence
		}
	}
	episodes, err := barbell500.ComputeDrawdownEpisodes(e.Sessions, e.Marks)
	if err != nil || !slices.Equal(episodes, e.Episodes) {
		return BarbellEvaluation{}, errBarbellEvidence
	}

	result := BarbellEvaluation{Mode: e.Mode, State: BarbellShadow, Transitions: []BarbellTransition{}}
	high := money.Int(500)
	underwater, clean, trips := 0, 0, 0
	for i, equity := range e.Marks {
		change := func(to, reason string) {
			date := time.Unix(e.Sessions[i], 0).UTC().Format(time.DateOnly)
			result.Transitions = append(result.Transitions, BarbellTransition{date, result.State, to, reason})
			result.State = to
		}
		// Compare before any wire rounding. Record a hard escalation even
		// when an earlier sustained decline has already demoted the book.
		limit := high.Mul(money.MustParse("0.85"))
		if !limit.Valid() {
			return BarbellEvaluation{}, errBarbellEvidence
		}
		if equity.Cmp(money.Int(425)) <= 0 || equity.Cmp(limit) <= 0 {
			change(BarbellDemoted, "HARD_BREAKER")
			trips = 1
			break
		}
		if equity.Cmp(high) < 0 {
			underwater++
			clean = 0
			switch {
			case result.State == BarbellCooldown:
				change(BarbellDemoted, "COOLDOWN_RESET")
			case result.State == BarbellShadow && underwater >= barbellDecayDays:
				change(BarbellDemoted, "DRAWDOWN_DECAY")
			}
			continue
		}
		high, underwater = equity, 0
		if result.State == BarbellDemoted {
			change(BarbellCooldown, "PEAK_RECOVERED")
		}
		if result.State == BarbellCooldown {
			clean++
			if clean >= barbellCleanDays {
				change(BarbellShadow, "COOLDOWN_COMPLETE")
			}
		}
	}
	if trips != e.BreakerTrips {
		return BarbellEvaluation{}, errBarbellEvidence
	}
	return result, nil
}
