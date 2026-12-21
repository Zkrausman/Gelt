package backtest

import (
	"fmt"
	"math"
	"math/big"
	"strings"
	"testing"
	"time"

	"gelt/pkg/strategies"
)

const v3Packet = `{"schema":"crypto-rules/v3","venue":"alpaca","symbol":"%s","timeframe":"1d","feature":"donchian_channel","kind":"close","entry_n":%d,"warmup":%d,"position":"LONG","target_weight":1,"sizing":"fixed"}`

func compileV3(t *testing.T, packet string) strategies.DailyRuleV3 {
	t.Helper()
	r, err := strategies.CompileDailyV3([]byte(packet))
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func TestDailyV3Replay(t *testing.T) {
	r := compileV3(t, fmt.Sprintf(v3Packet, "ETH/USD", 2, 3))
	var bars []DailyPriceV3
	for i, x := range []string{"10", "11", "12", "12", "10", "9"} {
		bars = append(bars, DailyPriceV3{"ETH/USD", time.Date(2022, 1, 1+i, 0, 0, 0, 0, time.UTC), x, x, x, x})
	}
	if _, _, err := ReplayDailyV3(r, bars, 3, 5); err == nil {
		t.Fatal("short prefix")
	}
	a, h, err := ReplayDailyV3(r, bars, 4, 5)
	if err != nil || a[0].WeightBP != 10000 || a[1].WeightBP != 0 || a[1].Units != "0" {
		t.Fatalf("%v %v", a, err)
	}
	_, h2, err := ReplayDailyV3(r, bars, 4, 5)
	if err != nil || h != h2 {
		t.Fatal("unstable replay")
	}
	scaled := strings.Replace(fmt.Sprintf(v3Packet, "ETH/USD", 2, 3), `"fixed"`, `"realized_vol_sizing","window":2,"target_vol":0.04`, 1)
	partial, _, err := ReplayDailyV3(compileV3(t, scaled), bars, 4, 10)
	if err != nil || partial[0].WeightBP != 3257 || partial[0].OpenCash != "6743" {
		t.Fatalf("sized replay %v %v", partial, err)
	}
	bars[3].Close = "8"
	bars[3].Low = "8"
	b, _, err := ReplayDailyV3(r, bars, 4, 5)
	if err != nil || a[0] != b[0] {
		t.Fatal("D-1 leaked into D")
	}
	bars[5].Symbol = "BTC/USD"
	if _, _, err := ReplayDailyV3(r, bars, 4, 5); err == nil {
		t.Fatal("mixed tape")
	}
}

func TestDailyV3Exact(t *testing.T) {
	for _, bad := range []float64{-1, 1.1, math.NaN(), math.Inf(1), math.Inf(-1)} {
		if _, err := weightBP(bad); err == nil {
			t.Fatal(bad)
		}
	}
	if bp, err := weightBP(.123499); err != nil || bp != 1234 {
		t.Fatal(bp, err)
	}
	cash, units, price := big.NewRat(10000, 1), new(big.Rat), big.NewRat(100, 1)
	tradeV3(cash, units, price, 5000, 5)
	if cash.RatString() != "5000" || units.FloatString(9) != "49.850074962" {
		t.Fatal(cash, units)
	}
	tradeV3(cash, units, price, 0, 5)
	if units.Sign() != 0 || cash.FloatString(6) != "9970.058704" {
		t.Fatal(cash)
	}
}
