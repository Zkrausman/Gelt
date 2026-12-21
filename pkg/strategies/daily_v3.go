package strategies

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"math/big"
	"time"
)

// DailyRuleV3 is a single-symbol spot rule. Zero values cannot trade.
type DailyRuleV3 struct {
	symbol, feature, kind, sizing string
	entry, exit, warmup, window   int
	target                        float64
}

func (r DailyRuleV3) Symbol() string { return r.symbol }

// CompileDailyV3 accepts only the fields of the selected signal and sizer.
// Consume each key once, without case folding or null defaults.
func CompileDailyV3(raw []byte) (DailyRuleV3, error) {
	var r DailyRuleV3
	var schema, venue, frame, position string
	var weight int
	fields := map[string]any{
		"schema": &schema, "symbol": &r.symbol, "venue": &venue, "timeframe": &frame,
		"feature": &r.feature, "kind": &r.kind, "warmup": &r.warmup,
		"position": &position, "target_weight": &weight, "sizing": &r.sizing,
		"entry_n": &r.entry, "exit_m": &r.exit, "window": &r.window, "target_vol": &r.target,
	}
	d := json.NewDecoder(bytes.NewReader(raw))
	invalid := func(reason string) (DailyRuleV3, error) { return DailyRuleV3{}, fmt.Errorf("%s", reason) }
	if t, err := d.Token(); err != nil || t != json.Delim('{') {
		return invalid("INVALID_PACKET")
	}
	for d.More() {
		k, err := d.Token()
		name, ok := k.(string)
		if err != nil || !ok || fields[name] == nil {
			return invalid("INVALID_FIELD")
		}
		var value json.RawMessage
		if d.Decode(&value) != nil || string(value) == "null" || json.Unmarshal(value, fields[name]) != nil {
			return invalid("INVALID_FIELD: " + name)
		}
		delete(fields, name)
	}
	if t, err := d.Token(); err != nil || t != json.Delim('}') || d.Decode(new(any)) != io.EOF {
		return invalid("INVALID_PACKET")
	}
	if position != "LONG" || weight != 1 {
		return invalid("NOT_REPRESENTABLE: only LONG with unit ceiling")
	}
	if schema != "crypto-rules/v3" || venue != "alpaca" || frame != "1d" || (r.symbol != "BTC/USD" && r.symbol != "ETH/USD") {
		return invalid("INVALID_PROFILE")
	}
	valid := func(n int) bool { return n >= 1 && n <= 8760 }
	switch {
	case r.feature == "donchian_channel" && r.kind == "close":
		if !valid(r.entry) || fields["exit_m"] == nil {
			return invalid("INVALID_WINDOWS")
		}
	case r.feature == "donchian_channel" && r.kind == "high_low":
		if !valid(r.entry) || !valid(r.exit) {
			return invalid("INVALID_WINDOWS")
		}
	case r.feature == "ma_pair" && r.kind == "sma":
		if !valid(r.entry) || !valid(r.exit) || r.entry >= r.exit {
			return invalid("INVALID_WINDOWS")
		}
	default:
		return invalid("INVALID_SIGNAL")
	}
	switch r.sizing {
	case "fixed":
		if fields["window"] == nil || fields["target_vol"] == nil {
			return invalid("INVALID_SIZING")
		}
	case "realized_vol_sizing":
		if !valid(r.window) || r.window < 2 || !(r.target > 0) || math.IsInf(r.target, 0) {
			return invalid("INVALID_SIZING")
		}
	default:
		return invalid("INVALID_SIZING")
	}
	if r.warmup <= max(r.entry, r.exit, r.window) {
		return invalid("INSUFFICIENT_WARMUP")
	}
	return r, nil
}

// DailyBarV3 uses exact prices for strict boundary comparisons. End is
// exclusive. Symbol identifies the tape independently of the rule.
type DailyBarV3 struct {
	Symbol           string
	End, KnownAt     time.Time
	High, Low, Close *big.Rat
}

type DailyDecisionV3 struct {
	Ready, Long bool // Long is the signal latch, independent of sizing.
	Weight      float64
}

type DailyStateV3 struct {
	rule     DailyRuleV3
	bars     []DailyBarV3
	count    int
	decision time.Time
	long     bool
	ma       *DailyState
}

func (r DailyRuleV3) NewState() *DailyStateV3 {
	s := &DailyStateV3{rule: r}
	if r.feature == "ma_pair" {
		s.ma = DailyRule{schema: "crypto-rules/v3", kind: "sma", fast: r.entry, slow: r.exit, warmup: r.warmup, entry: "above", exit: "at_or_below"}.NewState()
	}
	return s
}

// StartFold clears the breakout latch while retaining completed history.
func (s *DailyStateV3) StartFold() { s.long = false }

func (s *DailyStateV3) Observe(b DailyBarV3, decision time.Time) (DailyDecisionV3, error) {
	r := s.rule
	n := len(s.bars)
	if r.symbol == "" || b.Symbol != r.symbol || !midnight(b.End) || !midnight(decision) || decision.Before(s.decision) ||
		n > 0 && !b.End.Equal(s.bars[n-1].End.UTC().AddDate(0, 0, 1)) ||
		b.KnownAt.IsZero() || b.KnownAt.Before(b.End) || b.KnownAt.After(decision) ||
		b.Low == nil || b.High == nil || b.Close == nil || b.Low.Sign() <= 0 || b.Low.Cmp(b.Close) > 0 || b.Close.Cmp(b.High) > 0 {
		return DailyDecisionV3{}, fmt.Errorf("INVALID_DAILY_BAR")
	}
	closeValue, _ := b.Close.Float64()
	if !(closeValue > 0) || closeValue > math.MaxFloat64/10000 {
		return DailyDecisionV3{}, fmt.Errorf("INVALID_DAILY_PRICE")
	}
	if s.ma != nil {
		d, err := s.ma.ObservePrice(b.End, b.KnownAt, decision, b.Close)
		if err != nil {
			return DailyDecisionV3{}, err
		}
		s.long = d.Long
	} else if s.count+1 >= r.warmup {
		// Evaluate against strictly prior bars before appending the new close.
		s.long = s.breakout(b.Close)
	}
	b.High = new(big.Rat).Set(b.High)
	b.Low = new(big.Rat).Set(b.Low)
	b.Close = new(big.Rat).Set(b.Close)
	s.bars = append(s.bars, b)
	if n >= max(r.entry, r.exit, r.window)+1 {
		s.bars = s.bars[1:]
	}
	s.count++
	s.decision = decision
	if s.count < r.warmup {
		return DailyDecisionV3{}, nil
	}
	d := DailyDecisionV3{Ready: true, Long: s.long}
	if d.Long {
		d.Weight = 1
		if r.window > 0 {
			d.Weight = volWeight(s.bars[len(s.bars)-r.window-1:], r.target)
		}
	}
	return d, nil
}

func (s *DailyStateV3) breakout(closePrice *big.Rat) bool {
	r := s.rule
	if r.kind == "high_low" && s.long {
		for _, b := range s.bars[len(s.bars)-r.exit:] {
			if closePrice.Cmp(b.Low) >= 0 {
				return true
			}
		}
		return false
	}
	for _, b := range s.bars[len(s.bars)-r.entry:] {
		ref := b.High
		if r.kind == "close" {
			ref = b.Close
		}
		if closePrice.Cmp(ref) <= 0 {
			return false
		}
	}
	return true
}

// Annualized sample deviation of completed simple daily returns.
// Convert the signed return, preserving small changes near a unit ratio.
func volWeight(bars []DailyBarV3, target float64) float64 {
	var mean, m2 float64
	var change big.Rat
	for i := 1; i < len(bars); i++ {
		prior := bars[i-1].Close
		change.Sub(bars[i].Close, prior)
		x, _ := change.Quo(&change, prior).Float64()
		delta := x - mean
		mean += delta / float64(i)
		m2 += delta * (x - mean)
	}
	vol := math.Sqrt(m2 / float64(len(bars)-2) * 365)
	if !(vol > 0) || math.IsInf(vol, 0) {
		return 0
	}
	w := target / vol
	if !(w > 0) || math.IsInf(w, 0) {
		return 0
	}
	return min(1, w)
}
