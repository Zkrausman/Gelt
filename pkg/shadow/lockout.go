package shadow

import (
	"sync"
	"time"
)

var (
	easternLocation *time.Location
	nyLocOnce       sync.Once
)

func getEasternLocation() *time.Location {
	nyLocOnce.Do(func() {
		loc, err := time.LoadLocation("America/New_York")
		if err != nil {
			easternLocation = time.Local
		} else {
			easternLocation = loc
		}
	})
	return easternLocation
}

// IsPromotionWindowOpen checks if strategy promotions are allowed based on the evaluation time.
// It returns false if the time is at or after 3:30 PM ET (15:30 ET).
func IsPromotionWindowOpen(evalTime time.Time) bool {
	etTime := evalTime.In(getEasternLocation())

	hour := etTime.Hour()
	minute := etTime.Minute()

	if hour > 15 {
		return false
	}

	if hour == 15 && minute >= 30 {
		return false
	}

	return true
}

// LatchPaperRunnerLockout persists the paper runner kill switch. It creates an
// uninitialized locked state when invoked before baseline initialization.
func (s *Store) LatchPaperRunnerLockout(at time.Time, reason string) error {
	if at.IsZero() || !at.After(time.Time{}) {
		return ErrPaperRunnerControl
	}
	state, err := s.LoadExactPaperRunnerControl()
	if err != nil && err != ErrPaperRunnerControlMissing {
		return err
	}
	if err == ErrPaperRunnerControlMissing {
		state = ExactPaperRunnerControl{SchemaVersion: PaperRunnerControlSchemaVersion}
	}
	switch reason {
	case "operator_kill_switch", "breaker_tripped", "reconciliation_unhealthy", "risk_state_lockout":
	default:
		return ErrPaperRunnerControl
	}
	if state.OperatorKillSwitchLatched == nil && state.LockoutReason == "operator_kill_switch" {
		latched := true
		state.OperatorKillSwitchLatched = &latched
	}
	if reason == "operator_kill_switch" {
		latched := true
		state.OperatorKillSwitchLatched = &latched
	}
	state.LockoutLatched = true
	if state.BreakerTripped {
		// The breaker reason is part of the durable breaker invariant. An
		// operator kill-switch request must not overwrite it and make the state
		// invalid before open orders can be canceled.
		state.LockoutReason = "breaker_tripped"
	} else if state.OperatorKillSwitchLatched != nil && *state.OperatorKillSwitchLatched {
		state.LockoutReason = "operator_kill_switch"
	} else {
		state.LockoutReason = reason
	}
	state.UpdatedAt = at.UTC()
	return s.SaveExactPaperRunnerControl(state)
}

// ClearPaperRunnerLockout requires an explicit caller acknowledgement that no
// paper order remains open. Breakers and unresolved reconciliation cannot be
// cleared through the operator kill-switch command.
func (s *Store) ClearPaperRunnerLockout(at time.Time, noOpenOrders bool) error {
	if at.IsZero() || !noOpenOrders {
		return ErrPaperRunnerControl
	}
	state, err := s.LoadExactPaperRunnerControl()
	if err != nil || state.UpdatedAt.After(at) || !state.Initialized || state.BreakerTripped || state.ReconciliationPending ||
		state.LockoutReason == "breaker_tripped" {
		return ErrPaperRunnerControl
	}
	state.LockoutLatched = false
	state.LockoutReason = ""
	latched := false
	state.OperatorKillSwitchLatched = &latched
	state.UpdatedAt = at.UTC()
	return s.SaveExactPaperRunnerControl(state)
}
