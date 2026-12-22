package rules

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"math/big"
	"slices"
	"time"
)

// V51 is a compiled offline allocation rule. A state belongs to one book.
type V51 struct {
	p packet51
}

type packet51 struct {
	Schema   string   `json:"schema"`
	Venue    string   `json:"venue"`
	Symbols  []string `json:"symbols"`
	Frame    string   `json:"timeframe"`
	Position string   `json:"position"`
	Cash     string   `json:"cash"`
	Feature  string   `json:"feature"`
	Window   int      `json:"window"`
	Band     int      `json:"band_mult_bps"`
	Top      int      `json:"top_k"`
	Sizing   string   `json:"sizing"`
	Target   int      `json:"target_vol_bps"`
	Stop     string   `json:"stop"`
	ATR      int      `json:"atr_period"`
	Trail    int      `json:"atr_mult_bps"`
}

// CompileV51 requires an explicit closed schema, including inactive zero fields.
func CompileV51(raw []byte) (V51, error) {
	bad := errors.New("invalid v5.1 packet")
	var p packet51
	d := json.NewDecoder(bytes.NewReader(raw))
	d.UseNumber()
	if len(raw) > 16384 || !uniqueValue(d, true) || d.Decode(new(any)) != io.EOF || json.Unmarshal(raw, &p) != nil {
		return V51{}, bad
	}
	canonical, _ := json.Marshal(p)
	if !bytes.Equal(sortedJSON(raw), sortedJSON(canonical)) || p.Schema != "crypto-rules/v5.1" || p.Venue != "alpaca" || p.Position != "LONG" || p.Cash != "zero" ||
		(p.Frame != "1h" && p.Frame != "1d") || p.Window < 2 || p.Window > 365 || p.Sizing != "rv20" || p.Target < 1 || p.Target > 10000 || p.Stop != "atr_trail" || p.ATR < 2 || p.ATR > 72 || p.Trail < 1 || p.Trail > 100000 {
		return V51{}, bad
	}
	switch p.Feature {
	case "bollinger_reversion", "keltner_reversion":
		if len(p.Symbols) != 1 || p.Band < 1 || p.Band > 100000 || p.Top != 0 {
			return V51{}, bad
		}
	case "momentum_rotation":
		if len(p.Symbols) != 6 || p.Top < 1 || p.Top > 6 || p.Band != 0 {
			return V51{}, bad
		}
	default:
		return V51{}, bad
	}
	slices.Sort(p.Symbols)
	for i, s := range p.Symbols {
		if !ShadowSymbol(s) || i > 0 && s == p.Symbols[i-1] {
			return V51{}, bad
		}
	}
	return V51{p}, nil
}

// MarshalJSON emits the validated packet with ordered keys and symbols.
func (r V51) MarshalJSON() ([]byte, error) {
	if r.p.Schema == "" {
		return nil, errors.New("uncompiled v5.1 rule")
	}
	raw, err := json.Marshal(r.p)
	if err != nil {
		return nil, err
	}
	return sortedJSON(raw), nil
}

func (r V51) Symbols() []string { return slices.Clone(r.p.Symbols) }
func (r V51) Interval() time.Duration {
	if r.p.Frame == "1h" {
		return time.Hour
	}
	return 24 * time.Hour
}

type StateV51 struct {
	rule   V51
	last   time.Time
	assets map[string]*asset51
}

type asset51 struct {
	closes, ranges []*big.Rat
	peak, stop     *big.Rat
}

// AllocationV51 is a target for the next open, in whole basis points.
// The unallocated remainder stays in cash.
type AllocationV51 struct {
	Symbol  string `json:"symbol"`
	Weight  int    `json:"weight_bps"`
	Stopped bool   `json:"stopped"`
}

func (r V51) NewState() *StateV51 {
	s := &StateV51{rule: r, assets: map[string]*asset51{}}
	for _, symbol := range r.p.Symbols {
		s.assets[symbol] = new(asset51)
	}
	return s
}

func mean51(values []*big.Rat) *big.Rat {
	sum := new(big.Rat)
	for _, v := range values {
		sum.Add(sum, v)
	}
	return sum.Quo(sum, big.NewRat(int64(len(values)), 1))
}

func variance51(values []*big.Rat, mean *big.Rat) *big.Rat {
	sum := new(big.Rat)
	for _, v := range values {
		d := new(big.Rat).Sub(v, mean)
		sum.Add(sum, d.Mul(d, d))
	}
	return sum.Quo(sum, big.NewRat(int64(len(values)), 1))
}

// floor(target_bps / sigma) by integer square root, capped at full size.
// A flat window offers no volatility estimate and receives no allocation.
func size51(closes []*big.Rat, target int) int {
	var returns [20]*big.Rat
	h := closes[len(closes)-21:]
	for i := range returns {
		x := new(big.Rat).Sub(h[i+1], h[i])
		returns[i] = x.Quo(x, h[i])
	}
	variance := variance51(returns[:], mean51(returns[:]))
	if variance.Sign() == 0 {
		return 0
	}
	square := new(big.Rat).Quo(big.NewRat(int64(target*target), 1), variance)
	n := new(big.Int).Quo(square.Num(), square.Denom())
	if n.Cmp(big.NewInt(100000000)) >= 0 {
		return 10000
	}
	return int(n.Sqrt(n).Int64())
}

// Bands exclude the observation being tested. The finite-window EMA starts
// at the oldest prior close. Squaring a positive deficit avoids sqrt rounding.
func (a *asset51) score(p packet51, c *big.Rat) *big.Rat {
	window := a.closes[len(a.closes)-p.Window:]
	if p.Feature == "momentum_rotation" {
		return new(big.Rat).Sub(new(big.Rat).Quo(c, window[0]), big.NewRat(1, 1))
	}
	center := mean51(window)
	if p.Feature == "keltner_reversion" {
		center = window[0]
		for _, v := range window[1:] {
			center = average(center, v, 2, int64(p.Window+1))
		}
	}
	diff := new(big.Rat).Sub(center, c)
	if a.peak != nil || diff.Sign() <= 0 {
		return diff
	}
	mult := big.NewRat(int64(p.Band), 10000)
	if p.Feature == "keltner_reversion" {
		return diff.Sub(diff, mult.Mul(mult, mean51(a.ranges[len(a.ranges)-p.ATR:])))
	}
	threshold := variance51(window, center)
	threshold.Mul(threshold, mult.Mul(mult, mult))
	return diff.Mul(diff, diff).Sub(diff, threshold)
}

func (a *asset51) observe(p packet51, b HourV5) (*big.Rat, bool) {
	hi, lo := b.High, b.Low
	n := len(a.closes)
	if n > 0 {
		last := a.closes[n-1]
		if last.Cmp(hi) > 0 {
			hi = last
		}
		if last.Cmp(lo) < 0 {
			lo = last
		}
	}
	score := new(big.Rat)
	if n >= max(20, p.Window) && len(a.ranges) >= p.ATR {
		score = a.score(p, b.Close)
	}
	a.closes = append(a.closes[max(0, n-max(20, p.Window)):], new(big.Rat).Set(b.Close))
	a.ranges = append(a.ranges[max(0, len(a.ranges)-p.ATR+1):], new(big.Rat).Sub(hi, lo))
	if a.peak == nil {
		return score, false
	}
	if b.High.Cmp(a.peak) > 0 {
		a.peak.Set(b.High)
	}
	candidate := new(big.Rat).Sub(a.peak, scaledV5(mean51(a.ranges), p.Trail))
	if a.stop == nil || candidate.Cmp(a.stop) > 0 {
		a.stop = candidate
	}
	return score, b.Close.Cmp(a.stop) <= 0
}

// Observe accepts one complete UTC frame of HourV5 candles (TS is the open
// of either interval). Validate the entire frame before mutating any latch.
// Known must equal the close because the decision is at that exact boundary.
func (s *StateV51) Observe(bars []HourV5, at time.Time) ([]AllocationV51, error) {
	bad := errors.New("invalid v5.1 closed frame")
	p := s.rule.p
	interval := s.rule.Interval()
	if len(p.Symbols) == 0 || len(bars) != len(p.Symbols) || at.IsZero() || at.Location() != time.UTC || !at.Equal(at.Truncate(interval)) || !s.last.IsZero() && !s.last.Add(interval).Equal(at) {
		return nil, bad
	}
	frame := map[string]HourV5{}
	for _, b := range bars {
		if s.assets[b.Symbol] == nil || frame[b.Symbol].Symbol != "" || b.TS.IsZero() || b.TS.Location() != time.UTC || !b.TS.Add(interval).Equal(at) || b.Known.Location() != time.UTC || !b.Known.Equal(at) ||
			b.Low == nil || b.High == nil || b.Open == nil || b.Close == nil || b.Low.Sign() <= 0 || b.Low.Cmp(b.Open) > 0 || b.Low.Cmp(b.Close) > 0 || b.High.Cmp(b.Open) < 0 || b.High.Cmp(b.Close) < 0 {
			return nil, bad
		}
		frame[b.Symbol] = b
	}
	s.last = at
	out := make([]AllocationV51, len(p.Symbols))
	scores := make([]*big.Rat, len(out))
	var rank []int
	for i, symbol := range p.Symbols {
		out[i].Symbol = symbol
		scores[i], out[i].Stopped = s.assets[symbol].observe(p, frame[symbol])
		if !out[i].Stopped && scores[i].Sign() > 0 {
			rank = append(rank, i)
		}
	}
	// Stable ordering preserves lexicographic symbol ties. Unfilled slots
	// and sizing remainders stay in cash, with no leverage or short weights.
	slices.SortStableFunc(rank, func(i, j int) int { return scores[j].Cmp(scores[i]) })
	slots := max(1, p.Top)
	for _, i := range rank[:min(len(rank), slots)] {
		out[i].Weight = size51(s.assets[out[i].Symbol].closes, p.Target) / slots
	}
	for _, row := range out {
		a := s.assets[row.Symbol]
		if row.Weight == 0 {
			a.peak, a.stop = nil, nil
		} else if a.peak == nil {
			a.peak = new(big.Rat).Set(frame[row.Symbol].Close)
		}
	}
	return out, nil
}
