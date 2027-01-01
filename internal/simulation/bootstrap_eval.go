package simulation

import (
	"errors"
	"math"
	"math/rand/v2"
	"slices"
	"time"
)

const (
	bootstrapStart   = 500.0
	bootstrapBreaker = 425.0
	maxTrials        = 100_000
	maxSessions      = 24_000
	maxDraws         = 10_000_000
)

// SessionReturn is a dated simple return before optional extra fee drag.
// A return of 0.01 means a gain of one percent.
type SessionReturn struct {
	Timestamp string
	Return    float64
}

type BootstrapInput struct {
	Tier3Locked          bool
	Seed                 uint64
	BlockLen             int
	Trials               int
	FeeDragBPSPerSession float64
	Returns              []SessionReturn
}

type ReturnPercentiles struct {
	P5  float64 `json:"p5"`
	P25 float64 `json:"p25"`
	P50 float64 `json:"p50"`
	P75 float64 `json:"p75"`
	P95 float64 `json:"p95"`
}

type BootstrapReport struct {
	Schema                  string            `json:"schema"`
	Tier3Locked             bool              `json:"tier3_locked"`
	Seed                    uint64            `json:"seed"`
	BlockLen                int               `json:"block_len"`
	Trials                  int               `json:"trials"`
	Sessions                int               `json:"sessions"`
	FeeDragBPSPerSession    float64           `json:"fee_drag_bps_per_session"`
	StartingEquityUSD       float64           `json:"starting_equity_usd"`
	BreakerUSD              float64           `json:"breaker_usd"`
	NetReturnPct            ReturnPercentiles `json:"net_return_pct"`
	P95MaxDrawdownPct       float64           `json:"p95_max_drawdown_pct"`
	BreakerTouchProbability float64           `json:"breaker_touch_probability"`
}

func bootstrapFactors(in BootstrapInput) ([]float64, error) {
	n := len(in.Returns)
	switch {
	case !in.Tier3Locked:
		return nil, errors.New("bootstrap requires tier3_locked")
	case n == 0 || n > maxSessions || in.BlockLen <= 0 || in.BlockLen > n:
		return nil, errors.New("invalid bootstrap series or block length")
	case in.Trials <= 0 || in.Trials > maxTrials || in.Trials > maxDraws/n:
		return nil, errors.New("invalid bootstrap trial count or sampling budget exceeded")
	case math.IsNaN(in.FeeDragBPSPerSession) || in.FeeDragBPSPerSession < 0 || in.FeeDragBPSPerSession > 10_000:
		return nil, errors.New("invalid bootstrap fee drag")
	}

	factors := make([]float64, n)
	var previous string
	for i, row := range in.Returns {
		if _, err := time.Parse(time.DateOnly, row.Timestamp); err != nil || row.Timestamp <= previous || row.Timestamp >= "2025-09-11" {
			return nil, errors.New("expected increasing pre-cutoff session dates")
		}
		previous = row.Timestamp
		net := row.Return - in.FeeDragBPSPerSession/10_000
		if math.IsNaN(net) || math.IsInf(net, 0) || net < -1 {
			return nil, errors.New("invalid bootstrap session return after fees")
		}
		factors[i] = 1 + net
	}
	return factors, nil
}

// EvaluateBootstrap samples overlapping, non-wrapping blocks with replacement.
// Each trial runs for the original number of sessions, even after a touch.
// The PRNG is local, and the input series is never reordered or modified.
func EvaluateBootstrap(in BootstrapInput) (BootstrapReport, error) {
	factors, err := bootstrapFactors(in)
	if err != nil {
		return BootstrapReport{}, err
	}
	rng := rand.New(rand.NewPCG(in.Seed, 0)) // #nosec G404 -- deterministic statistical sampling only.
	returns := make([]float64, in.Trials)
	drawdowns := make([]float64, in.Trials)
	touches := 0
	for i := range in.Trials {
		equity, peak := bootstrapStart, bootstrapStart
		touched := false
		for left := len(factors); left > 0; left -= in.BlockLen {
			start := rng.IntN(len(factors) - in.BlockLen + 1)
			for _, factor := range factors[start : start+min(left, in.BlockLen)] {
				equity *= factor
				if math.IsInf(equity, 0) {
					return BootstrapReport{}, errors.New("bootstrap equity overflow")
				}
				peak = max(peak, equity)
				drawdowns[i] = max(drawdowns[i], (peak-equity)/peak)
				// Compounding can put an exact $425 touch just above the breaker in float64.
				touched = touched || equity <= bootstrapBreaker+1e-9
			}
		}
		returns[i] = (equity - bootstrapStart) / bootstrapStart * 100
		if touched {
			touches++
		}
	}

	slices.Sort(returns)
	slices.Sort(drawdowns)
	// Empirical nearest rank, including the single-trial case.
	rank := func(p int) int { return (p*in.Trials - 1) / 100 }
	return BootstrapReport{
		Schema: "gelt.execsim.bootstrap_audit.v1", Tier3Locked: true,
		Seed: in.Seed, BlockLen: in.BlockLen, Trials: in.Trials, Sessions: len(factors),
		FeeDragBPSPerSession: in.FeeDragBPSPerSession,
		StartingEquityUSD:    bootstrapStart, BreakerUSD: bootstrapBreaker,
		NetReturnPct: ReturnPercentiles{
			P5: returns[rank(5)], P25: returns[rank(25)], P50: returns[rank(50)],
			P75: returns[rank(75)], P95: returns[rank(95)],
		},
		P95MaxDrawdownPct:       drawdowns[rank(95)] * 100,
		BreakerTouchProbability: float64(touches) / float64(in.Trials),
	}, nil
}
