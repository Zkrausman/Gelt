package strategies

import (
	"math"
	"math/big"
	"strings"
	"testing"
	"time"
)

const channelV3 = `{"schema":"crypto-rules/v3","symbol":"ETH/USD","venue":"alpaca","timeframe":"1d","position":"LONG","target_weight":1,"feature":"donchian_channel","kind":"high_low","entry_n":2,"exit_m":1,"warmup":3,"sizing":"fixed"}`
const trendV3 = `{"schema":"crypto-rules/v3","symbol":"BTC/USD","venue":"alpaca","timeframe":"1d","position":"LONG","target_weight":1,"feature":"ma_pair","kind":"sma","entry_n":1,"exit_m":2,"warmup":3,"sizing":"realized_vol_sizing","window":2,"target_vol":0.4}`

func TestDailyV3Strict(t *testing.T) {
	if _, err := CompileDaily([]byte(channelV3)); err == nil {
		t.Fatal("v2 accepted v3")
	}
	for _, pair := range [][2]string{
		{"v3", "v2"}, {"BTC/USD", "DOGE/USD"}, {"BTC/USD", "*/USD"}, {"LONG", "SHORT"},
		{`"target_weight":1`, `"target_weight":-1`}, {`"target_weight":1`, `"target_weight":2`},
		{`"window":2`, `"window":0`}, {`"window":2`, `"window":-1`}, {`"window":2`, `"window":1`},
		{"0.4", "0"}, {"0.4", "-1"}, {"0.4", "1e999"}, {"0.4", "null"},
		{`"warmup":3`, `"warmup":2`}, {"entry_n", "ENTRY_N"}, {"exit_m", "entry_n"},
		{`"entry_n":1`, `"entry_n":0`}, {`"exit_m":2`, `"exit_m":-1`},
		{`"sizing"`, `"joint_weights":null,"sizing"`}, {"}", "}{}"},
	} {
		raw := strings.Replace(trendV3, pair[0], pair[1], 1)
		if _, err := CompileDailyV3([]byte(raw)); err == nil {
			t.Fatal(raw)
		}
	}
}

func observeV3(t *testing.T, packet string, bars [][3]int64) []DailyDecisionV3 {
	t.Helper()
	r, err := CompileDailyV3([]byte(packet))
	if err != nil {
		t.Fatal(err)
	}
	s := r.NewState()
	var out []DailyDecisionV3
	for i, p := range bars {
		end := time.Date(2024, 1, i+1, 0, 0, 0, 0, time.UTC)
		b := DailyBarV3{r.Symbol(), end, end.Add(time.Minute), big.NewRat(p[0], 1), big.NewRat(p[1], 1), big.NewRat(p[2], 1)}
		if _, err := s.Observe(b, end); err == nil {
			t.Fatal("unpublished bar")
		}
		d, err := s.Observe(b, end.Add(24*time.Hour))
		if err != nil {
			t.Fatal(err)
		}
		out = append(out, d)
		b.High.SetInt64(999)
	}
	return out
}

func TestDailyV3PriorOnly(t *testing.T) {
	// Equal high stays flat. New close beats prior highs despite its
	// own wick. Equality with prior low persists until a strict break.
	bars := [][3]int64{{14, 8, 9}, {12, 8, 10}, {14, 9, 14}, {30, 12, 15}, {16, 11, 12}, {12, 9, 10}}
	got := observeV3(t, channelV3, bars)
	for i, want := range []bool{false, false, false, true, true, false} {
		if got[i].Long != want || got[i].Ready != (i >= 2) {
			t.Fatal(got)
		}
	}
	closeOnly := strings.Replace(channelV3, `"high_low","entry_n":2,"exit_m":1`, `"close","entry_n":2`, 1)
	got = observeV3(t, closeOnly, bars)
	if !got[2].Long || got[4].Long {
		t.Fatal(got)
	}
}

func TestDailyV3Vol(t *testing.T) {
	bars := [][3]int64{{10, 10, 10}, {20, 20, 20}, {40, 40, 40}, {44, 44, 44}}
	got := observeV3(t, trendV3, bars)
	for i := range 3 {
		if got[i].Weight != 0 || got[i].Ready != (i == 2) {
			t.Fatal(got)
		}
	}
	if !got[2].Long || math.Abs(got[3].Weight-.4/(.9*math.Sqrt(365./2))) > 1e-14 {
		t.Fatal(got)
	}
	if d := observeV3(t, strings.Replace(trendV3, "0.4", "100", 1), bars); d[3].Weight != 1 {
		t.Fatal(d)
	}
	// Tiny nonzero volatility overflows the ratio before the cap.
	if d := observeV3(t, strings.Replace(trendV3, "0.4", "1e308", 1), [][3]int64{{100, 100, 100}, {100, 100, 100}, {101, 101, 101}}); d[2].Weight != 0 || !d[2].Long {
		t.Fatal(d)
	}
}

func TestDailyV3SmallReturns(t *testing.T) {
	packet := strings.Replace(trendV3, "0.4", "1e-17", 1)
	r, err := CompileDailyV3([]byte(packet))
	if err != nil {
		t.Fatal(err)
	}
	state := r.NewState()
	var d DailyDecisionV3
	for i, price := range []string{"1", "1", "1.000000000000000001"} {
		end := time.Date(2024, 1, 1+i, 0, 0, 0, 0, time.UTC)
		p, ok := new(big.Rat).SetString(price)
		if !ok {
			t.Fatal(price)
		}
		d, err = state.Observe(DailyBarV3{r.Symbol(), end, end, p, p, p}, end)
		if err != nil {
			t.Fatal(err)
		}
	}
	want := 10 / math.Sqrt(365./2)
	if !d.Long || math.Abs(d.Weight-want) > 1e-14 {
		t.Fatalf("got %+v, want weight %.16g", d, want)
	}
}
