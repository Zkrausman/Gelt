package simulation

import (
	"math"
	"slices"
	"testing"
	"time"
)

func bootstrapSample(values ...float64) BootstrapInput {
	in := BootstrapInput{Tier3Locked: true, Seed: 951, BlockLen: 1, Trials: 20}
	start := time.Date(2024, 1, 1, 0, 0, 0, 0, time.UTC)
	for i, value := range values {
		in.Returns = append(in.Returns, SessionReturn{
			Timestamp: start.AddDate(0, 0, i).Format(time.DateOnly), Return: value,
		})
	}
	return in
}

func mustBootstrap(t *testing.T, in BootstrapInput) BootstrapReport {
	t.Helper()
	got, err := EvaluateBootstrap(in)
	if err != nil {
		t.Fatal(err)
	}
	return got
}

func TestBootstrapSeededBlocks(t *testing.T) {
	in := bootstrapSample(-0.25, 0.125, -0.125, 0.25, 0.5)
	in.BlockLen = 2
	before := slices.Clone(in.Returns)
	got := mustBootstrap(t, in)
	// PCG(951,0) first draws starts 2,3,0, giving indices 2,3,3,4,0.
	// Of 20 paths, 9 touch. Nearest ranks are 1,5,10,15,19.
	want := ReturnPercentiles{
		P5: -37.70751953125, P25: -19.25048828125, P50: 15.3564453125,
		P75: 53.80859375, P95: 156.34765625,
	}
	if got.NetReturnPct != want || got.P95MaxDrawdownPct != 37.70751953125 || got.BreakerTouchProbability != 0.45 {
		t.Fatalf("unexpected distribution: %+v", got)
	}
	other := in
	other.Seed++
	if mustBootstrap(t, other).NetReturnPct == want {
		t.Fatal("seed has no effect")
	}
	other = in
	other.BlockLen = 1
	if mustBootstrap(t, other).NetReturnPct == want {
		t.Fatal("block length has no effect")
	}
	if mustBootstrap(t, in) != got || !slices.Equal(in.Returns, before) {
		t.Fatal("replay changed the report or source data")
	}
}

func TestBootstrapPathMetrics(t *testing.T) {
	for _, tc := range []struct {
		name                      string
		series                    []float64
		fee, net, drawdown, touch float64
	}{
		{"losses", []float64{-0.1, -0.1}, 0, -19, 19, 1},
		{"gains", []float64{0.1, 0.1}, 0, 21, 0, 0},
		{"exact touch then recovery", []float64{-0.15, 1}, 0, 70, 15, 1},
		{"compounded touch", []float64{1, -0.575}, 0, -15, 57.5, 1},
		{"compounded one cent above", []float64{1, -0.57499}, 0, -14.998, 57.499, 0},
		{"above breaker", []float64{-0.14999}, 0, -14.999, 14.999, 0},
		{"from later peak", []float64{1, -0.25}, 0, 50, 25, 0},
		{"fee every session", []float64{0, 0}, 1000, -19, 19, 1},
		{"total loss", []float64{-1, 1}, 0, -100, 100, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			in := bootstrapSample(tc.series...)
			in.BlockLen, in.Trials, in.FeeDragBPSPerSession = len(tc.series), 1, tc.fee
			got := mustBootstrap(t, in)
			q := got.NetReturnPct
			if math.Abs(q.P50-tc.net) > 1e-10 || q.P5 != q.P50 || q.P25 != q.P50 || q.P75 != q.P50 || q.P95 != q.P50 ||
				math.Abs(got.P95MaxDrawdownPct-tc.drawdown) > 1e-10 || got.BreakerTouchProbability != tc.touch {
				t.Fatalf("unexpected path: %+v", got)
			}
		})
	}
}

func TestBootstrapRefusals(t *testing.T) {
	for name, mutate := range map[string]func(*BootstrapInput){
		"unlocked":           func(in *BootstrapInput) { in.Tier3Locked = false },
		"empty":              func(in *BootstrapInput) { in.Returns = nil },
		"too many sessions":  func(in *BootstrapInput) { in.Returns = make([]SessionReturn, maxSessions+1) },
		"zero trials":        func(in *BootstrapInput) { in.Trials = 0 },
		"negative trials":    func(in *BootstrapInput) { in.Trials = -1 },
		"too many trials":    func(in *BootstrapInput) { in.Trials = maxTrials + 1 },
		"zero block":         func(in *BootstrapInput) { in.BlockLen = 0 },
		"negative block":     func(in *BootstrapInput) { in.BlockLen = -1 },
		"oversize block":     func(in *BootstrapInput) { in.BlockLen = 3 },
		"invalid date":       func(in *BootstrapInput) { in.Returns[1].Timestamp = "2025-02-29" },
		"duplicate date":     func(in *BootstrapInput) { in.Returns[1].Timestamp = in.Returns[0].Timestamp },
		"reversed":           func(in *BootstrapInput) { slices.Reverse(in.Returns) },
		"cutoff":             func(in *BootstrapInput) { in.Returns[1].Timestamp = "2025-09-11" },
		"nan":                func(in *BootstrapInput) { in.Returns[1].Return = math.NaN() },
		"infinite":           func(in *BootstrapInput) { in.Returns[0].Return = math.Inf(-1) },
		"nan fee":            func(in *BootstrapInput) { in.FeeDragBPSPerSession = math.NaN() },
		"infinite fee":       func(in *BootstrapInput) { in.FeeDragBPSPerSession = math.Inf(1) },
		"negative fee":       func(in *BootstrapInput) { in.FeeDragBPSPerSession = -1 },
		"excess loss":        func(in *BootstrapInput) { in.Returns[0].Return = -1.01 },
		"fees exceed equity": func(in *BootstrapInput) { in.FeeDragBPSPerSession = 10_000 },
		"overflow":           func(in *BootstrapInput) { in.Returns[0].Return = math.MaxFloat64 },
	} {
		t.Run(name, func(t *testing.T) {
			in := bootstrapSample(-0.1, 0.1)
			in.BlockLen = 2
			mutate(&in)
			if got, err := EvaluateBootstrap(in); err == nil || got != (BootstrapReport{}) {
				t.Fatal(got, err)
			}
		})
	}
}

func TestBootstrapWorkBudget(t *testing.T) {
	in := bootstrapSample(make([]float64, maxDraws/maxTrials+1)...)
	in.Trials = maxTrials
	if _, err := EvaluateBootstrap(in); err == nil {
		t.Fatal("accepted excessive draws")
	}
	in.Returns = in.Returns[:len(in.Returns)-1]
	if got := mustBootstrap(t, in); got.Trials != maxTrials || got.NetReturnPct != (ReturnPercentiles{}) || got.BreakerTouchProbability != 0 {
		t.Fatal(got)
	}
}
