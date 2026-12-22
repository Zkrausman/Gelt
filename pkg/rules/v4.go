package rules

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"math/big"
	"time"
)

// V4 is an offline, single-asset equal vote book. No execution interface.
type V4 struct {
	symbol, cash string
	signals      []vote
	stop         int
}

type vote struct {
	Kind string `json:"kind"`
	N    int    `json:"n"`
	M    int    `json:"m"`
}

func (v vote) valid() bool {
	if v.N < 1 || v.N > 365 || v.M < 0 || v.M > 365 {
		return false
	}
	switch v.Kind {
	case "rsi14":
		return v.N < v.M && v.M <= 100
	case "sma", "sma_cross", "ema_cross":
		return v.N < v.M
	case "channel":
		return v.M > 0 && v.M <= v.N
	case "momentum", "breakout", "log_ma_spread":
		return v.M == 0
	}
	return false
}

// CompileV4 requires explicit cash and stop policies. Require the complete
// canonical key set, including zeroes, to avoid implicit JSON defaults.
func CompileV4(raw []byte) (V4, error) {
	var p struct {
		Schema   string `json:"schema"`
		Venue    string `json:"venue"`
		Symbol   string `json:"symbol"`
		Frame    string `json:"timeframe"`
		Position string `json:"position"`
		Cash     string `json:"cash"`
		Stop     int    `json:"stop_bp"`
		Signals  []vote `json:"signals"`
	}
	bad := errors.New("invalid v4 packet")
	d := json.NewDecoder(bytes.NewReader(raw))
	d.UseNumber()
	if !uniqueValue(d, true) || d.Decode(new(any)) != io.EOF || json.Unmarshal(raw, &p) != nil {
		return V4{}, bad
	}
	// Compare JSON objects after sorting keys. Reject null, unknown and missing fields.
	canonical, _ := json.Marshal(p)
	if !bytes.Equal(sortedJSON(raw), sortedJSON(canonical)) || p.Schema != "crypto-rules/v4" || p.Venue != "alpaca" || (p.Frame != "1d" && p.Frame != "1Day") || p.Position != "LONG" ||
		!ShadowSymbol(p.Symbol) || (p.Cash != "zero" && p.Cash != "dated") || len(p.Signals) < 1 || len(p.Signals) > 32 ||
		p.Stop < 0 || p.Stop >= 10000 || (p.Stop > 0 && (len(p.Signals) != 1 || p.Signals[0].Kind != "rsi14")) {
		return V4{}, bad
	}
	seen := map[vote]bool{}
	for _, v := range p.Signals {
		if !v.valid() || seen[v] {
			return V4{}, bad
		}
		seen[v] = true
	}
	return V4{p.Symbol, p.Cash, p.Signals, p.Stop}, nil
}

func sortedJSON(raw []byte) []byte {
	var x any
	d := json.NewDecoder(bytes.NewReader(raw))
	d.UseNumber()
	if d.Decode(&x) != nil {
		return nil
	}
	b, _ := json.Marshal(x)
	return b
}

type DayV4 struct {
	Symbol, Day, Known     string
	Open, High, Low, Close *big.Rat
}

type CarryV4 struct {
	Day, Known string
	Return     *big.Rat
}

type StepV4 struct {
	Weight, Carry *big.Rat
	StopFill      *big.Rat // nil unless triggered, before adverse slippage
}

type latch struct {
	long                         bool
	gain, loss, fast, slow, prev *big.Rat
}

func average(prev *big.Rat, x *big.Rat, num, den int64) *big.Rat {
	delta := new(big.Rat).Sub(x, prev)
	return delta.Add(prev, delta.Mul(delta, big.NewRat(num, den)))
}

func mean(b []DayV4, n int, prev *big.Rat) *big.Rat {
	if prev != nil {
		return average(prev, b[len(b)-1].Close, 2, int64(n+1))
	}
	total := new(big.Rat)
	for _, bar := range b[len(b)-n:] {
		total.Add(total, bar.Close)
	}
	return total.Quo(total, big.NewRat(int64(n), 1))
}

// Seed with the first fourteen changes. Common factor 14 cancels
// in RSI, including after each subsequent Wilder update.
func (s *latch) rsi(b []DayV4, v vote) bool {
	if len(b) < 2 {
		return false
	}
	if s.gain == nil {
		s.gain, s.loss = new(big.Rat), new(big.Rat)
	}
	change := new(big.Rat).Sub(b[len(b)-1].Close, b[len(b)-2].Close)
	gain, loss := new(big.Rat), new(big.Rat)
	if change.Sign() < 0 {
		loss.Neg(change)
	} else {
		gain.Set(change)
	}
	if len(b) <= 15 {
		s.gain.Add(s.gain, gain)
		s.loss.Add(s.loss, loss)
		if len(b) < 15 {
			return false
		}
	} else {
		s.gain = average(s.gain, gain.Mul(gain, big.NewRat(14, 1)), 1, 14)
		s.loss = average(s.loss, loss.Mul(loss, big.NewRat(14, 1)), 1, 14)
	}
	total := new(big.Rat).Add(s.gain, s.loss)
	value := big.NewRat(50, 1)
	if total.Sign() != 0 {
		value.Quo(new(big.Rat).Mul(s.gain, big.NewRat(100, 1)), total)
	}
	s.long = value.Cmp(big.NewRat(int64(v.N), 1)) < 0 || (s.long && value.Cmp(big.NewRat(int64(v.M), 1)) < 0)
	return true
}

func (s *latch) update(b []DayV4, v vote) bool {
	n, m := v.N, v.M
	c := b[len(b)-1].Close
	switch v.Kind {
	case "rsi14":
		return s.rsi(b, v)
	case "sma", "sma_cross", "ema_cross":
		if len(b) < n {
			return false
		}
		if v.Kind == "ema_cross" {
			s.fast = mean(b, n, s.fast)
		}
		if len(b) < m {
			return false
		}
		if v.Kind == "ema_cross" {
			s.slow = mean(b, m, s.slow)
		} else {
			s.fast, s.slow = mean(b, n, nil), mean(b, m, nil)
		}
		spread := new(big.Rat).Sub(s.fast, s.slow)
		if v.Kind == "sma" {
			s.long = spread.Sign() > 0
			return true
		}
		prev := s.prev
		s.prev = spread
		if prev == nil {
			return false
		}
		if prev.Sign() <= 0 && spread.Sign() > 0 {
			s.long = true
		}
		if prev.Sign() >= 0 && spread.Sign() < 0 {
			s.long = false
		}
	case "log_ma_spread":
		if len(b) < n {
			return false
		}
		// log(c) > mean(log(prices)) iff c^n > product(prices).
		power := big.NewInt(int64(n))
		left := new(big.Int).Exp(c.Num(), power, nil)
		right := new(big.Int).Exp(c.Denom(), power, nil)
		for _, bar := range b[len(b)-n:] {
			left.Mul(left, bar.Close.Denom())
			right.Mul(right, bar.Close.Num())
		}
		s.long = left.Cmp(right) > 0
	default:
		if len(b) <= n {
			return false
		}
		prior := b[len(b)-1-n : len(b)-1]
		s.long = channel(prior, c, v, s.long)
	}
	return true
}

func channel(prior []DayV4, c *big.Rat, v vote, long bool) bool {
	if v.Kind == "momentum" {
		return c.Cmp(prior[0].Close) > 0
	}
	if v.Kind == "channel" && long {
		for _, p := range prior[len(prior)-v.M:] {
			if c.Cmp(p.Low) >= 0 {
				return true
			}
		}
		return false
	}
	for _, p := range prior {
		threshold := p.Close
		if v.Kind == "channel" {
			threshold = p.High
		}
		if c.Cmp(threshold) <= 0 {
			return false
		}
	}
	return true
}

func validDay(bar DayV4, symbol string, previous time.Time) (time.Time, bool) {
	day, e := time.Parse(time.DateOnly, bar.Day)
	known, k := time.Parse(time.DateOnly, bar.Known)
	return day, !day.IsZero() && e == nil && k == nil && bar.Symbol == symbol && (previous.IsZero() || day.Equal(previous.AddDate(0, 0, 1))) &&
		!known.Before(day.AddDate(0, 0, 1)) && !known.After(day.AddDate(0, 0, 2)) &&
		bar.Low != nil && bar.High != nil && bar.Open != nil && bar.Close != nil && bar.Low.Sign() > 0 &&
		bar.Low.Cmp(bar.Open) <= 0 && bar.Low.Cmp(bar.Close) <= 0 && bar.High.Cmp(bar.Open) >= 0 && bar.High.Cmp(bar.Close) >= 0
}

// Replay consumes only D-2 for signals. D open establishes the stop basis;
// D low can liquidate even on entry day. A stop clears the RSI latch.
func (r V4) Replay(b []DayV4, start, slipBP int, rates []CarryV4) ([]StepV4, error) {
	bad := errors.New("invalid tape, carry or warmup")
	if len(r.signals) == 0 || start < 2 || start >= len(b) || slipBP < 0 || slipBP >= 10000 ||
		(r.cash == "zero" && len(rates) != 0) || (r.cash == "dated" && len(rates) != len(b)-start) {
		return nil, bad
	}
	states := make([]latch, len(r.signals))
	var steps []StepV4
	var stop *big.Rat
	var prev time.Time
	for i, bar := range b {
		day, ok := validDay(bar, r.symbol, prev)
		if !ok {
			return nil, bad
		}
		prev = day
		if i < 2 {
			continue
		}
		count := int64(0)
		for j, v := range r.signals {
			if !states[j].update(b[:i-1], v) && i >= start {
				return nil, bad
			}
			if states[j].long {
				count++
			}
		}
		if i < start {
			continue
		}
		step := StepV4{Weight: big.NewRat(count, int64(len(states))), Carry: new(big.Rat)}
		if r.cash == "dated" {
			rate := rates[i-start]
			known, err := time.Parse(time.DateOnly, rate.Known)
			if rate.Day != bar.Day || err != nil || known.IsZero() || known.After(day) || rate.Return == nil || rate.Return.Cmp(big.NewRat(-1, 1)) <= 0 {
				return nil, bad
			}
			if count == 0 {
				step.Carry.Set(rate.Return)
			}
		}
		if count == 0 {
			stop = nil
		} else if r.stop > 0 {
			if stop == nil {
				stop = new(big.Rat).Mul(bar.Open, big.NewRat(int64((10000+slipBP)*(10000-r.stop)), 100000000))
			}
			if bar.Low.Cmp(stop) <= 0 {
				step.StopFill = new(big.Rat).Set(bar.Low)
				stop = nil
				states[0].long = false
			}
		}
		steps = append(steps, step)
	}
	return steps, nil
}

// ShadowSymbol is the closed offline v4/v5 spot universe.
func ShadowSymbol(symbol string) bool {
	switch symbol {
	case "BTC/USD", "ETH/USD", "SOL/USD", "AVAX/USD", "LTC/USD", "LINK/USD":
		return true
	}
	return false
}

// ShadowSignal adapts binary long/cash votes to all-in shadow books.
// Carry, intrabar stops and fractional target weights require a different ledger.
func (r V4) ShadowSignal() (func(DayV4) bool, error) {
	if r.cash != "zero" || r.stop != 0 || len(r.signals) != 1 {
		return nil, errors.New("shadow requires one binary v4 vote without carry or intrabar stop")
	}
	var s latch
	var bars []DayV4
	return func(closed DayV4) bool {
		bars = append(bars[max(0, len(bars)-365):], closed)
		return s.update(bars, r.signals[0]) && s.long
	}, nil
}
