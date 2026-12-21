package backtest

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"math/big"
	"regexp"
	"time"

	"gelt/pkg/strategies"
)

// DailyPrice identifies an Alpaca BTC/USD bar by its UTC opening date.
// Prices retain the original decimal representation.
type DailyPrice struct {
	Day         time.Time
	Open, Close string
}

type DailyStep struct {
	Day      time.Time
	Decision strategies.DailyDecision
	// Exact balances after the open and after any scheduled liquidation.
	OpenCash, OpenBTC, Cash, BTC string
}

var dailyDecimal = regexp.MustCompile(`^[0-9]{1,16}(\.[0-9]{1,20})?([eE][+-]?[0-9]{1,2})?$`)

func dailyPrice(x string) (*big.Rat, error) {
	if dailyDecimal.MatchString(x) {
		if v, ok := new(big.Rat).SetString(x); ok && v.Sign() > 0 {
			return v, nil
		}
	}
	return nil, fmt.Errorf("INVALID_DAILY_PRICE")
}

// ReplayDaily runs one independent #337 fold with a $10,000 flat start.
// first is the first execution index. Earlier bars seed the indicators.
// The close of D-1 is known one minute AFTER the D open.
func ReplayDaily(rule strategies.DailyRule, bars []DailyPrice, first, slipBP int) ([]DailyStep, [32]byte, error) {
	var zero [32]byte
	if first < 2 || first >= len(bars) || (slipBP != 5 && slipBP != 10) {
		return nil, zero, fmt.Errorf("INVALID_FOLD")
	}
	state := rule.NewState()
	cash, btc := big.NewRat(10000, 1), new(big.Rat)
	var path []DailyStep
	for i, b := range bars {
		_, offset := b.Day.Zone()
		if b.Day.IsZero() || offset != 0 || !b.Day.Equal(b.Day.UTC().Truncate(24*time.Hour)) || i > 0 && !b.Day.Equal(bars[i-1].Day.UTC().AddDate(0, 0, 1)) {
			return nil, zero, fmt.Errorf("INVALID_DAY at %d", i)
		}
		open, err := dailyPrice(b.Open)
		if err != nil {
			return nil, zero, err
		}
		closePrice, err := dailyPrice(b.Close)
		if err != nil {
			return nil, zero, err
		}
		if i < 2 {
			continue
		}
		end := bars[i-1].Day
		eligible, err := dailyPrice(bars[i-2].Close)
		if err != nil {
			return nil, zero, err
		}
		value, _ := eligible.Float64()
		d, err := state.Observe(strategies.DailyBar{End: end, KnownAt: end.Add(time.Minute), Close: value}, b.Day)
		if err != nil {
			return nil, zero, err
		}
		if i < first {
			continue
		}
		if !d.Ready {
			return nil, zero, fmt.Errorf("INSUFFICIENT_WARMUP")
		}
		dailyTrade(cash, btc, open, d.Long, slipBP)
		step := DailyStep{Day: b.Day.UTC(), Decision: d, OpenCash: cash.RatString(), OpenBTC: btc.RatString()}
		if i == len(bars)-1 {
			dailyTrade(cash, btc, closePrice, false, slipBP)
		}
		step.Cash, step.BTC = cash.RatString(), btc.RatString()
		path = append(path, step)
	}
	raw, err := json.Marshal(path)
	if err != nil {
		return nil, zero, err
	}
	return path, sha256.Sum256(raw), nil
}

// Binary targets spend available cash or sell whole nanounits. Receipts
// are floored after fees in the received asset, as in benchmark519.trade.
func dailyTrade(cash, btc, price *big.Rat, long bool, slipBP int) {
	floor := func(x *big.Rat, scale int64) *big.Rat {
		n := new(big.Int).Mul(x.Num(), big.NewInt(scale))
		return new(big.Rat).SetFrac(n.Quo(n, x.Denom()), big.NewInt(scale))
	}
	minimum, net := big.NewRat(10, 1), big.NewRat(9975, 10000)
	if long {
		if cash.Cmp(minimum) >= 0 {
			ask := new(big.Rat).Mul(price, big.NewRat(10000+int64(slipBP), 10000))
			received := new(big.Rat).Mul(cash, net)
			btc.Add(btc, floor(received.Quo(received, ask), 1e9))
			cash.SetInt64(0)
		}
		return
	}
	sold := floor(btc, 1e9)
	bid := new(big.Rat).Mul(price, big.NewRat(10000-int64(slipBP), 10000))
	gross := new(big.Rat).Mul(sold, bid)
	if gross.Cmp(minimum) >= 0 {
		cash.Add(cash, floor(gross.Mul(gross, net), 1e6))
		btc.Sub(btc, sold)
	}
}
