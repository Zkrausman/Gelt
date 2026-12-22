package backtest

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"math"
	"testing"
	"time"

	"gelt/pkg/strategies"
)

func TestAdversarialBarAdmission(t *testing.T) {
	for _, bad := range []struct {
		name  string
		price float64
	}{
		{"nan", math.NaN()}, {"pos_inf", math.Inf(1)}, {"neg_inf", math.Inf(-1)}, {"zero", 0}, {"negative", -1},
	} {
		for i, field := range []string{"Open", "High", "Low", "Close"} {
			t.Run(field+"/"+bad.name, func(t *testing.T) {
				bars := causalBars(22)
				last := &bars[21]
				prices := []*float64{&last.Open, &last.High, &last.Low, &last.Close}
				*prices[i] = bad.price
				want := CausalInputIssue{Code: CausalInvalidInput, BarIndex: 21, Field: field, Reason: "out_of_range"}
				if issue := DiagnoseCausalBars(bars); issue == nil || *issue != want {
					t.Fatalf("diagnosis: %+v", issue)
				}
				s := causalNewStrategy()
				result, err := NewStrategyEngine(s).RunCausal(t.Context(), "TEST", bars)
				causalWantFailure(t, result, err, CausalInvalidInput, 21)
				if len(s.calls) != 0 {
					t.Fatal("evaluated before complete tape validation")
				}
			})
		}
	}
}

func TestAdversarialCausalClock(t *testing.T) {
	for _, n := range []int{0, 1, 19, 20, 21} {
		t.Run(fmt.Sprintf("bars_%d", n), func(t *testing.T) {
			s := causalScript(causalBuyThenHold, 0, 0)
			result, err := NewStrategyEngine(s).RunCausal(t.Context(), "TEST", causalBars(n))
			if n == 0 {
				causalWantFailure(t, result, err, CausalInvalidInput, -1)
			} else if err != nil {
				t.Fatal(err)
			}
			if len(s.calls) != max(0, n-19) || len(result.Evaluations) != len(s.calls) || len(result.Fills) != max(0, n-20) {
				t.Fatal("unexpected warmup or fill", result)
			}
		})
	}
	t.Run("next_open", func(t *testing.T) {
		bars := causalBars(21)
		causalSetBar(bars, 20, 110, 120, 110, 120)
		bars[20].Volume = 2500
		s := causalScript(causalBuyThenHold, 0, 0)
		s.keepPrefix = true
		result := causalRun(t, NewStrategyEngine(s), bars)
		if len(s.calls) != 2 || len(result.Fills) != 1 {
			t.Fatal(result)
		}
		first := s.calls[0]
		if !first.at.Equal(time.Unix(bars[19].Timestamp, 0)) || len(first.closes) != 20 || len(first.volume) != 20 || first.closes[19] != 100 || first.volume[19] != 1000 {
			t.Fatal("future data visible at first decision", first)
		}
		fill := result.Fills[0]
		if fill.EvaluationBarIndex != 19 || fill.BarIndex != 20 || fill.Price != 110 {
			t.Fatal("incorrect next-open fill", fill)
		}
	})
	t.Run("future_signal", func(t *testing.T) {
		s := causalNewStrategy()
		s.fn = func(_ context.Context, at time.Time, symbol string, closes, volumes []float64) (strategies.StrategySignal, error) {
			if len(closes) != 20 || len(volumes) != 20 {
				t.Fatal("wrong prefix length")
			}
			return causalCompleteSignal(s.name, symbol, at.Add(time.Nanosecond)), nil
		}
		result, err := NewStrategyEngine(s).RunCausal(t.Context(), "TEST", causalBars(21))
		causalWantFailure(t, result, err, CausalEvaluatorIdentity, 19)
		if len(s.calls) != 1 {
			t.Fatal("expected immediate timestamp rejection")
		}
	})
}

func TestAdversarialDailyDigest(t *testing.T) {
	run := func(last string) [32]byte {
		t.Helper()
		rule := compileV3(t, fmt.Sprintf(v3Packet, "BTC/USD", 2, 3))
		var bars []DailyPriceV3
		for i, p := range []string{"10", "11", "12", "13", "14", last} {
			bars = append(bars, DailyPriceV3{"BTC/USD", time.Date(2025, 1, i+1, 0, 0, 0, 0, time.UTC), p, p, p, p})
		}
		path, digest, err := ReplayDailyV3(rule, bars, 4, 5)
		if err != nil || len(path) != 2 || path[0].WeightBP != 10000 || path[1].Units != "0" {
			t.Fatal(path, err)
		}
		data, err := json.Marshal(path)
		if err != nil || sha256.Sum256(data) != digest {
			t.Fatal("incorrect path digest", err)
		}
		return digest
	}
	a, b := run("15"), run("15")
	if a != b || a == run("16") {
		t.Fatalf("unstable or insensitive digest %x %x", a, b)
	}
	t.Logf("daily SHA-256 %x", a)
}
