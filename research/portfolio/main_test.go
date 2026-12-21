package main

import (
	"math/big"
	"strconv"
	"testing"
	"time"

	"gelt/pkg/backtest"
	"gelt/pkg/strategies"
)

func tape(symbol string) []backtest.DailyPriceV3 {
	bars := make([]backtest.DailyPriceV3, prefix+4)
	for i := range bars {
		p := strconv.Itoa(100 + i)
		bars[i] = backtest.DailyPriceV3{Symbol: symbol, Day: time.Date(2021, 1, 1+i, 0, 0, 0, 0, time.UTC), Open: p, Close: p, High: "500", Low: "1"}
	}
	return bars
}

func TestLagAndReset(t *testing.T) {
	f := fold{tape("BTC/USD"), tape("ETH/USD"), 5}
	first, err := replay(f)
	if err != nil {
		t.Fatal(err)
	}
	f.ETH[prefix-1].Close = "1"
	second, err := replay(f)
	if err != nil {
		t.Fatal(err)
	}
	for name, path := range first {
		if path[0].NAV.Cmp(second[name][0].NAV) != 0 || path[3].NAV.Cmp(path[3].Cash) != 0 {
			t.Fatal(name)
		}
	}
	if second["B"][1].NAV.Cmp(second["B"][1].Cash) != 0 || first["B"][1].Cash.Sign() != 0 {
		t.Fatal("D-2 breakout")
	}
	f.BTC[0].Day = f.BTC[1].Day
	if _, err := replay(f); err == nil {
		t.Fatal("accepted misaligned fold")
	}
}

func TestZeroVolAndWarmup(t *testing.T) {
	bars := tape("BTC/USD")
	for i := range bars {
		if i >= prefix-22 {
			bars[i].Close = "300"
		}
	}
	for _, vol := range []bool{false, true} {
		w, err := targets(bars, true, vol, 10)
		if err != nil || w[0] != map[bool]int64{true: 0, false: 10000}[vol] {
			t.Fatal(w, err)
		}
	}
	if _, err := targets(bars[:prefix], true, true, 10); err == nil {
		t.Fatal("empty fold")
	}
}

func TestSleeveFills(t *testing.T) {
	s := sleeve{cash: big.NewRat(10000, 3), units: new(big.Rat)}
	p := big.NewRat(100, 1)
	if s.trade(p, 29, 10).Sign() != 0 || s.trade(p, 30, 10).Cmp(big.NewRat(10, 1)) != 0 || s.units.Cmp(big.NewRat(99650349, 1e9)) != 0 {
		t.Fatal(s.cash, s.units)
	}
	if s.trade(p, 0, 10).Sign() != 0 || s.units.Sign() == 0 {
		t.Fatal("dust")
	}
	s.trade(big.NewRat(200, 1), 0, 10)
	if s.units.Sign() != 0 || s.cash.Cmp(new(big.Rat).Add(big.NewRat(9970, 3), big.NewRat(19860364, 1e6))) != 0 {
		t.Fatal(s.cash)
	}
}

func TestIsolatedCapital(t *testing.T) {
	bars := tape("BTC/USD")
	path := simulate([]sleeve{{bars: bars}, {bars: bars, weights: []int64{0, 0}}}, 2, 5)
	if path[0].Cash.Cmp(big.NewRat(5000, 1)) != 0 || path[0].Turnover.Cmp(big.NewRat(1, 2)) != 0 || path[1].Turnover.Sign() <= 0 {
		t.Fatal(path)
	}
}

// At full capital, partial fills and year-end balances must agree with v3.
func TestVolReplayParity(t *testing.T) {
	bars := tape("BTC/USD")
	for i := prefix - 21; i < len(bars); i += 2 {
		bars[i].Close = "300"
	}
	rule, err := strategies.CompileDailyV3([]byte(`{"schema":"crypto-rules/v3","venue":"alpaca","symbol":"BTC/USD","timeframe":"1d","position":"LONG","target_weight":1,"feature":"ma_pair","kind":"sma","entry_n":20,"exit_m":100,"warmup":101,"sizing":"realized_vol_sizing","window":20,"target_vol":0.4}`))
	if err != nil {
		t.Fatal(err)
	}
	for _, slip := range []int64{5, 10} {
		steps, _, err := backtest.ReplayDailyV3(rule, bars, prefix, int(slip))
		if err != nil {
			t.Fatal(err)
		}
		weights, err := targets(bars, true, true, slip)
		if err != nil || weights[0] <= 0 || weights[0] >= 10000 {
			t.Fatal(weights, err)
		}
		books := []sleeve{{bars: bars, weights: weights}}
		for i, m := range simulate(books, len(steps), slip) {
			price, _ := new(big.Rat).SetString(bars[prefix+i].Close)
			units, _ := new(big.Rat).SetString(steps[i].Units)
			cash, _ := new(big.Rat).SetString(steps[i].Cash)
			if m.Cash.Cmp(cash) != 0 || m.NAV.Cmp(units.Mul(units, price).Add(units, cash)) != 0 {
				t.Fatal(i, slip)
			}
		}
	}
}
