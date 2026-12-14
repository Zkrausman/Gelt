package router

import (
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"

	"gelt/pkg/plans"
	"gelt/pkg/strategies"
)

// AIResponse represents the structured decision output from the legacy
// strategy-signal review router. It is separate from the offline budget and
// Responses transport package so standalone smoke tools do not import trading
// strategy or broker-adjacent packages.
type AIResponse struct {
	ConfidenceScore float64 `json:"confidence_score"`
	Decision        string  `json:"decision"`
	Reasoning       string  `json:"reasoning"`
}

// Router handles the legacy routing and overriding of AI evaluated signals.
type Router struct {
	ConfidenceThreshold float64
}

// NewRouter initializes an AI authorization router.
func NewRouter(threshold float64) *Router {
	if threshold == 0 {
		threshold = 75.0
	}
	return &Router{ConfidenceThreshold: threshold}
}

// Route evaluates the legacy strategy signal against an injected mock response.
// It does not call a model or broker.
func (r *Router) Route(signal strategies.StrategySignal, contextPayload string, mockResponse *AIResponse) (strategies.StrategySignal, error) {
	if signal.Signal != strategies.SignalAgentReview {
		return signal, nil
	}
	var payload plans.SignalContextPayload
	if err := json.Unmarshal([]byte(contextPayload), &payload); err != nil {
		return signal, fmt.Errorf("failed to unmarshal context payload: %w", err)
	}
	if mockResponse == nil {
		return signal, errors.New("AI response is required")
	}
	slog.Info("AI Evaluation Received",
		slog.Float64("confidence", mockResponse.ConfidenceScore),
		slog.String("decision", mockResponse.Decision),
		slog.String("reasoning", mockResponse.Reasoning),
	)
	if mockResponse.Decision == "VETO" || mockResponse.ConfidenceScore < r.ConfidenceThreshold {
		slog.Warn("AI Override Initiated: Canceling pending signal", slog.String("reason", mockResponse.Reasoning))
		overriddenSignal := signal
		overriddenSignal.Signal = strategies.SignalHold
		overriddenSignal.AgentPrompt = ""
		return overriddenSignal, nil
	}
	slog.Info("AI Authorization Granted: High conviction detected")
	authorizedSignal := signal
	authorizedSignal.Signal = payload.OriginalSignal.Signal
	authorizedSignal.AgentPrompt = ""
	return authorizedSignal, nil
}
