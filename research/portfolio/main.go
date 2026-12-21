// Command portfolio consumes a fold from run.py and returns exact daily marks.
package main

import (
	"encoding/json"
	"fmt"
	"math/big"
	"os"

	"gelt/pkg/backtest"
	"gelt/pkg/strategies"
)

const prefix = 152

type fold struct {
	BTC, ETH []backtest.DailyPriceV3
	Slip     int64
}

func targets(bars []backtest.DailyPriceV3, sma, vol bool, slip int64) ([]int64, error) {
	signal := `"feature":"donchian_channel","kind":"close","entry_n":150,"warmup":151`
	if sma {
		signal = `"feature":"ma_pair","kind":"sma","entry_n":20,"exit_m":100,"warmup":101`
	}
	sizing := `"sizing":"fixed"`
	if vol {
		sizing = `"sizing":"realized_vol_sizing","window":20,"target_vol":0.4`
	}
	packet := fmt.Sprintf(`{"schema":"crypto-rules/v3","venue":"alpaca","symbol":%q,"timeframe":"1d","position":"LONG","target_weight":1,%s,%s}`, bars[0].Symbol, signal, sizing)
	rule, err := strategies.CompileDailyV3([]byte(packet))
	if err != nil {
		return nil, err
	}
	steps, _, err := backtest.ReplayDailyV3(rule, bars, prefix, int(slip))
	if err != nil {
		return nil, err
	}
	weights := make([]int64, len(steps))
	for i, s := range steps {
		weights[i] = s.WeightBP
	}
	return weights, nil
}

type sleeve struct {
	cash, units *big.Rat
	bars        []backtest.DailyPriceV3
	weights     []int64
}

func floor(x *big.Rat, scale int64) *big.Rat {
	n := new(big.Int).Mul(x.Num(), big.NewInt(scale))
	return new(big.Rat).SetFrac(n.Quo(n, x.Denom()), big.NewInt(scale))
}
func (s sleeve) nav(price *big.Rat) *big.Rat {
	return new(big.Rat).Add(s.cash, new(big.Rat).Mul(s.units, price))
}

// Re-size at actual sleeve capital. Scaling a $10k replay would scale
// the minimum ticket and receipt precision as well.
func (s sleeve) trade(price *big.Rat, bp, slip int64) *big.Rat {
	delta := new(big.Rat).Mul(s.nav(price), big.NewRat(bp, 10000))
	delta.Sub(delta, new(big.Rat).Mul(s.units, price))
	net, minUSD := big.NewRat(9975, 10000), big.NewRat(10, 1)
	if delta.Sign() > 0 {
		if delta.Cmp(minUSD) < 0 {
			return new(big.Rat)
		}
		ask := new(big.Rat).Mul(price, big.NewRat(10000+slip, 10000))
		received := new(big.Rat).Quo(delta, ask)
		s.cash.Sub(s.cash, delta)
		s.units.Add(s.units, floor(received.Mul(received, net), 1e9))
		return delta
	}
	sold := floor(delta.Neg(delta).Quo(delta, price), 1e9)
	gross := new(big.Rat).Mul(price, big.NewRat(10000-slip, 10000))
	gross.Mul(gross, sold)
	if gross.Cmp(minUSD) < 0 {
		return new(big.Rat)
	}
	s.units.Sub(s.units, sold)
	s.cash.Add(s.cash, floor(new(big.Rat).Mul(gross, net), 1e6))
	return gross
}

type mark struct{ NAV, Cash, Turnover *big.Rat }

func simulate(books []sleeve, days int, slip int64) []mark {
	for i := range books {
		books[i].cash = big.NewRat(10000, int64(len(books)))
		books[i].units = new(big.Rat)
	}
	path := make([]mark, days)
	for i := range path {
		var openNAV, gross, closeNAV, exit big.Rat
		m := mark{new(big.Rat), new(big.Rat), new(big.Rat)}
		for _, s := range books {
			// Both prices have already passed ReplayDailyV3 validation.
			b := s.bars[prefix+i]
			open, _ := new(big.Rat).SetString(b.Open)
			closePrice, _ := new(big.Rat).SetString(b.Close)
			openNAV.Add(&openNAV, s.nav(open))
			bp := int64(10000) // buy and hold
			if s.weights != nil {
				bp = s.weights[i]
			}
			gross.Add(&gross, s.trade(open, bp, slip))
			closeNAV.Add(&closeNAV, s.nav(closePrice))
			if i == days-1 {
				exit.Add(&exit, s.trade(closePrice, 0, slip))
			}
			m.NAV.Add(m.NAV, s.nav(closePrice))
			m.Cash.Add(m.Cash, s.cash)
		}
		m.Turnover.Add(gross.Quo(&gross, &openNAV), exit.Quo(&exit, &closeNAV))
		path[i] = m
	}
	return path
}

func replay(f fold) (map[string][]mark, error) {
	if len(f.BTC) <= prefix || len(f.BTC) != len(f.ETH) || f.BTC[0].Symbol != "BTC/USD" || f.ETH[0].Symbol != "ETH/USD" || !f.BTC[0].Day.Equal(f.ETH[0].Day) || (f.Slip != 5 && f.Slip != 10) {
		return nil, fmt.Errorf("invalid paired fold")
	}
	var fixed, vol []sleeve
	for i, bars := range [][]backtest.DailyPriceV3{f.BTC, f.ETH, f.BTC} {
		a, err := targets(bars, i == 0, false, f.Slip)
		if err != nil {
			return nil, err
		}
		b, err := targets(bars, i == 0, true, f.Slip)
		if err != nil {
			return nil, err
		}
		fixed = append(fixed, sleeve{bars: bars, weights: a})
		vol = append(vol, sleeve{bars: bars, weights: b})
	}
	plans := map[string][]sleeve{"A": fixed[:1], "B": fixed[1:2], "C": fixed[2:], "Hold": {{bars: f.BTC}, {bars: f.ETH}}, "AB": fixed[:2], "ABC": fixed, "Vol": vol}
	out := make(map[string][]mark)
	for name, books := range plans {
		out[name] = simulate(books, len(f.BTC)-prefix, f.Slip)
	}
	return out, nil
}

func main() {
	var f fold
	if err := json.NewDecoder(os.Stdin).Decode(&f); err != nil {
		panic(err)
	}
	paths, err := replay(f)
	if err != nil {
		panic(err)
	}
	if err = json.NewEncoder(os.Stdout).Encode(paths); err != nil {
		panic(err)
	}
}
