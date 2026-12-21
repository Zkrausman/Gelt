package backtest

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"math"
	"math/big"
	"strconv"
	"time"

	"gelt/pkg/strategies"
)

type DailyPriceV3 struct {
	Symbol                 string
	Day                    time.Time
	Open, High, Low, Close string
}

type DailyStepV3 struct {
	Symbol                           string
	Day                              time.Time
	Decision                         strategies.DailyDecisionV3
	WeightBP                         int64
	OpenCash, OpenUnits, Cash, Units string
}

// ReplayDailyV3 starts flat at first. Observations through D-2 are
// eligible at open D. A signal latch starts flat at the fold boundary.
func ReplayDailyV3(rule strategies.DailyRuleV3, bars []DailyPriceV3, first, slipBP int) ([]DailyStepV3, [32]byte, error) {
	var zero [32]byte
	if first < 2 || first >= len(bars) || (slipBP != 5 && slipBP != 10) {
		return nil, zero, fmt.Errorf("INVALID_FOLD")
	}
	state := rule.NewState()
	cash, units := big.NewRat(10000, 1), new(big.Rat)
	var path []DailyStepV3
	var pending [2]strategies.DailyBarV3
	for i, b := range bars {
		_, offset := b.Day.Zone()
		if b.Symbol != rule.Symbol() || b.Symbol == "" || b.Day.IsZero() || offset != 0 || !b.Day.Equal(b.Day.UTC().Truncate(24*time.Hour)) || i > 0 && !b.Day.Equal(bars[i-1].Day.UTC().AddDate(0, 0, 1)) {
			return nil, zero, fmt.Errorf("INVALID_TAPE at %d", i)
		}
		open, e1 := dailyPrice(b.Open)
		high, e2 := dailyPrice(b.High)
		low, e3 := dailyPrice(b.Low)
		closePrice, e4 := dailyPrice(b.Close)
		if e1 != nil || e2 != nil || e3 != nil || e4 != nil || open.Cmp(low) < 0 || open.Cmp(high) > 0 || closePrice.Cmp(low) < 0 || closePrice.Cmp(high) > 0 {
			return nil, zero, fmt.Errorf("INVALID_OHLC at %d", i)
		}
		eligible := pending[i%2]
		end := b.Day.UTC().AddDate(0, 0, 1)
		pending[i%2] = strategies.DailyBarV3{Symbol: b.Symbol, End: end, KnownAt: end.Add(time.Minute), High: high, Low: low, Close: closePrice}
		if i < 2 {
			continue
		}
		if i == first {
			state.StartFold()
		}
		d, err := state.Observe(eligible, b.Day)
		if err != nil {
			return nil, zero, err
		}
		if i < first {
			continue
		}
		if !d.Ready {
			return nil, zero, fmt.Errorf("INSUFFICIENT_WARMUP")
		}
		bp, err := weightBP(d.Weight)
		if err != nil {
			return nil, zero, err
		}
		tradeV3(cash, units, open, bp, int64(slipBP))
		step := DailyStepV3{Symbol: b.Symbol, Day: b.Day.UTC(), Decision: d, WeightBP: bp, OpenCash: cash.RatString(), OpenUnits: units.RatString()}
		if i == len(bars)-1 {
			tradeV3(cash, units, closePrice, 0, int64(slipBP))
		}
		step.Cash, step.Units = cash.RatString(), units.RatString()
		path = append(path, step)
	}
	raw, err := json.Marshal(path)
	if err != nil {
		return nil, zero, err
	}
	return path, sha256.Sum256(raw), nil
}

// Floor the shortest round-trip decimal to basis points before sizing.
func weightBP(w float64) (int64, error) {
	if math.IsNaN(w) || w < 0 || w > 1 {
		return 0, fmt.Errorf("INVALID_WEIGHT")
	}
	v, ok := new(big.Rat).SetString(strconv.FormatFloat(w, 'g', -1, 64))
	if !ok {
		return 0, fmt.Errorf("INVALID_WEIGHT")
	}
	v.Mul(v, big.NewRat(10000, 1))
	return new(big.Int).Quo(v.Num(), v.Denom()).Int64(), nil
}

// Match benchmark519.trade: pretrade NAV, $10 minimum, net receipt
// flooring in the received asset, no borrowing or sale beyond inventory.
func tradeV3(cash, units, price *big.Rat, bp, slip int64) {
	floor := func(x *big.Rat, scale int64) *big.Rat {
		n := new(big.Int).Mul(x.Num(), big.NewInt(scale))
		return new(big.Rat).SetFrac(n.Quo(n, x.Denom()), big.NewInt(scale))
	}
	held := new(big.Rat).Mul(units, price)
	delta := new(big.Rat).Add(cash, held)
	delta.Mul(delta, big.NewRat(bp, 10000)).Sub(delta, held)
	minimum, net := big.NewRat(10, 1), big.NewRat(9975, 10000)
	if delta.Sign() > 0 {
		if delta.Cmp(minimum) >= 0 {
			ask := new(big.Rat).Mul(price, big.NewRat(10000+slip, 10000))
			cash.Sub(cash, delta)
			units.Add(units, floor(delta.Mul(delta, net).Quo(delta, ask), 1e9))
		}
		return
	}
	sold := floor(delta.Neg(delta).Quo(delta, price), 1e9)
	bid := new(big.Rat).Mul(price, big.NewRat(10000-slip, 10000))
	gross := new(big.Rat).Mul(sold, bid)
	if gross.Cmp(minimum) >= 0 {
		cash.Add(cash, floor(gross.Mul(gross, net), 1e6))
		units.Sub(units, sold)
	}
}
