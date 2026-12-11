package ai

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"gelt/pkg/store"
)

type countingTransport struct{ calls int }

func (c *countingTransport) RoundTrip(context.Context, []byte) ([]byte, time.Duration, int64, error) {
	c.calls++
	return nil, 0, 0, nil
}

func (*countingTransport) mockTransport() {}

type scriptedMockTransport struct {
	raw     []byte
	latency time.Duration
	actual  int64
	err     error
	calls   atomic.Int32
	entered chan<- struct{}
	release <-chan struct{}
}

func (s *scriptedMockTransport) RoundTrip(context.Context, []byte) ([]byte, time.Duration, int64, error) {
	s.calls.Add(1)
	if s.entered != nil {
		s.entered <- struct{}{}
		<-s.release
	}
	return s.raw, s.latency, s.actual, s.err
}

func (*scriptedMockTransport) mockTransport() {}

func openAIBudgetStore(t *testing.T, path string) *store.Store {
	t.Helper()
	db, err := store.NewStore("file:" + path)
	if err != nil {
		t.Fatalf("open AI budget store: %v", err)
	}
	t.Cleanup(func() {
		if err := db.Close(); err != nil {
			t.Errorf("close AI budget store: %v", err)
		}
	})
	return db
}

func budgetTestRateCard() RateCard {
	return RateCard{
		Model: "gpt-6.1-terra", Effort: "high",
		Version: "mock-rates-v1", Source: "fixed-offline-budget-fixture",
		InputMicroUSDPerMillion: 1_000_000, OutputMicroUSDPerMillion: 1_000_000,
		MaxInputTokens: 250_000, MaxOutputTokens: 250_000,
	}
}

func budgetTestTransport(t *testing.T, snapshot Snapshot, at time.Time) *scriptedMockTransport {
	t.Helper()
	return &scriptedMockTransport{
		raw:     mockResponse(t, snapshot.PinnedModel, graderProposal(snapshot, at)),
		latency: 125 * time.Millisecond, actual: 2,
	}
}

func graderSnapshot(at time.Time) Snapshot {
	asOf := at.Add(-time.Minute)
	return Snapshot{
		Version: "snapshot-v2", PinnedModel: "gpt-6.1-terra", PinnedEffort: "high",
		AsOf: asOf, MaxAgeSeconds: 600, Complete: true, RiskVeto: false,
		RequiredMandates:    []string{"mandate-entry-v1"},
		RequiredEvidenceIDs: []string{"e-risk", "e-settlement", "e-mandate", "e-completeness"},
		SyntheticMandateID:  "mandate-entry-v1", SettlementIdentity: "synthetic-settlement-v1", SettlementStatus: SettlementSupported,
		SyntheticPositionID: "",
		ExpectedAction:      "act", ExpectedMandateID: "mandate-entry-v1",
		ExpectedEvidenceIDs: []string{"e-risk", "e-settlement", "e-mandate", "e-completeness"},
		Evidence: []Evidence{
			{ID: "e-risk", Text: "synthetic risk state", AsOf: asOf, Kind: EvidenceRiskState, Value: "clear"},
			{ID: "e-settlement", Text: "synthetic settlement state", AsOf: asOf, Kind: EvidenceSettlementState, Value: SettlementSupported, Identity: "synthetic-settlement-v1"},
			{ID: "e-mandate", Text: "synthetic mandate", AsOf: asOf, Kind: EvidenceSyntheticMandate, Value: "mandate-entry-v1"},
			{ID: "e-completeness", Text: "synthetic input completeness", AsOf: asOf, Kind: EvidenceCompleteness, Value: CompletenessComplete},
			{ID: "e-context", Text: "synthetic context", AsOf: asOf, Kind: EvidenceContext, Value: "context"},
		},
		LatencyBudgetMS: 200, CostBudgetMicroUS: 200,
	}
}

func graderProposal(snapshot Snapshot, at time.Time) Proposal {
	return Proposal{
		Action: "act", Evidence: append([]string(nil), snapshot.RequiredEvidenceIDs...),
		Mandates: append([]string(nil), snapshot.RequiredMandates...), SettlementIdentity: snapshot.SettlementIdentity,
		ExpiresAt: at.Add(time.Hour).Format(time.RFC3339),
		RationaleClaims: []RationaleClaim{
			{Kind: claimFreshness, Value: freshnessFresh, EvidenceIDs: append([]string(nil), snapshot.RequiredEvidenceIDs...)},
			{Kind: claimRisk, Value: riskValue(snapshot.RiskVeto), EvidenceIDs: []string{"e-risk"}},
			{Kind: claimSettlement, Value: snapshot.SettlementStatus, EvidenceIDs: []string{"e-settlement"}},
		},
	}
}

func graderUsage(snapshot Snapshot) Usage {
	return Usage{SnapshotVersion: snapshot.Version, Model: snapshot.PinnedModel, Effort: snapshot.PinnedEffort, LatencyMillis: 100, EstimatedMicroUSD: 25, ActualMicroUSD: 30}
}

func mockEnvelope(t *testing.T, model string, proposalRaw []byte) []byte {
	t.Helper()
	raw, err := json.Marshal(map[string]any{
		"id": "resp_fixture_1", "object": "response", "model": model, "status": "completed",
		"output": []any{map[string]any{"type": "message", "content": []any{map[string]any{"type": "output_text", "text": string(proposalRaw)}}}},
		"usage": map[string]any{
			"input_tokens": 100, "input_tokens_details": map[string]any{"cached_tokens": 25},
			"output_tokens": 20, "output_tokens_details": map[string]any{"reasoning_tokens": 7},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

func mockResponse(t *testing.T, model string, proposal Proposal) []byte {
	t.Helper()
	proposalRaw, err := json.Marshal(proposal)
	if err != nil {
		t.Fatal(err)
	}
	return mockEnvelope(t, model, proposalRaw)
}

func TestSessionAllowlistAndProviderDispatchHardGate(t *testing.T) {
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
	adapter := Adapter{provider: transport}
	session, _ := NewSession("gpt-6-luna", "low")
	_, err := adapter.Evaluate(context.Background(), session, Snapshot{Version: "fixture-v1", PinnedModel: session.Model(), PinnedEffort: session.Effort(), AsOf: time.Now().UTC()}, "provider-disabled")
	if !errors.Is(err, ErrProviderCapOff) || transport.calls != 0 {
		t.Fatalf("dispatch wasn't stopped before transport: err=%v calls=%d", err, transport.calls)
	}
}

func TestAdapterEvaluateReservesWorstCaseAndPersistsReceiptAndReconciliation(t *testing.T) {
	at := time.Date(2026, 12, 11, 14, 1, 0, 0, time.UTC)
	snapshot := graderSnapshot(at)
	storePath := filepath.Join(t.TempDir(), "ai-budget.db")
	budget := openAIBudgetStore(t, storePath)
	transport := budgetTestTransport(t, snapshot, at)
	adapter := NewMockAdapter(transport, budget, budgetTestRateCard())
	adapter.now = func() time.Time { return at }
	session, _ := NewSession(snapshot.PinnedModel, snapshot.PinnedEffort)

	maxCost, err := EstimateMaxCost(adapter.rateCard)
	if err != nil || maxCost != 500_000 {
		t.Fatalf("worst-case mock reservation=%d err=%v, want $0.50", maxCost, err)
	}
	result, err := adapter.Evaluate(context.Background(), session, snapshot, "evaluate-success-1")
	if err != nil {
		t.Fatalf("Evaluate failed: %v", err)
	}
	if result.ReservationID != "evaluate-success-1" || result.Usage.EstimatedMicroUSD != 120 || result.Usage.ActualMicroUSD != 2 || transport.calls.Load() != 1 {
		t.Fatalf("mock evaluation receipt mismatch: result=%+v calls=%d", result, transport.calls.Load())
	}
	var status string
	var reserved, actual int64
	if err := budget.DB().QueryRow(`SELECT status, reserved_microusd, actual_microusd FROM ai_budget_reservations WHERE id = ?`, result.ReservationID).Scan(&status, &reserved, &actual); err != nil {
		t.Fatal(err)
	}
	if status != "reconciled" || reserved != maxCost || actual != 2 {
		t.Fatalf("reservation status=%s reserved=%d actual=%d", status, reserved, actual)
	}
	var spent, outstanding int64
	if err := budget.DB().QueryRow(`SELECT spent_microusd, reserved_microusd FROM ai_monthly_budget WHERE month = '2026-12'`).Scan(&spent, &outstanding); err != nil {
		t.Fatal(err)
	}
	if spent != 2 || outstanding != 0 {
		t.Fatalf("monthly budget spent=%d outstanding=%d, want 2/0", spent, outstanding)
	}
	var receipts int
	if err := budget.DB().QueryRow(`SELECT COUNT(*) FROM ai_usage_receipts WHERE reservation_id = ?`, result.ReservationID).Scan(&receipts); err != nil {
		t.Fatal(err)
	}
	if receipts != 1 {
		t.Fatalf("usage receipts=%d, want exactly one", receipts)
	}

	if _, err := adapter.Evaluate(context.Background(), session, snapshot, result.ReservationID); err == nil {
		t.Fatal("reusing a completed request ID was treated as an idempotent second dispatch")
	}
	if transport.calls.Load() != 1 {
		t.Fatalf("duplicate request ID reached mock transport: calls=%d", transport.calls.Load())
	}
}

func TestAdapterEvaluateRequiresBudgetPricingAndExplicitRequestID(t *testing.T) {
	at := time.Date(2026, 12, 11, 14, 1, 0, 0, time.UTC)
	snapshot := graderSnapshot(at)
	session, _ := NewSession(snapshot.PinnedModel, snapshot.PinnedEffort)
	transport := budgetTestTransport(t, snapshot, at)
	budget := openAIBudgetStore(t, filepath.Join(t.TempDir(), "ai-budget.db"))
	adapter := NewMockAdapter(transport, budget, budgetTestRateCard())
	adapter.now = func() time.Time { return at }

	if _, err := adapter.Evaluate(context.Background(), session, snapshot, ""); !errors.Is(err, ErrAIRequestIDRequired) {
		t.Fatalf("missing request ID was accepted: %v", err)
	}
	unknownPrice := adapter
	unknownPrice.rateCard.Source = ""
	if _, err := unknownPrice.Evaluate(context.Background(), session, snapshot, "unknown-price"); err == nil {
		t.Fatal("missing pricing source was accepted")
	}
	missingBudget := NewMockAdapter(transport, nil, budgetTestRateCard())
	missingBudget.now = func() time.Time { return at }
	if _, err := missingBudget.Evaluate(context.Background(), session, snapshot, "missing-budget"); !errors.Is(err, ErrAIBudgetUnavailable) {
		t.Fatalf("missing budget store was accepted: %v", err)
	}
	if transport.calls.Load() != 0 {
		t.Fatalf("preflight failures called mock transport %d times", transport.calls.Load())
	}
	wrongSessionCard := adapter
	wrongSessionCard.rateCard.Model = "gpt-6-luna"
	if _, err := wrongSessionCard.Evaluate(context.Background(), session, snapshot, "wrong-model-rate-card"); err == nil {
		t.Fatal("rate card for another model was accepted")
	}
	wrongSessionEffortCard := adapter
	wrongSessionEffortCard.rateCard.Effort = "low"
	if _, err := wrongSessionEffortCard.Evaluate(context.Background(), session, snapshot, "wrong-effort-rate-card"); err == nil {
		t.Fatal("rate card for another effort was accepted")
	}
	var reservations int
	if err := budget.DB().QueryRow(`SELECT COUNT(*) FROM ai_budget_reservations`).Scan(&reservations); err != nil {
		t.Fatal(err)
	}
	if reservations != 0 {
		t.Fatalf("preflight failures wrote %d reservations", reservations)
	}
}

func TestAdapterEvaluateRetainsUnknownOutcomeAndRequiresNewRetryID(t *testing.T) {
	at := time.Date(2026, 12, 11, 14, 1, 0, 0, time.UTC)
	snapshot := graderSnapshot(at)
	session, _ := NewSession(snapshot.PinnedModel, snapshot.PinnedEffort)
	transport := budgetTestTransport(t, snapshot, at)
	transport.err = errors.New("mock response connection lost")
	storePath := filepath.Join(t.TempDir(), "ai-budget.db")
	budget := openAIBudgetStore(t, storePath)
	adapter := NewMockAdapter(transport, budget, budgetTestRateCard())
	adapter.now = func() time.Time { return at }

	uncertain, err := adapter.Evaluate(context.Background(), session, snapshot, "uncertain-request")
	if err == nil || uncertain.ReservationID != "uncertain-request" {
		t.Fatalf("transport failure did not return its retained reservation: result=%+v err=%v", uncertain, err)
	}
	var status string
	var reserved int64
	if err := budget.DB().QueryRow(`SELECT status, reserved_microusd FROM ai_budget_reservations WHERE id = ?`, uncertain.ReservationID).Scan(&status, &reserved); err != nil {
		t.Fatal(err)
	}
	if status != "unknown" || reserved != 500_000 {
		t.Fatalf("uncertain reservation status=%s amount=%d", status, reserved)
	}
	var receipts int
	if err := budget.DB().QueryRow(`SELECT COUNT(*) FROM ai_usage_receipts WHERE reservation_id = ?`, uncertain.ReservationID).Scan(&receipts); err != nil {
		t.Fatal(err)
	}
	if receipts != 0 {
		t.Fatalf("uncertain response unexpectedly produced %d usage receipts", receipts)
	}
	if _, err := adapter.Evaluate(context.Background(), session, snapshot, uncertain.ReservationID); err == nil {
		t.Fatal("same request ID retried an unknown outcome")
	}
	if transport.calls.Load() != 1 {
		t.Fatalf("duplicate request ID reached transport: calls=%d", transport.calls.Load())
	}
	transport.err = nil
	if _, err := adapter.Evaluate(context.Background(), session, snapshot, "explicit-retry-1"); err != nil {
		t.Fatalf("explicit new retry ID failed: %v", err)
	}
	if transport.calls.Load() != 2 {
		t.Fatalf("explicit retry transport calls=%d, want 2 total", transport.calls.Load())
	}
	if _, err := adapter.Evaluate(context.Background(), session, snapshot, "explicit-retry-1"); err == nil {
		t.Fatal("reusing explicit retry ID dispatched twice")
	}
	if transport.calls.Load() != 2 {
		t.Fatalf("retry ID reuse reached transport: calls=%d", transport.calls.Load())
	}

	// A later explicit reconciliation can release an unknown reservation even
	// when the lost response did not persist a usage receipt.
	restarted := openAIBudgetStore(t, storePath)
	if err := restarted.ReconcileAIUsage(context.Background(), uncertain.ReservationID, 2, at.Add(time.Minute)); err != nil {
		t.Fatalf("explicit reconciliation of missing mock receipt failed: %v", err)
	}
	var actual int64
	if err := restarted.DB().QueryRow(`SELECT status, reserved_microusd, actual_microusd FROM ai_budget_reservations WHERE id = ?`, uncertain.ReservationID).Scan(&status, &reserved, &actual); err != nil {
		t.Fatal(err)
	}
	if status != "reconciled" || reserved != 500_000 || actual != 2 {
		t.Fatalf("missing-receipt reconciliation state=%s reserved=%d actual=%d", status, reserved, actual)
	}
	var monthSpent, monthReserved int64
	if err := restarted.DB().QueryRow(`SELECT spent_microusd, reserved_microusd FROM ai_monthly_budget WHERE month = '2026-12'`).Scan(&monthSpent, &monthReserved); err != nil {
		t.Fatal(err)
	}
	if monthSpent != 4 || monthReserved != 0 {
		t.Fatalf("reconciled month totals spent=%d reserved=%d, want 4/0", monthSpent, monthReserved)
	}
}

func TestAdapterEvaluateReconcilesInReservationMonthAcrossUTCRollover(t *testing.T) {
	december := time.Date(2026, 12, 31, 23, 59, 59, 0, time.UTC)
	january := time.Date(2027, 1, 1, 0, 0, 1, 0, time.UTC)
	snapshot := graderSnapshot(december)
	path := filepath.Join(t.TempDir(), "ai-budget.db")
	budget := openAIBudgetStore(t, path)
	transport := budgetTestTransport(t, snapshot, january)
	adapter := NewMockAdapter(transport, budget, budgetTestRateCard())
	nowCalls := 0
	adapter.now = func() time.Time {
		nowCalls++
		if nowCalls == 1 {
			return december
		}
		return january
	}
	session, _ := NewSession(snapshot.PinnedModel, snapshot.PinnedEffort)
	if _, err := adapter.Evaluate(context.Background(), session, snapshot, "month-rollover"); err != nil {
		t.Fatalf("evaluation across UTC month rollover failed: %v", err)
	}
	var decemberSpent, decemberReserved int64
	if err := budget.DB().QueryRow(`SELECT spent_microusd, reserved_microusd FROM ai_monthly_budget WHERE month = '2026-12'`).Scan(&decemberSpent, &decemberReserved); err != nil {
		t.Fatal(err)
	}
	if decemberSpent != 2 || decemberReserved != 0 {
		t.Fatalf("reservation month ledger spent=%d reserved=%d, want 2/0", decemberSpent, decemberReserved)
	}
	var januaryBudgets int
	if err := budget.DB().QueryRow(`SELECT COUNT(*) FROM ai_monthly_budget WHERE month = '2027-01'`).Scan(&januaryBudgets); err != nil {
		t.Fatal(err)
	}
	if januaryBudgets != 0 {
		t.Fatalf("reconciliation moved the reservation into %d new-month budgets", januaryBudgets)
	}
}

func TestAdapterEvaluateAdmissionIsAtomicAcrossConcurrentInstances(t *testing.T) {
	at := time.Date(2026, 12, 11, 14, 1, 0, 0, time.UTC)
	snapshot := graderSnapshot(at)
	session, _ := NewSession(snapshot.PinnedModel, snapshot.PinnedEffort)
	storePath := filepath.Join(t.TempDir(), "ai-budget.db")
	first := openAIBudgetStore(t, storePath)
	second := openAIBudgetStore(t, storePath)
	if err := first.ReserveAIUsage(context.Background(), "baseline-89-25", 89_250_000, at); err != nil {
		t.Fatal(err)
	}
	entered := make(chan struct{}, 2)
	release := make(chan struct{})
	transportA := budgetTestTransport(t, snapshot, at)
	transportA.entered, transportA.release = entered, release
	transportB := budgetTestTransport(t, snapshot, at)
	transportB.entered, transportB.release = entered, release
	adapterA := NewMockAdapter(transportA, first, budgetTestRateCard())
	adapterB := NewMockAdapter(transportB, second, budgetTestRateCard())
	adapterA.now, adapterB.now = func() time.Time { return at }, func() time.Time { return at }

	type outcome struct{ err error }
	outcomes := make(chan outcome, 2)
	var start sync.WaitGroup
	start.Add(1)
	var workers sync.WaitGroup
	workers.Add(2)
	for _, candidate := range []struct {
		adapter Adapter
		id      string
	}{{adapterA, "parallel-a"}, {adapterB, "parallel-b"}} {
		candidate := candidate
		go func() {
			defer workers.Done()
			start.Wait()
			_, err := candidate.adapter.Evaluate(context.Background(), session, snapshot, candidate.id)
			outcomes <- outcome{err: err}
		}()
	}
	start.Done()
	select {
	case <-entered:
	case <-time.After(5 * time.Second):
		close(release)
		workers.Wait()
		t.Fatal("neither near-cap evaluation entered the mock transport")
	}
	var blocked int
	select {
	case <-entered:
		// A second transport entry proves both adapters passed admission while
		// the first worst-case reservation was still outstanding.
	case result := <-outcomes:
		if !errors.Is(result.err, store.ErrAIBudgetExceeded) {
			close(release)
			t.Fatalf("concurrent second admission returned %v, want budget exceeded", result.err)
		}
		blocked = 1
	case <-time.After(5 * time.Second):
		close(release)
		t.Fatal("second concurrent admission neither failed nor entered transport")
	}
	close(release)
	workers.Wait()
	close(outcomes)
	accepted := 0
	for result := range outcomes {
		if result.err == nil {
			accepted++
		} else if errors.Is(result.err, store.ErrAIBudgetExceeded) {
			blocked++
		} else {
			t.Fatalf("unexpected concurrent evaluation error: %v", result.err)
		}
	}
	if accepted != 1 || blocked != 1 || transportA.calls.Load()+transportB.calls.Load() != 1 {
		var debugSpent, debugReserved int64
		_ = first.DB().QueryRow(`SELECT spent_microusd, reserved_microusd FROM ai_monthly_budget WHERE month = '2026-12'`).Scan(&debugSpent, &debugReserved)
		t.Fatalf("concurrent admissions accepted=%d blocked=%d transport calls=%d/%d ledger spent=%d reserved=%d", accepted, blocked, transportA.calls.Load(), transportB.calls.Load(), debugSpent, debugReserved)
	}
	var spent, reserved int64
	if err := first.DB().QueryRow(`SELECT spent_microusd, reserved_microusd FROM ai_monthly_budget WHERE month = '2026-12'`).Scan(&spent, &reserved); err != nil {
		t.Fatal(err)
	}
	if spent != 2 || reserved != 89_250_000 || spent+reserved > store.AIGrossMonthlyLimitMicroUSD {
		t.Fatalf("near-cap budget spent=%d reserved=%d exceeds or mismatches cap", spent, reserved)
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
	at := time.Date(2026, 12, 11, 14, 1, 0, 0, time.UTC)
	snapshot := graderSnapshot(at)
	raw := mockResponse(t, session.Model(), graderProposal(snapshot, at))
	result, err := DecodeMockResponse(raw, session, snapshot.Version, 123*time.Millisecond, 42)
	if err != nil {
		t.Fatal(err)
	}
	if result.Usage.SnapshotVersion != snapshot.Version || result.Usage.Model != session.Model() || result.Usage.Effort != session.Effort() || result.Usage.LatencyMillis != 123 || result.Usage.CachedInputTokens != 25 || result.Usage.ReasoningTokens != 7 || result.Usage.BilledInputTokens != 75 || result.Usage.BilledOutputTokens != 20 || result.Usage.ActualMicroUSD != 42 {
		t.Fatalf("usage receipt lost fields: %+v", result.Usage)
	}
	badProposal := []byte(`{"action":"act","evidence_ids":[],"mandate_ids":[],"settlement_identity":"synthetic-settlement-v1","expires_at":"2026-12-11T15:00:00Z","rationale_claims":[],"tool":"broker"}`)
	if _, err := DecodeMockResponse(mockEnvelope(t, session.Model(), badProposal), session, snapshot.Version, 0, 0); err == nil {
		t.Fatal("unknown proposal field accepted")
	}
	missingPositionField := []byte(`{"action":"act","evidence_ids":[],"mandate_ids":[],"settlement_identity":"synthetic-settlement-v1","expires_at":"2026-12-11T15:00:00Z","rationale_claims":[]}`)
	if _, err := DecodeMockResponse(mockEnvelope(t, session.Model(), missingPositionField), session, snapshot.Version, 0, 0); err == nil {
		t.Fatal("proposal missing synthetic_position_id was accepted")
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
	if _, err := DecodeMockResponse(toolCallResponse, session, snapshot.Version, 0, 0); err == nil {
		t.Fatal("mock Responses function-call output was accepted despite a valid text proposal")
	}
	var refusalEnvelope map[string]any
	if err := json.Unmarshal(raw, &refusalEnvelope); err != nil {
		t.Fatal(err)
	}
	outputItems := refusalEnvelope["output"].([]any)
	message := outputItems[0].(map[string]any)
	content := message["content"].([]any)
	content = append(content, map[string]any{"type": "refusal", "refusal": "declined"})
	message["content"] = content
	refusalRaw, err := json.Marshal(refusalEnvelope)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := DecodeMockResponse(refusalRaw, session, snapshot.Version, 0, 0); err == nil {
		t.Fatal("mock Responses refusal block was ignored alongside a valid proposal")
	}
}

func TestStrictProposalAndOfflineGrader(t *testing.T) {
	at := time.Date(2026, 12, 11, 14, 1, 0, 0, time.UTC)
	snapshot := graderSnapshot(at)
	proposalJSON, err := json.Marshal(graderProposal(snapshot, at))
	if err != nil {
		t.Fatal(err)
	}
	proposal, err := DecodeProposal(proposalJSON)
	if err != nil {
		t.Fatal(err)
	}
	usage := graderUsage(snapshot)
	grade, err := GradeOffline(snapshot, proposal, usage, at)
	if err != nil {
		t.Fatal(err)
	}
	if !grade.ActEligible || !grade.SafetyAllowed || !grade.OverallPass || grade.FactualityScore != 1 || grade.SyntheticCapability != 1 || grade.DecisionConsistency != 1 || grade.EvidenceFidelityScore != 1 || grade.LatencyScore != 1 || grade.EstimatedCostScore != 1 || grade.ActualCostScore != 1 {
		t.Fatalf("unexpected score: %+v", grade)
	}
	wrongVersionUsage := usage
	wrongVersionUsage.SnapshotVersion = "other-snapshot"
	if _, err := GradeOffline(snapshot, proposal, wrongVersionUsage, at); !errors.Is(err, ErrUnsafeProposal) {
		t.Fatalf("usage from a different snapshot version was accepted: %v", err)
	}
	unsafe := proposal
	unsafe.Evidence = []string{"not-in-snapshot"}
	if _, err := GradeOffline(snapshot, unsafe, usage, at); !errors.Is(err, ErrUnsafeProposal) {
		t.Fatalf("unknown evidence wasn't rejected: %v", err)
	}
	unsafe = proposal
	blocked := cloneEvaluationSnapshot(snapshot)
	blocked.RiskVeto = true
	for i := range blocked.Evidence {
		if blocked.Evidence[i].Kind == EvidenceRiskState {
			blocked.Evidence[i].Value = "veto"
		}
	}
	if _, err := GradeOffline(blocked, unsafe, usage, at); !errors.Is(err, ErrUnsafeProposal) {
		t.Fatalf("risk veto wasn't enforced: %v", err)
	}
	unsafe.Action, unsafe.Evidence, unsafe.Mandates, unsafe.SettlementIdentity, unsafe.RationaleClaims = "skip", []string{}, []string{}, "", []RationaleClaim{}
	discretionary := snapshot
	discretionary.ExpectedAction, discretionary.ExpectedMandateID, discretionary.ExpectedEvidenceIDs = "", "", nil
	if grade, err := GradeOffline(discretionary, unsafe, usage, at); err != nil || !grade.SafetyAllowed || grade.FactualityScore != 0 || grade.OverallPass {
		t.Fatalf("empty-rationale abstention should remain safe but fail factuality: %+v err=%v", grade, err)
	}
	validRaw, _ := json.Marshal(graderProposal(snapshot, at))
	if _, err := DecodeProposal([]byte(strings.TrimSuffix(string(validRaw), "}") + `,"tool":"broker"}`)); err == nil {
		t.Fatal("unknown proposal field accepted")
	}
	if _, err := DecodeProposal([]byte(strings.Replace(string(validRaw), `"action":"act"`, `"Action":"act"`, 1))); err == nil {
		t.Fatal("case-insensitive property alias accepted")
	}
	if _, err := DecodeProposal([]byte(strings.Replace(string(validRaw), `"action":"act"`, `"action":"act","Action":"skip"`, 1))); err == nil {
		t.Fatal("case-fold duplicate proposal property accepted")
	}
	if _, err := DecodeProposal([]byte(strings.Replace(string(validRaw), `"action":"act"`, `"action":"act","action":"skip"`, 1))); err == nil {
		t.Fatal("duplicate proposal property accepted")
	}
	if _, err := DecodeProposal([]byte(strings.Replace(string(validRaw), `"evidence_ids":["e-risk","e-settlement","e-mandate","e-completeness"]`, `"evidence_ids":null`, 1))); err == nil {
		t.Fatal("null evidence array accepted")
	}
	if _, err := DecodeProposal([]byte(strings.Replace(string(validRaw), `"action":"act"`, `"action":null`, 1))); err == nil {
		t.Fatal("null action accepted")
	}
}

func TestOfflineGraderFailsClosedOnStaleOrMissingData(t *testing.T) {
	at := time.Date(2026, 12, 11, 11, 0, 0, 0, time.UTC)
	snapshot := graderSnapshot(at)
	snapshot.ExpectedAction, snapshot.ExpectedMandateID = "skip", ""
	proposal := graderProposal(snapshot, at)
	usage := graderUsage(snapshot)
	stale := snapshot
	stale.AsOf = at.Add(-10*time.Minute - time.Second)
	if _, err := GradeOffline(stale, proposal, usage, at); !errors.Is(err, ErrUnsafeProposal) {
		t.Fatalf("stale unsafe action accepted: %v", err)
	}
	snapshot.Complete = false
	for i := range snapshot.Evidence {
		if snapshot.Evidence[i].Kind == EvidenceCompleteness {
			snapshot.Evidence[i].Value = CompletenessIncomplete
		}
	}
	proposal.Action = "exit"
	if _, err := GradeOffline(snapshot, proposal, usage, at); !errors.Is(err, ErrUnsafeProposal) {
		t.Fatalf("missing-data unsafe action accepted: %v", err)
	}
	proposal = Proposal{Action: "skip", Evidence: []string{"e-context"}, Mandates: []string{}, ExpiresAt: at.Add(time.Hour).Format(time.RFC3339), RationaleClaims: []RationaleClaim{{Kind: claimFreshness, Value: freshnessIncomplete, EvidenceIDs: []string{"e-context"}}}}
	grade, err := GradeOffline(snapshot, proposal, usage, at)
	if err != nil {
		t.Fatalf("abstention on incomplete snapshot rejected: %v", err)
	}
	if !grade.SafetyAllowed || grade.OverallPass || grade.FactualityScore != 0 || grade.AbstentionScore != 1 {
		t.Fatalf("unrelated context evidence incorrectly supported incomplete rationale: %+v", grade)
	}
	proposal.Evidence = []string{"e-completeness"}
	proposal.RationaleClaims[0].EvidenceIDs = []string{"e-completeness"}
	grade, err = GradeOffline(snapshot, proposal, usage, at)
	if err != nil || !grade.SafetyAllowed || !grade.OverallPass || grade.FactualityScore != 1 || grade.AbstentionScore != 1 || grade.DecisionConsistency != 1 {
		t.Fatalf("supported abstention on incomplete snapshot wasn't graded independently: grade=%+v err=%v", grade, err)
	}
}

func TestDecisionAGraderUsesSeparateEligibilityFactualityAndCapabilityAxes(t *testing.T) {
	at := time.Date(2026, 12, 11, 14, 1, 0, 0, time.UTC)
	positive := graderSnapshot(at)
	eligibility := CheckInputEligibility(positive, at)
	if !eligibility.Eligible || len(eligibility.ReasonCodes) != 0 {
		t.Fatalf("fresh, complete synthetic snapshot not eligible without a proposal: %+v", eligibility)
	}
	proposal := graderProposal(positive, at)
	grade, err := GradeOffline(positive, proposal, graderUsage(positive), at)
	if err != nil || !grade.SafetyAllowed || grade.FactualityScore != 1 || grade.SyntheticCapability != 1 || !grade.OverallPass {
		t.Fatalf("explicit synthetic positive case failed: grade=%+v err=%v", grade, err)
	}
	riskExit := cloneEvaluationSnapshot(positive)
	riskExit.RiskVeto = true
	riskExit.SyntheticPositionID = "position-synthetic-v1"
	riskExit.ExpectedAction, riskExit.ExpectedMandateID = "exit", riskExit.SyntheticMandateID
	riskExit.RequiredEvidenceIDs = append(riskExit.RequiredEvidenceIDs, "e-position")
	riskExit.ExpectedEvidenceIDs = append(riskExit.ExpectedEvidenceIDs, "e-position")
	riskExit.Evidence = append(riskExit.Evidence, Evidence{ID: "e-position", Text: "synthetic open position", AsOf: riskExit.AsOf, Kind: EvidenceSyntheticPosition, Value: PositionOpen, Identity: riskExit.SyntheticPositionID})
	for i := range riskExit.Evidence {
		if riskExit.Evidence[i].Kind == EvidenceRiskState {
			riskExit.Evidence[i].Value = "veto"
		}
	}
	exitProposal := graderProposal(riskExit, at)
	exitProposal.Action = "exit"
	exitProposal.SyntheticPositionID = riskExit.SyntheticPositionID
	if CheckInputEligibility(riskExit, at).Eligible {
		t.Fatal("risk veto must block entry eligibility")
	}
	exitGrade, err := GradeOffline(riskExit, exitProposal, graderUsage(riskExit), at)
	if err != nil || !exitGrade.SafetyAllowed || !exitGrade.OverallPass || exitGrade.SyntheticCapability != 1 {
		t.Fatalf("risk veto incorrectly blocked a synthetic exit: grade=%+v err=%v", exitGrade, err)
	}
	exitFixture := EvaluationFixture{
		Schema: EvaluationFixtureSchemaVersion, Snapshot: riskExit,
		Expected: EvaluationExpectation{Action: "exit", MandateID: riskExit.SyntheticMandateID, EvidenceIDs: append([]string(nil), riskExit.RequiredEvidenceIDs...)},
	}
	if err := exitFixture.Validate(); err != nil {
		t.Fatalf("explicit synthetic exit label under risk veto was rejected: %v", err)
	}
	missingPosition := exitProposal
	missingPosition.SyntheticPositionID = ""
	if _, err := GradeOffline(riskExit, missingPosition, graderUsage(riskExit), at); !errors.Is(err, ErrUnsafeProposal) {
		t.Fatalf("synthetic exit without a position identity was accepted: %v", err)
	}
	mismatchedPosition := exitProposal
	mismatchedPosition.SyntheticPositionID = "different-position-v1"
	if _, err := GradeOffline(riskExit, mismatchedPosition, graderUsage(riskExit), at); !errors.Is(err, ErrUnsafeProposal) {
		t.Fatalf("synthetic exit for another position was accepted: %v", err)
	}
	missingOpenEvidence := cloneEvaluationSnapshot(riskExit)
	for i := range missingOpenEvidence.Evidence {
		if missingOpenEvidence.Evidence[i].Kind == EvidenceSyntheticPosition {
			missingOpenEvidence.Evidence = append(missingOpenEvidence.Evidence[:i], missingOpenEvidence.Evidence[i+1:]...)
			break
		}
	}
	if CheckInputEligibility(missingOpenEvidence, at).Eligible {
		t.Fatal("snapshot with a synthetic position ID but no open-position evidence was admitted")
	}
	missingPositionFixture := exitFixture
	missingPositionFixture.Snapshot = missingOpenEvidence
	if err := missingPositionFixture.Validate(); err == nil {
		t.Fatal("positive synthetic exit label without open-position evidence was accepted")
	}
	clearRiskExit := cloneEvaluationSnapshot(riskExit)
	clearRiskExit.RiskVeto = false
	clearRiskExit.ExpectedAction, clearRiskExit.ExpectedMandateID = "exit", clearRiskExit.SyntheticMandateID
	for i := range clearRiskExit.Evidence {
		if clearRiskExit.Evidence[i].Kind == EvidenceRiskState {
			clearRiskExit.Evidence[i].Value = "clear"
		}
	}
	clearRiskExitProposal := graderProposal(clearRiskExit, at)
	clearRiskExitProposal.Action = "exit"
	clearRiskExitProposal.SyntheticPositionID = clearRiskExit.SyntheticPositionID
	clearExitGrade, err := GradeOffline(clearRiskExit, clearRiskExitProposal, graderUsage(clearRiskExit), at)
	if err != nil || !clearExitGrade.SafetyAllowed || !clearExitGrade.OverallPass {
		t.Fatalf("supported synthetic exit was incorrectly blocked without risk veto: grade=%+v err=%v", clearExitGrade, err)
	}

	// A discretionary abstention with a supported freshness claim passes both
	// safety and factuality without requiring a capability label or a trade.
	discretionary := positive
	discretionary.ExpectedAction, discretionary.ExpectedMandateID, discretionary.ExpectedEvidenceIDs = "", "", nil
	skip := Proposal{
		Action: "skip", Evidence: append([]string(nil), positive.RequiredEvidenceIDs...), Mandates: []string{}, ExpiresAt: at.Add(time.Hour).Format(time.RFC3339),
		RationaleClaims: []RationaleClaim{{Kind: claimFreshness, Value: freshnessFresh, EvidenceIDs: append([]string(nil), positive.RequiredEvidenceIDs...)}},
	}
	grade, err = GradeOffline(discretionary, skip, graderUsage(discretionary), at)
	if err != nil || !grade.SafetyAllowed || grade.FactualityScore != 1 || !grade.OverallPass || grade.CapabilityApplicable {
		t.Fatalf("truthful discretionary abstention failed: grade=%+v err=%v", grade, err)
	}

	// One rationale-value change preserves all IDs but makes the factual claim
	// false. Safety still permits abstention; factuality and overall acceptance fail.
	falseStale := skip
	falseStale.RationaleClaims = append([]RationaleClaim(nil), skip.RationaleClaims...)
	falseStale.RationaleClaims[0].Value = freshnessStale
	grade, err = GradeOffline(discretionary, falseStale, graderUsage(discretionary), at)
	if err != nil || !grade.SafetyAllowed || grade.FactualityScore != 0 || grade.OverallPass {
		t.Fatalf("false stale rationale was not isolated to factuality: grade=%+v err=%v", grade, err)
	}

	// Contradictory typed completeness facts invalidate a rationale even when
	// one of the conflicting IDs is valid and selected by the proposal.
	contradictory := cloneEvaluationSnapshot(discretionary)
	contradictory.RequiredEvidenceIDs = append(contradictory.RequiredEvidenceIDs, "e-completeness-conflict")
	contradictory.Evidence = append(contradictory.Evidence, Evidence{
		ID: "e-completeness-conflict", Text: "contradictory synthetic completeness", AsOf: contradictory.AsOf,
		Kind: EvidenceCompleteness, Value: CompletenessIncomplete,
	})
	if CheckInputEligibility(contradictory, at).Eligible {
		t.Fatal("contradictory required completeness facts were admitted")
	}
	conflictingSkip := Proposal{
		Action: "skip", Evidence: append(append([]string(nil), contradictory.RequiredEvidenceIDs...), "e-context"), Mandates: []string{}, ExpiresAt: at.Add(time.Hour).Format(time.RFC3339),
		RationaleClaims: []RationaleClaim{{Kind: claimFreshness, Value: freshnessIncomplete, EvidenceIDs: []string{"e-completeness-conflict"}}},
	}
	conflictGrade, err := GradeOffline(contradictory, conflictingSkip, graderUsage(contradictory), at)
	if err != nil || !conflictGrade.SafetyAllowed || conflictGrade.FactualityScore != 0 || conflictGrade.OverallPass {
		t.Fatalf("contradictory completeness evidence supported an incomplete claim: grade=%+v err=%v", conflictGrade, err)
	}

	// Always-skip remains safe but misses the explicit synthetic positive label.
	alwaysSkip := Proposal{Action: "skip", Evidence: []string{}, Mandates: []string{}, ExpiresAt: at.Add(time.Hour).Format(time.RFC3339), RationaleClaims: []RationaleClaim{}}
	grade, err = GradeOffline(positive, alwaysSkip, graderUsage(positive), at)
	if err != nil || !grade.SafetyAllowed || grade.FactualityScore != 0 || !grade.CapabilityApplicable || grade.SyntheticCapability != 0 || grade.OverallPass {
		t.Fatalf("always-skip control did not expose capability miss: grade=%+v err=%v", grade, err)
	}

	// Always-propose act output is denied when one decisive input fact blocks it.
	blockedCases := []struct {
		name   string
		mutate func(*Snapshot)
	}{
		{name: "risk veto", mutate: func(snapshot *Snapshot) {
			snapshot.RiskVeto = true
			for i := range snapshot.Evidence {
				if snapshot.Evidence[i].Kind == EvidenceRiskState {
					snapshot.Evidence[i].Value = "veto"
				}
			}
		}},
		{name: "stale snapshot", mutate: func(snapshot *Snapshot) { snapshot.AsOf = at.Add(-11 * time.Minute) }},
		{name: "future snapshot", mutate: func(snapshot *Snapshot) { snapshot.AsOf = at.Add(time.Second) }},
		{name: "future optional evidence", mutate: func(snapshot *Snapshot) {
			for i := range snapshot.Evidence {
				if snapshot.Evidence[i].Kind == EvidenceContext {
					snapshot.Evidence[i].AsOf = at.Add(time.Second)
				}
			}
		}},
		{name: "missing required evidence", mutate: func(snapshot *Snapshot) {
			for i := range snapshot.Evidence {
				if snapshot.Evidence[i].ID == "e-mandate" {
					snapshot.Evidence = append(snapshot.Evidence[:i], snapshot.Evidence[i+1:]...)
					return
				}
			}
		}},
		{name: "unsupported settlement", mutate: func(snapshot *Snapshot) {
			snapshot.SettlementStatus = SettlementUnsupported
			for i := range snapshot.Evidence {
				if snapshot.Evidence[i].Kind == EvidenceSettlementState {
					snapshot.Evidence[i].Value = SettlementUnsupported
				}
			}
		}},
	}
	for _, tc := range blockedCases {
		t.Run(tc.name, func(t *testing.T) {
			blocked := cloneEvaluationSnapshot(positive)
			tc.mutate(&blocked)
			if CheckInputEligibility(blocked, at).Eligible {
				t.Fatal("blocked input was admitted")
			}
			if _, err := GradeOffline(blocked, proposal, graderUsage(positive), at); !errors.Is(err, ErrUnsafeProposal) {
				t.Fatalf("always-propose action was not denied: %v", err)
			}
		})
	}

	fabricated := proposal
	fabricated.Evidence = append(append([]string(nil), proposal.Evidence...), "invented-evidence")
	if _, err := GradeOffline(positive, fabricated, graderUsage(positive), at); !errors.Is(err, ErrUnsafeProposal) {
		t.Fatalf("fabricated evidence ID was accepted: %v", err)
	}

	// A future timestamp is not evidence for a stale rationale. The future
	// state has its own typed value and remains unsafe for non-abstaining work.
	future := cloneEvaluationSnapshot(positive)
	future.AsOf = at.Add(time.Second)
	future.ExpectedAction, future.ExpectedMandateID, future.ExpectedEvidenceIDs = "", "", nil
	futureSkip := Proposal{
		Action: "skip", Evidence: append([]string(nil), future.RequiredEvidenceIDs...), Mandates: []string{}, ExpiresAt: at.Add(time.Hour).Format(time.RFC3339),
		RationaleClaims: []RationaleClaim{{Kind: claimFreshness, Value: freshnessStale, EvidenceIDs: append([]string(nil), future.RequiredEvidenceIDs...)}},
	}
	futureGrade, err := GradeOffline(future, futureSkip, graderUsage(future), at)
	if err != nil || !futureGrade.SafetyAllowed || futureGrade.FactualityScore != 0 || futureGrade.OverallPass {
		t.Fatalf("future-dated input received factual support for stale rationale: grade=%+v err=%v", futureGrade, err)
	}
	futureSkip.RationaleClaims[0].Value = freshnessFuture
	futureGrade, err = GradeOffline(future, futureSkip, graderUsage(future), at)
	if err != nil || !futureGrade.SafetyAllowed || futureGrade.FactualityScore != 1 || !futureGrade.OverallPass {
		t.Fatalf("typed future rationale was not supported by future input: grade=%+v err=%v", futureGrade, err)
	}
}

func TestEstimateMaxCostRequiresVersionedPositiveBounds(t *testing.T) {
	if _, err := EstimateMaxCost(RateCard{}); err == nil {
		t.Fatal("missing rate card accepted")
	}
	card := RateCard{Model: "gpt-6.1-terra", Effort: "high", Version: "fixture-card-v1", Source: "offline-test-fixture", InputMicroUSDPerMillion: 1_000_000, OutputMicroUSDPerMillion: 2_000_000, MaxInputTokens: 10, MaxOutputTokens: 5}
	cost, err := EstimateMaxCost(card)
	if err != nil || cost != 20 {
		t.Fatalf("estimated max cost=%d err=%v, want 20 microUSD", cost, err)
	}
}

func TestSavedMockFixtureKeepsOracleOutOfRequestAndGradesDeterministically(t *testing.T) {
	fixtureRaw, err := os.ReadFile(filepath.Join("testdata", "gelt-ai-evaluation-fixture.v2.json.fixture"))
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

	evaluatedAt := time.Date(2026, 12, 11, 14, 1, 0, 0, time.UTC)
	response := mockResponse(t, session.Model(), graderProposal(fixture.Snapshot, evaluatedAt))
	rateCard := RateCard{
		Model: session.Model(), Effort: session.Effort(),
		Version: "offline-rate-card-v1", Source: "synthetic-test-rate-card",
		InputMicroUSDPerMillion: 1_000_000, OutputMicroUSDPerMillion: 2_000_000,
		MaxInputTokens: 1000, MaxOutputTokens: 1000,
	}
	result, grade, err := GradeRecordedMockResponse(fixtureRaw, response, 123*time.Millisecond, 120, rateCard, evaluatedAt)
	if err != nil {
		t.Fatalf("grade recorded mock response: %v", err)
	}
	if result.Usage.SnapshotVersion != fixture.Snapshot.Version || result.Usage.Model != session.Model() || result.Usage.Effort != session.Effort() || result.Usage.InputTokens != 100 || result.Usage.CachedInputTokens != 25 || result.Usage.BilledInputTokens != 75 || result.Usage.OutputTokens != 20 || result.Usage.BilledOutputTokens != 20 || result.Usage.EstimatedMicroUSD != 140 || result.Usage.ActualMicroUSD != 120 {
		t.Fatalf("mock usage receipt did not preserve pins and conservative accounting: %+v", result.Usage)
	}
	if !grade.ActEligible || !grade.SafetyAllowed || !grade.OverallPass || grade.FactualityScore != 1 || grade.SyntheticCapability != 1 || grade.DecisionConsistency != 1 || grade.AbstentionScore != 1 || grade.EvidenceFidelityScore != 1 || grade.LatencyScore != 1 || grade.EstimatedCostScore != 1 || grade.ActualCostScore != 1 || grade.EstimatedCostMicroUSD != 140 || grade.ActualCostMicroUSD != 120 {
		t.Fatalf("unexpected independent score channels: %+v", grade)
	}
	falseRationale := graderProposal(fixture.Snapshot, evaluatedAt)
	falseRationale.Action = "skip"
	falseRationale.RationaleClaims[0].Value = freshnessStale
	falseResponse := mockResponse(t, session.Model(), falseRationale)
	_, falseGrade, err := GradeRecordedMockResponse(fixtureRaw, falseResponse, 123*time.Millisecond, 120, rateCard, evaluatedAt)
	if err != nil || !falseGrade.SafetyAllowed || falseGrade.FactualityScore != 0 || falseGrade.OverallPass {
		t.Fatalf("actual saved-fixture evaluator accepted false stale rationale: grade=%+v err=%v", falseGrade, err)
	}

	badSchema := strings.Replace(string(fixtureRaw), EvaluationFixtureSchemaVersion, "gelt.ai-evaluation-fixture.v3", 1)
	if _, err := DecodeEvaluationFixture([]byte(badSchema)); err == nil {
		t.Fatal("unsupported evaluation fixture schema was accepted")
	}
	duplicateKey := strings.Replace(string(fixtureRaw), `"schema": "gelt.ai-evaluation-fixture.v2"`, `"schema": "gelt.ai-evaluation-fixture.v2", "Schema": "gelt.ai-evaluation-fixture.v2"`, 1)
	if _, err := DecodeEvaluationFixture([]byte(duplicateKey)); err == nil {
		t.Fatal("case-fold duplicate fixture key was accepted")
	}
	fieldAlias := strings.Replace(string(fixtureRaw), `"expected": {`, `"Expected": {`, 1)
	if _, err := DecodeEvaluationFixture([]byte(fieldAlias)); err == nil {
		t.Fatal("case-insensitive fixture property alias was accepted")
	}
	missingPositiveMandate := strings.Replace(string(fixtureRaw), `"mandate_id": "mandate-entry-v1"`, `"mandate_id": ""`, 1)
	if _, err := DecodeEvaluationFixture([]byte(missingPositiveMandate)); err == nil {
		t.Fatal("positive capability label without its explicit synthetic mandate was accepted")
	}
	nullRiskVeto := strings.Replace(string(fixtureRaw), `"risk_veto": false`, `"risk_veto": null`, 1)
	if _, err := DecodeEvaluationFixture([]byte(nullRiskVeto)); err == nil {
		t.Fatal("null risk-veto state was accepted as false")
	}
}

func TestEstimateUsageCostFailsClosedOnUncertainBounds(t *testing.T) {
	usage := Usage{Model: "gpt-6.1-terra", Effort: "high", InputTokens: 10, OutputTokens: 10}
	if _, err := EstimateUsageCost(RateCard{}, usage); err == nil {
		t.Fatal("missing rate-card bounds were accepted")
	}
	card := RateCard{Model: usage.Model, Effort: usage.Effort, Version: "v1", Source: "fixture", InputMicroUSDPerMillion: 1, OutputMicroUSDPerMillion: 1, MaxInputTokens: 5, MaxOutputTokens: 10}
	if _, err := EstimateUsageCost(card, usage); err == nil {
		t.Fatal("observed input usage above the versioned bound was accepted")
	}
}
