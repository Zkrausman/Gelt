package strategies

import (
	"fmt"
	"math/big"
	"strings"
	"testing"
	"time"
)

func dailyCross(kind string, fast, slow int) string {
	return fmt.Sprintf(`{"schema":"crypto-rules/v2","venue":"alpaca","symbol":"BTC/USD","timeframe":"1d",
"feature":"ma_pair","kind":"%s","fast":%d,"slow":%d,"warmup":%d,"entry":"crosses_above",
"exit":"crosses_below","position":"LONG","target_weight":1}`, kind, fast, slow, slow+1)
}

func TestDailyCross(t *testing.T) {
	for _, tc := range []struct {
		kind       string
		fast, slow int
	}{{"ema", 6, 95}, {"sma", 7, 21}} {
		t.Run(tc.kind, func(t *testing.T) {
			r, err := CompileDaily([]byte(dailyCross(tc.kind, tc.fast, tc.slow)))
			if err != nil {
				t.Fatal(err)
			}
			prices := make([]float64, tc.slow)
			for i := range prices {
				prices[i] = 100
			}
			prices = append(prices, 110, 92, 60, 99)
			want := []DailyDecision{
				{Ready: true, Long: true, Enter: true}, {Ready: true, Long: true}, {Ready: true, Exit: true}, {Ready: true},
			}
			// EMA reacts to the reversal one bar before SMA.
			if tc.kind == "ema" {
				want[1], want[2] = DailyDecision{Ready: true, Exit: true}, DailyDecision{Ready: true}
			}
			for restart := tc.slow; restart < len(prices); restart++ {
				s := r.NewState()
				for i, p := range prices {
					end := time.Date(2026, 1, i+1, 0, 0, 0, 0, time.UTC)
					bar := DailyBar{end, end.Add(time.Minute), p}
					if i == restart {
						if _, err := s.Observe(bar, end); err == nil {
							t.Fatal("late close")
						}
						if _, err := s.Observe(bar, end.Add(time.Hour)); err == nil {
							t.Fatal("intraday decision")
						}
					}
					got, err := s.Observe(bar, end.Add(24*time.Hour))
					var expected DailyDecision
					if i >= tc.slow {
						expected = want[i-tc.slow]
					}
					if err != nil || got != expected {
						t.Fatalf("bar %d: %+v %v want %+v", i, got, err, expected)
					}
					if i == restart {
						fresh := r.NewState()
						for j, v := range prices[:i+1] {
							day := time.Date(2026, 1, j+1, 0, 0, 0, 0, time.UTC)
							replay, e := fresh.Observe(DailyBar{day, day.Add(time.Minute), v}, day.Add(24*time.Hour))
							if e != nil || j == i && replay != got {
								t.Fatal("restart mismatch")
							}
						}
						s = fresh
					}
				}
			}
		})
	}
}

func TestDailyReject(t *testing.T) {
	for _, tc := range []struct{ from, to, code string }{
		{`"fast":7`, `"fast":21`, "INVALID_WINDOWS"}, {`"fast":7`, `"fast":22`, "INVALID_WINDOWS"},
		{`"fast":7`, `"fast":0`, "INVALID_WINDOWS"}, {`"slow":21`, `"slow":-1`, "INVALID_WINDOWS"},
		{`"warmup":22`, `"warmup":21`, "INSUFFICIENT_WARMUP"}, {"1d", "1h", "INVALID_TIMEFRAME"},
		{"LONG", "SHORT", "NOT_REPRESENTABLE"}, {"target_weight", "signed_position", "NOT_REPRESENTABLE"},
		{`"target_weight":1`, `"target_weight":-0.5`, "NOT_REPRESENTABLE"},
		{`"target_weight":1`, `"target_weight":-1`, "NOT_REPRESENTABLE"},
		{`"fast":7`, `"fast":0,"fast":7`, "INVALID_FIELD"}, {"v2", "v1", "INVALID_PROFILE"},
	} {
		raw := strings.Replace(dailyCross("sma", 7, 21), tc.from, tc.to, 1)
		if _, err := CompileDaily([]byte(raw)); err == nil || !strings.HasPrefix(err.Error(), tc.code) {
			t.Errorf("%s: %v", tc.to, err)
		}
	}
}

func TestDailyExactSMATie(t *testing.T) {
	packet := strings.NewReplacer("crosses_above", "above", "crosses_below", "at_or_below").Replace(dailyCross("sma", 20, 100))
	rule, err := CompileDaily([]byte(packet))
	if err != nil {
		t.Fatal(err)
	}
	state := rule.NewState()
	var d DailyDecision
	for i := 0; i < 101; i++ {
		price := 40000.16
		switch {
		case i >= 1 && i <= 54:
			price = 40000.09
		case i >= 55 && i <= 75:
			price = 40000.34
		}
		end := time.Date(2026, 1, i+1, 0, 0, 0, 0, time.UTC)
		d, err = state.Observe(DailyBar{end, end, price}, end)
		if err != nil {
			t.Fatal(err)
		}
	}
	if d != (DailyDecision{Ready: true, Exit: true}) {
		t.Fatalf("exact tie must select CASH: %+v", d)
	}
}

func TestDailyDecimalOrder(t *testing.T) {
	rule, err := CompileDaily([]byte(dailyCross("sma", 1, 2)))
	if err != nil {
		t.Fatal(err)
	}
	state := rule.NewState()
	for i, x := range []string{"1", "1", "1.00000000000000000001", "1"} {
		end := time.Date(2026, 1, i+1, 0, 0, 0, 0, time.UTC)
		price, ok := new(big.Rat).SetString(x)
		if !ok {
			t.Fatal(x)
		}
		d, err := state.ObservePrice(end, end, end, price)
		if err != nil || d.Enter != (i == 2) || d.Exit != (i == 3) {
			t.Fatalf("bar %d: %+v %v", i, d, err)
		}
	}
}
