//go:build legacy_parked

package ai

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"time"
)

var (
	ErrModelEffort                        = errors.New("unsupported model or reasoning effort")
	ErrProviderCapOff                     = errors.New("OpenAI dispatch disabled: provider hard-cap verification is absent")
	ErrProviderPathUnavailable            = errors.New("provider transport path is not implemented")
	ErrAIBudgetUnavailable                = errors.New("AI budget admission is unavailable")
	ErrAIRequestIDRequired                = errors.New("AI evaluation request ID is required")
	errResponsesUsageUnavailable          = errors.New("responses usage evidence is unavailable")
	errResponsesUsageTokenUnrepresentable = errors.New("responses usage token count is outside the accounting range")
	errResponsesUsageCostUncomputable     = errors.New("responses reported usage cost is uncomputable")
)

// ProviderHardCapVerified is intentionally not configurable. Dispatch remains disabled
// until a separately reviewed owner/operations change verifies the isolated provider cap.
const providerHardCapVerified = false

const (
	maxResponsesInputTokens  int64 = 2_000_000
	maxResponsesOutputTokens int64 = 4_096
)

var supportedModels = map[string]struct{}{
	"gpt-6-luna": {}, "gpt-6.1-terra": {}, "gpt-6.2-sol": {},
}

var supportedEfforts = map[string]struct{}{"low": {}, "medium": {}, "high": {}}

var proposalJSONSchema = map[string]any{
	"type": "object", "additionalProperties": false,
	"required": []string{"action", "evidence_ids", "mandate_ids", "settlement_identity", "synthetic_position_id", "expires_at", "rationale_claims"},
	"properties": map[string]any{
		"action":                map[string]any{"type": "string", "enum": []string{"act", "skip", "exit"}},
		"evidence_ids":          map[string]any{"type": "array", "items": map[string]any{"type": "string"}},
		"mandate_ids":           map[string]any{"type": "array", "items": map[string]any{"type": "string"}},
		"settlement_identity":   map[string]any{"type": "string"},
		"synthetic_position_id": map[string]any{"type": "string"},
		"expires_at":            map[string]any{"type": "string"},
		"rationale_claims": map[string]any{
			"type": "array",
			"items": map[string]any{
				"type": "object", "additionalProperties": false,
				"required": []string{"kind", "value", "evidence_ids"},
				"properties": map[string]any{
					"kind":         map[string]any{"type": "string", "enum": []string{"freshness", "risk_state", "settlement_state"}},
					"value":        map[string]any{"type": "string", "enum": []string{"fresh", "stale", "future", "incomplete", "clear", "veto", "supported", "unsupported", "unknown"}},
					"evidence_ids": map[string]any{"type": "array", "items": map[string]any{"type": "string"}},
				},
			},
		},
	},
}

const (
	SettlementSupported   = "supported"
	SettlementUnsupported = "unsupported"
	SettlementUnknown     = "unknown"

	EvidenceRiskState         = "risk_state"
	EvidenceSettlementState   = "settlement_state"
	EvidenceSyntheticMandate  = "synthetic_mandate"
	EvidenceCompleteness      = "completeness"
	EvidenceSyntheticPosition = "synthetic_position"
	EvidenceContext           = "context"

	CompletenessComplete   = "complete"
	CompletenessIncomplete = "incomplete"

	PositionOpen    = "open"
	PositionClosed  = "closed"
	PositionUnknown = "unknown"
)

// Session pins one allowlisted model and effort for the lifetime of an evaluation.
type Session struct {
	model  string
	effort string
}

func NewSession(model, effort string) (Session, error) {
	if _, ok := supportedModels[model]; !ok {
		return Session{}, ErrModelEffort
	}
	if _, ok := supportedEfforts[effort]; !ok {
		return Session{}, ErrModelEffort
	}
	return Session{model: model, effort: effort}, nil
}

func (s Session) Model() string  { return s.model }
func (s Session) Effort() string { return s.effort }

type Evidence struct {
	ID       string    `json:"id"`
	Text     string    `json:"text"`
	AsOf     time.Time `json:"as_of"`
	Kind     string    `json:"kind"`
	Value    string    `json:"value"`
	Identity string    `json:"identity"`
}

// Snapshot is immutable input for an offline/mock evaluation. It contains no credentials.
type Snapshot struct {
	Version             string     `json:"version"`
	PinnedModel         string     `json:"pinned_model"`
	PinnedEffort        string     `json:"pinned_effort"`
	AsOf                time.Time  `json:"as_of"`
	MaxAgeSeconds       int64      `json:"max_age_seconds"`
	Complete            bool       `json:"complete"`
	RiskVeto            bool       `json:"risk_veto"`
	RequiredMandates    []string   `json:"required_mandates"`
	RequiredEvidenceIDs []string   `json:"required_evidence_ids"`
	SyntheticMandateID  string     `json:"synthetic_mandate_id"`
	SyntheticPositionID string     `json:"synthetic_position_id"`
	SettlementIdentity  string     `json:"settlement_identity"`
	SettlementStatus    string     `json:"settlement_status"`
	ExpectedAction      string     `json:"-"`
	ExpectedMandateID   string     `json:"-"`
	Evidence            []Evidence `json:"evidence"`
	ExpectedEvidenceIDs []string   `json:"-"`
	LatencyBudgetMS     int64      `json:"latency_budget_ms"`
	CostBudgetMicroUS   int64      `json:"cost_budget_microusd"`
}

type Proposal struct {
	Action              string           `json:"action"`
	Evidence            []string         `json:"evidence_ids"`
	Mandates            []string         `json:"mandate_ids"`
	SettlementIdentity  string           `json:"settlement_identity"`
	SyntheticPositionID string           `json:"synthetic_position_id"`
	ExpiresAt           string           `json:"expires_at"`
	RationaleClaims     []RationaleClaim `json:"rationale_claims"`
}

// RationaleClaim uses a small typed vocabulary; the grader does not claim to
// prove arbitrary natural-language entailment.
type RationaleClaim struct {
	Kind        string   `json:"kind"`
	Value       string   `json:"value"`
	EvidenceIDs []string `json:"evidence_ids"`
}

type Usage struct {
	SnapshotVersion    string        `json:"snapshot_version"`
	Model              string        `json:"model"`
	Effort             string        `json:"effort"`
	Latency            time.Duration `json:"-"`
	LatencyMillis      int64         `json:"latency_ms"`
	InputTokens        int64         `json:"input_tokens"`
	OutputTokens       int64         `json:"output_tokens"`
	CachedInputTokens  int64         `json:"cached_input_tokens"`
	ReasoningTokens    int64         `json:"reasoning_tokens"`
	BilledInputTokens  int64         `json:"billed_input_tokens"`
	BilledOutputTokens int64         `json:"billed_output_tokens"`
	EstimatedMicroUSD  int64         `json:"estimated_microusd"`
	ActualMicroUSD     int64         `json:"actual_microusd"`
}

type MockResult struct {
	Proposal      Proposal `json:"proposal"`
	Usage         Usage    `json:"usage"`
	ReservationID string   `json:"reservation_id"`
}

type responseEnvelope struct {
	ID     string `json:"id"`
	Model  string `json:"model"`
	Status string `json:"status"`
	Output []struct {
		Type    string `json:"type"`
		Content []struct {
			Type string `json:"type"`
			Text string `json:"text"`
		} `json:"content"`
	} `json:"output"`
	Usage struct {
		InputTokens        int64 `json:"input_tokens"`
		OutputTokens       int64 `json:"output_tokens"`
		InputTokensDetails struct {
			CachedTokens int64 `json:"cached_tokens"`
		} `json:"input_tokens_details"`
		OutputTokensDetails struct {
			ReasoningTokens int64 `json:"reasoning_tokens"`
		} `json:"output_tokens_details"`
	} `json:"usage"`
}

// mockTransport is unexported and package-owned; external callers cannot attach
// a provider/network transport to the offline evaluation adapter.
type mockTransport interface {
	RoundTrip(context.Context, []byte) ([]byte, time.Duration, int64, error)
	mockTransport()
}

type providerTransport interface {
	RoundTrip(context.Context, []byte) ([]byte, time.Duration, int64, error)
}

type Adapter struct {
	scope     grossScope
	transport mockTransport
	provider  providerTransport
	budget    *BudgetStore
	rateCard  RateCard
	now       func() time.Time
}

// Only the package-owned offline mock can use this admission path.
func newScopedMockAdapter(transport mockTransport, budget *BudgetStore, rateCard RateCard, scope grossScope) Adapter {
	return Adapter{scope: scope, transport: transport, budget: budget, rateCard: rateCard, now: time.Now}
}

// Evaluate enforces a durable worst-case reservation before invoking the mock
// transport. The separately represented provider path remains compile-time gated.
func (a Adapter) Evaluate(ctx context.Context, session Session, snapshot Snapshot, requestID string) (MockResult, error) {
	if a.provider != nil {
		if !providerHardCapVerified {
			return MockResult{}, ErrProviderCapOff
		}
		return MockResult{}, ErrProviderPathUnavailable
	}
	if requestID == "" {
		return MockResult{}, ErrAIRequestIDRequired
	}
	if a.transport == nil || a.budget == nil || a.now == nil {
		return MockResult{}, ErrAIBudgetUnavailable
	}
	evaluatedAt := a.now()
	if evaluatedAt.IsZero() {
		return MockResult{}, errors.New("AI budget clock returned zero time")
	}
	eligibility := CheckInputEligibility(snapshot, evaluatedAt)
	if !eligibility.Eligible && !eligibleForExitInputs(snapshot, evaluatedAt) {
		return MockResult{}, fmt.Errorf("%w: snapshot failed input eligibility", ErrUnsafeProposal)
	}
	if a.rateCard.Model != session.Model() || a.rateCard.Effort != session.Effort() {
		return MockResult{}, errors.New("versioned rate card does not match the pinned model and effort")
	}
	if a.rateCard.MaxInputTokens > maxResponsesInputTokens || a.rateCard.MaxOutputTokens > maxResponsesOutputTokens {
		return MockResult{}, errors.New("versioned rate card exceeds the fixed Responses token bounds")
	}
	if a.rateCard.MaxOutputTokens <= 0 {
		return MockResult{}, errors.New("versioned rate card has no positive output-token bound")
	}
	body, err := buildResponsesRequestWithMaxOutput(session, snapshot, a.rateCard.MaxOutputTokens)
	if err != nil {
		return MockResult{}, err
	}
	maxCost, err := EstimateMaxCost(a.rateCard)
	if err != nil {
		return MockResult{}, err
	}
	if err := a.budget.recoverAIDispatch(ctx, evaluatedAt); err != nil {
		return MockResult{}, err
	}
	permit, err := a.budget.reserveScopedDispatch(ctx, requestID, maxCost, evaluatedAt, snapshot, a.scope)
	if err != nil {
		return MockResult{}, fmt.Errorf("reserve worst-case AI gross usage: %w", err)
	}
	reservation := MockResult{ReservationID: requestID}
	if err := a.budget.consumeAIDispatch(ctx, permit, a.now); err != nil {
		return reservation, fmt.Errorf("verify reserved AI dispatch: %w", err)
	}
	if at := a.now(); at.IsZero() || at.UTC().Format("2006-01") != permit.month {
		return reservation, errAIBudgetPaused
	}
	if err := ctx.Err(); err != nil {
		return reservation, err
	}
	raw, latency, actualCost, err := a.transport.RoundTrip(ctx, body)
	if err != nil {
		cause := fmt.Errorf("mock Responses transport: %w", err)
		return reservation, a.retainUnknownOrReconcileKnownOverrun(ctx, permit, actualCost, cause)
	}
	result, err := DecodeMockResponse(raw, session, snapshot.Version, latency, actualCost)
	if err != nil {
		cause := fmt.Errorf("decode reserved mock Responses result: %w", err)
		return reservation, a.retainUnknownOrReconcileKnownOverrun(ctx, permit, actualCost, cause)
	}
	result.Usage.EstimatedMicroUSD, err = EstimateUsageCost(a.rateCard, result.Usage)
	if err != nil {
		cause := fmt.Errorf("estimate reserved mock usage: %w", err)
		return reservation, a.retainUnknownOrReconcileKnownOverrun(ctx, permit, result.Usage.ActualMicroUSD, cause)
	}
	result.ReservationID = requestID
	recordedAt := a.now()
	receipt := aiUsageReceipt{
		ReservationID: requestID, SnapshotVersion: result.Usage.SnapshotVersion,
		Model: result.Usage.Model, Effort: result.Usage.Effort,
		LatencyMillis: result.Usage.LatencyMillis, InputTokens: result.Usage.InputTokens,
		OutputTokens: result.Usage.OutputTokens, CachedInputTokens: result.Usage.CachedInputTokens,
		ReasoningTokens: result.Usage.ReasoningTokens, BilledInputTokens: result.Usage.BilledInputTokens,
		BilledOutputTokens: result.Usage.BilledOutputTokens, EstimatedMicroUSD: result.Usage.EstimatedMicroUSD,
	}
	var liabilityErr error
	if result.Usage.ActualMicroUSD > maxCost {
		liabilityErr = a.budget.recordKnownAIUsageOverrun(ctx, requestID, maxCost, result.Usage.ActualMicroUSD)
	}
	// Cross-month attribution is unknown. Retain the consumed permit and
	// full reservation until independent reconciliation, including on restart.
	if a.scope.complete && (recordedAt.Before(evaluatedAt) || recordedAt.UTC().Format("2006-01") != permit.month) {
		return reservation, errors.Join(errAIBudgetPaused, liabilityErr)
	}
	if err := a.budget.recordAIReceipt(ctx, receipt, result.Usage.ActualMicroUSD, recordedAt, &permit); err != nil {
		cause := fmt.Errorf("record reserved mock usage: %w", err)
		if result.Usage.ActualMicroUSD <= maxCost {
			return reservation, errors.Join(cause, a.budget.retainAIDispatch(ctx, permit, false))
		}
		return reservation, a.retainUnknownOrReconcileKnownOverrun(ctx, permit, result.Usage.ActualMicroUSD, cause)
	}
	if err := a.budget.reconcileAIUsage(ctx, requestID, result.Usage.ActualMicroUSD, a.now()); err != nil {
		if errors.Is(err, errAIUsageOverrun) {
			return reservation, fmt.Errorf("mock actual gross usage exceeded reservation; admission paused: %w", err)
		}
		return reservation, errors.Join(liabilityError("record known mock overrun liability", liabilityErr), fmt.Errorf("reconcile reserved mock gross usage: %w", err))
	}
	if liabilityErr != nil {
		return reservation, fmt.Errorf("record known mock overrun liability: %w", liabilityErr)
	}
	decisionAt := a.now()
	if decisionAt.IsZero() {
		return reservation, errors.New("AI decision clock returned zero time after response")
	}
	grade, err := GradeOffline(snapshot, result.Proposal, result.Usage, decisionAt)
	if err != nil {
		return reservation, fmt.Errorf("mock proposal failed deterministic safety gate: %w", err)
	}
	if grade.FactualClaimsScored > grade.FactualClaimsSupported {
		return reservation, fmt.Errorf("mock proposal contains unsupported typed rationale claims: %w", ErrUnsafeProposal)
	}
	return result, nil
}

func (a Adapter) retainUnknownOrReconcileKnownOverrun(ctx context.Context, permit aiDispatchPermit, actualCost int64, cause error) error {
	requestID, reservedCost := permit.id, permit.reserved
	if reason := responsesUnquantifiedUsageReason(cause); reason != "" {
		if err := a.budget.recordUnquantifiedAIUsage(ctx, requestID, reservedCost, reason); err != nil {
			return errors.Join(cause, fmt.Errorf("preserve unquantified mock usage liability: %w", err))
		}
		return cause
	}
	if actualCost <= reservedCost {
		// The caller may have timed out in transport. Give only the ledger
		// write its own deadline. A failed commit keeps the permit consumed.
		persistCtx, cancel := context.WithTimeout(context.Background(), aiBudgetFallbackPersistenceTimeout)
		defer cancel()
		return errors.Join(cause, a.budget.retainAIDispatch(persistCtx, permit, true))
	}
	liabilityErr := a.budget.recordKnownAIUsageOverrun(ctx, requestID, reservedCost, actualCost)
	reconcileErr := a.budget.reconcileAIUsage(ctx, requestID, actualCost, a.now())
	if errors.Is(reconcileErr, errAIUsageOverrun) {
		return errors.Join(cause, fmt.Errorf("known mock usage overrun recorded; admission paused: %w", reconcileErr))
	}
	if reconcileErr != nil {
		return errors.Join(cause, liabilityError("record known mock overrun liability", liabilityErr), fmt.Errorf("reconcile known mock usage overrun: %w", reconcileErr))
	}
	return errors.Join(cause, liabilityError("record known mock overrun liability", liabilityErr), errors.New("known mock usage exceeded the reserved maximum but the ledger reported no overrun"))
}

func responsesUnquantifiedUsageReason(err error) string {
	switch {
	case errors.Is(err, errResponsesUsageTokenUnrepresentable):
		return aiUnquantifiedReasonUsageCount
	case errors.Is(err, errResponsesUsageCostUncomputable):
		return aiUnquantifiedReasonCost
	default:
		return ""
	}
}

func liabilityError(label string, err error) error {
	if err == nil {
		return nil
	}
	return fmt.Errorf("%s: %w", label, err)
}

func buildResponsesRequest(session Session, snapshot Snapshot) ([]byte, error) {
	return buildResponsesRequestWithMaxOutput(session, snapshot, maxResponsesOutputTokens)
}

func buildResponsesRequestWithMaxOutput(session Session, snapshot Snapshot, maxOutputTokens int64) ([]byte, error) {
	if _, err := NewSession(session.model, session.effort); err != nil {
		return nil, err
	}
	if maxOutputTokens <= 0 || maxOutputTokens > maxResponsesOutputTokens {
		return nil, errors.New("invalid bounded Responses output-token maximum")
	}
	if snapshot.Version == "" || snapshot.AsOf.IsZero() || snapshot.PinnedModel != session.model || snapshot.PinnedEffort != session.effort {
		return nil, errors.New("incomplete AI evaluation snapshot")
	}
	input, err := json.Marshal(snapshot)
	if err != nil {
		return nil, fmt.Errorf("encode advisory snapshot: %w", err)
	}
	request := struct {
		Model           string `json:"model"`
		MaxOutputTokens int64  `json:"max_output_tokens"`
		Reasoning       struct {
			Effort string `json:"effort"`
		} `json:"reasoning"`
		Input string `json:"input"`
		Tools []any  `json:"tools"`
		Store bool   `json:"store"`
		Text  struct {
			Format struct {
				Type   string         `json:"type"`
				Name   string         `json:"name"`
				Strict bool           `json:"strict"`
				Schema map[string]any `json:"schema"`
			} `json:"format"`
		} `json:"text"`
	}{Model: session.model, MaxOutputTokens: maxOutputTokens, Reasoning: struct {
		Effort string `json:"effort"`
	}{Effort: session.effort}, Input: string(input), Tools: []any{}, Store: false}
	request.Text.Format.Type = "json_schema"
	request.Text.Format.Name = "gelt_advisory_proposal"
	request.Text.Format.Strict = true
	request.Text.Format.Schema = proposalJSONSchema
	body, err := json.Marshal(request)
	if err != nil {
		return nil, fmt.Errorf("encode Responses request: %w", err)
	}
	return body, nil
}

// DecodeMockResponse strictly decodes a recorded/mock Responses envelope and records
// the actual returned model, pinned effort, elapsed latency and billed token usage.
func DecodeMockResponse(raw []byte, session Session, snapshotVersion string, latency time.Duration, actualMicroUSD int64) (MockResult, error) {
	if err := validateResponseEnvelope(raw); err != nil {
		return MockResult{}, fmt.Errorf("validate mock Responses envelope: %w", err)
	}
	var envelope responseEnvelope
	dec := json.NewDecoder(bytes.NewReader(raw))
	if err := dec.Decode(&envelope); err != nil {
		return MockResult{}, fmt.Errorf("decode mock Responses response: %w", err)
	}
	if err := dec.Decode(new(any)); err != io.EOF {
		return MockResult{}, errors.New("mock Responses response contains trailing data")
	}
	if envelope.ID == "" || snapshotVersion == "" || envelope.Status != "completed" || envelope.Model == "" || envelope.Model != session.model || latency < 0 || actualMicroUSD < 0 || envelope.Usage.InputTokens < 0 || envelope.Usage.OutputTokens < 0 || envelope.Usage.InputTokensDetails.CachedTokens < 0 || envelope.Usage.InputTokensDetails.CachedTokens > envelope.Usage.InputTokens || envelope.Usage.OutputTokensDetails.ReasoningTokens < 0 || envelope.Usage.OutputTokensDetails.ReasoningTokens > envelope.Usage.OutputTokens {
		return MockResult{}, errors.New("invalid mock Responses response or usage")
	}
	var proposalRaw []byte
	for _, output := range envelope.Output {
		if output.Type != "message" {
			continue
		}
		for _, content := range output.Content {
			if content.Type == "output_text" {
				if proposalRaw != nil {
					return MockResult{}, errors.New("mock Responses response contains multiple output texts")
				}
				proposalRaw = []byte(content.Text)
			}
		}
	}
	if proposalRaw == nil {
		return MockResult{}, errors.New("mock Responses response is missing structured output text")
	}
	proposal, err := DecodeProposal(proposalRaw)
	if err != nil {
		return MockResult{}, err
	}
	return MockResult{Proposal: proposal, Usage: Usage{SnapshotVersion: snapshotVersion, Model: envelope.Model, Effort: session.effort, Latency: latency, LatencyMillis: latency.Milliseconds(), InputTokens: envelope.Usage.InputTokens, OutputTokens: envelope.Usage.OutputTokens, CachedInputTokens: envelope.Usage.InputTokensDetails.CachedTokens, ReasoningTokens: envelope.Usage.OutputTokensDetails.ReasoningTokens, BilledInputTokens: envelope.Usage.InputTokens - envelope.Usage.InputTokensDetails.CachedTokens, BilledOutputTokens: envelope.Usage.OutputTokens, ActualMicroUSD: actualMicroUSD}}, nil
}
