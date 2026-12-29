package lifecycle

import (
	"strconv"
	"testing"
	"time"

	"gelt/internal/money"
)

func coreReceipt(day int) Receipt {
	bar := time.Date(2025, 2, day, 0, 0, 0, 0, time.UTC)
	return Receipt{
		ID: "lowvol-capped-core", Key: "key-" + strconv.Itoa(day),
		From: paper, To: paper, Reason: "HOLD",
		Metrics: map[string]string{
			"bar_unix":     strconv.FormatInt(bar.Unix(), 10),
			"drawdown_bps": "0", "slippage_drift_bps": "10", "decay_slippage_drift_bps": "0",
			"fast_down": "0", "fast_up": "0", "slow_loss": "0",
		},
	}
}

func TestCoreExactBreachThresholds(t *testing.T) {
	p := Policy{Drawdown: money.Int(2500), Drift: money.Int(15)}
	for _, tc := range []struct{ metric, good, bad, reason string }{
		{"slippage_drift_bps", "10", "10.00000000000000000000000001", "SLIPPAGE_DRIFT"},
		{"decay_slippage_drift_bps", "29/3", "31/3", "SLIPPAGE_DRIFT"},
		{"drawdown_bps", "2500", "2500.0000000000000000001", "DRAWDOWN_BREACH"},
		{"fast_up", "10.99999999999999999999", "11", "FAST_BREAK"},
		{"fast_down", "10.99999999999999999999", "11", "FAST_BREAK"},
		{"slow_loss", "10", "14", "CUSUM"},
	} {
		t.Run(tc.metric, func(t *testing.T) {
			r := coreReceipt(1)
			r.Metrics[tc.metric] = tc.good
			if reason, healthy, err := coreHealth(r, p); err != nil || !healthy || reason != "" {
				t.Fatal(reason, healthy, err)
			}
			r.Metrics[tc.metric] = tc.bad
			r.Metrics["stale"] = "1"
			r.Reason = frozen
			if reason, healthy, err := coreHealth(r, p); err != nil || healthy || reason != tc.reason {
				t.Fatal(reason, healthy, err)
			}
			r.Metrics[tc.metric] = "NaN"
			if _, _, err := coreHealth(r, p); err == nil {
				t.Fatal("malformed metric accepted")
			}
		})
	}
}

func TestCoreStreakRequiresUnbrokenEvidence(t *testing.T) {
	p := Policy{Cooldown: 3, Drawdown: money.Int(2500)}
	for _, tc := range []struct {
		name   string
		change func(*Receipt)
	}{
		{"trip", func(r *Receipt) { r.Reason = "HARD_BREAKER" }},
		{"slip", func(r *Receipt) { r.Metrics["slippage_drift_bps"] = "11" }},
		{"stale", func(r *Receipt) { r.Metrics["stale"] = "1" }},
		{"halt", func(r *Receipt) { r.Metrics["halted"] = "1" }},
		{"missing fast", func(r *Receipt) { delete(r.Metrics, "fast_up") }},
		{"missing drift", func(r *Receipt) { delete(r.Metrics, "slippage_drift_bps") }},
		{"partial", func(r *Receipt) { r.Reason = "INSUFFICIENT_EVIDENCE" }},
		{"watch", func(r *Receipt) { r.Metrics["loss_watch"] = "1" }},
		{"paused", func(r *Receipt) { r.To = paused }},
		{"non-midnight", func(r *Receipt) { r.Metrics["bar_unix"] = "1" }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var s coreStreak
			for day, want := range []int{0, 1, 2, 0, 1, 2, 3} {
				r := coreReceipt(day + 1)
				switch day {
				case 0:
					r.Reason = "ALPHA_DECAY"
				case 3:
					tc.change(&r)
				}
				if err := s.observe(r, p); err != nil {
					t.Fatal(err)
				}
				if s.Healthy != want || s.Eligible != (want == 3) {
					t.Fatalf("bar %d expected %d healthy, got %+v", day, want, s)
				}
			}
		})
	}
}

func TestCoreStreakGapAndCheckpointReset(t *testing.T) {
	p := Policy{Cooldown: 3, Drawdown: money.Int(2500)}
	var s coreStreak
	for _, tc := range []struct{ day, generic, want int }{
		{1, 0, 0}, {2, 1, 1}, {3, 2, 2}, {5, 3, 1}, {6, 4, 2},
		{7, 1, 1}, {8, 2, 2}, {9, 3, 3},
	} {
		r := coreReceipt(tc.day)
		r.From, r.To, r.Reason = demoted, demoted, "COOLDOWN"
		r.Metrics["clean_bars"] = strconv.Itoa(tc.generic)
		if tc.day == 1 {
			r.From, r.Reason = paper, "DRAWDOWN_BREACH"
		} else if tc.generic == 3 {
			r.To, r.Reason = shadow, "COOLDOWN_COMPLETE"
		}
		if err := s.observe(r, p); err != nil || s.Healthy != tc.want || s.Eligible != (tc.day == 9) {
			t.Fatal(tc, s, err)
		}
	}
	p.Cooldown = 0
	if err := s.observe(coreReceipt(10), p); err != nil || s.Eligible {
		t.Fatal("zero cooldown enabled recovery", s, err)
	}
}
