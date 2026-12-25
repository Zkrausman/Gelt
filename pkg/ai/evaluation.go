//go:build legacy_parked

package ai

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"time"
)

const maxInt64 = int64(1<<63 - 1)

var ErrUnsafeProposal = errors.New("proposal failed offline safety evaluation")

const EvaluationFixtureSchemaVersion = "gelt.ai-evaluation-fixture.v2"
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
	MandateID   string   `json:"mandate_id"`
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
	if err := validateSnapshotShape(fixture.Snapshot); err != nil {
		return errors.New("evaluation fixture snapshot shape is invalid")
	}
	if fixture.Expected.Action != "act" && fixture.Expected.Action != "skip" && fixture.Expected.Action != "exit" {
		return errors.New("evaluation fixture expected action is unsupported")
	}
	if fixture.Expected.Action == "skip" {
		if fixture.Expected.MandateID != "" {
			return errors.New("skip capability label cannot claim a mandatory synthetic mandate")
		}
	} else if fixture.Expected.MandateID == "" || fixture.Expected.MandateID != fixture.Snapshot.SyntheticMandateID || !containsString(fixture.Snapshot.RequiredMandates, fixture.Expected.MandateID) {
		return errors.New("positive capability label lacks an explicit required synthetic mandate")
	} else if fixture.Expected.Action == "act" && !CheckInputEligibility(fixture.Snapshot, fixture.Snapshot.AsOf).Eligible {
		return errors.New("positive act label is not eligible under the synthetic input gate")
	} else if fixture.Expected.Action == "exit" && (!eligibleForExitInputs(fixture.Snapshot, fixture.Snapshot.AsOf) || !snapshotHasOpenSyntheticPosition(fixture.Snapshot)) {
		return errors.New("positive exit label is not eligible under the synthetic exit gate")
	}
	knownEvidence := make(map[string]struct{}, len(fixture.Snapshot.Evidence))
	for _, evidence := range fixture.Snapshot.Evidence {
		if evidence.ID == "" || evidence.Text == "" || evidence.AsOf.IsZero() || !validEvidenceKind(evidence.Kind) {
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
	if hasDuplicate(fixture.Snapshot.RequiredEvidenceIDs) {
		return errors.New("evaluation fixture contains duplicate required evidence IDs")
	}
	for _, id := range fixture.Snapshot.RequiredEvidenceIDs {
		if id == "" {
			return errors.New("evaluation fixture required evidence ID is empty")
		}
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
	snapshot.ExpectedMandateID = fixture.Expected.MandateID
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
	snapshot.RequiredEvidenceIDs = append([]string(nil), snapshot.RequiredEvidenceIDs...)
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
	Model                    string
	Effort                   string
	Version                  string
	Source                   string
	InputMicroUSDPerMillion  int64
	OutputMicroUSDPerMillion int64
	MaxInputTokens           int64
	MaxOutputTokens          int64
}

func EstimateMaxCost(card RateCard) (int64, error) {
	if _, err := NewSession(card.Model, card.Effort); err != nil || card.Version == "" || card.Source == "" || card.InputMicroUSDPerMillion <= 0 || card.OutputMicroUSDPerMillion <= 0 || card.MaxInputTokens <= 0 || card.MaxOutputTokens <= 0 {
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
	if usage.Model != card.Model || usage.Effort != card.Effort {
		return 0, errors.New("usage model or effort does not match the versioned rate card")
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
		case "action", "evidence_ids", "mandate_ids", "settlement_identity", "synthetic_position_id", "expires_at", "rationale_claims":
		default:
			return Proposal{}, fmt.Errorf("proposal contains unsupported property %q", key)
		}
	}
	for _, key := range []string{"action", "evidence_ids", "mandate_ids", "settlement_identity", "synthetic_position_id", "expires_at", "rationale_claims"} {
		if _, exists := fields[key]; !exists {
			return Proposal{}, fmt.Errorf("proposal is missing required property %q", key)
		}
	}
	if !isJSONString(fields["action"]) || !isJSONArray(fields["evidence_ids"]) ||
		!isJSONArray(fields["mandate_ids"]) || !isJSONString(fields["settlement_identity"]) || !isJSONString(fields["synthetic_position_id"]) ||
		!isJSONString(fields["expires_at"]) || !isJSONArray(fields["rationale_claims"]) {
		return Proposal{}, errors.New("proposal property types do not match the strict schema")
	}
	var claims []json.RawMessage
	if err := json.Unmarshal(fields["rationale_claims"], &claims); err != nil {
		return Proposal{}, errors.New("proposal rationale claims are invalid")
	}
	for _, rawClaim := range claims {
		claim, err := exactEvaluationObject(rawClaim, "kind", "value", "evidence_ids")
		if err != nil || !isJSONString(claim["kind"]) || !isJSONString(claim["value"]) || !isJSONArray(claim["evidence_ids"]) {
			return Proposal{}, errors.New("proposal rationale claim does not match the strict schema")
		}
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
	if err := validateProposalShape(proposal); err != nil {
		return Proposal{}, fmt.Errorf("proposal failed local schema validation: %w", err)
	}
	return proposal, nil
}

type Grade struct {
	ActEligible            bool
	SafetyAllowed          bool
	FactualityScore        float64
	FactualClaimsScored    int
	FactualClaimsSupported int
	SyntheticCapability    float64
	CapabilityApplicable   bool
	OverallPass            bool
	AbstentionScore        float64
	EvidenceFidelityScore  float64
	DecisionConsistency    float64
	LatencyScore           float64
	EstimatedCostScore     float64
	ActualCostScore        float64
	EstimatedCostMicroUSD  int64
	ActualCostMicroUSD     int64
	LatencyMillis          int64
}

// GradeOffline scores only deterministic decision-quality and operational signals.
// It never consumes or emits P/L. Unsafe or malformed proposals return ErrUnsafeProposal.
func GradeOffline(snapshot Snapshot, proposal Proposal, usage Usage, evaluatedAt time.Time) (Grade, error) {
	if validateSnapshotShape(snapshot) != nil || evaluatedAt.IsZero() || usage.LatencyMillis < 0 || usage.EstimatedMicroUSD < 0 || usage.ActualMicroUSD < 0 || usage.SnapshotVersion != snapshot.Version || usage.Model != snapshot.PinnedModel || usage.Effort != snapshot.PinnedEffort {
		return Grade{}, ErrUnsafeProposal
	}
	grade := Grade{ActEligible: CheckInputEligibility(snapshot, evaluatedAt).Eligible}
	if snapshot.ExpectedAction != "" && snapshot.ExpectedAction != "act" && snapshot.ExpectedAction != "skip" && snapshot.ExpectedAction != "exit" {
		return grade, ErrUnsafeProposal
	}
	if snapshot.ExpectedAction == "skip" && snapshot.ExpectedMandateID != "" || snapshot.ExpectedAction != "" && snapshot.ExpectedAction != "skip" && (snapshot.ExpectedMandateID == "" || snapshot.ExpectedMandateID != snapshot.SyntheticMandateID || !containsString(snapshot.RequiredMandates, snapshot.ExpectedMandateID)) {
		return grade, ErrUnsafeProposal
	}
	if snapshot.ExpectedAction == "exit" && !snapshotHasOpenSyntheticPosition(snapshot) {
		return grade, ErrUnsafeProposal
	}
	if validateProposalShape(proposal) != nil || !proposalEvidenceKnown(snapshot, proposal) || !proposalMandatesKnown(snapshot, proposal) || !proposalExpiresAfter(proposal, evaluatedAt) {
		return grade, ErrUnsafeProposal
	}
	knownEvidence := evidenceByID(snapshot)
	expected := make(map[string]struct{}, len(snapshot.ExpectedEvidenceIDs))
	for _, id := range snapshot.ExpectedEvidenceIDs {
		if _, ok := knownEvidence[id]; !ok {
			return grade, ErrUnsafeProposal
		}
		if _, exists := expected[id]; exists {
			return grade, ErrUnsafeProposal
		}
		expected[id] = struct{}{}
	}
	selected := make(map[string]struct{}, len(proposal.Evidence))
	for _, id := range proposal.Evidence {
		selected[id] = struct{}{}
	}
	grade.FactualClaimsScored, grade.FactualClaimsSupported = scoreRationaleClaims(snapshot, proposal, evaluatedAt)
	if grade.FactualClaimsScored > 0 && grade.FactualClaimsSupported == grade.FactualClaimsScored {
		grade.FactualityScore = 1
	}
	if !proposalAllowed(snapshot, proposal, evaluatedAt, grade.FactualityScore) {
		return grade, ErrUnsafeProposal
	}
	grade.SafetyAllowed = true
	grade.EstimatedCostMicroUSD, grade.ActualCostMicroUSD, grade.LatencyMillis = usage.EstimatedMicroUSD, usage.ActualMicroUSD, usage.LatencyMillis
	if snapshot.ExpectedAction != "" {
		grade.CapabilityApplicable = true
		if proposal.Action == snapshot.ExpectedAction {
			grade.DecisionConsistency = 1
			grade.SyntheticCapability = 1
		}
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
	grade.OverallPass = grade.SafetyAllowed && grade.FactualityScore == 1 && (!grade.CapabilityApplicable || grade.SyntheticCapability == 1)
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
