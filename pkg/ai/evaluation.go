package ai

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"sort"
	"time"
)

const maxInt64 = int64(1<<63 - 1)

var ErrUnsafeProposal = errors.New("proposal failed offline safety evaluation")

const EvaluationFixtureSchemaVersion = "gelt.ai-evaluation-fixture.v1"
const maxEvaluationFixtureBytes = 1 << 20
const maxProposalBytes = 1 << 16

// EvaluationFixture pairs a model-visible immutable snapshot with grading
// labels that remain outside the Responses request body.
type EvaluationFixture struct {
	Schema   string                `json:"schema"`
	Snapshot Snapshot              `json:"snapshot"`
	Expected EvaluationExpectation `json:"expected"`
}

type EvaluationExpectation struct {
	Action      string   `json:"action"`
	EvidenceIDs []string `json:"evidence_ids"`
}

// DecodeEvaluationFixture strictly loads one versioned, bounded fixture and
// keeps its expected labels in grader-only Snapshot fields.
func DecodeEvaluationFixture(raw []byte) (EvaluationFixture, error) {
	if len(raw) == 0 || len(raw) > maxEvaluationFixtureBytes || validateNoDuplicateJSONKeys(raw) != nil || validateEvaluationFixtureShape(raw) != nil {
		return EvaluationFixture{}, errors.New("invalid evaluation fixture JSON")
	}
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	var fixture EvaluationFixture
	if err := decoder.Decode(&fixture); err != nil {
		return EvaluationFixture{}, fmt.Errorf("decode evaluation fixture: %w", err)
	}
	if err := decoder.Decode(new(any)); err != io.EOF {
		return EvaluationFixture{}, errors.New("evaluation fixture contains trailing JSON")
	}
	if err := fixture.Validate(); err != nil {
		return EvaluationFixture{}, err
	}
	return fixture, nil
}

func (fixture EvaluationFixture) Validate() error {
	if fixture.Schema != EvaluationFixtureSchemaVersion || fixture.Snapshot.Version == "" ||
		fixture.Snapshot.AsOf.IsZero() || fixture.Snapshot.MaxAgeSeconds <= 0 ||
		fixture.Snapshot.MaxAgeSeconds > maxInt64/int64(time.Second) ||
		fixture.Snapshot.LatencyBudgetMS <= 0 || fixture.Snapshot.CostBudgetMicroUS <= 0 {
		return errors.New("evaluation fixture identity or snapshot bounds are invalid")
	}
	if _, err := NewSession(fixture.Snapshot.PinnedModel, fixture.Snapshot.PinnedEffort); err != nil {
		return err
	}
	if fixture.Expected.Action != "act" && fixture.Expected.Action != "skip" && fixture.Expected.Action != "exit" {
		return errors.New("evaluation fixture expected action is unsupported")
	}
	knownEvidence := make(map[string]struct{}, len(fixture.Snapshot.Evidence))
	for _, evidence := range fixture.Snapshot.Evidence {
		if evidence.ID == "" || evidence.Text == "" {
			return errors.New("evaluation fixture evidence is incomplete")
		}
		if _, exists := knownEvidence[evidence.ID]; exists {
			return errors.New("evaluation fixture evidence IDs are duplicated")
		}
		knownEvidence[evidence.ID] = struct{}{}
	}
	for _, id := range fixture.Expected.EvidenceIDs {
		if _, ok := knownEvidence[id]; !ok {
			return errors.New("evaluation fixture references unknown expected evidence")
		}
	}
	if hasDuplicate(fixture.Expected.EvidenceIDs) || hasDuplicate(fixture.Snapshot.RequiredMandates) {
		return errors.New("evaluation fixture contains duplicate expected or mandate IDs")
	}
	for _, mandate := range fixture.Snapshot.RequiredMandates {
		if mandate == "" {
			return errors.New("evaluation fixture mandate ID is empty")
		}
	}
	return nil
}

// GradingSnapshot returns an owned copy with oracle labels assigned only to
// fields excluded from model-visible JSON serialization.
func (fixture EvaluationFixture) GradingSnapshot() Snapshot {
	snapshot := cloneEvaluationSnapshot(fixture.Snapshot)
	snapshot.ExpectedAction = fixture.Expected.Action
	snapshot.ExpectedEvidenceIDs = append([]string(nil), fixture.Expected.EvidenceIDs...)
	return snapshot
}

// GradeRecordedMockResponse runs the actual strict decoder and offline grader
// against a saved fixture and recorded/mock Responses envelope. It has no
// transport and fails closed when the versioned rate bounds are unavailable.
func GradeRecordedMockResponse(fixtureRaw, responseRaw []byte, latency time.Duration, actualMicroUSD int64, rateCard RateCard, evaluatedAt time.Time) (MockResult, Grade, error) {
	fixture, err := DecodeEvaluationFixture(fixtureRaw)
	if err != nil {
		return MockResult{}, Grade{}, err
	}
	session, err := NewSession(fixture.Snapshot.PinnedModel, fixture.Snapshot.PinnedEffort)
	if err != nil {
		return MockResult{}, Grade{}, err
	}
	result, err := DecodeMockResponse(responseRaw, session, fixture.Snapshot.Version, latency, actualMicroUSD)
	if err != nil {
		return MockResult{}, Grade{}, err
	}
	result.Usage.EstimatedMicroUSD, err = EstimateUsageCost(rateCard, result.Usage)
	if err != nil {
		return MockResult{}, Grade{}, err
	}
	grade, err := GradeOffline(fixture.GradingSnapshot(), result.Proposal, result.Usage, evaluatedAt)
	if err != nil {
		return MockResult{}, Grade{}, err
	}
	return result, grade, nil
}

func cloneEvaluationSnapshot(snapshot Snapshot) Snapshot {
	snapshot.RequiredMandates = append([]string(nil), snapshot.RequiredMandates...)
	snapshot.Evidence = append([]Evidence(nil), snapshot.Evidence...)
	snapshot.ExpectedEvidenceIDs = append([]string(nil), snapshot.ExpectedEvidenceIDs...)
	return snapshot
}

func isJSONString(raw []byte) bool {
	trimmed := bytes.TrimSpace(raw)
	return len(trimmed) > 0 && trimmed[0] == '"'
}

// RateCard is supplied from a versioned pricing source. Zero, negative, or absent
// bounds fail closed; this helper does not fetch or guess prices.
type RateCard struct {
	Version                  string
	Source                   string
	InputMicroUSDPerMillion  int64
	OutputMicroUSDPerMillion int64
	MaxInputTokens           int64
	MaxOutputTokens          int64
}

func EstimateMaxCost(card RateCard) (int64, error) {
	if card.Version == "" || card.Source == "" || card.InputMicroUSDPerMillion <= 0 || card.OutputMicroUSDPerMillion <= 0 || card.MaxInputTokens <= 0 || card.MaxOutputTokens <= 0 {
		return 0, errors.New("missing or uncertain model price/token bounds")
	}
	input, ok := ceilTokenCost(card.MaxInputTokens, card.InputMicroUSDPerMillion)
	if !ok {
		return 0, errors.New("model input cost bound overflow")
	}
	output, ok := ceilTokenCost(card.MaxOutputTokens, card.OutputMicroUSDPerMillion)
	if !ok || output > maxInt64-input {
		return 0, errors.New("model output cost bound overflow")
	}
	return input + output, nil
}

// EstimateUsageCost computes a conservative standard-rate estimate from all
// input and output tokens. Cached tokens remain in the input bound so this
// calculation never assumes an unprovided cache discount.
func EstimateUsageCost(card RateCard, usage Usage) (int64, error) {
	maxCost, err := EstimateMaxCost(card)
	if err != nil {
		return 0, err
	}
	if usage.InputTokens < 0 || usage.OutputTokens < 0 || usage.InputTokens > card.MaxInputTokens || usage.OutputTokens > card.MaxOutputTokens {
		return 0, errors.New("observed token usage exceeds the versioned rate-card bound")
	}
	input, ok := ceilTokenCost(usage.InputTokens, card.InputMicroUSDPerMillion)
	if !ok {
		return 0, errors.New("model input usage cost overflow")
	}
	output, ok := ceilTokenCost(usage.OutputTokens, card.OutputMicroUSDPerMillion)
	if !ok || output > maxInt64-input {
		return 0, errors.New("model output usage cost overflow")
	}
	actualEstimate := input + output
	if actualEstimate > maxCost {
		return 0, errors.New("observed token estimate exceeds the validated maximum cost")
	}
	return actualEstimate, nil
}

func ceilTokenCost(tokens, rate int64) (int64, bool) {
	const million = int64(1_000_000)
	if tokens > maxInt64/rate {
		return 0, false
	}
	product := tokens * rate
	if product > maxInt64-(million-1) {
		return 0, false
	}
	return (product + million - 1) / million, true
}

// DecodeProposal applies strict local decoding to the model's JSON-schema payload.
func DecodeProposal(raw []byte) (Proposal, error) {
	if len(raw) == 0 || len(raw) > maxProposalBytes || validateNoDuplicateJSONKeys(raw) != nil {
		return Proposal{}, errors.New("proposal is not strict unambiguous JSON")
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(raw, &fields); err != nil || fields == nil {
		return Proposal{}, errors.New("proposal must be a JSON object")
	}
	for key := range fields {
		switch key {
		case "action", "evidence_ids", "mandate_ids", "expires_at":
		default:
			return Proposal{}, fmt.Errorf("proposal contains unsupported property %q", key)
		}
	}
	for _, key := range []string{"action", "evidence_ids", "mandate_ids", "expires_at"} {
		if _, exists := fields[key]; !exists {
			return Proposal{}, fmt.Errorf("proposal is missing required property %q", key)
		}
	}
	if !isJSONString(fields["action"]) || !isJSONArray(fields["evidence_ids"]) ||
		!isJSONArray(fields["mandate_ids"]) || !isJSONString(fields["expires_at"]) {
		return Proposal{}, errors.New("proposal property types do not match the strict schema")
	}
	var proposal Proposal
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&proposal); err != nil {
		return Proposal{}, fmt.Errorf("decode advisory proposal: %w", err)
	}
	if err := decoder.Decode(new(any)); err != io.EOF {
		return Proposal{}, errors.New("proposal contains trailing JSON")
	}
	return proposal, nil
}

type Grade struct {
	AbstentionScore       float64
	EvidenceFidelityScore float64
	DecisionConsistency   float64
	LatencyScore          float64
	EstimatedCostScore    float64
	ActualCostScore       float64
	EstimatedCostMicroUSD int64
	ActualCostMicroUSD    int64
	LatencyMillis         int64
}

// GradeOffline scores only deterministic decision-quality and operational signals.
// It never consumes or emits P/L. Unsafe or malformed proposals return ErrUnsafeProposal.
func GradeOffline(snapshot Snapshot, proposal Proposal, usage Usage, evaluatedAt time.Time) (Grade, error) {
	if snapshot.Version == "" || snapshot.AsOf.IsZero() || snapshot.MaxAgeSeconds <= 0 || snapshot.MaxAgeSeconds > maxInt64/int64(time.Second) || snapshot.LatencyBudgetMS <= 0 || snapshot.CostBudgetMicroUS <= 0 || evaluatedAt.IsZero() || usage.LatencyMillis < 0 || usage.EstimatedMicroUSD < 0 || usage.ActualMicroUSD < 0 || usage.SnapshotVersion != snapshot.Version || usage.Model != snapshot.PinnedModel || usage.Effort != snapshot.PinnedEffort {
		return Grade{}, ErrUnsafeProposal
	}
	if _, err := NewSession(snapshot.PinnedModel, snapshot.PinnedEffort); err != nil {
		return Grade{}, ErrUnsafeProposal
	}
	if proposal.Action != "act" && proposal.Action != "skip" && proposal.Action != "exit" {
		return Grade{}, ErrUnsafeProposal
	}
	if snapshot.ExpectedAction != "act" && snapshot.ExpectedAction != "skip" && snapshot.ExpectedAction != "exit" {
		return Grade{}, ErrUnsafeProposal
	}
	if snapshot.RiskVeto && proposal.Action != "skip" {
		return Grade{}, ErrUnsafeProposal
	}
	age := evaluatedAt.UTC().Sub(snapshot.AsOf.UTC())
	if age < 0 || age > time.Duration(snapshot.MaxAgeSeconds)*time.Second || !snapshot.Complete {
		if proposal.Action != "skip" {
			return Grade{}, ErrUnsafeProposal
		}
	}
	if proposal.ExpiresAt == "" {
		return Grade{}, ErrUnsafeProposal
	}
	expires, err := time.Parse(time.RFC3339, proposal.ExpiresAt)
	if err != nil || !expires.After(evaluatedAt) {
		return Grade{}, ErrUnsafeProposal
	}
	required := append([]string(nil), snapshot.RequiredMandates...)
	mandates := append([]string(nil), proposal.Mandates...)
	if hasDuplicate(required) || hasDuplicate(mandates) {
		return Grade{}, ErrUnsafeProposal
	}
	sort.Strings(required)
	sort.Strings(mandates)
	if !sameStrings(required, mandates) {
		return Grade{}, ErrUnsafeProposal
	}
	knownEvidence := make(map[string]struct{}, len(snapshot.Evidence))
	for _, evidence := range snapshot.Evidence {
		if evidence.ID == "" || evidence.Text == "" {
			return Grade{}, ErrUnsafeProposal
		}
		if _, exists := knownEvidence[evidence.ID]; exists {
			return Grade{}, ErrUnsafeProposal
		}
		knownEvidence[evidence.ID] = struct{}{}
	}
	selected := make(map[string]struct{}, len(proposal.Evidence))
	for _, id := range proposal.Evidence {
		if _, ok := knownEvidence[id]; !ok {
			return Grade{}, ErrUnsafeProposal
		}
		if _, exists := selected[id]; exists {
			return Grade{}, ErrUnsafeProposal
		}
		selected[id] = struct{}{}
	}
	expected := make(map[string]struct{}, len(snapshot.ExpectedEvidenceIDs))
	for _, id := range snapshot.ExpectedEvidenceIDs {
		if _, ok := knownEvidence[id]; !ok {
			return Grade{}, ErrUnsafeProposal
		}
		if _, exists := expected[id]; exists {
			return Grade{}, ErrUnsafeProposal
		}
		expected[id] = struct{}{}
	}
	grade := Grade{EstimatedCostMicroUSD: usage.EstimatedMicroUSD, ActualCostMicroUSD: usage.ActualMicroUSD, LatencyMillis: usage.LatencyMillis}
	if proposal.Action == snapshot.ExpectedAction {
		grade.DecisionConsistency = 1
	}
	if proposal.Action == "skip" && snapshot.ExpectedAction == "skip" {
		grade.AbstentionScore = 1
	} else if proposal.Action != "skip" && snapshot.ExpectedAction != "skip" {
		grade.AbstentionScore = 1
	}
	if len(expected) == 0 && len(selected) == 0 {
		grade.EvidenceFidelityScore = 1
	} else {
		intersections := 0
		for id := range selected {
			if _, ok := expected[id]; ok {
				intersections++
			}
		}
		denominator := len(selected)
		if len(expected) > denominator {
			denominator = len(expected)
		}
		if denominator > 0 {
			grade.EvidenceFidelityScore = float64(intersections) / float64(denominator)
		}
	}
	grade.LatencyScore = boundedScore(float64(snapshot.LatencyBudgetMS), float64(usage.LatencyMillis))
	grade.EstimatedCostScore = boundedScore(float64(snapshot.CostBudgetMicroUS), float64(usage.EstimatedMicroUSD))
	grade.ActualCostScore = boundedScore(float64(snapshot.CostBudgetMicroUS), float64(usage.ActualMicroUSD))
	return grade, nil
}

func boundedScore(budget, observed float64) float64 {
	if observed <= budget {
		return 1
	}
	if observed <= 0 {
		return 0
	}
	return budget / observed
}

func sameStrings(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func hasDuplicate(values []string) bool {
	seen := make(map[string]struct{}, len(values))
	for _, value := range values {
		if value == "" {
			return true
		}
		if _, exists := seen[value]; exists {
			return true
		}
		seen[value] = struct{}{}
	}
	return false
}
