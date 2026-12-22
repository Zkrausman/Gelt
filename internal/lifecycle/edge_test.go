package lifecycle

import (
	"bytes"
	"encoding/json"
	"path/filepath"
	"testing"

	"gelt/internal/money"
)

func TestEdgeCooldownDigest(t *testing.T) {
	run := func() []byte {
		dir := t.TempDir()
		// Exactly 2500 bps and 10 bps drift pass. A breach during recovery
		// interrupts the two consecutive clean bars needed to return to shadow.
		for day, want := range []struct{ drawdown, stage, reason, clean string }{
			{"0.25", paper, "POLICY_PASSED", ""},
			{"0.2500000000000000001", demoted, "DRAWDOWN_BREACH", ""},
			{"0.25", demoted, "COOLDOWN", "1"},
			{"0.26", demoted, "DRAWDOWN_BREACH", ""},
			{"0.25", demoted, "COOLDOWN", "1"},
			{"0.25", shadow, "COOLDOWN_COMPLETE", "2"},
			{"0.25", paper, "POLICY_PASSED", ""},
		} {
			s := tick(t, dir, day, want.drawdown, "current", "15", 0, 1)
			if !s.Locked || len(s.Recent) != day+1 || s.Stages["alpha"] != want.stage {
				t.Fatal(day, s)
			}
			r := s.Recent[day]
			if r.Reason != want.reason || r.Metrics["clean_bars"] != want.clean {
				t.Fatal(day, r)
			}
			if want.stage != paper && (s.Cash != one || len(s.Allocations) != 0) {
				t.Fatal(day, s)
			}
		}
		d, err := Digest(DigestInputs{Lifecycle: filepath.Join(dir, "snapshot.json")}, "weekly", start.AddDate(0, 0, 6))
		if err != nil || d.Lifecycle.Counts["recent_receipts_in_window"] != 7 || d.Lifecycle.Counts["recent_transitions_in_window"] != 4 || d.Markdown == "" {
			t.Fatal(d, err)
		}
		raw, err := json.Marshal(d)
		if err != nil {
			t.Fatal(err)
		}
		return raw
	}
	if !bytes.Equal(run(), run()) {
		t.Fatal("digest differs across independent replays")
	}
}

func TestEdgeAllocation(t *testing.T) {
	for _, tc := range []struct{ name, stage, cap, reserve, weight string }{
		{"empty", "", "1", "0", "0"},
		{"ineligible", shadow, "1", "0", "0"},
		{"cap", paper, "0.450000009", "0.1", "0.45"},
		{"reserve", paper, "1", "0.100000001", "0.89999999"},
		{"all_cash", paper, "1", "1", "0"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := policy{Allocator: "equal_weight", Cap: money.MustParse(tc.cap), Reserve: money.MustParse(tc.reserve)}
			latest := map[string]Receipt{}
			if tc.stage != "" {
				latest["alpha"] = Receipt{To: tc.stage}
			}
			weights, cash, err := allocate(p, latest)
			wantCount := 0
			if tc.stage == paper {
				wantCount = 1
			}
			w, ok := weights["alpha"]
			if err != nil || ok != (tc.stage == paper) || len(weights) != wantCount ||
				w != money.MustParse(tc.weight) || w.Add(cash) != one || cash.Cmp(p.Reserve) < 0 {
				t.Fatal(weights, cash, err)
			}
		})
	}
}
