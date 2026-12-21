package regime

import (
	"errors"
	"math"
	"math/big"
	"strconv"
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
	enter, exit := indicatorDecimal(c.EnterTrendBPS), indicatorDecimal(c.ExitTrendBPS)
	current, pending, count := Chop, Chop, 0
	for end := c.RequiredBars; end <= len(closes); end++ {
		window := closes[end-c.RequiredBars : end]
		first, last := window[0], window[len(window)-1]
		if !finiteIndicator((last/first - 1) * 10000) {
			return UnknownWarmup, errors.New("nonfinite trend")
		}
		next := trendCandidate(current, first, last, enter, exit)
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

// indicatorDecimal interprets each validated finite input as its shortest
// round-tripping decimal. This preserves adjacent prices without a tolerance.
func indicatorDecimal(v float64) *big.Rat {
	r, _ := new(big.Rat).SetString(strconv.FormatFloat(v, 'g', -1, 64))
	return r
}

func trendCandidate(current CausalRegime, first, last float64, enter, exit *big.Rat) CausalRegime {
	// Cross-multiply by the positive starting close before comparing thresholds.
	base := indicatorDecimal(first)
	delta := new(big.Rat).Sub(indicatorDecimal(last), base)
	direction := Bull
	if delta.Sign() < 0 {
		direction = Bear
	}
	magnitude := delta.Abs(delta)
	magnitude.Mul(magnitude, big.NewRat(10000, 1))
	if magnitude.Cmp(new(big.Rat).Mul(base, enter)) >= 0 ||
		(current == direction && magnitude.Cmp(new(big.Rat).Mul(base, exit)) > 0) {
		return direction
	}
	return Chop
}
