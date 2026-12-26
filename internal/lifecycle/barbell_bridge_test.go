package lifecycle

import (
	"slices"
	"testing"
	"time"

	"gelt/internal/barbell500"
	"gelt/internal/money"
)

func barbellFixture(t *testing.T, marks ...string) BarbellEvidence {
	t.Helper()
	start := time.Date(2025, 3, 1, 0, 0, 0, 0, time.UTC)
	e := BarbellEvidence{Mode: "fixed", Tier3Locked: true, Verified: true, AsOf: start.AddDate(0, 0, len(marks))}
	for i, mark := range marks {
		e.Sessions = append(e.Sessions, start.AddDate(0, 0, i).Unix())
		e.Marks = append(e.Marks, money.MustParse(mark))
	}
	var err error
	e.Episodes, err = barbell500.ComputeDrawdownEpisodes(e.Sessions, e.Marks)
	if err != nil {
		t.Fatal(err)
	}
	return e
}

func TestBarbellBreakerExactAndLatched(t *testing.T) {
	for _, c := range []struct {
		peak, mark string
		trips      int
	}{
		{"500", "425.000000001", 0}, {"500", "425", 1}, {"500", "424.999999999", 1},
		{"600", "510.000000001", 0}, {"600", "510", 1}, {"600", "509.999999999", 1},
	} {
		e := barbellFixture(t, "500", c.peak, c.mark, "610", "620")
		e.BreakerTrips = c.trips
		got, err := EvaluateBarbell(e, e.AsOf)
		if err != nil || len(got.Transitions) != c.trips {
			t.Fatal(c, got, err)
		}
		if c.trips == 1 && (got.State != BarbellDemoted || got.Transitions[0] !=
			(BarbellTransition{"2025-03-03", BarbellShadow, BarbellDemoted, "HARD_BREAKER"})) {
			t.Fatal("breaker did not latch at first crossing", got)
		}
		if c.trips == 0 && got.State != BarbellShadow {
			t.Fatal("rounded near miss", got)
		}
		e.BreakerTrips = 1 - c.trips
		if _, err := EvaluateBarbell(e, e.AsOf); err == nil {
			t.Fatal("accepted contradictory breaker receipt")
		}
	}
}

func TestBarbellEpisodePrefixes(t *testing.T) {
	path := []string{"500", "490", "490", "495", "493", "499", "500", "499", "501", "501"}
	want := []BarbellTransition{
		{"2025-03-06", "SHADOW", "DEMOTED", "DRAWDOWN_DECAY"},
		{"2025-03-07", "DEMOTED", "COOLDOWN", "PEAK_RECOVERED"},
		{"2025-03-08", "COOLDOWN", "DEMOTED", "COOLDOWN_RESET"},
		{"2025-03-09", "DEMOTED", "COOLDOWN", "PEAK_RECOVERED"},
		{"2025-03-10", "COOLDOWN", "SHADOW", "COOLDOWN_COMPLETE"},
	}
	for n := 1; n <= len(path); n++ {
		e := barbellFixture(t, path[:n]...)
		e.Mode = "invvol"
		got, err := EvaluateBarbell(e, e.AsOf.Add(24*time.Hour-time.Nanosecond))
		if err != nil || got.Mode != e.Mode || !slices.Equal(got.Transitions, want[:max(0, n-5)]) {
			t.Fatal(n, got, err)
		}
	}
	// A recovery on the fifth observation is not five underwater days.
	e := barbellFixture(t, "500", "499", "499", "499", "499", "500", "499")
	if got, err := EvaluateBarbell(e, e.AsOf); err != nil || got.State != BarbellShadow || len(got.Transitions) != 0 {
		t.Fatal(got, err)
	}
	e = barbellFixture(t, append(path[:6], "425", "500", "500")...)
	e.BreakerTrips = 1
	if got, err := EvaluateBarbell(e, e.AsOf); err != nil || got.State != BarbellDemoted ||
		len(got.Transitions) != 2 || got.Transitions[1].Reason != "HARD_BREAKER" {
		t.Fatal("hard escalation lost", got, err)
	}
}

func TestBarbellEvidenceRefusals(t *testing.T) {
	for name, corrupt := range map[string]func(*BarbellEvidence){
		"unverified":     func(e *BarbellEvidence) { e.Verified = false },
		"unlocked":       func(e *BarbellEvidence) { e.Tier3Locked = false },
		"mode":           func(e *BarbellEvidence) { e.Mode = "live" },
		"missing":        func(e *BarbellEvidence) { e.Episodes = nil },
		"loss omitted":   func(e *BarbellEvidence) { e.Episodes = e.Episodes[:0] },
		"wrong duration": func(e *BarbellEvidence) { e.Episodes[0].DurationSessions++ },
		"wrong loss":     func(e *BarbellEvidence) { e.Episodes[0].DrawdownPct = money.MustParse("0.02") },
		"history gap":    func(e *BarbellEvidence) { e.Sessions[1]-- },
		"extra capital":  func(e *BarbellEvidence) { e.Marks[0] = money.MustParse("500.01") },
		"invalid mark":   func(e *BarbellEvidence) { e.Marks[1] = money.MustParse("1e308").Mul(money.Int(10)) },
		"missing mark":   func(e *BarbellEvidence) { e.Marks = nil },
	} {
		t.Run(name, func(t *testing.T) {
			e := barbellFixture(t, "500", "495", "500")
			corrupt(&e)
			if _, err := EvaluateBarbell(e, e.AsOf); err == nil {
				t.Fatal("accepted bad evidence")
			}
		})
	}
	e := barbellFixture(t, "500")
	for _, now := range []time.Time{{}, e.AsOf.Add(-time.Nanosecond), e.AsOf.Add(24 * time.Hour)} {
		if _, err := EvaluateBarbell(e, now); err == nil {
			t.Fatal("accepted wrong clock", now)
		}
	}
}
