package regime_test

import (
	"math"
	"strings"
	"testing"
	"time"

	"gelt/internal/money"
	"gelt/pkg/macro"
	"gelt/pkg/regime"
)

var decisionTime = time.Date(2026, 12, 13, 0, 0, 0, 0, time.UTC)

func config() regime.CausalConfig {
	return regime.CausalConfig{BarDuration: time.Hour, RequiredBars: 3, EnterTrendBPS: 100, ExitTrendBPS: 40, MinPersistBars: 3, BarsPerYear: 365, HighVolThreshold: 1, Conservative: money.MustParse("0.1234567890123456789")}
}

func history(prices ...float64) []regime.CausalBar {
	bars := make([]regime.CausalBar, len(prices))
	for i, p := range prices {
		bars[i] = regime.CausalBar{Start: decisionTime.Add(-time.Duration(len(prices)-i) * time.Hour), Close: p}
	}
	return bars
}

func proxy(t *testing.T, age time.Duration, threshold float64) *macro.Lagged {
	t.Helper()
	l, err := macro.LoadLagged(strings.NewReader("series_id,obs_date,known_at_utc,value\nVIX,2026-12-10,2026-12-12T15:00:00Z,20"), "csv", "VIX", age, threshold)
	if err != nil {
		t.Fatal(err)
	}
	return l
}

func TestCausalSizing(t *testing.T) {
	c := config()
	calm := proxy(t, 72*time.Hour, 21)
	for _, tc := range []struct {
		name   string
		bars   []regime.CausalBar
		series *macro.Lagged
		state  regime.CausalRegime
		reason regime.ReasonCode
		size   money.Decimal
	}{
		{"warmup", history(100, 101), calm, regime.UnknownWarmup, regime.ReasonWarmup, money.Int(0)},
		{"bull", history(100, 101, 102, 103, 104), calm, regime.Bull, regime.ReasonNormal, money.Int(1)},
		{"bear", history(105, 104, 103, 102, 101), calm, regime.Bear, regime.ReasonNormal, money.Int(1)},
		{"volatile", history(100, 120, 100), calm, regime.HighVol, regime.ReasonHighVol, money.MustParse("0.5")},
		{"stale", history(100, 100, 100), proxy(t, 71*time.Hour, 21), regime.Chop, regime.ReasonUnknownMacro, c.Conservative},
		{"missing", history(100, 100, 100), nil, regime.Chop, regime.ReasonUnknownMacro, c.Conservative},
		{"stress", history(100, 120, 100), proxy(t, 72*time.Hour, 20), regime.HighVol, regime.ReasonStress, c.Conservative},
	} {
		t.Run(tc.name, func(t *testing.T) {
			d, err := c.EvaluateCausal(tc.bars, tc.series, decisionTime)
			if err != nil || d.Regime != tc.state || d.Reason != tc.reason || d.Multiplier != tc.size {
				t.Fatalf("%+v %v", d, err)
			}
			for _, offset := range []time.Duration{-time.Hour + 1, 0, time.Hour} {
				bars := append(tc.bars, regime.CausalBar{Start: decisionTime.Add(offset), Close: math.NaN()})
				got, err := c.EvaluateCausal(bars, tc.series, decisionTime)
				if err != nil || got != d {
					t.Fatalf("future changed decision: %+v %v", got, err)
				}
			}
		})
	}
}

func TestTrendNoise(t *testing.T) {
	c := config()
	prices := []float64{100, 100}
	for i, bps := range []float64{105, 95, 105, 95, 105, 95, 105, 105, 105, 95, 45, 35, 45, 35, 35, 35} {
		prices = append(prices, prices[i]*(1+bps/10000))
		want := regime.Chop
		if i >= 8 && i < 15 {
			want = regime.Bull
		}
		d, err := c.EvaluateCausal(history(prices...), nil, decisionTime)
		if err != nil || d.Regime != want {
			t.Fatalf("step %d: %+v %v", i, d, err)
		}
	}
}

func TestSizingBounds(t *testing.T) {
	for _, value := range []string{"0", "0.5", "-0.00000000000000001", "0.50000000000000001"} {
		c := config()
		c.Conservative = money.MustParse(value)
		d, err := c.EvaluateCausal(history(100, 100, 100), nil, decisionTime)
		valid := value == "0" || value == "0.5"
		if valid != (err == nil) || (valid && d.Multiplier != c.Conservative) {
			t.Fatalf("%s: %+v %v", value, d, err)
		}
	}
}

func TestUnreleasedCalmCannotIncreaseSize(t *testing.T) {
	c := config()
	at := decisionTime.Add(-48 * time.Hour)
	bars := history(100, 100, 100)
	for i := range bars {
		bars[i].Start = bars[i].Start.Add(-48 * time.Hour)
	}
	d, err := c.EvaluateCausal(bars, proxy(t, 72*time.Hour, 21), at)
	if err != nil || d.Macro != macro.UnknownMacro || d.Reason != regime.ReasonUnknownMacro || d.Multiplier != c.Conservative {
		t.Fatalf("%+v %v", d, err)
	}
}

func TestExactTrendBoundaries(t *testing.T) {
	c := config()
	c.MinPersistBars, c.BarsPerYear = 1, 1
	for _, tc := range []struct {
		name   string
		enter  float64
		prices []float64
		want   regime.CausalRegime
	}{
		{"decimal bull", 10, []float64{100, 100, 100.1}, regime.Bull},
		{"integer bull", 10, []float64{1000, 1000, 1001}, regime.Bull},
		{"decimal bear", 1, []float64{100, 100, 99.99}, regime.Bear},
		{"below bull entry", 10, []float64{100, 100, math.Nextafter(100.1, 100)}, regime.Chop},
		{"above bear entry", 1, []float64{100, 100, math.Nextafter(99.99, 100)}, regime.Chop},
		{"bull exit", 10, []float64{100, 100, 101, 100.05}, regime.Chop},
		{"bear exit", 10, []float64{100, 100, 99, 99.95}, regime.Chop},
		{"above bull exit", 10, []float64{100, 100, 101, math.Nextafter(100.05, 101)}, regime.Bull},
		{"below bear exit", 10, []float64{100, 100, 99, math.Nextafter(99.95, 99)}, regime.Bear},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c.EnterTrendBPS, c.ExitTrendBPS = tc.enter, tc.enter/2
			d, err := c.EvaluateCausal(history(tc.prices...), nil, decisionTime)
			if err != nil || d.Regime != tc.want {
				t.Fatalf("got %s, want %s, err %v", d.Regime, tc.want, err)
			}
		})
	}
}
