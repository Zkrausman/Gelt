package lifecycle

import (
	"errors"
	"strconv"
	"strings"
	"time"

	"gelt/internal/money"
)

const (
	ExecutionStarvation = "EXECUTION_STARVATION"
	executionWatch      = "EXECUTION_WATCH"
)

var errExecution = errors.New("invalid synthetic execution evidence")

// ExecutionObservation describes one session, independently of price drift.
// A spread deferral has no fill report. A settled cycle supplies all three
// fields so the displayed completion can be checked against exact dollars.
type ExecutionObservation struct {
	WideSpreadDeferred bool   `json:"wide_spread_deferred,omitempty"`
	Intended           string `json:"intended_notional_usd,omitempty"`
	Unfinished         string `json:"unfinished_notional_usd,omitempty"`
	Completion         string `json:"exposure_completion_bps,omitempty"`
}

func executionAmount(raw string) (money.Decimal, error) {
	if len(raw) > 64 || strings.ContainsAny(raw, "eE-") {
		return money.Decimal{}, errExecution
	}
	return money.Parse(raw)
}

func (o ExecutionObservation) impaired(metrics map[string]string) (bool, error) {
	if o.WideSpreadDeferred {
		if o.Intended != "" || o.Unfinished != "" || o.Completion != "" {
			return false, errExecution
		}
		if metrics != nil {
			metrics["wide_spread_deferred"] = "1"
		}
		return true, nil
	}
	target, a := executionAmount(o.Intended)
	left, b := executionAmount(o.Unfinished)
	bps, c := executionAmount(o.Completion)
	if a != nil || b != nil || c != nil || target.Sign() <= 0 || left.Cmp(target) > 0 {
		return false, errExecution
	}
	actual := target.Sub(left).Mul(money.Int(10000)).Quo(target)
	rounded, err := money.Parse(actual.Fixed(2))
	if err != nil || bps != actual && bps != rounded {
		return false, errExecution
	}
	if metrics != nil {
		metrics["intended_notional_usd"] = target.String()
		metrics["unfinished_notional_usd"] = left.String()
		metrics["exposure_completion_bps"] = bps.String()
	}
	return actual.Cmp(money.Int(8000)) < 0, nil
}

// ExecutionState is per strategy. Cooldown completion never authorizes a buy.
type ExecutionState struct {
	Consecutive int    `json:"impaired_sessions"`
	Clean       int    `json:"clean_sessions"`
	Cooldown    bool   `json:"cooldown"`
	Reason      string `json:"reason_code"`
}

// Observe consumes exactly one completed synthetic session. Missing evidence
// breaks both streaks and cannot release an existing cooldown.
func (s ExecutionState) Observe(o *ExecutionObservation) (ExecutionState, error) {
	return s.observe(o, nil)
}

func (s ExecutionState) observe(o *ExecutionObservation, metrics map[string]string) (ExecutionState, error) {
	next := ExecutionState{Cooldown: s.Cooldown, Reason: "INSUFFICIENT_EVIDENCE"}
	if o == nil {
		return next, nil
	}
	bad, err := o.impaired(metrics)
	if err != nil {
		return ExecutionState{}, err
	}
	switch {
	case bad:
		next.Consecutive = min(2, s.Consecutive+1)
		next.Reason = executionWatch
		if next.Consecutive == 2 {
			next.Cooldown = true
			next.Reason = ExecutionStarvation
		} else if s.Cooldown {
			next.Reason = "COOLDOWN_RESET"
		}
	case s.Cooldown:
		next.Clean = s.Clean + 1
		next.Reason = "COOLDOWN"
		if next.Clean >= barbellCleanDays {
			next.Cooldown = false
			next.Reason = "COOLDOWN_COMPLETE"
		}
	default:
		next.Reason = "HOLD"
	}
	return next, nil
}

// Lifecycle receipts store numeric, canonical metrics. The native policy
// controls recovery here, including policies that disable re-entry entirely.
func executionSignal(o *ExecutionObservation, prior Receipt, bar time.Time, m map[string]string) (string, error) {
	prev := prior.Metrics["execution_streak"]
	if o == nil && prev == "" {
		return "", nil
	}
	state := ExecutionState{}
	last, err := prior.bar()
	if prev != "" && err == nil && bar.Equal(last.AddDate(0, 0, 1)) {
		state.Consecutive, err = strconv.Atoi(prev)
		if err != nil || state.Consecutive < 0 || state.Consecutive > 2 {
			return "", errExecution
		}
	}
	if m["stale"] != "" {
		o = nil
	}
	result, err := state.observe(o, m)
	if err != nil {
		return "", err
	}
	m["execution_streak"] = strconv.Itoa(result.Consecutive)
	if result.Reason == "HOLD" {
		return "", nil
	}
	return result.Reason, nil
}
