package router

import (
	"time"

	"gelt/internal/lifecycle"
)

// BarbellDecision is an audit projection only. It carries neither an
// execution target nor inventory, allocation or a promotion capability.
type BarbellDecision struct {
	lifecycle.BarbellEvaluation
	Verified      bool   `json:"verified"`
	Action        string `json:"action"`
	Tier3Locked   bool   `json:"tier3_locked"`
	Route         string `json:"route"`
	Qualification string `json:"qualification"`
}

// RouteBarbell returns a locked refusal even if a caller ignores the error.
func RouteBarbell(e lifecycle.BarbellEvidence, now time.Time) (BarbellDecision, error) {
	decision := BarbellDecision{
		BarbellEvaluation: lifecycle.BarbellEvaluation{State: lifecycle.BarbellDemoted},
		Action:            "DEMOTED_TO_SHADOW", Tier3Locked: true, Route: ShadowOnly, Qualification: "NOT_QUALIFIED",
	}
	evaluation, err := lifecycle.EvaluateBarbell(e, now)
	if err != nil {
		return decision, err
	}
	decision.BarbellEvaluation = evaluation
	decision.Verified = true
	switch evaluation.State {
	case lifecycle.BarbellShadow:
		decision.Action = "OBSERVE"
	case lifecycle.BarbellCooldown:
		decision.Action = "COOLDOWN"
	}
	return decision, nil
}
