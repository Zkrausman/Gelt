package regime

import (
	"errors"
	"math"
	"time"

	"gelt/internal/money"
	"gelt/pkg/macro"
)

type CausalRegime string

const (
	Bull          CausalRegime = "bull"
	Bear          CausalRegime = "bear"
	Chop          CausalRegime = "chop"
	HighVol       CausalRegime = "high_vol"
	UnknownWarmup CausalRegime = "unknown_warmup"
)

// CausalBar is timestamped at the start of its interval.
type CausalBar struct {
	Start time.Time
	Close float64
}

type CausalConfig struct {
	BarDuration                   time.Duration
	RequiredBars                  int
	EnterTrendBPS, ExitTrendBPS   float64
	MinPersistBars                int
	BarsPerYear, HighVolThreshold float64
	Conservative                  money.Decimal
}

type ReasonCode string

const (
	ReasonNormal       ReasonCode = "NORMAL"
	ReasonWarmup       ReasonCode = "UNKNOWN_WARMUP"
	ReasonHighVol      ReasonCode = "HIGH_VOL"
	ReasonUnknownMacro ReasonCode = "UNKNOWN_MACRO"
	ReasonStress       ReasonCode = "STRESS"
)

type Decision struct {
	Regime     CausalRegime
	Macro      macro.MacroState
	Multiplier money.Decimal
	Reason     ReasonCode
}

func finiteIndicator(v float64) bool { return !math.IsNaN(v) && !math.IsInf(v, 0) }

func (c CausalConfig) validate() error {
	if c.BarDuration <= 0 || c.RequiredBars < 3 || c.MinPersistBars < 1 ||
		!finiteIndicator(c.EnterTrendBPS) || !finiteIndicator(c.ExitTrendBPS) || c.EnterTrendBPS <= c.ExitTrendBPS || c.ExitTrendBPS < 0 ||
		!finiteIndicator(c.BarsPerYear) || c.BarsPerYear <= 0 || !finiteIndicator(c.HighVolThreshold) || c.HighVolThreshold <= 0 {
		return errors.New("invalid causal indicator configuration")
	}
	if !c.Conservative.Valid() || c.Conservative.Sign() < 0 || c.Conservative.Cmp(money.MustParse("0.5")) > 0 {
		return errors.New("conservative multiplier outside [0, 0.5]")
	}
	return nil
}

// EvaluateCausal replays chronological bars and queries macro releases at the
// same decision time. An error returns a zero multiplier.
func (c CausalConfig) EvaluateCausal(bars []CausalBar, releases *macro.Lagged, decision time.Time) (Decision, error) {
	if err := c.validate(); err != nil {
		return Decision{}, err
	}
	state, err := c.classify(bars, decision.Add(-c.BarDuration))
	if err != nil {
		return Decision{}, err
	}
	_, risk := releases.AsOf(decision)
	d := Decision{Regime: state, Macro: risk, Multiplier: c.Conservative}
	switch {
	case state == UnknownWarmup:
		d.Reason, d.Multiplier = ReasonWarmup, money.Int(0)
	case risk == macro.UnknownMacro:
		d.Reason = ReasonUnknownMacro
	case risk == macro.MacroStress:
		d.Reason = ReasonStress
	case state == HighVol:
		d.Reason, d.Multiplier = ReasonHighVol, money.MustParse("0.5")
	default:
		d.Reason, d.Multiplier = ReasonNormal, money.Int(1)
	}
	return d, nil
}

func (c CausalConfig) classify(bars []CausalBar, cutoff time.Time) (CausalRegime, error) {
	closes := make([]float64, 0, len(bars))
	var previous time.Time
	for _, b := range bars {
		if b.Start.After(cutoff) {
			continue
		}
		if b.Start.IsZero() || (len(closes) > 0 && b.Start.Sub(previous) < c.BarDuration) || !finiteIndicator(b.Close) || b.Close <= 0 {
			return UnknownWarmup, errors.New("invalid or overlapping completed bar")
		}
		previous = b.Start
		closes = append(closes, b.Close)
	}
	if len(closes) < c.RequiredBars {
		return UnknownWarmup, nil
	}
	current, pending, count := Chop, Chop, 0
	for end := c.RequiredBars; end <= len(closes); end++ {
		window := closes[end-c.RequiredBars : end]
		trend := (window[len(window)-1]/window[0] - 1) * 10000
		if !finiteIndicator(trend) {
			return UnknownWarmup, errors.New("nonfinite trend")
		}
		next := c.candidate(current, trend)
		if next != pending {
			pending, count = next, 0
		}
		count++
		if count >= c.MinPersistBars {
			current = pending
		}
	}
	// Immediate volatility override leaves the underlying trend history intact.
	window := closes[len(closes)-c.RequiredBars:]
	var mean, m2 float64
	for i := 1; i < len(window); i++ {
		change := math.Log(window[i]) - math.Log(window[i-1])
		delta := change - mean
		mean += delta / float64(i)
		m2 += delta * (change - mean)
	}
	vol := math.Sqrt(m2/float64(len(window)-2)) * math.Sqrt(c.BarsPerYear)
	if vol > c.HighVolThreshold {
		return HighVol, nil
	}
	return current, nil
}

func (c CausalConfig) candidate(current CausalRegime, trend float64) CausalRegime {
	switch {
	case trend >= c.EnterTrendBPS:
		return Bull
	case trend <= -c.EnterTrendBPS:
		return Bear
	case current == Bull && trend > c.ExitTrendBPS:
		return Bull
	case current == Bear && trend < -c.ExitTrendBPS:
		return Bear
	default:
		return Chop
	}
}
