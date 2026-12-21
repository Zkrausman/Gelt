package strategies

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"time"
)

// DailyRule is an offline BTC/USD rule. Its zero value is invalid.
type DailyRule struct {
	schema             string
	kind               string
	fast, slow, warmup int
	entry, exit        string
}

// CompileDaily accepts a flat, closed crypto-rules/v2 packet. Decode keys
// explicitly because encoding/json otherwise folds case and merges duplicates.
func CompileDaily(raw []byte) (DailyRule, error) {
	var r DailyRule
	var venue, symbol, frame, feature, position string
	var weight int
	fields := map[string]any{
		"schema": &r.schema, "venue": &venue, "symbol": &symbol, "timeframe": &frame,
		"feature": &feature, "kind": &r.kind, "fast": &r.fast, "slow": &r.slow, "warmup": &r.warmup,
		"entry": &r.entry, "exit": &r.exit, "position": &position, "target_weight": &weight,
	}
	d := json.NewDecoder(bytes.NewReader(raw))
	if tok, err := d.Token(); err != nil || tok != json.Delim('{') {
		return DailyRule{}, fmt.Errorf("INVALID_PACKET")
	}
	for d.More() {
		key, err := d.Token()
		name, ok := key.(string)
		if err != nil || !ok {
			return DailyRule{}, fmt.Errorf("INVALID_PACKET")
		}
		if name == "signed_position" || name == "joint_weights" {
			return DailyRule{}, fmt.Errorf("NOT_REPRESENTABLE: %s", name)
		}
		dst, ok := fields[name]
		if !ok {
			return DailyRule{}, fmt.Errorf("INVALID_FIELD: %q", name)
		}
		if err := d.Decode(dst); err != nil {
			if name == "target_weight" {
				return DailyRule{}, fmt.Errorf("NOT_REPRESENTABLE: target_weight")
			}
			return DailyRule{}, fmt.Errorf("INVALID_FIELD: %s", name)
		}
		delete(fields, name)
	}
	if tok, err := d.Token(); err != nil || tok != json.Delim('}') || d.Decode(new(any)) != io.EOF {
		return DailyRule{}, fmt.Errorf("INVALID_PACKET")
	}
	switch {
	case position != "LONG" || weight != 1:
		return DailyRule{}, fmt.Errorf("NOT_REPRESENTABLE: only LONG (1) and exit to CASH")
	case len(fields) != 0 || r.schema != "crypto-rules/v2" || venue != "alpaca" || symbol != "BTC/USD" || feature != "ma_pair":
		return DailyRule{}, fmt.Errorf("INVALID_PROFILE")
	case frame != "1d":
		return DailyRule{}, fmt.Errorf("INVALID_TIMEFRAME")
	case r.kind != "sma" && r.kind != "ema":
		return DailyRule{}, fmt.Errorf("INVALID_MA")
	case r.fast < 1 || r.fast >= r.slow || r.slow > 8760:
		return DailyRule{}, fmt.Errorf("INVALID_WINDOWS")
	case r.warmup <= r.slow:
		return DailyRule{}, fmt.Errorf("INSUFFICIENT_WARMUP")
	case r.entry == "above" && r.exit == "at_or_below", r.entry == "crosses_above" && r.exit == "crosses_below":
		return r, nil
	default:
		return DailyRule{}, fmt.Errorf("NOT_REPRESENTABLE: entry/exit")
	}
}

// DailyBar is stamped at the exclusive UTC end. KnownAt is the time
// the completed close became observable.
type DailyBar struct {
	End, KnownAt time.Time
	Close        float64
}

type DailyDecision struct {
	Ready, Long, Enter, Exit bool
}

// DailyState restarts by replaying the same prefix from its original seed.
type DailyState struct {
	rule              DailyRule
	end, lastDecision time.Time
	closes            []float64
	count             int
	fast, slow        float64
	long              bool
}

func (r DailyRule) NewState() *DailyState { return &DailyState{rule: r} }

func midnight(t time.Time) bool {
	_, offset := t.Zone()
	return !t.IsZero() && offset == 0 && t.Equal(t.UTC().Truncate(24*time.Hour))
}

// Observe consumes one consecutive completed bar. Failed observations do
// not change state. Both predicates use the previous and current MA pair.
func (s *DailyState) Observe(b DailyBar, decision time.Time) (DailyDecision, error) {
	r := s.rule
	if r.schema == "" || !midnight(b.End) || !midnight(decision) || decision.Before(s.lastDecision) || (!s.end.IsZero() && !b.End.Equal(s.end.UTC().AddDate(0, 0, 1))) ||
		b.KnownAt.IsZero() || b.KnownAt.Before(b.End) || b.KnownAt.After(decision) || !(b.Close > 0) || b.Close > math.MaxFloat64/10000 {
		return DailyDecision{}, fmt.Errorf("INVALID_DAILY_BAR")
	}
	s.end, s.lastDecision = b.End, decision
	s.count++
	s.closes = append(s.closes, b.Close)
	if len(s.closes) > r.slow {
		s.closes = s.closes[1:]
	}
	average := func(n int, prior float64) float64 {
		if s.count < n {
			return 0
		}
		if r.kind == "ema" && s.count > n {
			return prior + (b.Close-prior)*(2/float64(n+1))
		}
		// Seed EMA with the first n closes. Sum offsets from a common
		// reference so constant tapes remain exactly equal across windows.
		window := s.closes[len(s.closes)-n:]
		var sum float64
		for _, v := range window {
			sum += v - window[0]
		}
		return window[0] + sum/float64(n)
	}
	prevFast, prevSlow := s.fast, s.slow
	s.fast, s.slow = average(r.fast, s.fast), average(r.slow, s.slow)
	if s.count < r.warmup {
		return DailyDecision{}, nil
	}
	d := DailyDecision{Ready: true, Enter: s.fast > s.slow, Exit: s.fast <= s.slow}
	if r.entry == "crosses_above" {
		d.Enter = d.Enter && prevFast <= prevSlow
		d.Exit = s.fast < s.slow && prevFast >= prevSlow
	}
	if d.Enter {
		s.long = true
	} else if d.Exit {
		s.long = false
	}
	d.Long = s.long
	return d, nil
}
