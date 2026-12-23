package rules

import (
	"bytes"
	"encoding/json"
	"errors"
	"math/big"
	"slices"
	"time"
)

const (
	regime52  = "regime_trend_filter"
	channel52 = "donchian_breakout_vol"
	pairs52   = "pairs_spread_reversion"
)

type packet52 struct {
	Schema   string   `json:"schema"`
	Venue    string   `json:"venue"`
	Symbols  []string `json:"symbols"`
	Frame    string   `json:"timeframe"`
	Position string   `json:"position"`
	Cash     string   `json:"cash"`
	Feature  string   `json:"feature"`
	Window   int      `json:"window"`
	Band     int      `json:"band_mult_bps"`
	Cap      int      `json:"vol_cap_bps"`
	Top      int      `json:"top_k"`
	Sizing   string   `json:"sizing"`
	Target   int      `json:"target_vol_bps"`
	Stop     string   `json:"stop"`
	ATR      int      `json:"atr_period"`
	Trail    int      `json:"atr_mult_bps"`
}

// V52 is an offline rule. A pair's symbol order defines its ratio.
type V52 struct{ p packet52 }

func CompileV52(raw []byte) (V52, error) {
	bad := errors.New("invalid v5.2 packet")
	var p packet52
	if len(raw) > 16384 || !UnambiguousJSON(raw) || json.Unmarshal(raw, &p) != nil {
		return V52{}, bad
	}
	full, err := json.Marshal(p)
	if err != nil || !bytes.Equal(sortedJSON(raw), sortedJSON(full)) || p.Schema != "crypto-rules/v5.2" ||
		p.Venue != "alpaca" || p.Position != "LONG" || p.Cash != "zero" || (p.Frame != "1h" && p.Frame != "1d") ||
		p.Window < 2 || p.Window > 365 || p.Sizing != "rv20" || p.Target < 1 || p.Target > 10000 ||
		p.Stop != "atr_trail" || p.ATR < 2 || p.ATR > 72 || p.Trail < 1 || p.Trail > 100000 || len(p.Symbols) < 1 || len(p.Symbols) > 6 {
		return V52{}, bad
	}
	for i, s := range p.Symbols {
		if !ShadowSymbol(s) || slices.Contains(p.Symbols[:i], s) {
			return V52{}, bad
		}
	}
	switch p.Feature {
	case regime52:
		if len(p.Symbols) != 6 || p.Top < 1 || p.Top > 6 || p.Cap < 1 || p.Cap > 10000 || p.Band != 0 {
			return V52{}, bad
		}
	case channel52:
		if p.Top != 0 || p.Cap != 0 || p.Band != 0 {
			return V52{}, bad
		}
	case pairs52:
		if len(p.Symbols) != 2 || p.Top != 0 || p.Cap != 0 || p.Band < 1 || p.Band > 100000 {
			return V52{}, bad
		}
	default:
		return V52{}, bad
	}
	if p.Feature != pairs52 {
		slices.Sort(p.Symbols)
	}
	return V52{p}, nil
}

func (r V52) MarshalJSON() ([]byte, error) {
	if r.p.Schema == "" {
		return nil, errors.New("uncompiled v5.2 rule")
	}
	raw, err := json.Marshal(r.p)
	if err != nil {
		return nil, err
	}
	return sortedJSON(raw), nil
}
func (r V52) Symbols() []string { return slices.Clone(r.p.Symbols) }
func (r V52) Interval() time.Duration {
	if r.p.Frame == "1h" {
		return time.Hour
	}
	return 24 * time.Hour
}

// AllocationV52 is the long-only next-open target. Keys and rows are sorted.
type AllocationV52 struct {
	Stopped bool   `json:"stopped"`
	Symbol  string `json:"symbol"`
	Weight  int    `json:"weight_bps"`
}

type asset52 struct {
	closes, highs, lows, ranges []*big.Rat
	peak, stop                  *big.Rat
}
type StateV52 struct {
	rule   V52
	last   time.Time
	assets map[string]*asset52
	order  []string
}

func (r V52) NewState() *StateV52 {
	s := &StateV52{rule: r, assets: map[string]*asset52{}, order: r.Symbols()}
	slices.Sort(s.order)
	for _, symbol := range s.order {
		s.assets[symbol] = new(asset52)
	}
	return s
}

func keep52(history []*big.Rat, x *big.Rat, n int) []*big.Rat {
	return append(history[max(0, len(history)-n+1):], new(big.Rat).Set(x))
}

func (a *asset52) observe(p packet52, b HourV5) bool {
	hi, lo := b.High, b.Low
	if n := len(a.closes); n > 0 {
		last := a.closes[n-1]
		if last.Cmp(hi) > 0 {
			hi = last
		}
		if last.Cmp(lo) < 0 {
			lo = last
		}
	}
	a.ranges = keep52(a.ranges, new(big.Rat).Sub(hi, lo), p.ATR)
	a.closes = keep52(a.closes, b.Close, max(21, p.Window+1))
	if p.Feature == channel52 {
		a.highs = keep52(a.highs, b.High, p.Window+1)
		a.lows = keep52(a.lows, b.Low, p.Window+1)
	}
	if a.peak == nil {
		return false
	}
	if b.High.Cmp(a.peak) > 0 {
		a.peak.Set(b.High)
	}
	trail := new(big.Rat).Sub(a.peak, scaledV5(mean51(a.ranges), p.Trail))
	if a.stop == nil || trail.Cmp(a.stop) > 0 {
		a.stop = trail
	}
	return b.Close.Cmp(a.stop) <= 0
}

func change52(h []*big.Rat, n int) *big.Rat {
	x := new(big.Rat).Quo(h[len(h)-1], h[len(h)-1-n])
	return x.Sub(x, big.NewRat(1, 1))
}

// Benchmark trend is the mean window return. Risk uses the population
// variance of 20 equally weighted one-bar returns, compared in squares.
func (s *StateV52) leaders(p packet52, stopped map[string]bool) []string {
	btc, eth := s.assets["BTC/USD"].closes, s.assets["ETH/USD"].closes
	composite := func(n, lag int) *big.Rat {
		x := change52(btc[:len(btc)-lag], n)
		return x.Add(x, change52(eth[:len(eth)-lag], n)).Quo(x, big.NewRat(2, 1))
	}
	benchmark := composite(p.Window, 0)
	if benchmark.Sign() <= 0 {
		return nil
	}
	var returns [20]*big.Rat
	for i := range returns {
		returns[i] = composite(1, i)
	}
	capRate := big.NewRat(int64(p.Cap), 10000)
	if variance51(returns[:], mean51(returns[:])).Cmp(capRate.Mul(capRate, capRate)) > 0 {
		return nil
	}
	scores := map[string]*big.Rat{}
	var rank []string
	for _, symbol := range s.order {
		x := change52(s.assets[symbol].closes, p.Window)
		if !stopped[symbol] && x.Cmp(benchmark) > 0 {
			scores[symbol] = x
			rank = append(rank, symbol)
		}
	}
	slices.SortStableFunc(rank, func(a, b string) int { return scores[b].Cmp(scores[a]) })
	return rank[:min(p.Top, len(rank))]
}

// Compare the current ratio to the prior window only. Normalizing by
// the positive mean scales deviation and standard deviation equally.
func (s *StateV52) pair(p packet52, stopped map[string]bool) []string {
	a, b := p.Symbols[0], p.Symbols[1]
	if stopped[a] || stopped[b] {
		return nil
	}
	x, y := s.assets[a].closes, s.assets[b].closes
	n := len(x) - 1
	prior := make([]*big.Rat, p.Window)
	for i := range prior {
		j := n - p.Window + i
		prior[i] = new(big.Rat).Quo(x[j], y[j])
	}
	center := mean51(prior)
	delta := new(big.Rat).Sub(new(big.Rat).Quo(x[n], y[n]), center)
	if delta.Sign() == 0 {
		return nil
	}
	leg := a
	if delta.Sign() > 0 {
		leg = b
	}
	if s.assets[leg].peak == nil {
		mult := big.NewRat(int64(p.Band), 10000)
		threshold := new(big.Rat).Mul(variance51(prior, center), mult.Mul(mult, mult))
		if delta.Mul(delta, delta).Cmp(threshold) <= 0 {
			return nil
		}
	}
	return []string{leg}
}

func (a *asset52) breakout() bool {
	c := a.closes[len(a.closes)-1]
	n := len(a.highs) - 1
	if a.peak != nil {
		return c.Cmp(slices.MinFunc(a.lows[:n], (*big.Rat).Cmp)) >= 0
	}
	return c.Cmp(slices.MaxFunc(a.highs[:n], (*big.Rat).Cmp)) > 0
}

// Observe validates the whole closed frame before changing any history.
// Warmup emits cash and a rejected frame may be resubmitted intact.
func (s *StateV52) Observe(bars []HourV5, at time.Time) ([]AllocationV52, error) {
	bad := errors.New("invalid v5.2 closed frame")
	p, step := s.rule.p, s.rule.Interval()
	if len(p.Symbols) == 0 || len(bars) != len(p.Symbols) || at.IsZero() || at.Location() != time.UTC ||
		!at.Equal(at.Truncate(step)) || !s.last.IsZero() && !s.last.Add(step).Equal(at) {
		return nil, bad
	}
	seen := map[string]bool{}
	for _, b := range bars {
		if s.assets[b.Symbol] == nil || seen[b.Symbol] || b.TS.IsZero() || b.TS.Location() != time.UTC || !b.TS.Add(step).Equal(at) ||
			b.Known.Location() != time.UTC || !b.Known.Equal(at) || b.Open == nil || b.High == nil || b.Low == nil || b.Close == nil ||
			b.Low.Sign() <= 0 || b.Low.Cmp(b.Open) > 0 || b.Low.Cmp(b.Close) > 0 || b.High.Cmp(b.Open) < 0 || b.High.Cmp(b.Close) < 0 {
			return nil, bad
		}
		seen[b.Symbol] = true
	}
	s.last = at
	stopped := map[string]bool{}
	for _, b := range bars {
		stopped[b.Symbol] = s.assets[b.Symbol].observe(p, b)
	}
	var chosen []string
	slots := 1
	first := s.assets[s.order[0]]
	if len(first.closes) >= max(21, p.Window+1) && len(first.ranges) >= p.ATR {
		switch p.Feature {
		case regime52:
			slots = p.Top
			chosen = s.leaders(p, stopped)
		case channel52:
			slots = len(s.order)
			for _, symbol := range s.order {
				if !stopped[symbol] && s.assets[symbol].breakout() {
					chosen = append(chosen, symbol)
				}
			}
		case pairs52:
			chosen = s.pair(p, stopped)
		}
	}
	out := make([]AllocationV52, len(s.order))
	for i, symbol := range s.order {
		a := s.assets[symbol]
		weight := 0
		if slices.Contains(chosen, symbol) {
			weight = size51(a.closes, p.Target) / slots
		}
		if weight == 0 {
			a.peak, a.stop = nil, nil
		} else if a.peak == nil {
			a.peak = new(big.Rat).Set(a.closes[len(a.closes)-1])
		}
		out[i] = AllocationV52{stopped[symbol], symbol, weight}
	}
	return out, nil
}
