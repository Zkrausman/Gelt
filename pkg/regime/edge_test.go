package regime_test

import (
	"slices"
	"testing"
	"time"

	"gelt/internal/money"
	"gelt/pkg/macro"
	"gelt/pkg/regime"
)

func TestEdgeCompletedHistory(t *testing.T) {
	c := config()
	calm := proxy(t, 72*time.Hour, 21)
	// Elapsed intervals are not bars. A gap does not create observations
	// or reset persistence across otherwise valid completed bars.
	sparse := history(100, 101, 102, 103, 104)
	for i := range sparse[:2] {
		sparse[i].Start = sparse[i].Start.Add(-24 * time.Hour)
	}
	partial := history(100, 100, 100)
	partial[2].Start = partial[2].Start.Add(time.Nanosecond)
	for _, tc := range []struct {
		name string
		bars []regime.CausalBar
		want regime.CausalRegime
	}{
		{"empty", nil, regime.UnknownWarmup},
		{"gap below warmup", []regime.CausalBar{sparse[0], sparse[4]}, regime.UnknownWarmup},
		{"unfinished third bar", partial, regime.UnknownWarmup},
		{"minimum flat", history(100, 100, 100), regime.Chop},
		{"persistent flat", history(100, 100, 100, 100, 100, 100), regime.Chop},
		{"trend across gap", sparse, regime.Bull},
	} {
		t.Run(tc.name, func(t *testing.T) {
			before := slices.Clone(tc.bars)
			want := regime.Decision{Regime: tc.want, Macro: macro.MacroCalm, Reason: regime.ReasonNormal, Multiplier: money.Int(1)}
			if tc.want == regime.UnknownWarmup {
				want.Reason, want.Multiplier = regime.ReasonWarmup, money.Int(0)
			}
			for range 3 {
				got, err := c.EvaluateCausal(tc.bars, calm, decisionTime)
				if err != nil || got != want || !slices.Equal(tc.bars, before) {
					t.Fatalf("got %+v, %v, want %+v with unchanged history", got, err, want)
				}
			}
		})
	}
}

func TestEdgeOverlappingHistory(t *testing.T) {
	c := config()
	bars := history(100, 100, 100)
	bars[1].Start = bars[1].Start.Add(-time.Nanosecond)
	if d, err := c.EvaluateCausal(bars, nil, decisionTime); err == nil || !d.Multiplier.IsZero() {
		t.Fatalf("overlap must fail with zero size: %+v, %v", d, err)
	}
}
