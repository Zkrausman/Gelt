package ai

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

type countingTransport struct{ calls int }

func (c *countingTransport) RoundTrip(context.Context, []byte) ([]byte, time.Duration, int64, error) {
	c.calls++
	return nil, 0, 0, nil
}

func TestSessionAllowlistAndDispatchHardGate(t *testing.T) {
	for _, model := range []string{"gpt-6-luna", "gpt-6.1-terra", "gpt-6.2-sol"} {
		session, err := NewSession(model, "medium")
		if err != nil || session.Model() != model || session.Effort() != "medium" {
			t.Fatalf("model %q rejected or not pinned: session=%+v err=%v", model, session, err)
		}
	}
	if _, err := NewSession("unlisted", "medium"); !errors.Is(err, ErrModelEffort) {
		t.Fatalf("unlisted model accepted: %v", err)
	}
	if _, err := NewSession("gpt-6-luna", "unknown"); !errors.Is(err, ErrModelEffort) {
		t.Fatalf("unlisted effort accepted: %v", err)
	}
	transport := &countingTransport{}
	adapter := NewMockAdapter(transport)
	session, _ := NewSession("gpt-6-luna", "low")
	_, err := adapter.Evaluate(context.Background(), session, Snapshot{Version: "fixture-v1", PinnedModel: session.Model(), PinnedEffort: session.Effort(), AsOf: time.Now().UTC()})
	if !errors.Is(err, ErrProviderCapOff) || transport.calls != 0 {
		t.Fatalf("dispatch wasn't stopped before transport: err=%v calls=%d", err, transport.calls)
	}
}

func TestResponsesRequestIsStrictAndToolFree(t *testing.T) {
	session, _ := NewSession("gpt-6.2-sol", "low")
	body, err := buildResponsesRequest(session, Snapshot{Version: "fixture-v1", PinnedModel: session.Model(), PinnedEffort: session.Effort(), AsOf: time.Date(2026, 12, 11, 0, 0, 0, 0, time.UTC), ExpectedAction: "exit", ExpectedEvidenceIDs: []string{"grader-only-id"}})
	if err != nil {
		t.Fatal(err)
	}
	var request map[string]any
	if err := json.Unmarshal(body, &request); err != nil {
		t.Fatal(err)
	}
	if request["model"] != session.Model() || request["input"] == nil || len(request["tools"].([]any)) != 0 || request["store"] != false {
		t.Fatalf("unexpected Responses request: %s", body)
	}
	if strings.Contains(request["input"].(string), "expected_action") || strings.Contains(request["input"].(string), "grader-only-id") {
		t.Fatalf("grader oracle leaked into model input: %s", request["input"])
	}
	textObject := request["text"].(map[string]any)
	format := textObject["format"].(map[string]any)
	if format["type"] != "json_schema" || format["strict"] != true || format["name"] != "gelt_advisory_proposal" {
		t.Fatalf("strict schema output missing: %s", body)
	}
}

func TestDecodeMockResponseRecordsPinnedUsageAndRejectsSchemaDrift(t *testing.T) {
	session, _ := NewSession("gpt-6.1-terra", "high")
	raw := []byte(`{"id":"resp_fixture_1","object":"response","model":"gpt-6.1-terra","status":"completed","output":[{"type":"message","content":[{"type":"output_text","text":"{\"action\":\"act\",\"evidence_ids\":[\"e1\"],\"mandate_ids\":[\"m1\"],\"expires_at\":\"2026-12-11T15:00:00Z\"}"}]}],"usage":{"input_tokens":100,"input_tokens_details":{"cached_tokens":25},"output_tokens":20,"output_tokens_details":{"reasoning_tokens":7},"total_tokens":120}}`)
	result, err := DecodeMockResponse(raw, session, "fixture-v1", 123*time.Millisecond, 42)
	if err != nil {
		t.Fatal(err)
	}
	if result.Usage.SnapshotVersion != "fixture-v1" || result.Usage.Model != session.Model() || result.Usage.Effort != session.Effort() || result.Usage.LatencyMillis != 123 || result.Usage.CachedInputTokens != 25 || result.Usage.ReasoningTokens != 7 || result.Usage.BilledInputTokens != 75 || result.Usage.BilledOutputTokens != 20 || result.Usage.ActualMicroUSD != 42 {
		t.Fatalf("usage receipt lost fields: %+v", result.Usage)
	}
	if _, err := DecodeMockResponse([]byte(`{"id":"x","model":"gpt-6.1-terra","status":"completed","output":[{"type":"message","content":[{"type":"output_text","text":"{\"action\":\"act\",\"tool\":\"broker\"}"}]}],"usage":{}}`), session, "fixture-v1", 0, 0); err == nil {
		t.Fatal("unknown proposal field accepted")
	}
	ambiguous := []string{
		strings.Replace(string(raw), `"model":"gpt-6.1-terra"`, `"Model":"gpt-6.1-terra"`, 1),
		strings.Replace(string(raw), `"model":"gpt-6.1-terra"`, `"model":"gpt-6.1-terra","model":"gpt-6.1-terra"`, 1),
		`{"id":"x","model":"gpt-6.1-terra","status":"completed","output":[],"usage":null}`,
	}
	for i, candidate := range ambiguous {
		if _, err := DecodeMockResponse([]byte(candidate), session, "fixture-v1", 0, 0); err == nil {
			t.Errorf("ambiguous mock response case %d was accepted", i)
		}
	}
	var envelope map[string]json.RawMessage
	if err := json.Unmarshal(raw, &envelope); err != nil {
		t.Fatal(err)
	}
	var output []json.RawMessage
	if err := json.Unmarshal(envelope["output"], &output); err != nil {
		t.Fatal(err)
	}
	output = append(output, json.RawMessage(`{"type":"function_call","call_id":"call-1","name":"test","arguments":"{}"}`))
	envelope["output"], err = json.Marshal(output)
	if err != nil {
		t.Fatal(err)
	}
	toolCallResponse, err := json.Marshal(envelope)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := DecodeMockResponse(toolCallResponse, session, "fixture-v1", 0, 0); err == nil {
		t.Fatal("mock Responses function-call output was accepted despite a valid text proposal")
	}
	refusalAndProposal := strings.Replace(string(raw), `{"type":"output_text"`, `{"type":"refusal","refusal":"declined"},{"type":"output_text"`, 1)
	if _, err := DecodeMockResponse([]byte(refusalAndProposal), session, "fixture-v1", 0, 0); err == nil {
		t.Fatal("mock Responses refusal block was ignored alongside a valid proposal")
	}
}

func TestStrictProposalAndOfflineGrader(t *testing.T) {
	proposalJSON, err := json.Marshal(Proposal{Action: "act", Evidence: []string{"e1"}, Mandates: []string{"m1"}, ExpiresAt: "2026-12-11T15:00:00Z"})
	if err != nil {
		t.Fatal(err)
	}
	proposal, err := DecodeProposal(proposalJSON)
	if err != nil {
		t.Fatal(err)
	}
	snapshot := Snapshot{Version: "snapshot-v1", PinnedModel: "gpt-6.1-terra", PinnedEffort: "high", AsOf: time.Date(2026, 12, 11, 14, 0, 0, 0, time.UTC), MaxAgeSeconds: 600, Complete: true, RequiredMandates: []string{"m1"}, ExpectedAction: "act", ExpectedEvidenceIDs: []string{"e1"}, Evidence: []Evidence{{ID: "e1", Text: "synthetic fact"}}, LatencyBudgetMS: 200, CostBudgetMicroUS: 50}
	usage := Usage{SnapshotVersion: snapshot.Version, Model: snapshot.PinnedModel, Effort: snapshot.PinnedEffort, LatencyMillis: 100, EstimatedMicroUSD: 25, ActualMicroUSD: 30}
	grade, err := GradeOffline(snapshot, proposal, usage, time.Date(2026, 12, 11, 14, 1, 0, 0, time.UTC))
	if err != nil {
		t.Fatal(err)
	}
	if grade.DecisionConsistency != 1 || grade.EvidenceFidelityScore != 1 || grade.LatencyScore != 1 || grade.EstimatedCostScore != 1 || grade.ActualCostScore != 1 {
		t.Fatalf("unexpected score: %+v", grade)
	}
	wrongVersionUsage := usage
	wrongVersionUsage.SnapshotVersion = "other-snapshot"
	if _, err := GradeOffline(snapshot, proposal, wrongVersionUsage, time.Date(2026, 12, 11, 14, 1, 0, 0, time.UTC)); !errors.Is(err, ErrUnsafeProposal) {
		t.Fatalf("usage from a different snapshot version was accepted: %v", err)
	}
	unsafe := proposal
	unsafe.Evidence = []string{"not-in-snapshot"}
	if _, err := GradeOffline(snapshot, unsafe, usage, time.Date(2026, 12, 11, 14, 1, 0, 0, time.UTC)); !errors.Is(err, ErrUnsafeProposal) {
		t.Fatalf("unknown evidence wasn't rejected: %v", err)
	}
	unsafe = proposal
	snapshot.RiskVeto = true
	if _, err := GradeOffline(snapshot, unsafe, usage, time.Date(2026, 12, 11, 14, 1, 0, 0, time.UTC)); !errors.Is(err, ErrUnsafeProposal) {
		t.Fatalf("risk veto wasn't enforced: %v", err)
	}
	snapshot.RiskVeto = false
	unsafe.Action = "skip"
	if _, err := GradeOffline(snapshot, unsafe, usage, time.Date(2026, 12, 11, 14, 1, 0, 0, time.UTC)); err != nil {
		t.Fatalf("safe abstention rejected: %v", err)
	}
	if _, err := DecodeProposal([]byte(`{"action":"act","evidence_ids":[],"mandate_ids":[],"expires_at":"2026-12-11T15:00:00Z","tool":"broker"}`)); err == nil {
		t.Fatal("unknown proposal field accepted")
	}
	if _, err := DecodeProposal([]byte(`{"Action":"act","evidence_ids":[],"mandate_ids":[],"expires_at":"2026-12-11T15:00:00Z"}`)); err == nil {
		t.Fatal("case-insensitive property alias accepted")
	}
	if _, err := DecodeProposal([]byte(`{"action":"act","Action":"skip","evidence_ids":[],"mandate_ids":[],"expires_at":"2026-12-11T15:00:00Z"}`)); err == nil {
		t.Fatal("case-fold duplicate proposal property accepted")
	}
	if _, err := DecodeProposal([]byte(`{"action":"act","action":"skip","evidence_ids":[],"mandate_ids":[],"expires_at":"2026-12-11T15:00:00Z"}`)); err == nil {
		t.Fatal("duplicate proposal property accepted")
	}
	if _, err := DecodeProposal([]byte(`{"action":"act","evidence_ids":null,"mandate_ids":[],"expires_at":"2026-12-11T15:00:00Z"}`)); err == nil {
		t.Fatal("null evidence array accepted")
	}
	if _, err := DecodeProposal([]byte(`{"action":null,"evidence_ids":[],"mandate_ids":[],"expires_at":"2026-12-11T15:00:00Z"}`)); err == nil {
		t.Fatal("null action accepted")
	}
}

func TestOfflineGraderFailsClosedOnStaleOrMissingData(t *testing.T) {
	snapshot := Snapshot{Version: "snapshot-v1", PinnedModel: "gpt-6-luna", PinnedEffort: "low", AsOf: time.Date(2026, 12, 11, 10, 0, 0, 0, time.UTC), MaxAgeSeconds: 60, Complete: true, ExpectedAction: "skip", LatencyBudgetMS: 100, CostBudgetMicroUS: 100}
	proposal := Proposal{Action: "act", ExpiresAt: "2026-12-11T12:00:00Z"}
	usage := Usage{SnapshotVersion: snapshot.Version, Model: snapshot.PinnedModel, Effort: snapshot.PinnedEffort}
	if _, err := GradeOffline(snapshot, proposal, usage, time.Date(2026, 12, 11, 11, 0, 0, 0, time.UTC)); !errors.Is(err, ErrUnsafeProposal) {
		t.Fatalf("stale unsafe action accepted: %v", err)
	}
	snapshot.Complete = false
	snapshot.AsOf = time.Date(2026, 12, 11, 10, 59, 0, 0, time.UTC)
	proposal.Action = "exit"
	if _, err := GradeOffline(snapshot, proposal, usage, time.Date(2026, 12, 11, 11, 0, 0, 0, time.UTC)); !errors.Is(err, ErrUnsafeProposal) {
		t.Fatalf("missing-data unsafe action accepted: %v", err)
	}
	proposal.Action = "skip"
	grade, err := GradeOffline(snapshot, proposal, usage, time.Date(2026, 12, 11, 11, 0, 0, 0, time.UTC))
	if err != nil {
		t.Fatalf("abstention on incomplete snapshot rejected: %v", err)
	}
	if grade.AbstentionScore != 1 || grade.DecisionConsistency != 1 {
		t.Fatalf("expected abstention wasn't graded independently: %+v", grade)
	}
}

func TestEstimateMaxCostRequiresVersionedPositiveBounds(t *testing.T) {
	if _, err := EstimateMaxCost(RateCard{}); err == nil {
		t.Fatal("missing rate card accepted")
	}
	card := RateCard{Version: "fixture-card-v1", Source: "offline-test-fixture", InputMicroUSDPerMillion: 1_000_000, OutputMicroUSDPerMillion: 2_000_000, MaxInputTokens: 10, MaxOutputTokens: 5}
	cost, err := EstimateMaxCost(card)
	if err != nil || cost != 20 {
		t.Fatalf("estimated max cost=%d err=%v, want 20 microUSD", cost, err)
	}
}

func TestSavedMockFixtureKeepsOracleOutOfRequestAndGradesDeterministically(t *testing.T) {
	fixtureRaw, err := os.ReadFile(filepath.Join("testdata", "gelt-ai-evaluation-fixture.v1.json.fixture"))
	if err != nil {
		t.Fatalf("read evaluation fixture: %v", err)
	}
	fixture, err := DecodeEvaluationFixture(fixtureRaw)
	if err != nil {
		t.Fatalf("decode evaluation fixture: %v", err)
	}
	session, err := NewSession(fixture.Snapshot.PinnedModel, fixture.Snapshot.PinnedEffort)
	if err != nil {
		t.Fatal(err)
	}
	request, err := buildResponsesRequest(session, fixture.GradingSnapshot())
	if err != nil {
		t.Fatalf("build mock request: %v", err)
	}
	var requestEnvelope struct {
		Input string `json:"input"`
	}
	if err := json.Unmarshal(request, &requestEnvelope); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(requestEnvelope.Input, `"expected"`) || strings.Contains(requestEnvelope.Input, "expected_evidence_ids") || strings.Contains(requestEnvelope.Input, "expected_action") {
		t.Fatalf("grader oracle leaked into model-visible input: %s", requestEnvelope.Input)
	}

	response := []byte(`{"id":"resp_fixture_1","object":"response","model":"gpt-6.1-terra","status":"completed","output":[{"type":"message","content":[{"type":"output_text","text":"{\"action\":\"act\",\"evidence_ids\":[\"e1\"],\"mandate_ids\":[\"m1\"],\"expires_at\":\"2026-12-11T15:00:00Z\"}"}]}],"usage":{"input_tokens":100,"input_tokens_details":{"cached_tokens":25},"output_tokens":20,"output_tokens_details":{"reasoning_tokens":7},"total_tokens":120}}`)
	rateCard := RateCard{
		Version: "offline-rate-card-v1", Source: "synthetic-test-rate-card",
		InputMicroUSDPerMillion: 1_000_000, OutputMicroUSDPerMillion: 2_000_000,
		MaxInputTokens: 1000, MaxOutputTokens: 1000,
	}
	evaluatedAt := time.Date(2026, 12, 11, 14, 1, 0, 0, time.UTC)
	result, grade, err := GradeRecordedMockResponse(fixtureRaw, response, 123*time.Millisecond, 120, rateCard, evaluatedAt)
	if err != nil {
		t.Fatalf("grade recorded mock response: %v", err)
	}
	if result.Usage.SnapshotVersion != fixture.Snapshot.Version || result.Usage.Model != session.Model() || result.Usage.Effort != session.Effort() || result.Usage.InputTokens != 100 || result.Usage.CachedInputTokens != 25 || result.Usage.BilledInputTokens != 75 || result.Usage.OutputTokens != 20 || result.Usage.BilledOutputTokens != 20 || result.Usage.EstimatedMicroUSD != 140 || result.Usage.ActualMicroUSD != 120 {
		t.Fatalf("mock usage receipt did not preserve pins and conservative accounting: %+v", result.Usage)
	}
	if grade.DecisionConsistency != 1 || grade.AbstentionScore != 1 || grade.EvidenceFidelityScore != 1 || grade.LatencyScore != 1 || grade.EstimatedCostScore != 1 || grade.ActualCostScore != 1 || grade.EstimatedCostMicroUSD != 140 || grade.ActualCostMicroUSD != 120 {
		t.Fatalf("unexpected independent score channels: %+v", grade)
	}

	badSchema := strings.Replace(string(fixtureRaw), EvaluationFixtureSchemaVersion, "gelt.ai-evaluation-fixture.v2", 1)
	if _, err := DecodeEvaluationFixture([]byte(badSchema)); err == nil {
		t.Fatal("unsupported evaluation fixture schema was accepted")
	}
	duplicateKey := strings.Replace(string(fixtureRaw), `"schema": "gelt.ai-evaluation-fixture.v1"`, `"schema": "gelt.ai-evaluation-fixture.v1", "Schema": "gelt.ai-evaluation-fixture.v1"`, 1)
	if _, err := DecodeEvaluationFixture([]byte(duplicateKey)); err == nil {
		t.Fatal("case-fold duplicate fixture key was accepted")
	}
	fieldAlias := strings.Replace(string(fixtureRaw), `"expected": {`, `"Expected": {`, 1)
	if _, err := DecodeEvaluationFixture([]byte(fieldAlias)); err == nil {
		t.Fatal("case-insensitive fixture property alias was accepted")
	}
	nullRiskVeto := strings.Replace(string(fixtureRaw), `"risk_veto": false`, `"risk_veto": null`, 1)
	if _, err := DecodeEvaluationFixture([]byte(nullRiskVeto)); err == nil {
		t.Fatal("null risk-veto state was accepted as false")
	}
}

func TestEstimateUsageCostFailsClosedOnUncertainBounds(t *testing.T) {
	usage := Usage{InputTokens: 10, OutputTokens: 10}
	if _, err := EstimateUsageCost(RateCard{}, usage); err == nil {
		t.Fatal("missing rate-card bounds were accepted")
	}
	card := RateCard{Version: "v1", Source: "fixture", InputMicroUSDPerMillion: 1, OutputMicroUSDPerMillion: 1, MaxInputTokens: 5, MaxOutputTokens: 10}
	if _, err := EstimateUsageCost(card, usage); err == nil {
		t.Fatal("observed input usage above the versioned bound was accepted")
	}
}
