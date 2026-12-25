//go:build legacy_parked

package ai

import (
	"bufio"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

type countingTransport struct{ calls int }

func (c *countingTransport) RoundTrip(context.Context, []byte) ([]byte, time.Duration, int64, error) {
	c.calls++
	return nil, 0, 0, nil
}

func (*countingTransport) mockTransport() {}

type scriptedMockTransport struct {
	raw        []byte
	latency    time.Duration
	actual     int64
	err        error
	calls      atomic.Int32
	beforeCall func()
	entered    chan<- struct{}
	release    <-chan struct{}
}

func (s *scriptedMockTransport) RoundTrip(context.Context, []byte) ([]byte, time.Duration, int64, error) {
	s.calls.Add(1)
	if s.beforeCall != nil {
		s.beforeCall()
	}
	if s.entered != nil {
		s.entered <- struct{}{}
		<-s.release
	}
	return s.raw, s.latency, s.actual, s.err
}

func (*scriptedMockTransport) mockTransport() {}

const (
	b03ChildModeEnv = "GELT_TEST_AI_BUDGET_B03_CHILD"
	b03December     = "fixed-december-settlement"
	b03January      = "fixed-january-settlement"
)

const (
	unquantifiedChildModeEnv     = "GELT_TEST_AI_UNQUANTIFIED_CHILD"
	unquantifiedChildDirEnv      = "GELT_TEST_AI_UNQUANTIFIED_FIXTURE_DIR"
	unquantifiedChildIdentityEnv = "GELT_TEST_AI_UNQUANTIFIED_FIXTURE_ID"
	unquantifiedChildLatch       = "fixed-january-reservation-latch-check"
	unquantifiedChildFallback    = "fixed-january-global-pause-check"
	unquantifiedChildInterrupted = "fixed-january-pause-before-status-check"
	unquantifiedChildPriorMonth  = "fixed-january-prior-month-reserved-check"
)

type b03MockTransport struct {
	t        *testing.T
	scenario string
	raw      []byte
	calls    atomic.Int32
}

func (s *b03MockTransport) RoundTrip(context.Context, []byte) ([]byte, time.Duration, int64, error) {
	s.calls.Add(1)
	s.t.Logf("B03_MOCK_CALL:%s", s.scenario)
	return s.raw, 125 * time.Millisecond, 80, nil
}

func (*b03MockTransport) mockTransport() {}

type b03FixtureState int

const (
	b03FixtureEmpty b03FixtureState = iota
	b03FixtureDecemberSettled
	b03FixtureBothMonthsSettled
)

func openAIBudgetStore(t *testing.T, path string) *BudgetStore {
	t.Helper()
	db, err := NewBudgetStore("file:" + path)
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
		MaxInputTokens: 250_000, MaxOutputTokens: maxResponsesOutputTokens,
	}
}

func knownOverrunRateCard() RateCard {
	return RateCard{
		Model: "gpt-6.1-terra", Effort: "high", Version: "mock-overrun-rates-v1", Source: "fixed-offline-overrun-fixture",
		InputMicroUSDPerMillion: 118, OutputMicroUSDPerMillion: 1,
		MaxInputTokens: 1_000_000, MaxOutputTokens: 1,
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

func mockResponseWithTokenUsage(t *testing.T, model string, proposal Proposal, input, cached, output, reasoning int64) []byte {
	t.Helper()
	var envelope map[string]json.RawMessage
	if err := json.Unmarshal(mockResponse(t, model, proposal), &envelope); err != nil {
		t.Fatalf("decode mock response fixture: %v", err)
	}
	var usage map[string]json.RawMessage
	if err := json.Unmarshal(envelope["usage"], &usage); err != nil {
		t.Fatalf("decode mock usage fixture: %v", err)
	}
	var inputDetails, outputDetails map[string]json.RawMessage
	var err error
	if err := json.Unmarshal(usage["input_tokens_details"], &inputDetails); err != nil {
		t.Fatalf("decode mock input-token details: %v", err)
	}
	if err := json.Unmarshal(usage["output_tokens_details"], &outputDetails); err != nil {
		t.Fatalf("decode mock output-token details: %v", err)
	}
	marshalTokenCount := func(value int64) json.RawMessage {
		encoded, err := json.Marshal(value)
		if err != nil {
			t.Fatalf("encode mock token count: %v", err)
		}
		return encoded
	}
	usage["input_tokens"] = marshalTokenCount(input)
	usage["output_tokens"] = marshalTokenCount(output)
	inputDetails["cached_tokens"] = marshalTokenCount(cached)
	outputDetails["reasoning_tokens"] = marshalTokenCount(reasoning)
	usage["input_tokens_details"], err = json.Marshal(inputDetails)
	if err != nil {
		t.Fatalf("encode mock input-token details: %v", err)
	}
	usage["output_tokens_details"], err = json.Marshal(outputDetails)
	if err != nil {
		t.Fatalf("encode mock output-token details: %v", err)
	}
	envelope["usage"], err = json.Marshal(usage)
	if err != nil {
		t.Fatalf("encode mock usage: %v", err)
	}
	raw, err := json.Marshal(envelope)
	if err != nil {
		t.Fatalf("encode mock response usage fixture: %v", err)
	}
	return raw
}

func assertKnownOverrunLedger(t *testing.T, budget *BudgetStore, requestID string) {
	t.Helper()
	var status string
	var reserved, actual int64
	if err := budget.db.QueryRow(`SELECT status, reserved_microusd, COALESCE(actual_microusd, -1) FROM ai_budget_reservations WHERE id = ?`, requestID).Scan(&status, &reserved, &actual); err != nil {
		t.Errorf("read known-overrun reservation: %v", err)
		return
	}
	if status != "reconciled" || reserved != 119 || actual != 120 {
		t.Errorf("known-overrun reservation status/reserved/actual=%s/%d/%d, want reconciled/119/120", status, reserved, actual)
	}
	var spent, held int64
	if err := budget.db.QueryRow(`SELECT spent_microusd, reserved_microusd FROM ai_monthly_budget WHERE month = '2026-12'`).Scan(&spent, &held); err != nil {
		t.Errorf("read known-overrun monthly ledger: %v", err)
		return
	}
	if spent != 120 || held != 0 {
		t.Errorf("known-overrun monthly spent/held=%d/%d, want 120/0", spent, held)
	}
	var paused, receipts int
	if err := budget.db.QueryRow(`SELECT paused FROM ai_budget_admission_state WHERE singleton = 1`).Scan(&paused); err != nil {
		t.Errorf("read known-overrun admission pause: %v", err)
	} else if paused != 1 {
		t.Errorf("known-overrun admission pause=%d, want 1", paused)
	}
	if err := budget.db.QueryRow(`SELECT COUNT(*) FROM ai_usage_receipts WHERE reservation_id = ?`, requestID).Scan(&receipts); err != nil {
		t.Errorf("count known-overrun usage receipts: %v", err)
	} else if receipts != 0 {
		t.Errorf("known overrun produced %d detailed receipts without a valid cost estimate", receipts)
	}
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
	adapter := newMockAdapter(transport, budget, budgetTestRateCard())
	adapter.now = func() time.Time { return at }
	session, _ := NewSession(snapshot.PinnedModel, snapshot.PinnedEffort)

	maxCost, err := EstimateMaxCost(adapter.rateCard)
	if err != nil || maxCost != 254_096 {
		t.Fatalf("worst-case mock reservation=%d err=%v, want 254096 microUSD", maxCost, err)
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
	if err := budget.db.QueryRow(`SELECT status, reserved_microusd, actual_microusd FROM ai_budget_reservations WHERE id = ?`, result.ReservationID).Scan(&status, &reserved, &actual); err != nil {
		t.Fatal(err)
	}
	if status != "reconciled" || reserved != maxCost || actual != 2 {
		t.Fatalf("reservation status=%s reserved=%d actual=%d", status, reserved, actual)
	}
	var spent, outstanding int64
	if err := budget.db.QueryRow(`SELECT spent_microusd, reserved_microusd FROM ai_monthly_budget WHERE month = '2026-12'`).Scan(&spent, &outstanding); err != nil {
		t.Fatal(err)
	}
	if spent != 2 || outstanding != 0 {
		t.Fatalf("monthly budget spent=%d outstanding=%d, want 2/0", spent, outstanding)
	}
	var receipts int
	if err := budget.db.QueryRow(`SELECT COUNT(*) FROM ai_usage_receipts WHERE reservation_id = ?`, result.ReservationID).Scan(&receipts); err != nil {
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
	adapter := newMockAdapter(transport, budget, budgetTestRateCard())
	adapter.now = func() time.Time { return at }

	if _, err := adapter.Evaluate(context.Background(), session, snapshot, ""); !errors.Is(err, ErrAIRequestIDRequired) {
		t.Fatalf("missing request ID was accepted: %v", err)
	}
	unknownPrice := adapter
	unknownPrice.rateCard.Source = ""
	if _, err := unknownPrice.Evaluate(context.Background(), session, snapshot, "unknown-price"); err == nil {
		t.Fatal("missing pricing source was accepted")
	}
	missingBudget := newMockAdapter(transport, nil, budgetTestRateCard())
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
	if err := budget.db.QueryRow(`SELECT COUNT(*) FROM ai_budget_reservations`).Scan(&reservations); err != nil {
		t.Fatal(err)
	}
	if reservations != 0 {
		t.Fatalf("preflight failures wrote %d reservations", reservations)
	}
}

func TestAIBudgetSettledAcrossFreshProcessB03(t *testing.T) {
	fixtureDir := newKnownOverrunFixtureDir(t)
	path := filepath.Join(fixtureDir, knownOverrunChildDatabase)
	dsn, err := knownOverrunSQLiteDSN(path, "rwc")
	if err != nil {
		t.Fatalf("build fixed B03 parent fixture URI: %v", err)
	}
	store, err := NewBudgetStore(dsn)
	if err != nil {
		t.Fatalf("create fixed B03 SQLite fixture: %v", err)
	}
	if err := store.Close(); err != nil {
		t.Fatalf("close empty B03 fixture: %v", err)
	}
	identity := writeKnownOverrunFixtureIdentity(t, fixtureDir)
	verifyB03FixtureReadOnly(t, fixtureDir, identity, b03FixtureEmpty)

	decemberOutput := runAIBudgetB03Child(t, fixtureDir, identity, b03December)
	if strings.Count(decemberOutput, "fixed B03 child completed: "+b03December) != 1 {
		t.Fatalf("December child did not finish its fixed scenario:\n%s", decemberOutput)
	}
	verifyB03FixtureReadOnly(t, fixtureDir, identity, b03FixtureDecemberSettled)

	januaryOutput := runAIBudgetB03Child(t, fixtureDir, identity, b03January)
	if strings.Count(januaryOutput, "fixed B03 child completed: "+b03January) != 1 {
		t.Fatalf("January child did not finish its fixed scenario:\n%s", januaryOutput)
	}
	verifyB03FixtureReadOnly(t, fixtureDir, identity, b03FixtureBothMonthsSettled)
}

// This fixed helper test is invoked only by the parent B03 regression with one
// of two synthetic scenarios. It never accepts a command or scenario argument.
func TestAIBudgetSettledFreshProcessB03Child(t *testing.T) {
	scenario := os.Getenv(b03ChildModeEnv)
	if scenario == "" {
		return
	}
	if scenario != b03December && scenario != b03January {
		t.Fatalf("unsupported fixed B03 child scenario %q", scenario)
	}
	directory := os.Getenv(knownOverrunChildDir)
	identity := os.Getenv(knownOverrunChildIdentity)
	path, err := validateKnownOverrunChildFixture(directory, identity)
	if err != nil {
		t.Fatalf("validate fixed B03 temp fixture: %v", err)
	}
	verifyB03FixtureReadOnly(t, directory, identity, b03ExpectedBeforeChild(scenario))
	dsn, err := knownOverrunSQLiteDSN(path, "rw")
	if err != nil {
		t.Fatalf("build fixed B03 writable fixture URI: %v", err)
	}
	store, err := NewBudgetStore(dsn)
	if err != nil {
		t.Fatalf("open fixed B03 synthetic store: %v", err)
	}
	t.Cleanup(func() {
		if err := store.Close(); err != nil {
			t.Errorf("close fixed B03 synthetic store: %v", err)
		}
	})
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	at := time.Date(2026, 12, 31, 23, 59, 59, 0, time.UTC)
	requestID := "b03-december"
	if scenario == b03January {
		at = time.Date(2027, 1, 1, 0, 0, 1, 0, time.UTC)
		requestID = "b03-january"
	}
	snapshot := graderSnapshot(at)
	session, err := NewSession(snapshot.PinnedModel, snapshot.PinnedEffort)
	if err != nil {
		t.Fatalf("create fixed B03 mock session: %v", err)
	}
	rate := budgetTestRateCard()
	rate.MaxInputTokens, rate.MaxOutputTokens = 100, 20
	transport := &b03MockTransport{
		t: t, scenario: scenario,
		raw: mockResponseWithTokenUsage(t, snapshot.PinnedModel, graderProposal(snapshot, at), 60, 0, 20, 0),
	}
	adapter := newMockAdapter(transport, store, rate)
	adapter.now = func() time.Time { return at }
	result, err := adapter.Evaluate(ctx, session, snapshot, requestID)
	if err != nil || result.ReservationID != requestID || result.Proposal.Action != "act" || transport.calls.Load() != 1 {
		t.Fatalf("fixed B03 %s result=%+v error=%v mock calls=%d", scenario, result, err, transport.calls.Load())
	}
	if scenario == b03January {
		_, retryErr := adapter.Evaluate(ctx, session, snapshot, "b03-december")
		if retryErr == nil || transport.calls.Load() != 1 {
			t.Fatalf("reusing the settled December ID error=%v mock calls=%d, want denial without dispatch", retryErr, transport.calls.Load())
		}
	}
	if err := verifyB03SettledState(ctx, store.db, scenario == b03January); err != nil {
		t.Fatalf("fixed B03 %s ledger state: %v", scenario, err)
	}
	t.Logf("fixed B03 child completed: %s", scenario)
}

func runAIBudgetB03Child(t *testing.T, directory, identity, scenario string) string {
	t.Helper()
	if scenario != b03December && scenario != b03January {
		t.Fatalf("unsupported fixed B03 child scenario %q", scenario)
	}
	executable, err := os.Executable()
	if err != nil {
		t.Fatalf("resolve test binary for fixed B03 child: %v", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	// #nosec G204 -- executable is this test binary and the test selector is fixed.
	cmd := exec.CommandContext(ctx, executable, "-test.run=^TestAIBudgetSettledFreshProcessB03Child$", "-test.v")
	cmd.Env = []string{
		b03ChildModeEnv + "=" + scenario,
		knownOverrunChildDir + "=" + directory,
		knownOverrunChildIdentity + "=" + identity,
		"TMPDIR=" + os.TempDir(),
	}
	output, err := cmd.CombinedOutput()
	if ctx.Err() != nil {
		t.Fatalf("fixed B03 child exceeded its timeout:\n%s", output)
	}
	if err != nil {
		t.Fatalf("fixed B03 child %s failed: %v\n%s", scenario, err, output)
	}
	marker := "B03_MOCK_CALL:" + scenario
	if calls := strings.Count(string(output), marker); calls != 1 {
		t.Fatalf("fixed B03 child %s reported %d mock calls, want exactly one:\n%s", scenario, calls, output)
	}
	return string(output)
}

func b03ExpectedBeforeChild(scenario string) b03FixtureState {
	if scenario == b03December {
		return b03FixtureEmpty
	}
	return b03FixtureDecemberSettled
}

func openAIBudgetStoreWithSafeURI(t *testing.T, path, mode string) *BudgetStore {
	t.Helper()
	dsn, err := knownOverrunSQLiteDSN(path, mode)
	if err != nil {
		t.Fatalf("build synthetic AI budget SQLite URI: %v", err)
	}
	store, err := NewBudgetStore(dsn)
	if err != nil {
		t.Fatalf("open synthetic AI budget store: %v", err)
	}
	t.Cleanup(func() {
		if err := store.Close(); err != nil {
			t.Errorf("close synthetic AI budget store: %v", err)
		}
	})
	return store
}

func verifyB03FixtureReadOnly(t *testing.T, directory, identity string, state b03FixtureState) {
	t.Helper()
	path, err := validateKnownOverrunChildFixture(directory, identity)
	if err != nil {
		t.Fatalf("validate fixed B03 temp fixture: %v", err)
	}
	dsn, err := knownOverrunSQLiteDSN(path, "ro")
	if err != nil {
		t.Fatalf("build fixed B03 read-only fixture URI: %v", err)
	}
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		t.Fatalf("open fixed B03 fixture read-only: %v", err)
	}
	db.SetMaxOpenConns(1)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := db.PingContext(ctx); err != nil {
		_ = db.Close()
		t.Fatalf("read fixed B03 fixture: %v", err)
	}
	switch state {
	case b03FixtureEmpty:
		err = verifyB03EmptyState(ctx, db)
	case b03FixtureDecemberSettled:
		err = verifyB03SettledState(ctx, db, false)
	case b03FixtureBothMonthsSettled:
		err = verifyB03SettledState(ctx, db, true)
	default:
		err = errors.New("unsupported fixed B03 fixture state")
	}
	closeErr := db.Close()
	if err != nil {
		t.Fatalf("fixed B03 read-only preflight: %v", err)
	}
	if closeErr != nil {
		t.Fatalf("close fixed B03 read-only fixture: %v", closeErr)
	}
}

func verifyB03EmptyState(ctx context.Context, db *sql.DB) error {
	var months, reservations, receipts, latches, states int64
	var paused int
	if err := db.QueryRowContext(ctx, `SELECT
		(SELECT COUNT(*) FROM ai_monthly_budget),
		(SELECT COUNT(*) FROM ai_budget_reservations),
		(SELECT COUNT(*) FROM ai_usage_receipts),
		(SELECT COUNT(*) FROM ai_budget_overrun_latches),
		(SELECT COUNT(*) FROM ai_budget_admission_state),
		(SELECT paused FROM ai_budget_admission_state WHERE singleton = 1)`).Scan(&months, &reservations, &receipts, &latches, &states, &paused); err != nil {
		return fmt.Errorf("read empty B03 fixture: %w", err)
	}
	if months != 0 || reservations != 0 || receipts != 0 || latches != 0 || states != 1 || paused != 0 {
		return fmt.Errorf("unexpected empty B03 fixture months/reservations/receipts/latches/state/paused=%d/%d/%d/%d/%d/%d", months, reservations, receipts, latches, states, paused)
	}
	return nil
}

func verifyB03SettledState(ctx context.Context, db *sql.DB, includeJanuary bool) error {
	expectedMonths := []string{"2026-12"}
	if includeJanuary {
		expectedMonths = append(expectedMonths, "2027-01")
	}
	for _, month := range expectedMonths {
		var months, spent, reserved int64
		if err := db.QueryRowContext(ctx, `SELECT COUNT(*), COALESCE(SUM(spent_microusd), 0), COALESCE(SUM(reserved_microusd), 0) FROM ai_monthly_budget WHERE month = ?`, month).Scan(&months, &spent, &reserved); err != nil {
			return fmt.Errorf("read %s B03 budget: %w", month, err)
		}
		if months != 1 || spent != 80 || reserved != 0 {
			return fmt.Errorf("%s B03 spend/hold rows=%d spent=%d reserved=%d, want 1/80/0", month, months, spent, reserved)
		}
	}
	var reservations, receipts, latches, states int64
	var paused int
	if err := db.QueryRowContext(ctx, `SELECT
		(SELECT COUNT(*) FROM ai_budget_reservations),
		(SELECT COUNT(*) FROM ai_usage_receipts),
		(SELECT COUNT(*) FROM ai_budget_overrun_latches),
		(SELECT COUNT(*) FROM ai_budget_admission_state),
		(SELECT paused FROM ai_budget_admission_state WHERE singleton = 1)`).Scan(&reservations, &receipts, &latches, &states, &paused); err != nil {
		return fmt.Errorf("read B03 settlement counts: %w", err)
	}
	want := int64(1)
	if includeJanuary {
		want = 2
	}
	if reservations != want || receipts != want || latches != 0 || states != 1 || paused != 0 {
		return fmt.Errorf("B03 reservations/receipts/latches/state/paused=%d/%d/%d/%d/%d, want %d/%d/0/1/0", reservations, receipts, latches, states, paused, want, want)
	}
	var budgetRows int64
	if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM ai_monthly_budget`).Scan(&budgetRows); err != nil {
		return fmt.Errorf("read B03 budget row count: %w", err)
	}
	if budgetRows != want {
		return fmt.Errorf("B03 monthly budget rows=%d, want %d", budgetRows, want)
	}
	reservationsToCheck := []struct {
		id    string
		month string
	}{{id: "b03-december", month: "2026-12"}, {id: "b03-january", month: "2027-01"}}
	for index, reservation := range reservationsToCheck {
		if int64(index) >= want {
			break
		}
		var count int64
		if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM ai_budget_reservations WHERE id = ? AND month = ? AND reserved_microusd = 120 AND status = 'reconciled' AND actual_microusd = 80`, reservation.id, reservation.month).Scan(&count); err != nil {
			return fmt.Errorf("read B03 reservation %s: %w", reservation.id, err)
		}
		if count != 1 {
			return fmt.Errorf("B03 reservation %s row count=%d, want one settled row", reservation.id, count)
		}
		if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM ai_usage_receipts WHERE reservation_id = ?`, reservation.id).Scan(&count); err != nil {
			return fmt.Errorf("read B03 receipt %s: %w", reservation.id, err)
		}
		if count != 1 {
			return fmt.Errorf("B03 receipt %s row count=%d, want one", reservation.id, count)
		}
	}
	if includeJanuary {
		return nil
	}
	var januaryRows int64
	if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM ai_monthly_budget WHERE month = '2027-01'`).Scan(&januaryRows); err != nil {
		return fmt.Errorf("read B03 January absence: %w", err)
	}
	if januaryRows != 0 {
		return fmt.Errorf("B03 December child left %d January budget rows", januaryRows)
	}
	return nil
}

func TestAdapterAggregateCapAllowsExactFitThenRejectsWithoutDispatch(t *testing.T) {
	at := time.Date(2026, 12, 31, 23, 59, 59, 0, time.UTC)
	if aiGrossMonthlyLimitMicroUSD != 90_000_000 {
		t.Fatalf("local gross monthly cap=%d micro-USD, want fixed 90,000,000", aiGrossMonthlyLimitMicroUSD)
	}
	for _, tc := range []struct {
		name          string
		spent         int64
		priorHeld     int64
		wantAdmission bool
	}{
		{name: "exact fit", spent: 89_999_880, wantAdmission: true},
		{name: "one micro over", spent: 89_999_881, wantAdmission: false},
		{name: "one micro over with existing hold", spent: 89_999_880, priorHeld: 1, wantAdmission: false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			budget := openAIBudgetStoreWithSafeURI(t, filepath.Join(t.TempDir(), "ai-budget.db"), "rwc")
			seedSettledAIBudgetAmount(t, budget, "settled-baseline", tc.spent, at)
			if tc.priorHeld > 0 {
				if err := budget.reserveAIUsage(context.Background(), "prior-held", tc.priorHeld, at); err != nil {
					t.Fatalf("seed synthetic outstanding hold: %v", err)
				}
			}
			snapshot := graderSnapshot(at)
			session, err := NewSession(snapshot.PinnedModel, snapshot.PinnedEffort)
			if err != nil {
				t.Fatal(err)
			}
			rate := budgetTestRateCard()
			rate.MaxInputTokens, rate.MaxOutputTokens = 100, 20
			transport := &scriptedMockTransport{
				raw:    mockResponseWithTokenUsage(t, snapshot.PinnedModel, graderProposal(snapshot, at), 60, 0, 20, 0),
				actual: 80,
			}
			adapter := newMockAdapter(transport, budget, rate)
			adapter.now = func() time.Time { return at }
			requestID := "aggregate-denied"
			if tc.wantAdmission {
				requestID = "aggregate-exact-fit"
			}
			result, evalErr := adapter.Evaluate(context.Background(), session, snapshot, requestID)
			if tc.wantAdmission {
				if evalErr != nil || result.Proposal.Action != "act" || transport.calls.Load() != 1 {
					t.Fatalf("exact aggregate fit result=%+v error=%v calls=%d", result, evalErr, transport.calls.Load())
				}
				_, evalErr = adapter.Evaluate(context.Background(), session, snapshot, "aggregate-excess")
				if !errors.Is(evalErr, errAIBudgetExceeded) || errors.Is(evalErr, errAIBudgetPaused) || transport.calls.Load() != 1 {
					t.Fatalf("over-cap follow-up error=%v calls=%d, want denial before a second dispatch", evalErr, transport.calls.Load())
				}
			} else if !errors.Is(evalErr, errAIBudgetExceeded) || errors.Is(evalErr, errAIBudgetPaused) || transport.calls.Load() != 0 || result.Proposal.Action != "" {
				t.Fatalf("one-micro aggregate excess result=%+v error=%v calls=%d, want denial before dispatch", result, evalErr, transport.calls.Load())
			}
			var spent, reserved int64
			if err := budget.db.QueryRow(`SELECT spent_microusd, reserved_microusd FROM ai_monthly_budget WHERE month = '2026-12'`).Scan(&spent, &reserved); err != nil {
				t.Fatal(err)
			}
			wantSpent, wantHeld := tc.spent, tc.priorHeld
			wantReservations, wantReceipts := 1, 1
			if tc.priorHeld > 0 {
				wantReservations++
			}
			if tc.wantAdmission {
				wantSpent, wantHeld = tc.spent+80, 0
				wantReservations, wantReceipts = 2, 2
			}
			if spent != wantSpent || reserved != wantHeld {
				t.Fatalf("aggregate post-evaluation spend/hold=%d/%d, want %d/%d", spent, reserved, wantSpent, wantHeld)
			}
			var reservations, receipts, excessRows, paused, latches int
			if err := budget.db.QueryRow(`SELECT COUNT(*) FROM ai_budget_reservations`).Scan(&reservations); err != nil {
				t.Fatal(err)
			}
			if err := budget.db.QueryRow(`SELECT COUNT(*) FROM ai_usage_receipts`).Scan(&receipts); err != nil {
				t.Fatal(err)
			}
			if err := budget.db.QueryRow(`SELECT COUNT(*) FROM ai_budget_reservations WHERE id IN ('aggregate-denied', 'aggregate-excess')`).Scan(&excessRows); err != nil {
				t.Fatal(err)
			}
			if err := budget.db.QueryRow(`SELECT paused FROM ai_budget_admission_state WHERE singleton = 1`).Scan(&paused); err != nil {
				t.Fatal(err)
			}
			if err := budget.db.QueryRow(`SELECT COUNT(*) FROM ai_budget_overrun_latches`).Scan(&latches); err != nil {
				t.Fatal(err)
			}
			if reservations != wantReservations || receipts != wantReceipts || excessRows != 0 || paused != 0 || latches != 0 {
				t.Fatalf("reservation/receipt/denied/pause/latch=%d/%d/%d/%d/%d, want %d/%d/0/0/0", reservations, receipts, excessRows, paused, latches, wantReservations, wantReceipts)
			}
		})
	}
}

const restartChildEnv = "GELT_TEST_AI_BUDGET_RESTART"

var restartAt = time.Date(2026, 12, 14, 17, 0, 0, 0, time.UTC)

type restartFixture struct {
	dir, identity string
	store         *BudgetStore
}

func newRestartFixture(t *testing.T) restartFixture {
	t.Helper()
	dir := newKnownOverrunFixtureDir(t)
	store := openAIBudgetStoreWithSafeURI(t, filepath.Join(dir, knownOverrunChildDatabase), "rwc")
	identity := writeKnownOverrunFixtureIdentity(t, dir)
	if _, err := store.db.Exec(`CREATE TABLE restart_fixture(identity TEXT PRIMARY KEY); INSERT INTO restart_fixture VALUES (?)`, identity); err != nil {
		t.Fatal(err)
	}
	return restartFixture{dir, identity, store}
}

// A child opens an independent SQLite connection and reports its observation
// before the parent changes anything. Closing stdin then lets it proceed.
func (f restartFixture) child(t *testing.T, action string, between func()) {
	t.Helper()
	release, finish := f.startChild(t, action)
	if between != nil {
		between()
	}
	release()
	finish()
}

func (f restartFixture) startChild(t *testing.T, action string) (release func(), finish func() bool) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	t.Cleanup(cancel)
	cmd := exec.CommandContext(ctx, "/proc/self/exe", "-test.run=^TestAIBudgetRestartProcess$")
	cmd.Env = []string{restartChildEnv + "=" + action, knownOverrunChildDir + "=" + f.dir,
		knownOverrunChildIdentity + "=" + f.identity, "TMPDIR=" + os.TempDir(), "GOMAXPROCS=1", "GORACE=atexit_sleep_ms=0"}
	in, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	out, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	var stderr strings.Builder
	cmd.Stderr = &stderr
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if cmd.ProcessState == nil {
			cancel()
			_ = cmd.Wait()
		}
	})
	reader := bufio.NewReader(out)
	line, readErr := reader.ReadString('\n')
	if line != "observed\n" || readErr != nil {
		cancel()
		_ = cmd.Wait()
		t.Fatalf("restart child %s failed before barrier: %v %s%s", action, readErr, line, stderr.String())
	}
	release = func() {
		if err := in.Close(); err != nil {
			t.Fatal(err)
		}
	}
	finish = func() bool {
		rest, err := io.ReadAll(reader)
		waitErr := cmd.Wait()
		stopped := cmd.ProcessState.ExitCode() == 42
		if err == nil && ctx.Err() == nil && stopped && (strings.HasPrefix(action, "stop-") || strings.HasPrefix(action, "race-")) {
			return true
		}
		if err != nil || ctx.Err() != nil || waitErr != nil || strings.TrimSpace(string(rest)) != "PASS" || strings.HasPrefix(action, "stop-") {
			t.Fatalf("restart child %s: %v, %v, %v\n%s%s", action, err, ctx.Err(), waitErr, rest, stderr.String())
		}
		return false
	}
	return release, finish
}

func restartAdapter(t *testing.T, store *BudgetStore) (Adapter, Session, Snapshot, *scriptedMockTransport) {
	t.Helper()
	snapshot := graderSnapshot(restartAt)
	session, err := NewSession(snapshot.PinnedModel, snapshot.PinnedEffort)
	if err != nil {
		t.Fatal(err)
	}
	transport := budgetTestTransport(t, snapshot, restartAt)
	adapter := newMockAdapter(transport, store, budgetTestRateCard())
	adapter.now = func() time.Time { return restartAt }
	return adapter, session, snapshot, transport
}

func TestAIBudgetRestartProcess(t *testing.T) {
	action := os.Getenv(restartChildEnv)
	switch action {
	case "":
		return
	case "stop-before", "stop-consumed", "stop-in-flight", "stop-recorded", "in-flight", "race-a", "race-b",
		"double-failure", "overrun-failure", "blocked", "allowed", "timeout", "exhausted", "observer", "overrun":
	case "crypto-observe", "crypto-repeat", "crypto-halted", "crypto-stop-in-flight", "crypto-blocked", "race-crypto":
	default:
		t.Fatal("unrecognized restart fixture")
	}
	identity := os.Getenv(knownOverrunChildIdentity)
	path, err := validateKnownOverrunChildFixture(os.Getenv(knownOverrunChildDir), identity)
	if err != nil {
		t.Fatal(err)
	}
	db, err := sql.Open("sqlite", mustKnownOverrunSQLiteDSN(t, path, "ro"))
	if err != nil {
		t.Fatal(err)
	}
	var marker string
	err = db.QueryRow(`SELECT identity FROM restart_fixture`).Scan(&marker)
	if closeErr := db.Close(); err != nil || closeErr != nil || marker != identity {
		t.Fatal("not the parent's synthetic restart database")
	}
	store := openAIBudgetStoreWithSafeURI(t, path, "rw")
	var paused int
	if err := store.db.QueryRow(`SELECT COALESCE((SELECT paused FROM ai_budget_admission_state WHERE singleton=1),-1)`).Scan(&paused); err != nil {
		t.Fatal(err)
	}
	wait := func() {
		fmt.Println("observed")
		if _, err := io.Copy(io.Discard, os.Stdin); err != nil {
			t.Fatal(err)
		}
	}
	if strings.HasPrefix(action, "crypto-") || action == "race-crypto" {
		runCryptoRestartChild(t, restartFixture{filepath.Dir(path), identity, store}, action, wait)
		return
	}
	adapter, session, snapshot, transport := restartAdapter(t, store)
	var observedID string
	var observedAmount int64
	if action == "observer" {
		if err := store.db.QueryRow(`SELECT r.id, r.actual_microusd FROM ai_budget_reservations r
			JOIN ai_budget_dispatches d ON r.id=d.reservation_id WHERE d.phase='consumed' AND d.receipt_hash IS NOT NULL`).
			Scan(&observedID, &observedAmount); err != nil {
			t.Fatal(err)
		}
	}
	if action == "in-flight" {
		transport.beforeCall = wait
	} else {
		wait()
	}
	switch action {
	case "stop-before", "stop-consumed", "stop-recorded":
		// Interrupt the actual adapter in the permit transaction, immediately
		// after consume, or after the receipt commit. Parent checks exact state.
		calls := 0
		adapter.now = func() time.Time {
			calls++
			if action == "stop-before" && calls == 2 || action == "stop-consumed" && calls == 3 ||
				action == "stop-recorded" && calls == 5 {
				os.Exit(42)
			}
			return restartAt
		}
		if action != "stop-recorded" {
			transport.beforeCall = func() { t.Fatal("interrupted request reached transport") }
		}
	case "stop-in-flight", "race-a", "race-b":
		transport.beforeCall = func() { os.Exit(42) }
	case "double-failure":
		transport.err = errResponsesUsageCostUncomputable
	case "overrun", "overrun-failure":
		transport.actual = 254097
	case "timeout":
		transport.err = context.DeadlineExceeded
	case "observer":
		if err := store.reconcileAIUsage(t.Context(), observedID, observedAmount, restartAt); err != nil {
			t.Fatalf("replay stale settlement: %v", err)
		}
	}
	result, err := adapter.Evaluate(t.Context(), session, snapshot, "restart-"+action)
	calls := transport.calls.Load()
	switch action {
	case "blocked", "observer", "race-a", "race-b":
		if !errors.Is(err, errAIBudgetPaused) || calls != 0 || result.Proposal.Action != "" {
			t.Errorf("admitted unresolved work after observing pause=%d: calls=%d, err=%v", paused, calls, err)
		}
		if err := store.reserveAIUsage(t.Context(), "direct-bypass", 1, restartAt); !errors.Is(err, errAIBudgetPaused) {
			t.Fatalf("ordinary handle bypassed the fence: %v", err)
		}
	case "exhausted":
		if !errors.Is(err, errAIBudgetExceeded) || errors.Is(err, errAIBudgetPaused) || calls != 0 {
			t.Fatalf("exhausted budget: calls=%d, err=%v", calls, err)
		}
	case "allowed", "in-flight":
		if err != nil || calls != 1 || result.Proposal.Action != "act" {
			t.Fatalf("distinct admissible request: calls=%d, err=%v", calls, err)
		}
	case "timeout", "double-failure":
		if !errors.Is(err, transport.err) || calls != 1 || result.Proposal.Action != "" {
			t.Fatalf("unexpected uncertain result: calls=%d, err=%v", calls, err)
		}
	case "overrun":
		if !errors.Is(err, errAIUsageOverrun) || calls != 1 || result.Proposal.Action != "" {
			t.Fatalf("overrun: calls=%d, err=%v", calls, err)
		}
	case "overrun-failure":
		if err == nil || !strings.Contains(err.Error(), "synthetic marker") || !strings.Contains(err.Error(), "synthetic latch") || calls != 1 || result.Proposal.Action != "" {
			t.Fatalf("unexpected failed marker result: calls=%d, err=%v", calls, err)
		}
	default:
		t.Fatal("did not interrupt dispatch")
	}
}

func (f restartFixture) totals(t *testing.T, wantHeld, wantSpent, wantRows, wantPaused int) {
	t.Helper()
	var held, spent, rows, paused int
	err := f.store.db.QueryRow(`SELECT reserved_microusd, spent_microusd,
		(SELECT count(*) FROM ai_budget_reservations), (SELECT paused FROM ai_budget_admission_state WHERE singleton=1)
		FROM ai_monthly_budget WHERE month='2026-12'`).Scan(&held, &spent, &rows, &paused)
	if err != nil || held != wantHeld || spent != wantSpent || rows != wantRows || paused != wantPaused {
		t.Fatalf("restart held/spent/rows/paused=%d/%d/%d/%d err=%v, want %d/%d/%d/%d",
			held, spent, rows, paused, err, wantHeld, wantSpent, wantRows, wantPaused)
	}
}

func (f restartFixture) checkDispatch(t *testing.T, id, phase, status string, actual int64, receipts int) {
	t.Helper()
	var gotPhase, gotStatus string
	var gotActual int64
	var gotReceipts int
	err := f.store.db.QueryRow(`SELECT d.phase, r.status, COALESCE(r.actual_microusd,-1),
		(SELECT count(*) FROM ai_usage_receipts WHERE reservation_id=r.id)
		FROM ai_budget_reservations r JOIN ai_budget_dispatches d ON d.reservation_id = r.id
		WHERE r.id = ? AND r.month='2026-12' AND r.reserved_microusd=254096`, id).Scan(
		&gotPhase, &gotStatus, &gotActual, &gotReceipts)
	if err != nil || gotPhase != phase || gotStatus != status || gotActual != actual || gotReceipts != receipts {
		t.Fatalf("%s dispatch phase/status/actual/receipts=%s/%s/%d/%d err=%v, want %s/%s/%d/%d",
			id, gotPhase, gotStatus, gotActual, gotReceipts, err, phase, status, actual, receipts)
	}
}

func TestAIBudgetDispatchPermit(t *testing.T) {
	ctx := t.Context()
	t.Run("only the original owner can consume once", func(t *testing.T) {
		f := newRestartFixture(t)
		a, _, snapshot, _ := restartAdapter(t, f.store)
		permit, err := f.store.reserveAIDispatch(ctx, "owner", 254096, restartAt, snapshot)
		if err != nil {
			t.Fatal(err)
		}
		f.child(t, "blocked", nil)
		stale := permit
		stale.nonce = "not-the-owner"
		if err := f.store.consumeAIDispatch(ctx, stale, a.now); !errors.Is(err, errAIReservation) {
			t.Fatalf("stale owner consumed permit: %v", err)
		}
		if err := f.store.markAIUsageUnknown(ctx, permit.id); !errors.Is(err, errAIReservation) {
			t.Fatalf("ordinary handle changed dispatch state: %v", err)
		}
		if err := f.store.consumeAIDispatch(ctx, permit, a.now); err != nil {
			t.Fatal(err)
		}
		if err := f.store.consumeAIDispatch(ctx, permit, a.now); !errors.Is(err, errAIReservation) {
			t.Fatalf("same owner reused permit: %v", err)
		}
		if err := f.store.retainAIDispatch(ctx, stale, true); !errors.Is(err, errAIReservation) {
			t.Fatalf("stale owner authorized retry: %v", err)
		}
		r := aiUsageReceipt{ReservationID: permit.id, SnapshotVersion: snapshot.Version, Model: snapshot.PinnedModel, Effort: snapshot.PinnedEffort}
		if err := f.store.recordValidatedAIUsage(ctx, r, 0, restartAt); !errors.Is(err, errAIReservation) {
			t.Fatalf("ordinary handle supplied a dispatch receipt: %v", err)
		}
		if err := f.store.recordAIReceipt(ctx, r, 0, restartAt, &stale); !errors.Is(err, errAIReservation) {
			t.Fatalf("stale owner supplied a dispatch receipt: %v", err)
		}
		if err := f.store.reconcileAIUsage(ctx, permit.id, 0, restartAt); !errors.Is(err, errAIUsageEvidenceUnavailable) {
			t.Fatalf("bare amount released dispatch hold: %v", err)
		}
		f.checkDispatch(t, permit.id, "consumed", "reserved", -1, 0)
		f.totals(t, 254096, 0, 1, 0)
	})
	t.Run("pause between reserve and consume", func(t *testing.T) {
		f := newRestartFixture(t)
		a, _, snapshot, _ := restartAdapter(t, f.store)
		p, err := f.store.reserveAIDispatch(ctx, "owner", 254096, restartAt, snapshot)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := f.store.db.Exec(`UPDATE ai_budget_admission_state SET paused=1 WHERE singleton=1`); err != nil {
			t.Fatal(err)
		}
		if err := f.store.consumeAIDispatch(ctx, p, a.now); !errors.Is(err, errAIBudgetPaused) {
			t.Fatalf("permit ignored intervening pause: %v", err)
		}
		f.checkDispatch(t, p.id, "ready", "reserved", -1, 0)
		f.child(t, "blocked", nil)
	})
	for _, stage := range []string{"rollover", "cancel"} {
		t.Run(stage, func(t *testing.T) {
			f := newRestartFixture(t)
			a, session, snapshot, tr := restartAdapter(t, f.store)
			requestCtx, cancel := context.WithCancel(ctx)
			defer cancel()
			reads := 0
			a.now = func() time.Time {
				reads++
				if reads == 3 {
					if stage == "rollover" {
						return restartAt.AddDate(0, 1, 0)
					}
					cancel()
				}
				return restartAt
			}
			result, err := a.Evaluate(requestCtx, session, snapshot, "shutdown")
			if err == nil || tr.calls.Load() != 0 || result.Proposal.Action != "" {
				t.Fatalf("unsafe pre-wire shutdown: calls=%d, err=%v", tr.calls.Load(), err)
			}
			f.checkDispatch(t, "shutdown", "consumed", "reserved", -1, 0)
			f.child(t, "blocked", nil)
		})
	}
	t.Run("hold and fence commit atomically", func(t *testing.T) {
		f := newRestartFixture(t)
		if _, err := f.store.db.Exec(`CREATE TRIGGER reject_permit BEFORE INSERT ON ai_budget_dispatches
			BEGIN SELECT RAISE(IGNORE); END`); err != nil {
			t.Fatal(err)
		}
		a, session, snapshot, tr := restartAdapter(t, f.store)
		_, err := a.Evaluate(ctx, session, snapshot, "unfunded")
		var rows int
		readErr := f.store.db.QueryRow(`SELECT (SELECT count(*) FROM ai_monthly_budget) +
			(SELECT count(*) FROM ai_budget_reservations) + (SELECT count(*) FROM ai_budget_dispatches)`).Scan(&rows)
		if err == nil || readErr != nil || tr.calls.Load() != 0 || rows != 0 {
			t.Fatalf("partial admission: calls=%d rows=%d err=%v read=%v", tr.calls.Load(), rows, err, readErr)
		}
	})
}

func TestAIBudgetRestartConsistency(t *testing.T) {
	for _, status := range []string{"reserved", "unknown"} {
		t.Run("legacy "+status, func(t *testing.T) {
			f := newRestartFixture(t)
			if err := f.store.reserveAIUsage(t.Context(), "legacy", 254096, restartAt); err != nil {
				t.Fatal(err)
			}
			// The old adapter could write only the unknown status after both
			// the overrun marker and its fallback latch failed. Recreate that
			// exact durable shape without a dispatch table or usage evidence.
			if status == "unknown" {
				if err := f.store.markAIUsageUnknown(t.Context(), "legacy"); err != nil {
					t.Fatal(err)
				}
			}
			if _, err := f.store.db.Exec(`DROP TABLE ai_budget_dispatches`); err != nil {
				t.Fatal(err)
			}
			f.child(t, "blocked", nil)
			f.totals(t, 254096, 0, 1, 0)
			var unchanged bool
			err := f.store.db.QueryRow(`SELECT EXISTS (
				SELECT 1 FROM ai_budget_reservations WHERE id='legacy' AND month='2026-12' AND status=?
				AND reserved_microusd=254096 AND actual_microusd IS NULL AND reconciled_at IS NULL)
				AND NOT EXISTS (SELECT 1 FROM ai_budget_dispatches)
				AND NOT EXISTS (SELECT 1 FROM ai_usage_receipts)
				AND NOT EXISTS (SELECT 1 FROM ai_budget_overrun_latches)
				AND NOT EXISTS (SELECT 1 FROM ai_budget_unquantified_latches)`, status).Scan(&unchanged)
			if err != nil || !unchanged {
				t.Fatalf("migration changed legacy %s evidence: %v", status, err)
			}
		})
	}
	for _, mutation := range []string{
		`UPDATE ai_monthly_budget SET spent_microusd=0`,
		`DELETE FROM ai_monthly_budget`,
		`DELETE FROM ai_budget_admission_state`,
	} {
		t.Run(mutation, func(t *testing.T) {
			f := newRestartFixture(t)
			f.child(t, "allowed", nil)
			if _, err := f.store.db.Exec(mutation); err != nil {
				t.Fatal(err)
			}
			f.child(t, "blocked", nil)
			f.checkDispatch(t, "restart-allowed", "settled", "reconciled", 2, 1)
		})
	}
	t.Run("failed evidence write is not an ordinary timeout", func(t *testing.T) {
		f := newRestartFixture(t)
		if _, err := f.store.db.Exec(`CREATE TRIGGER reject_usage BEFORE INSERT ON ai_usage_receipts
			BEGIN SELECT RAISE(ABORT,'synthetic evidence failure'); END`); err != nil {
			t.Fatal(err)
		}
		a, session, snapshot, tr := restartAdapter(t, f.store)
		result, err := a.Evaluate(t.Context(), session, snapshot, "missing-evidence")
		if err == nil || !strings.Contains(err.Error(), "synthetic evidence failure") || tr.calls.Load() != 1 || result.Proposal.Action != "" {
			t.Fatalf("receipt failure: calls=%d, err=%v", tr.calls.Load(), err)
		}
		f.child(t, "blocked", nil)
		f.checkDispatch(t, "missing-evidence", "consumed", "unknown", -1, 0)
		f.totals(t, 254096, 0, 1, 0)
	})
}

func TestAIBudgetSameMonthRecovery(t *testing.T) {
	for _, action := range []string{"stop-before", "stop-consumed"} {
		t.Run(action, func(t *testing.T) {
			f := newRestartFixture(t)
			f.child(t, action, nil)
			phase := "ready"
			if action == "stop-consumed" {
				phase = "consumed"
			}
			f.checkDispatch(t, "restart-"+action, phase, "reserved", -1, 0)
			f.child(t, "blocked", nil)
			f.totals(t, 254096, 0, 1, 0)
		})
	}
	t.Run("only one live runner enters transport", func(t *testing.T) {
		f := newRestartFixture(t)
		f.child(t, "in-flight", func() {
			f.child(t, "blocked", nil)
			f.checkDispatch(t, "restart-in-flight", "consumed", "reserved", -1, 0)
			f.totals(t, 254096, 0, 1, 0)
		})
		f.checkDispatch(t, "restart-in-flight", "settled", "reconciled", 2, 1)
		f.child(t, "allowed", nil)
		f.totals(t, 0, 4, 2, 0)
	})
	t.Run("receipt settles once despite late observer and new owner", func(t *testing.T) {
		f := newRestartFixture(t)
		f.child(t, "stop-recorded", nil)
		f.checkDispatch(t, "restart-stop-recorded", "consumed", "reserved", 2, 1)
		f.child(t, "observer", func() {
			f.child(t, "stop-in-flight", nil)
		})
		f.checkDispatch(t, "restart-stop-recorded", "settled", "reconciled", 2, 1)
		f.checkDispatch(t, "restart-stop-in-flight", "consumed", "reserved", -1, 0)
		f.totals(t, 254096, 2, 2, 0)
	})
	t.Run("accounting retains independent operator pause", func(t *testing.T) {
		f := newRestartFixture(t)
		f.child(t, "stop-recorded", nil)
		f.child(t, "blocked", func() {
			if _, err := f.store.db.Exec(`UPDATE ai_budget_admission_state SET paused=1 WHERE singleton=1`); err != nil {
				t.Fatal(err)
			}
		})
		f.checkDispatch(t, "restart-stop-recorded", "settled", "reconciled", 2, 1)
		f.totals(t, 0, 2, 1, 1)
		f.child(t, "blocked", nil)
	})
	t.Run("settlement rollback retains receipt and permits recovery", func(t *testing.T) {
		f := newRestartFixture(t)
		if _, err := f.store.db.Exec(`CREATE TRIGGER reject_settlement BEFORE UPDATE OF phase ON ai_budget_dispatches
			WHEN NEW.phase='settled' BEGIN SELECT RAISE(ABORT,'synthetic settlement failure'); END`); err != nil {
			t.Fatal(err)
		}
		adapter, session, snapshot, transport := restartAdapter(t, f.store)
		result, err := adapter.Evaluate(t.Context(), session, snapshot, "unsettled")
		if err == nil || !strings.Contains(err.Error(), "synthetic settlement failure") || transport.calls.Load() != 1 || result.Proposal.Action != "" {
			t.Fatalf("failed settlement: calls=%d err=%v", transport.calls.Load(), err)
		}
		f.child(t, "blocked", nil)
		f.checkDispatch(t, "unsettled", "consumed", "reserved", 2, 1)
		f.totals(t, 254096, 0, 1, 0)
		if _, err := f.store.db.Exec(`DROP TRIGGER reject_settlement`); err != nil {
			t.Fatal(err)
		}
		f.child(t, "allowed", nil)
		f.checkDispatch(t, "unsettled", "settled", "reconciled", 2, 1)
		f.totals(t, 0, 4, 2, 0)
	})
	for name, mutation := range map[string]string{
		"missing receipt": `DELETE FROM ai_usage_receipts`,
		"wrong model":     `UPDATE ai_usage_receipts SET model='gpt-6-luna'`,
		"wrong snapshot":  `UPDATE ai_usage_receipts SET snapshot_version='other'`,
		"wrong usage":     `UPDATE ai_usage_receipts SET input_tokens=input_tokens+1, billed_input_tokens=billed_input_tokens+1`,
		"wrong actual":    `UPDATE ai_budget_reservations SET actual_microusd=0`,
		"wrong owner":     `UPDATE ai_budget_dispatches SET owner_hash=zeroblob(32)`,
	} {
		t.Run(name, func(t *testing.T) {
			f := newRestartFixture(t)
			f.child(t, "stop-recorded", nil)
			if _, err := f.store.db.Exec(mutation); err != nil {
				t.Fatal(err)
			}
			f.child(t, "blocked", nil)
			f.totals(t, 254096, 0, 1, 0)
		})
	}
}

func TestAIBudgetSameMonthCanceledTransport(t *testing.T) {
	for _, failWrite := range []bool{false, true} {
		t.Run(fmt.Sprintf("classification_failure=%v", failWrite), func(t *testing.T) {
			f := newRestartFixture(t)
			if failWrite {
				if _, err := f.store.db.Exec(`CREATE TRIGGER reject_classification BEFORE UPDATE OF phase ON ai_budget_dispatches
					WHEN NEW.phase='retryable' BEGIN SELECT RAISE(ABORT,'synthetic classification failure'); END`); err != nil {
					t.Fatal(err)
				}
			}
			adapter, session, snapshot, tr := restartAdapter(t, f.store)
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			tr.beforeCall, tr.err = cancel, context.Canceled
			result, err := adapter.Evaluate(ctx, session, snapshot, "canceled")
			if !errors.Is(err, context.Canceled) || ctx.Err() == nil || tr.calls.Load() != 1 || result.Proposal.Action != "" {
				t.Fatalf("canceled transport: calls=%d err=%v", tr.calls.Load(), err)
			}
			if failWrite {
				if !strings.Contains(err.Error(), "synthetic classification failure") {
					t.Fatalf("did not attempt classification: %v", err)
				}
				f.checkDispatch(t, "canceled", "consumed", "reserved", -1, 0)
				f.child(t, "blocked", nil)
				f.totals(t, 254096, 0, 1, 0)
				return
			}
			f.checkDispatch(t, "canceled", "retryable", "unknown", -1, 0)
			if _, err := adapter.Evaluate(t.Context(), session, snapshot, "canceled"); err == nil || tr.calls.Load() != 1 {
				t.Fatalf("reused canceled ID: calls=%d err=%v", tr.calls.Load(), err)
			}
			f.child(t, "allowed", nil)
			f.totals(t, 254096, 2, 2, 0)
		})
	}
}

func TestAIBudgetSameMonthRestart(t *testing.T) {
	t.Run("competing cold processes", func(t *testing.T) {
		f := newRestartFixture(t)
		releaseA, finishA := f.startChild(t, "race-a")
		releaseB, finishB := f.startChild(t, "race-b")
		releaseA()
		releaseB()
		a, b := finishA(), finishB()
		if a == b {
			t.Fatalf("expected one transport entry, got A=%t B=%t", a, b)
		}
		f.child(t, "blocked", nil)
		f.totals(t, 254096, 0, 1, 0)
	})
	t.Run("spent plus held does not reset", func(t *testing.T) {
		f := newRestartFixture(t)
		seedSettledAIBudgetAmount(t, f.store, "baseline", aiGrossMonthlyLimitMicroUSD-2*254096, restartAt)
		f.child(t, "timeout", nil)
		f.child(t, "allowed", nil)
		f.child(t, "exhausted", nil)
		f.totals(t, 254096, 90_000_000-2*254096+2, 3, 0)
	})
	t.Run("overrun is permanent", func(t *testing.T) {
		f := newRestartFixture(t)
		f.child(t, "overrun", nil)
		f.child(t, "blocked", nil)
		f.totals(t, 0, 254097, 1, 1)
	})
	t.Run("known overrun marker and latch both fail", func(t *testing.T) {
		f := newRestartFixture(t)
		if _, err := f.store.db.Exec(`CREATE TRIGGER reject_marker BEFORE UPDATE OF status ON ai_budget_reservations
			WHEN NEW.status='unknown' BEGIN SELECT RAISE(ABORT,'synthetic marker'); END;
			CREATE TRIGGER reject_latch BEFORE INSERT ON ai_budget_overrun_latches
			BEGIN SELECT RAISE(ABORT,'synthetic latch'); END`); err != nil {
			t.Fatal(err)
		}
		f.child(t, "overrun-failure", nil)
		f.child(t, "blocked", nil)
		f.checkDispatch(t, "restart-overrun-failure", "consumed", "reserved", -1, 0)
		f.totals(t, 254096, 0, 1, 0)
	})
	t.Run("interrupted after dispatch", func(t *testing.T) {
		f := newRestartFixture(t)
		f.child(t, "stop-in-flight", nil)
		f.totals(t, 254096, 0, 1, 0)
		f.child(t, "blocked", nil)
		f.totals(t, 254096, 0, 1, 0)
	})
	t.Run("both liability writes fail", func(t *testing.T) {
		f := newRestartFixture(t)
		if _, err := f.store.db.Exec(`CREATE TRIGGER reject_latch BEFORE INSERT ON ai_budget_unquantified_latches
			BEGIN SELECT RAISE(ABORT,'synthetic latch failure'); END;
			CREATE TRIGGER reject_pause BEFORE UPDATE OF paused ON ai_budget_admission_state
			WHEN NEW.paused=1 BEGIN SELECT RAISE(ABORT,'synthetic pause failure'); END`); err != nil {
			t.Fatal(err)
		}
		f.child(t, "double-failure", nil)
		f.totals(t, 254096, 0, 1, 0)
		f.child(t, "blocked", nil)
		f.totals(t, 254096, 0, 1, 0)
	})
	t.Run("late observer with spare headroom", func(t *testing.T) {
		f := newRestartFixture(t)
		f.child(t, "blocked", func() {
			f.child(t, "stop-in-flight", nil)
		})
		f.totals(t, 254096, 0, 1, 0)
	})
	t.Run("ordinary timeout retains hold and permits distinct retry", func(t *testing.T) {
		f := newRestartFixture(t)
		f.child(t, "timeout", nil)
		f.child(t, "allowed", nil)
		f.totals(t, 254096, 2, 2, 0)
	})
}

func TestAdapterEvaluateRetainsUnknownOutcomeAndRequiresNewRetryID(t *testing.T) {
	if scenario := os.Getenv(unquantifiedChildModeEnv); scenario != "" {
		if scenario != unquantifiedChildLatch && scenario != unquantifiedChildFallback && scenario != unquantifiedChildInterrupted && scenario != unquantifiedChildPriorMonth {
			t.Fatal("unsupported fixed unquantified child scenario")
		}
		runUnquantifiedJanuaryChild(t, scenario, os.Getenv(unquantifiedChildDirEnv), os.Getenv(unquantifiedChildIdentityEnv))
		return
	}
	at := time.Date(2026, 12, 11, 14, 1, 0, 0, time.UTC)
	snapshot := graderSnapshot(at)
	session, _ := NewSession(snapshot.PinnedModel, snapshot.PinnedEffort)
	transport := budgetTestTransport(t, snapshot, at)
	transport.err = context.DeadlineExceeded
	storePath := filepath.Join(t.TempDir(), "ai-budget.db")
	budget := openAIBudgetStore(t, storePath)
	adapter := newMockAdapter(transport, budget, budgetTestRateCard())
	adapter.now = func() time.Time { return at }

	uncertain, err := adapter.Evaluate(context.Background(), session, snapshot, "uncertain-request")
	if !errors.Is(err, context.DeadlineExceeded) || uncertain.ReservationID != "uncertain-request" || uncertain.Proposal.Action != "" {
		t.Fatalf("mock timeout did not return its retained reservation: result=%+v err=%v", uncertain, err)
	}
	var status string
	var reserved int64
	if err := budget.db.QueryRow(`SELECT status, reserved_microusd FROM ai_budget_reservations WHERE id = ?`, uncertain.ReservationID).Scan(&status, &reserved); err != nil {
		t.Fatal(err)
	}
	if status != "unknown" || reserved != 254_096 {
		t.Fatalf("uncertain reservation status=%s amount=%d", status, reserved)
	}
	var receipts int
	if err := budget.db.QueryRow(`SELECT COUNT(*) FROM ai_usage_receipts WHERE reservation_id = ?`, uncertain.ReservationID).Scan(&receipts); err != nil {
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
	accepted, err := adapter.Evaluate(context.Background(), session, snapshot, "explicit-retry-1")
	if err != nil {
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

	// A caller-supplied amount cannot release a lost response with no receipt.
	restarted := openAIBudgetStore(t, storePath)
	for _, actual := range []int64{0, 2} {
		if err := restarted.reconcileAIUsage(context.Background(), uncertain.ReservationID, actual, at.Add(time.Minute)); !errors.Is(err, errAIUsageEvidenceUnavailable) {
			t.Fatalf("unverified reconciliation actual=%d error=%v, want evidence rejection", actual, err)
		}
	}
	var actual any
	if err := restarted.db.QueryRow(`SELECT status, reserved_microusd, actual_microusd FROM ai_budget_reservations WHERE id = ?`, uncertain.ReservationID).Scan(&status, &reserved, &actual); err != nil {
		t.Fatal(err)
	}
	if status != "unknown" || reserved != 254_096 || actual != nil {
		t.Fatalf("missing-receipt reservation changed: status=%s reserved=%d actual=%v", status, reserved, actual)
	}
	var monthSpent, monthReserved int64
	if err := restarted.db.QueryRow(`SELECT spent_microusd, reserved_microusd FROM ai_monthly_budget WHERE month = '2026-12'`).Scan(&monthSpent, &monthReserved); err != nil {
		t.Fatal(err)
	}
	if monthSpent != accepted.Usage.ActualMicroUSD || monthReserved != 254_096 {
		t.Fatalf("unknown usage changed month totals: spent=%d reserved=%d, want %d/254096", monthSpent, monthReserved, accepted.Usage.ActualMicroUSD)
	}

	t.Run("unquantified reservation holds through a fresh January process", func(t *testing.T) {
		testUnquantifiedFreshProcessHold(t)
	})
	t.Run("prior-month quarantine clears after validated settlement", func(t *testing.T) {
		testPriorMonthQuarantineClearsAfterSettlement(t)
	})
	t.Run("prior-month settlement does not clear a durable operator pause", func(t *testing.T) {
		testPriorMonthSettlementRetainsOperatorPause(t)
	})
	t.Run("prior-month settled row remains admissible", func(t *testing.T) {
		testPriorMonthSettledControl(t)
	})
	t.Run("prior-month ordinary unknown row keeps existing admission behavior", func(t *testing.T) {
		testPriorMonthOrdinaryUnknownControl(t)
	})
	t.Run("reservation identity is idempotent and conflicts fail closed", func(t *testing.T) {
		testUnquantifiedReservationIdentity(t)
	})
	t.Run("primary latch failure persists global fallback pause", func(t *testing.T) {
		testUnquantifiedPrimaryFailureFallback(t)
	})
	t.Run("fallback pause survives interruption before reservation marker", func(t *testing.T) {
		testUnquantifiedFallbackInterruptedBetweenWrites(t)
	})
	t.Run("fallback persistence ignores canceled request context", func(t *testing.T) {
		testUnquantifiedFallbackWithCanceledRequestContext(t)
	})
	t.Run("failed fallback pause holds this process and reports restart uncertainty", func(t *testing.T) {
		testUnquantifiedSimultaneousPersistenceFailure(t)
	})
}

func unquantifiedTestRateCard() RateCard {
	rate := budgetTestRateCard()
	rate.MaxInputTokens = 100
	rate.MaxOutputTokens = 1
	return rate
}

func newUnquantifiedFixtureStore(t *testing.T) (*BudgetStore, func() error, string, string) {
	t.Helper()
	directory := newKnownOverrunFixtureDir(t)
	path := filepath.Join(directory, knownOverrunChildDatabase)
	store, closeStore := openKnownOverrunStore(t, path)
	return store, closeStore, directory, path
}

func testUnquantifiedFreshProcessHold(t *testing.T) {
	t.Helper()
	december := time.Date(2026, 12, 31, 23, 59, 59, 0, time.UTC)
	store, closeStore, directory, _ := newUnquantifiedFixtureStore(t)
	rate := unquantifiedTestRateCard()
	transport := &scriptedMockTransport{err: errResponsesUsageCostUncomputable}
	snapshot := graderSnapshot(december)
	session, err := NewSession(snapshot.PinnedModel, snapshot.PinnedEffort)
	if err != nil {
		t.Fatal(err)
	}
	adapter := newMockAdapter(transport, store, rate)
	adapter.now = func() time.Time { return december }
	result, evalErr := adapter.Evaluate(context.Background(), session, snapshot, "unquantified-december")
	if !errors.Is(evalErr, errResponsesUsageCostUncomputable) || result.Proposal.Action != "" || result.ReservationID != "unquantified-december" || transport.calls.Load() != 1 {
		t.Fatalf("unquantified evaluation result=%+v calls=%d error=%v", result, transport.calls.Load(), evalErr)
	}
	assertUnquantifiedReservation(t, store, result.ReservationID, december, 1, aiUnquantifiedReasonCost)
	if err := closeStore(); err != nil {
		t.Fatal(err)
	}
	identity := writeKnownOverrunFixtureIdentity(t, directory)
	invokeUnquantifiedJanuaryChild(t, directory, identity, unquantifiedChildLatch)
}

func testPriorMonthQuarantineClearsAfterSettlement(t *testing.T) {
	t.Helper()
	ctx := context.Background()
	december := time.Date(2026, 12, 31, 23, 59, 59, 0, time.UTC)
	january := time.Date(2027, 1, 1, 0, 0, 1, 0, time.UTC)
	store := openAIBudgetStoreWithSafeURI(t, filepath.Join(t.TempDir(), "prior-month-resolved.db"), "rwc")
	if err := store.reserveAIUsage(ctx, "receipt-backed-december", 101, december); err != nil {
		t.Fatalf("seed prior-month reserved row: %v", err)
	}
	receipt := aiUsageReceipt{
		ReservationID: "receipt-backed-december", SnapshotVersion: "synthetic-prior-month-v1",
		Model: "gpt-6.1-terra", Effort: "high", LatencyMillis: 1,
		InputTokens: 50, OutputTokens: 1, BilledInputTokens: 50, BilledOutputTokens: 1,
		EstimatedMicroUSD: 51,
	}
	if err := store.recordValidatedAIUsage(ctx, receipt, 51, december); err != nil {
		t.Fatalf("persist synthetic prior-month receipt: %v", err)
	}
	if err := store.reserveAIUsage(ctx, "before-prior-month-recovery", 101, january); !errors.Is(err, errAIBudgetPaused) {
		t.Fatalf("January admission before validated reconciliation=%v, want prior-month quarantine", err)
	}
	var januaryRows int
	if err := store.db.QueryRow(`SELECT COUNT(*) FROM ai_monthly_budget WHERE month = '2027-01'`).Scan(&januaryRows); err != nil || januaryRows != 0 {
		t.Fatalf("quarantined January attempt left %d budget rows: %v", januaryRows, err)
	}
	if err := store.reconcileAIUsage(ctx, "receipt-backed-december", 51, january); err != nil {
		t.Fatalf("reconcile prior-month reservation from its persisted receipt: %v", err)
	}
	assertPriorMonthAdmissionControl(t, store, "receipt-backed-december", "after-prior-month-recovery")
}

func testPriorMonthSettlementRetainsOperatorPause(t *testing.T) {
	t.Helper()
	ctx := context.Background()
	december := time.Date(2026, 12, 31, 23, 59, 59, 0, time.UTC)
	january := time.Date(2027, 1, 1, 0, 0, 1, 0, time.UTC)
	store := openAIBudgetStoreWithSafeURI(t, filepath.Join(t.TempDir(), "prior-month-operator-pause.db"), "rwc")
	if err := store.reserveAIUsage(ctx, "operator-pause-december", 101, december); err != nil {
		t.Fatalf("seed prior-month reserved row: %v", err)
	}
	receipt := aiUsageReceipt{
		ReservationID: "operator-pause-december", SnapshotVersion: "synthetic-operator-pause-v1",
		Model: "gpt-6.1-terra", Effort: "high", LatencyMillis: 1,
		InputTokens: 50, OutputTokens: 1, BilledInputTokens: 50, BilledOutputTokens: 1,
		EstimatedMicroUSD: 51,
	}
	if err := store.recordValidatedAIUsage(ctx, receipt, 51, december); err != nil {
		t.Fatalf("persist synthetic prior-month receipt: %v", err)
	}
	if _, err := store.db.Exec(`UPDATE ai_budget_admission_state SET paused = 1 WHERE singleton = 1`); err != nil {
		t.Fatalf("seed durable operator pause: %v", err)
	}
	if err := store.reconcileAIUsage(ctx, "operator-pause-december", 51, january); err != nil {
		t.Fatalf("reconcile prior-month reservation from its persisted receipt: %v", err)
	}
	if err := store.reserveAIUsage(ctx, "operator-pause-january", 101, january); !errors.Is(err, errAIBudgetPaused) {
		t.Fatalf("January admission after settlement=%v, want durable operator pause", err)
	}
	var paused, januaryRows int
	if err := store.db.QueryRow(`SELECT paused FROM ai_budget_admission_state WHERE singleton = 1`).Scan(&paused); err != nil {
		t.Fatal(err)
	}
	if err := store.db.QueryRow(`SELECT COUNT(*) FROM ai_monthly_budget WHERE month = '2027-01'`).Scan(&januaryRows); err != nil {
		t.Fatal(err)
	}
	if paused != 1 || januaryRows != 0 {
		t.Fatalf("settlement changed durable pause or left January row: paused=%d January rows=%d", paused, januaryRows)
	}
}

func testPriorMonthSettledControl(t *testing.T) {
	t.Helper()
	december := time.Date(2026, 12, 31, 23, 59, 59, 0, time.UTC)
	store := openAIBudgetStoreWithSafeURI(t, filepath.Join(t.TempDir(), "prior-month-settled.db"), "rwc")
	seedSettledAIBudgetAmount(t, store, "settled-december-control", 80, december)
	assertPriorMonthAdmissionControl(t, store, "settled-december-control", "settled-january-control")
}

func testPriorMonthOrdinaryUnknownControl(t *testing.T) {
	t.Helper()
	december := time.Date(2026, 12, 31, 23, 59, 59, 0, time.UTC)
	store := openAIBudgetStoreWithSafeURI(t, filepath.Join(t.TempDir(), "prior-month-unknown.db"), "rwc")
	if err := store.reserveAIUsage(context.Background(), "unknown-december-control", 101, december); err != nil {
		t.Fatalf("seed prior-month unknown control reservation: %v", err)
	}
	if err := store.markAIUsageUnknown(context.Background(), "unknown-december-control"); err != nil {
		t.Fatalf("mark prior-month ordinary unknown control: %v", err)
	}
	assertPriorMonthAdmissionControl(t, store, "unknown-december-control", "unknown-january-control")
	var oldStatus string
	var oldActual sql.NullInt64
	var oldHeld int64
	if err := store.db.QueryRow(`SELECT r.status, r.actual_microusd, b.reserved_microusd FROM ai_budget_reservations r JOIN ai_monthly_budget b ON b.month = r.month WHERE r.id = ?`, "unknown-december-control").Scan(&oldStatus, &oldActual, &oldHeld); err != nil {
		t.Fatal(err)
	}
	if oldStatus != "unknown" || oldActual.Valid || oldHeld != 101 {
		t.Fatalf("prior-month ordinary unknown changed status/actual/held=%s/%v/%d", oldStatus, oldActual, oldHeld)
	}
}

func assertPriorMonthAdmissionControl(t *testing.T, store *BudgetStore, priorID, januaryID string) {
	t.Helper()
	january := time.Date(2027, 1, 1, 0, 0, 1, 0, time.UTC)
	snapshot := graderSnapshot(january)
	session, err := NewSession(snapshot.PinnedModel, snapshot.PinnedEffort)
	if err != nil {
		t.Fatal(err)
	}
	transport := &scriptedMockTransport{
		raw:    mockResponseWithTokenUsage(t, session.Model(), graderProposal(snapshot, january), 50, 0, 1, 0),
		actual: 2,
	}
	adapter := newMockAdapter(transport, store, unquantifiedTestRateCard())
	adapter.now = func() time.Time { return january }
	result, err := adapter.Evaluate(context.Background(), session, snapshot, januaryID)
	if err != nil || result.ReservationID != januaryID || result.Proposal.Action != "act" || transport.calls.Load() != 1 {
		t.Fatalf("prior-month control result=%+v calls=%d error=%v", result, transport.calls.Load(), err)
	}
	var priorStatus, januaryStatus string
	var januaryBudgetRows int
	if err := store.db.QueryRow(`SELECT status FROM ai_budget_reservations WHERE id = ?`, priorID).Scan(&priorStatus); err != nil {
		t.Fatal(err)
	}
	if err := store.db.QueryRow(`SELECT status FROM ai_budget_reservations WHERE id = ?`, januaryID).Scan(&januaryStatus); err != nil {
		t.Fatal(err)
	}
	if err := store.db.QueryRow(`SELECT COUNT(*) FROM ai_monthly_budget WHERE month = '2027-01'`).Scan(&januaryBudgetRows); err != nil {
		t.Fatal(err)
	}
	if januaryBudgetRows != 1 || januaryStatus != "reconciled" || priorStatus == "reserved" {
		t.Fatalf("prior/january statuses and January rows=%s/%s/%d, want prior non-reserved, January reconciled, one budget row", priorStatus, januaryStatus, januaryBudgetRows)
	}
}

func testUnquantifiedPrimaryFailureFallback(t *testing.T) {
	t.Helper()
	december := time.Date(2026, 12, 31, 23, 59, 59, 0, time.UTC)
	store, closeStore, directory, _ := newUnquantifiedFixtureStore(t)
	if _, err := store.db.Exec(`CREATE TRIGGER fail_unquantified_latch BEFORE INSERT ON ai_budget_unquantified_latches BEGIN SELECT RAISE(ABORT, 'synthetic latch write failure'); END`); err != nil {
		t.Fatal(err)
	}
	snapshot := graderSnapshot(december)
	session, err := NewSession(snapshot.PinnedModel, snapshot.PinnedEffort)
	if err != nil {
		t.Fatal(err)
	}
	transport := &scriptedMockTransport{err: errResponsesUsageTokenUnrepresentable}
	adapter := newMockAdapter(transport, store, unquantifiedTestRateCard())
	adapter.now = func() time.Time { return december }
	result, evalErr := adapter.Evaluate(context.Background(), session, snapshot, "unquantified-december")
	if !errors.Is(evalErr, errResponsesUsageTokenUnrepresentable) || !strings.Contains(evalErr.Error(), "durable global admission pause persisted") || result.Proposal.Action != "" || transport.calls.Load() != 1 {
		t.Fatalf("fallback evaluation result=%+v calls=%d error=%v", result, transport.calls.Load(), evalErr)
	}
	assertUnquantifiedReservation(t, store, result.ReservationID, december, 1, "")
	var latches int
	if err := store.db.QueryRow(`SELECT COUNT(*) FROM ai_budget_unquantified_latches`).Scan(&latches); err != nil || latches != 0 {
		t.Fatalf("failed primary write left %d reservation latches: %v", latches, err)
	}
	if err := closeStore(); err != nil {
		t.Fatal(err)
	}
	identity := writeKnownOverrunFixtureIdentity(t, directory)
	invokeUnquantifiedJanuaryChild(t, directory, identity, unquantifiedChildFallback)
}

func testUnquantifiedFallbackInterruptedBetweenWrites(t *testing.T) {
	t.Helper()
	december := time.Date(2026, 12, 31, 23, 59, 59, 0, time.UTC)
	store, closeStore, directory, _ := newUnquantifiedFixtureStore(t)
	for _, trigger := range []string{
		`CREATE TRIGGER fail_unquantified_latch BEFORE INSERT ON ai_budget_unquantified_latches BEGIN SELECT RAISE(ABORT, 'synthetic latch write failure'); END`,
		`CREATE TRIGGER fail_unquantified_status_after_pause BEFORE UPDATE ON ai_budget_reservations WHEN NEW.status = 'unknown' AND (SELECT paused FROM ai_budget_admission_state WHERE singleton = 1) = 1 BEGIN SELECT RAISE(ABORT, 'synthetic interruption after global pause'); END`,
	} {
		if _, err := store.db.Exec(trigger); err != nil {
			t.Fatal(err)
		}
	}
	snapshot := graderSnapshot(december)
	session, err := NewSession(snapshot.PinnedModel, snapshot.PinnedEffort)
	if err != nil {
		t.Fatal(err)
	}
	transport := &scriptedMockTransport{err: errResponsesUsageTokenUnrepresentable}
	adapter := newMockAdapter(transport, store, unquantifiedTestRateCard())
	adapter.now = func() time.Time { return december }
	result, evalErr := adapter.Evaluate(context.Background(), session, snapshot, "unquantified-december")
	if !errors.Is(evalErr, errResponsesUsageTokenUnrepresentable) || !strings.Contains(evalErr.Error(), "durable global admission pause persisted") || result.Proposal.Action != "" || transport.calls.Load() != 1 {
		t.Fatalf("interrupted fallback result=%+v calls=%d error=%v", result, transport.calls.Load(), evalErr)
	}
	assertUnquantifiedReservationState(t, store, "reserved", 1)
	if err := closeStore(); err != nil {
		t.Fatal(err)
	}
	identity := writeKnownOverrunFixtureIdentity(t, directory)
	invokeUnquantifiedJanuaryChild(t, directory, identity, unquantifiedChildInterrupted)
}

func testUnquantifiedFallbackWithCanceledRequestContext(t *testing.T) {
	t.Helper()
	december := time.Date(2026, 12, 31, 23, 59, 59, 0, time.UTC)
	store, closeStore, directory, _ := newUnquantifiedFixtureStore(t)
	if _, err := store.db.Exec(`CREATE TRIGGER fail_unquantified_latch BEFORE INSERT ON ai_budget_unquantified_latches BEGIN SELECT RAISE(ABORT, 'synthetic latch write failure'); END`); err != nil {
		t.Fatal(err)
	}
	snapshot := graderSnapshot(december)
	session, err := NewSession(snapshot.PinnedModel, snapshot.PinnedEffort)
	if err != nil {
		t.Fatal(err)
	}
	requestCtx, cancelRequest := context.WithCancel(context.Background())
	defer cancelRequest()
	transport := &scriptedMockTransport{
		err:        errResponsesUsageCostUncomputable,
		beforeCall: cancelRequest,
	}
	adapter := newMockAdapter(transport, store, unquantifiedTestRateCard())
	adapter.now = func() time.Time { return december }
	result, evalErr := adapter.Evaluate(requestCtx, session, snapshot, "unquantified-december")
	if requestCtx.Err() != context.Canceled {
		t.Fatal("synthetic transport did not cancel the request context")
	}
	if !errors.Is(evalErr, errResponsesUsageCostUncomputable) || !strings.Contains(evalErr.Error(), "durable global admission pause persisted") || result.Proposal.Action != "" || transport.calls.Load() != 1 {
		t.Fatalf("canceled-context fallback result=%+v calls=%d error=%v", result, transport.calls.Load(), evalErr)
	}
	assertUnquantifiedReservation(t, store, result.ReservationID, december, 1, "")
	if err := closeStore(); err != nil {
		t.Fatal(err)
	}
	identity := writeKnownOverrunFixtureIdentity(t, directory)
	invokeUnquantifiedJanuaryChild(t, directory, identity, unquantifiedChildFallback)
}

func assertUnquantifiedReservationState(t *testing.T, store *BudgetStore, wantStatus string, wantPaused int64) {
	t.Helper()
	var month, status string
	var actual sql.NullInt64
	var reserved, spent, held, paused, receipts, latchCount int64
	err := store.db.QueryRow(`SELECT r.month, r.status, r.reserved_microusd, r.actual_microusd,
		b.spent_microusd, b.reserved_microusd, s.paused,
		(SELECT COUNT(*) FROM ai_usage_receipts WHERE reservation_id = r.id),
		(SELECT COUNT(*) FROM ai_budget_unquantified_latches WHERE reservation_id = r.id)
		FROM ai_budget_reservations r JOIN ai_monthly_budget b ON b.month = r.month
		CROSS JOIN ai_budget_admission_state s WHERE r.id = 'unquantified-december'`).Scan(&month, &status, &reserved, &actual, &spent, &held, &paused, &receipts, &latchCount)
	if err != nil {
		t.Fatalf("read fallback state: %v", err)
	}
	if month != "2026-12" || status != wantStatus || reserved != 101 || actual.Valid || spent != 0 || held != 101 || paused != wantPaused || receipts != 0 || latchCount != 0 {
		t.Fatalf("fallback state month/status/reserved/actual/spent/held/paused/receipts/latches=%s/%s/%d/%v/%d/%d/%d/%d/%d", month, status, reserved, actual, spent, held, paused, receipts, latchCount)
	}
}

func testUnquantifiedSimultaneousPersistenceFailure(t *testing.T) {
	t.Helper()
	december := time.Date(2026, 12, 31, 23, 59, 59, 0, time.UTC)
	store, closeStore, directory, path := newUnquantifiedFixtureStore(t)
	for _, trigger := range []string{
		`CREATE TRIGGER fail_unquantified_latch BEFORE INSERT ON ai_budget_unquantified_latches BEGIN SELECT RAISE(ABORT, 'synthetic latch write failure'); END`,
		`CREATE TRIGGER fail_unquantified_pause BEFORE UPDATE ON ai_budget_admission_state WHEN NEW.paused = 1 BEGIN SELECT RAISE(ABORT, 'synthetic fallback pause failure'); END`,
	} {
		if _, err := store.db.Exec(trigger); err != nil {
			t.Fatal(err)
		}
	}
	snapshot := graderSnapshot(december)
	session, err := NewSession(snapshot.PinnedModel, snapshot.PinnedEffort)
	if err != nil {
		t.Fatal(err)
	}
	firstTransport := &scriptedMockTransport{err: errResponsesUsageCostUncomputable}
	adapter := newMockAdapter(firstTransport, store, unquantifiedTestRateCard())
	adapter.now = func() time.Time { return december }
	result, evalErr := adapter.Evaluate(context.Background(), session, snapshot, "unquantified-december")
	if !errors.Is(evalErr, errResponsesUsageCostUncomputable) || !strings.Contains(evalErr.Error(), "process restart cannot be guaranteed") || result.Proposal.Action != "" || firstTransport.calls.Load() != 1 {
		t.Fatalf("simultaneous write failure result=%+v calls=%d error=%v", result, firstTransport.calls.Load(), evalErr)
	}
	assertUnquantifiedReservationState(t, store, "reserved", 0)
	var latches int
	if err := store.db.QueryRow(`SELECT COUNT(*) FROM ai_budget_unquantified_latches`).Scan(&latches); err != nil || latches != 0 {
		t.Fatalf("failed writes left %d durable latches: %v", latches, err)
	}
	secondStore, err := NewBudgetStore(mustKnownOverrunSQLiteDSN(t, path, "rw"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := secondStore.Close(); err != nil {
			t.Errorf("close second in-process store: %v", err)
		}
	}()
	secondTransport := &scriptedMockTransport{raw: mockResponse(t, session.Model(), graderProposal(snapshot, december))}
	secondAdapter := newMockAdapter(secondTransport, secondStore, unquantifiedTestRateCard())
	secondAdapter.now = func() time.Time { return december }
	secondResult, secondErr := secondAdapter.Evaluate(context.Background(), session, snapshot, "unquantified-second-attempt")
	if !errors.Is(secondErr, errAIBudgetPaused) || secondTransport.calls.Load() != 0 || secondResult.Proposal.Action != "" {
		t.Fatalf("second same-process store result=%+v calls=%d error=%v; want process-wide hold before fake", secondResult, secondTransport.calls.Load(), secondErr)
	}
	if err := closeStore(); err != nil {
		t.Fatal(err)
	}
	identity := writeKnownOverrunFixtureIdentity(t, directory)
	invokeUnquantifiedJanuaryChild(t, directory, identity, unquantifiedChildPriorMonth)
}

func assertUnquantifiedReservation(t *testing.T, store *BudgetStore, id string, at time.Time, wantPaused int64, reason string) {
	t.Helper()
	var month, status string
	var reserved, spent, held, paused, receipts, knownLatches, unquantified int64
	var actualValue sql.NullInt64
	err := store.db.QueryRow(`SELECT r.month, r.status, r.reserved_microusd, r.actual_microusd,
		b.spent_microusd, b.reserved_microusd, s.paused,
		(SELECT COUNT(*) FROM ai_usage_receipts WHERE reservation_id = r.id),
		(SELECT COUNT(*) FROM ai_budget_overrun_latches WHERE reservation_id = r.id),
		(SELECT COUNT(*) FROM ai_budget_unquantified_latches WHERE reservation_id = r.id)
		FROM ai_budget_reservations r JOIN ai_monthly_budget b ON b.month = r.month
		CROSS JOIN ai_budget_admission_state s WHERE r.id = ?`, id).Scan(&month, &status, &reserved, &actualValue, &spent, &held, &paused, &receipts, &knownLatches, &unquantified)
	if err != nil {
		t.Fatalf("read unquantified reservation state: %v", err)
	}
	wantReservation := int64(101)
	if month != at.UTC().Format("2006-01") || status != "unknown" || reserved != wantReservation || actualValue.Valid || spent != 0 || held != wantReservation || paused != wantPaused || receipts != 0 || knownLatches != 0 {
		t.Fatalf("unquantified reservation month/status/reserved/actual/spent/held/paused/receipts/known=%s/%s/%d/%v/%d/%d/%d/%d/%d", month, status, reserved, actualValue, spent, held, paused, receipts, knownLatches)
	}
	if reason == "" {
		if unquantified != 0 {
			t.Fatalf("expected no reservation-scoped latch, found %d", unquantified)
		}
		return
	}
	if unquantified != 1 {
		t.Fatalf("reservation-scoped latch count=%d, want 1", unquantified)
	}
	var latchMonth, latchReason string
	var latchReserved int64
	if err := store.db.QueryRow(`SELECT month, reserved_microusd, reason FROM ai_budget_unquantified_latches WHERE reservation_id = ?`, id).Scan(&latchMonth, &latchReserved, &latchReason); err != nil {
		t.Fatal(err)
	}
	if latchMonth != month || latchReserved != reserved || latchReason != reason {
		t.Fatalf("reservation-scoped latch month/reserved/reason=%s/%d/%s", latchMonth, latchReserved, latchReason)
	}
}

func invokeUnquantifiedJanuaryChild(t *testing.T, directory, identity, scenario string) {
	t.Helper()
	if scenario != unquantifiedChildLatch && scenario != unquantifiedChildFallback && scenario != unquantifiedChildInterrupted && scenario != unquantifiedChildPriorMonth {
		t.Fatal("unsupported fixed January child scenario")
	}
	executable, err := os.Executable()
	if err != nil {
		t.Fatal("cannot resolve fixed synthetic test executable")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	// #nosec G204 -- executable is the current test binary and both its selector and scenario are fixed.
	cmd := exec.CommandContext(ctx, executable, "-test.run=^TestAdapterEvaluateRetainsUnknownOutcomeAndRequiresNewRetryID$", "-test.v")
	cmd.Env = []string{
		unquantifiedChildModeEnv + "=" + scenario,
		unquantifiedChildDirEnv + "=" + directory,
		unquantifiedChildIdentityEnv + "=" + identity,
		"TMPDIR=" + os.TempDir(),
	}
	output, err := cmd.CombinedOutput()
	if ctx.Err() != nil || err != nil || !strings.Contains(string(output), "fixed January child denied admission before mock") {
		t.Fatalf("fixed January child failed; timeout=%t exit=%v output=%s", ctx.Err() != nil, err, output)
	}
}

func runUnquantifiedJanuaryChild(t *testing.T, scenario, directory, identity string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	path, err := validateKnownOverrunChildFixture(directory, identity)
	if err != nil {
		t.Fatalf("fixed January child rejected validated fixture: %v", err)
	}
	if err := verifyUnquantifiedJanuaryFixtureReadOnly(ctx, path, scenario); err != nil {
		t.Fatalf("fixed January child read-only persisted-state preflight failed: %v", err)
	}
	dsn, err := knownOverrunSQLiteDSN(path, "rw")
	if err != nil {
		t.Fatalf("fixed January child rejected SQLite URI: %v", err)
	}
	store, err := NewBudgetStore(dsn)
	if err != nil {
		t.Fatalf("fixed January child could not open fixture: %v", err)
	}
	defer func() {
		if err := store.Close(); err != nil {
			t.Errorf("fixed January child could not close fixture: %v", err)
		}
	}()
	var paused int64
	wantPaused := int64(1)
	if scenario == unquantifiedChildPriorMonth {
		wantPaused = 0
	}
	if err := store.db.QueryRow(`SELECT paused FROM ai_budget_admission_state WHERE singleton = 1`).Scan(&paused); err != nil || paused != wantPaused {
		t.Fatalf("fixed January child durable pause=%d want=%d error=%v", paused, wantPaused, err)
	}
	var latchCount int
	if err := store.db.QueryRow(`SELECT COUNT(*) FROM ai_budget_unquantified_latches WHERE reservation_id = 'unquantified-december'`).Scan(&latchCount); err != nil {
		t.Fatal(err)
	}
	wantLatchCount := 1
	if scenario != unquantifiedChildLatch {
		wantLatchCount = 0
	}
	if latchCount != wantLatchCount {
		t.Fatalf("fixed January child reservation latch count=%d, want %d", latchCount, wantLatchCount)
	}
	jan := time.Date(2027, 1, 1, 0, 0, 1, 0, time.UTC)
	snapshot := graderSnapshot(jan)
	session, err := NewSession(snapshot.PinnedModel, snapshot.PinnedEffort)
	if err != nil {
		t.Fatal(err)
	}
	transport := &scriptedMockTransport{raw: mockResponse(t, session.Model(), graderProposal(snapshot, jan))}
	adapter := newMockAdapter(transport, store, unquantifiedTestRateCard())
	adapter.now = func() time.Time { return jan }
	result, evalErr := adapter.Evaluate(context.Background(), session, snapshot, "january-unquantified-check")
	if !errors.Is(evalErr, errAIBudgetPaused) || transport.calls.Load() != 0 || result.Proposal.Action != "" {
		t.Fatalf("fixed January child result=%+v calls=%d error=%v", result, transport.calls.Load(), evalErr)
	}
	var decemberStatus string
	var decemberActual sql.NullInt64
	var decemberReserved, decemberSpent, decemberHeld int64
	if err := store.db.QueryRow(`SELECT r.status, r.actual_microusd, r.reserved_microusd, b.spent_microusd, b.reserved_microusd
		FROM ai_budget_reservations r JOIN ai_monthly_budget b ON b.month = r.month WHERE r.id = 'unquantified-december'`).Scan(&decemberStatus, &decemberActual, &decemberReserved, &decemberSpent, &decemberHeld); err != nil {
		t.Fatal(err)
	}
	var januaryBudgets, januaryReservations, receipts int
	for _, check := range []struct {
		query       string
		destination *int
	}{
		{query: `SELECT COUNT(*) FROM ai_monthly_budget WHERE month = '2027-01'`, destination: &januaryBudgets},
		{query: `SELECT COUNT(*) FROM ai_budget_reservations WHERE month = '2027-01'`, destination: &januaryReservations},
		{query: `SELECT COUNT(*) FROM ai_usage_receipts WHERE reservation_id = 'january-unquantified-check'`, destination: &receipts},
	} {
		if err := store.db.QueryRow(check.query).Scan(check.destination); err != nil {
			t.Fatal(err)
		}
	}
	wantStatus := "unknown"
	if scenario == unquantifiedChildInterrupted || scenario == unquantifiedChildPriorMonth {
		wantStatus = "reserved"
	}
	if decemberStatus != wantStatus || decemberActual.Valid || decemberReserved != 101 || decemberSpent != 0 || decemberHeld != 101 || januaryBudgets != 0 || januaryReservations != 0 || receipts != 0 {
		t.Fatalf("January child changed ledger: December=%s/%v/%d/%d/%d January rows=%d/%d receipts=%d", decemberStatus, decemberActual, decemberReserved, decemberSpent, decemberHeld, januaryBudgets, januaryReservations, receipts)
	}
	t.Log("fixed January child denied admission before mock")
}

func verifyUnquantifiedJanuaryFixtureReadOnly(ctx context.Context, path, scenario string) (resultErr error) {
	dsn, err := knownOverrunSQLiteDSN(path, "ro")
	if err != nil {
		return fmt.Errorf("build read-only unquantified fixture URI: %w", err)
	}
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return fmt.Errorf("open unquantified fixture read-only: %w", err)
	}
	db.SetMaxOpenConns(1)
	defer func() {
		if closeErr := db.Close(); closeErr != nil {
			resultErr = errors.Join(resultErr, fmt.Errorf("close unquantified fixture preflight: %w", closeErr))
		}
	}()
	if err := db.PingContext(ctx); err != nil {
		return fmt.Errorf("read unquantified fixture: %w", err)
	}
	var month, status string
	var actual sql.NullInt64
	var reserved, spent, held, paused, receipts, latches, januaryBudgets, januaryReservations int64
	err = db.QueryRowContext(ctx, `SELECT r.month, r.status, r.reserved_microusd, r.actual_microusd,
		b.spent_microusd, b.reserved_microusd, state.paused,
		(SELECT COUNT(*) FROM ai_usage_receipts WHERE reservation_id = r.id),
		(SELECT COUNT(*) FROM ai_budget_unquantified_latches WHERE reservation_id = r.id),
		(SELECT COUNT(*) FROM ai_monthly_budget WHERE month = '2027-01'),
		(SELECT COUNT(*) FROM ai_budget_reservations WHERE month = '2027-01')
		FROM ai_budget_reservations r
		JOIN ai_monthly_budget b ON b.month = r.month
		JOIN ai_budget_admission_state state ON state.singleton = 1
		WHERE r.id = 'unquantified-december'`).Scan(&month, &status, &reserved, &actual, &spent, &held, &paused, &receipts, &latches, &januaryBudgets, &januaryReservations)
	if err != nil {
		return fmt.Errorf("read persisted unquantified fixture state: %w", err)
	}
	wantStatus := "unknown"
	if scenario == unquantifiedChildInterrupted || scenario == unquantifiedChildPriorMonth {
		wantStatus = "reserved"
	}
	wantPaused := int64(1)
	if scenario == unquantifiedChildPriorMonth {
		wantPaused = 0
	}
	wantLatches := int64(0)
	if scenario == unquantifiedChildLatch {
		wantLatches = 1
	}
	if scenario != unquantifiedChildLatch && scenario != unquantifiedChildFallback && scenario != unquantifiedChildInterrupted && scenario != unquantifiedChildPriorMonth {
		return errors.New("unsupported fixed January child scenario")
	}
	if month != "2026-12" || status != wantStatus || reserved != 101 || actual.Valid || spent != 0 || held != 101 || paused != wantPaused || receipts != 0 || latches != wantLatches || januaryBudgets != 0 || januaryReservations != 0 {
		return fmt.Errorf("unexpected pre-migration liability: month=%s status=%s reserved=%d actual=%v spent=%d held=%d paused=%d receipts=%d latches=%d january=%d/%d", month, status, reserved, actual, spent, held, paused, receipts, latches, januaryBudgets, januaryReservations)
	}
	return nil
}

func mustKnownOverrunSQLiteDSN(t *testing.T, path, mode string) string {
	t.Helper()
	dsn, err := knownOverrunSQLiteDSN(path, mode)
	if err != nil {
		t.Fatal(err)
	}
	return dsn
}

func TestValidatedUsageEvidenceWritesReceiptAndActualAtomically(t *testing.T) {
	at := time.Date(2026, 12, 12, 12, 0, 0, 0, time.UTC)
	budget := openAIBudgetStore(t, filepath.Join(t.TempDir(), "validated-usage.db"))
	if err := budget.reserveAIUsage(context.Background(), "completed", 254_096, at); err != nil {
		t.Fatal(err)
	}
	receipt := aiUsageReceipt{
		ReservationID: "completed", SnapshotVersion: "fixture-v1", Model: "gpt-6-luna", Effort: "low",
		InputTokens: 100, CachedInputTokens: 10, BilledInputTokens: 0,
		OutputTokens: 20, BilledOutputTokens: 19,
	}
	if err := budget.recordValidatedAIUsage(context.Background(), receipt, 0, at); err == nil {
		t.Fatal("inconsistent token receipt was persisted")
	}
	var status string
	var actual any
	var receipts int
	if err := budget.db.QueryRow(`SELECT status, actual_microusd, (SELECT COUNT(*) FROM ai_usage_receipts WHERE reservation_id = ?) FROM ai_budget_reservations WHERE id = ?`, "completed", "completed").Scan(&status, &actual, &receipts); err != nil {
		t.Fatal(err)
	}
	if status != "reserved" || actual != nil || receipts != 0 {
		t.Fatalf("invalid receipt changed reservation: status=%s actual=%v receipts=%d", status, actual, receipts)
	}
	if err := budget.reconcileAIUsage(context.Background(), "completed", 0, at.Add(time.Second)); !errors.Is(err, errAIUsageEvidenceUnavailable) {
		t.Fatalf("invalid receipt authorized zero settlement: %v", err)
	}
	receipt.BilledInputTokens = 90
	receipt.BilledOutputTokens = 20
	if err := budget.recordValidatedAIUsage(context.Background(), receipt, 0, at); err != nil {
		t.Fatalf("valid completed receipt rejected: %v", err)
	}
	if err := budget.reconcileAIUsage(context.Background(), "completed", 0, at.Add(time.Second)); err != nil {
		t.Fatalf("persisted completed actual failed to reconcile: %v", err)
	}
}

func TestAdapterKnownOverrunBeyondRateCardBoundsPausesAdmission(t *testing.T) {
	at := time.Date(2026, 12, 12, 12, 0, 0, 0, time.UTC)
	snapshot := graderSnapshot(at)
	session, _ := NewSession(snapshot.PinnedModel, snapshot.PinnedEffort)
	rateCard := knownOverrunRateCard()
	maxCost, err := EstimateMaxCost(rateCard)
	if err != nil || maxCost != 119 {
		t.Fatalf("synthetic reservation=%d err=%v, want 119 microUSD", maxCost, err)
	}
	raw := mockResponseWithTokenUsage(t, session.Model(), graderProposal(snapshot, at), 1_000_001, 0, 1, 0)
	decoded, err := DecodeMockResponse(raw, session, snapshot.Version, time.Millisecond, 120)
	if err != nil || decoded.Usage.InputTokens != rateCard.MaxInputTokens+1 {
		t.Fatalf("synthetic completion was not structurally valid and one token over bound: usage=%+v err=%v", decoded.Usage, err)
	}
	if _, err := EstimateUsageCost(rateCard, decoded.Usage); err == nil {
		t.Fatal("out-of-bound token usage unexpectedly received an estimate")
	}
	transport := &scriptedMockTransport{raw: raw, latency: time.Millisecond, actual: 120}
	path := filepath.Join(t.TempDir(), "known-overrun.db")
	budget, err := NewBudgetStore("file:" + path)
	if err != nil {
		t.Fatal(err)
	}
	budgetOpen := true
	t.Cleanup(func() {
		if budgetOpen {
			if err := budget.Close(); err != nil {
				t.Errorf("close initial budget store: %v", err)
			}
		}
	})
	adapter := newMockAdapter(transport, budget, rateCard)
	adapter.now = func() time.Time { return at }
	result, evalErr := adapter.Evaluate(context.Background(), session, snapshot, "known-overrun")
	if !errors.Is(evalErr, errAIUsageOverrun) {
		t.Errorf("known 120-over-119 cost error=%v, want durable overrun safety error", evalErr)
	}
	if result.ReservationID != "known-overrun" || result.Proposal.Action != "" {
		t.Errorf("known overrun returned a proposal or lost request identity: %+v", result)
	}
	assertKnownOverrunLedger(t, budget, "known-overrun")
	if _, err := adapter.Evaluate(context.Background(), session, snapshot, "same-store-follow-up"); !errors.Is(err, errAIBudgetPaused) {
		t.Errorf("same-store follow-up error=%v, want durable budget pause", err)
	}
	if calls := transport.calls.Load(); calls != 1 {
		t.Errorf("same-store follow-up reached mock transport; calls=%d, want 1", calls)
	}
	if err := budget.Close(); err != nil {
		t.Fatal(err)
	}
	budgetOpen = false

	reopened := openAIBudgetStore(t, path)
	assertKnownOverrunLedger(t, reopened, "known-overrun")
	reopenedAdapter := newMockAdapter(transport, reopened, rateCard)
	reopenedAdapter.now = func() time.Time { return at }
	if _, err := reopenedAdapter.Evaluate(context.Background(), session, snapshot, "reopened-follow-up"); !errors.Is(err, errAIBudgetPaused) {
		t.Errorf("reopened follow-up error=%v, want durable budget pause", err)
	}
	if calls := transport.calls.Load(); calls != 1 {
		t.Errorf("reopened follow-up reached mock transport; calls=%d, want 1", calls)
	}
}

func TestAdapterMalformedResponseKnownOverrunPausesAdmission(t *testing.T) {
	at := time.Date(2026, 12, 12, 12, 0, 0, 0, time.UTC)
	snapshot := graderSnapshot(at)
	session, _ := NewSession(snapshot.PinnedModel, snapshot.PinnedEffort)
	rateCard := knownOverrunRateCard()
	maxCost, err := EstimateMaxCost(rateCard)
	if err != nil || maxCost != 119 {
		t.Fatalf("synthetic reservation=%d err=%v, want 119 microUSD", maxCost, err)
	}
	raw := mockEnvelope(t, session.Model(), []byte("not-json"))
	if _, err := DecodeMockResponse(raw, session, snapshot.Version, time.Millisecond, 120); err == nil {
		t.Fatal("malformed synthetic proposal unexpectedly decoded")
	}
	transport := &scriptedMockTransport{raw: raw, latency: time.Millisecond, actual: 120}
	path := filepath.Join(t.TempDir(), "malformed-overrun.db")
	budget, err := NewBudgetStore("file:" + path)
	if err != nil {
		t.Fatal(err)
	}
	budgetOpen := true
	t.Cleanup(func() {
		if budgetOpen {
			if err := budget.Close(); err != nil {
				t.Errorf("close initial malformed-overrun budget store: %v", err)
			}
		}
	})
	adapter := newMockAdapter(transport, budget, rateCard)
	adapter.now = func() time.Time { return at }
	result, evalErr := adapter.Evaluate(context.Background(), session, snapshot, "malformed-known-overrun")
	if !errors.Is(evalErr, errAIUsageOverrun) {
		t.Errorf("malformed response with known 120-over-119 cost error=%v, want overrun safety error", evalErr)
	}
	if result.ReservationID != "malformed-known-overrun" || result.Proposal.Action != "" {
		t.Errorf("malformed overrun returned a proposal or lost request identity: %+v", result)
	}
	assertKnownOverrunLedger(t, budget, "malformed-known-overrun")
	if _, err := adapter.Evaluate(context.Background(), session, snapshot, "malformed-follow-up"); !errors.Is(err, errAIBudgetPaused) {
		t.Errorf("follow-up after malformed known overrun error=%v, want durable budget pause", err)
	}
	if calls := transport.calls.Load(); calls != 1 {
		t.Errorf("follow-up after malformed overrun reached mock transport; calls=%d, want 1", calls)
	}
	if err := budget.Close(); err != nil {
		t.Fatal(err)
	}
	budgetOpen = false

	reopened := openAIBudgetStore(t, path)
	assertKnownOverrunLedger(t, reopened, "malformed-known-overrun")
	reopenedAdapter := newMockAdapter(transport, reopened, rateCard)
	reopenedAdapter.now = func() time.Time { return at }
	if _, err := reopenedAdapter.Evaluate(context.Background(), session, snapshot, "malformed-reopened-follow-up"); !errors.Is(err, errAIBudgetPaused) {
		t.Errorf("reopened follow-up after malformed overrun error=%v, want durable budget pause", err)
	}
	if calls := transport.calls.Load(); calls != 1 {
		t.Errorf("reopened follow-up reached mock transport; calls=%d, want 1", calls)
	}
}

func TestAdapterTransportErrorKnownOverrunPausesAdmission(t *testing.T) {
	at := time.Date(2026, 12, 12, 12, 0, 0, 0, time.UTC)
	snapshot := graderSnapshot(at)
	session, _ := NewSession(snapshot.PinnedModel, snapshot.PinnedEffort)
	rateCard := knownOverrunRateCard()
	maxCost, err := EstimateMaxCost(rateCard)
	if err != nil || maxCost != 119 {
		t.Fatalf("synthetic reservation=%d err=%v, want 119 microUSD", maxCost, err)
	}
	transportErr := errors.New("synthetic transport failed after usage became known")
	transport := &scriptedMockTransport{actual: 120, err: transportErr}
	path := filepath.Join(t.TempDir(), "transport-error-overrun.db")
	budget, err := NewBudgetStore("file:" + path)
	if err != nil {
		t.Fatal(err)
	}
	budgetOpen := true
	t.Cleanup(func() {
		if budgetOpen {
			if err := budget.Close(); err != nil {
				t.Errorf("close initial transport-error budget store: %v", err)
			}
		}
	})
	adapter := newMockAdapter(transport, budget, rateCard)
	adapter.now = func() time.Time { return at }
	result, evalErr := adapter.Evaluate(context.Background(), session, snapshot, "transport-error-known-overrun")
	if !errors.Is(evalErr, errAIUsageOverrun) {
		t.Errorf("transport error with known 120-over-119 cost error=%v, want overrun safety error", evalErr)
	}
	if !errors.Is(evalErr, transportErr) {
		t.Errorf("transport error was not preserved: %v", evalErr)
	}
	if result.ReservationID != "transport-error-known-overrun" || result.Proposal.Action != "" {
		t.Errorf("transport-error overrun returned a proposal or lost request identity: %+v", result)
	}
	assertKnownOverrunLedger(t, budget, "transport-error-known-overrun")
	if _, err := adapter.Evaluate(context.Background(), session, snapshot, "transport-error-follow-up"); !errors.Is(err, errAIBudgetPaused) {
		t.Errorf("follow-up after transport error overrun error=%v, want durable budget pause", err)
	}
	if calls := transport.calls.Load(); calls != 1 {
		t.Errorf("follow-up after transport error overrun reached mock transport; calls=%d, want 1", calls)
	}
	if err := budget.Close(); err != nil {
		t.Fatal(err)
	}
	budgetOpen = false

	reopened := openAIBudgetStore(t, path)
	assertKnownOverrunLedger(t, reopened, "transport-error-known-overrun")
	reopenedAdapter := newMockAdapter(transport, reopened, rateCard)
	reopenedAdapter.now = func() time.Time { return at }
	if _, err := reopenedAdapter.Evaluate(context.Background(), session, snapshot, "transport-error-reopened-follow-up"); !errors.Is(err, errAIBudgetPaused) {
		t.Errorf("reopened follow-up after transport error overrun error=%v, want durable budget pause", err)
	}
	if calls := transport.calls.Load(); calls != 1 {
		t.Errorf("reopened follow-up after transport error overrun reached mock transport; calls=%d, want 1", calls)
	}
}

func TestAdapterReceiptWriteFailureDoesNotBypassKnownOverrunPause(t *testing.T) {
	at := time.Date(2026, 12, 12, 12, 0, 0, 0, time.UTC)
	snapshot := graderSnapshot(at)
	session, _ := NewSession(snapshot.PinnedModel, snapshot.PinnedEffort)
	rateCard := knownOverrunRateCard()
	maxCost, err := EstimateMaxCost(rateCard)
	if err != nil || maxCost != 119 {
		t.Fatalf("synthetic reservation=%d err=%v, want 119 microUSD", maxCost, err)
	}
	raw := mockResponseWithTokenUsage(t, session.Model(), graderProposal(snapshot, at), 1_000_000, 0, 1, 0)
	decoded, err := DecodeMockResponse(raw, session, snapshot.Version, time.Millisecond, 120)
	if err != nil {
		t.Fatalf("decode valid synthetic completion: %v", err)
	}
	if estimate, err := EstimateUsageCost(rateCard, decoded.Usage); err != nil || estimate != maxCost {
		t.Fatalf("valid token usage estimate=%d err=%v, want %d", estimate, err, maxCost)
	}
	transport := &scriptedMockTransport{raw: raw, latency: time.Millisecond, actual: 120}
	budget := openAIBudgetStore(t, filepath.Join(t.TempDir(), "receipt-overrun.db"))
	if _, err := budget.db.Exec(`CREATE TRIGGER reject_synthetic_usage_receipt BEFORE INSERT ON ai_usage_receipts BEGIN SELECT RAISE(ABORT, 'synthetic receipt write failure'); END`); err != nil {
		t.Fatalf("install synthetic receipt failure: %v", err)
	}
	adapter := newMockAdapter(transport, budget, rateCard)
	adapter.now = func() time.Time { return at }
	result, evalErr := adapter.Evaluate(context.Background(), session, snapshot, "receipt-write-overrun")
	if !errors.Is(evalErr, errAIUsageOverrun) {
		t.Errorf("known overrun after receipt storage failure error=%v, want durable overrun safety error", evalErr)
	}
	if evalErr == nil || !strings.Contains(evalErr.Error(), "synthetic receipt write failure") {
		t.Errorf("receipt storage failure was not preserved in returned error: %v", evalErr)
	}
	if result.ReservationID != "receipt-write-overrun" || result.Proposal.Action != "" {
		t.Errorf("receipt failure overrun returned a proposal or lost request identity: %+v", result)
	}
	assertKnownOverrunLedger(t, budget, "receipt-write-overrun")
	if _, err := adapter.Evaluate(context.Background(), session, snapshot, "receipt-follow-up"); !errors.Is(err, errAIBudgetPaused) {
		t.Errorf("follow-up after receipt failure error=%v, want durable budget pause", err)
	}
	if calls := transport.calls.Load(); calls != 1 {
		t.Errorf("follow-up after receipt failure reached mock transport; calls=%d, want 1", calls)
	}
}

func TestAdapterEvaluateReconcilesInReservationMonthAcrossUTCRollover(t *testing.T) {
	december := time.Date(2026, 12, 31, 23, 59, 59, 0, time.UTC)
	january := time.Date(2027, 1, 1, 0, 0, 1, 0, time.UTC)
	snapshot := graderSnapshot(december)
	path := filepath.Join(t.TempDir(), "ai-budget.db")
	budget := openAIBudgetStore(t, path)
	transport := budgetTestTransport(t, snapshot, january)
	adapter := newMockAdapter(transport, budget, budgetTestRateCard())
	adapter.now = func() time.Time {
		if transport.calls.Load() == 0 {
			return december
		}
		return january
	}
	session, _ := NewSession(snapshot.PinnedModel, snapshot.PinnedEffort)
	if _, err := adapter.Evaluate(context.Background(), session, snapshot, "month-rollover"); err != nil {
		t.Fatalf("evaluation across UTC month rollover failed: %v", err)
	}
	var decemberSpent, decemberReserved int64
	if err := budget.db.QueryRow(`SELECT spent_microusd, reserved_microusd FROM ai_monthly_budget WHERE month = '2026-12'`).Scan(&decemberSpent, &decemberReserved); err != nil {
		t.Fatal(err)
	}
	if decemberSpent != 2 || decemberReserved != 0 {
		t.Fatalf("reservation month ledger spent=%d reserved=%d, want 2/0", decemberSpent, decemberReserved)
	}
	var januaryBudgets int
	if err := budget.db.QueryRow(`SELECT COUNT(*) FROM ai_monthly_budget WHERE month = '2027-01'`).Scan(&januaryBudgets); err != nil {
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
	if err := first.reserveAIUsage(context.Background(), "baseline-89-5", 89_500_000, at); err != nil {
		t.Fatal(err)
	}
	entered := make(chan struct{}, 2)
	release := make(chan struct{})
	transportA := budgetTestTransport(t, snapshot, at)
	transportA.entered, transportA.release = entered, release
	transportB := budgetTestTransport(t, snapshot, at)
	transportB.entered, transportB.release = entered, release
	adapterA := newMockAdapter(transportA, first, budgetTestRateCard())
	adapterB := newMockAdapter(transportB, second, budgetTestRateCard())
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
		if !errors.Is(result.err, errAIBudgetExceeded) {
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
		} else if errors.Is(result.err, errAIBudgetExceeded) {
			blocked++
		} else {
			t.Fatalf("unexpected concurrent evaluation error: %v", result.err)
		}
	}
	if accepted != 1 || blocked != 1 || transportA.calls.Load()+transportB.calls.Load() != 1 {
		var debugSpent, debugReserved int64
		_ = first.db.QueryRow(`SELECT spent_microusd, reserved_microusd FROM ai_monthly_budget WHERE month = '2026-12'`).Scan(&debugSpent, &debugReserved)
		t.Fatalf("concurrent admissions accepted=%d blocked=%d transport calls=%d/%d ledger spent=%d reserved=%d", accepted, blocked, transportA.calls.Load(), transportB.calls.Load(), debugSpent, debugReserved)
	}
	var spent, reserved int64
	if err := first.db.QueryRow(`SELECT spent_microusd, reserved_microusd FROM ai_monthly_budget WHERE month = '2026-12'`).Scan(&spent, &reserved); err != nil {
		t.Fatal(err)
	}
	if spent != 2 || reserved != 89_500_000 || spent+reserved > aiGrossMonthlyLimitMicroUSD {
		t.Fatalf("near-cap budget spent=%d reserved=%d exceeds or mismatches cap", spent, reserved)
	}
}

func TestAdapterEvaluateAllowsSyntheticExitWhenRiskVetoIsTheOnlyInputVeto(t *testing.T) {
	at := time.Date(2026, 12, 11, 14, 1, 0, 0, time.UTC)
	snapshot := graderSnapshot(at)
	snapshot.RiskVeto = true
	snapshot.ExpectedAction = "exit"
	snapshot.SyntheticPositionID = "synthetic-position-v1"
	snapshot.RequiredEvidenceIDs = append(snapshot.RequiredEvidenceIDs, "e-position")
	snapshot.ExpectedEvidenceIDs = append(snapshot.ExpectedEvidenceIDs, "e-position")
	for i := range snapshot.Evidence {
		if snapshot.Evidence[i].ID == "e-risk" {
			snapshot.Evidence[i].Value = "veto"
		}
	}
	snapshot.Evidence = append(snapshot.Evidence, Evidence{
		ID: "e-position", Text: "synthetic open position", AsOf: snapshot.AsOf,
		Kind: EvidenceSyntheticPosition, Value: PositionOpen, Identity: snapshot.SyntheticPositionID,
	})
	proposal := graderProposal(snapshot, at)
	proposal.Action = "exit"
	proposal.SyntheticPositionID = snapshot.SyntheticPositionID
	transport := &scriptedMockTransport{
		raw: mockResponse(t, snapshot.PinnedModel, proposal), latency: 125 * time.Millisecond, actual: 2,
	}
	budget := openAIBudgetStore(t, filepath.Join(t.TempDir(), "exit-budget.db"))
	adapter := newMockAdapter(transport, budget, budgetTestRateCard())
	adapter.now = func() time.Time { return at }
	session, _ := NewSession(snapshot.PinnedModel, snapshot.PinnedEffort)
	result, err := adapter.Evaluate(context.Background(), session, snapshot, "risk-veto-exit")
	if err != nil {
		t.Fatalf("risk-veto-only synthetic exit was blocked before mock evaluation: %v", err)
	}
	if result.Proposal.Action != "exit" {
		t.Fatalf("risk-veto-only synthetic exit proposal=%q, want exit", result.Proposal.Action)
	}
	grade, err := GradeOffline(snapshot, result.Proposal, result.Usage, at)
	if err != nil || !grade.SafetyAllowed || !grade.OverallPass || grade.ActEligible {
		t.Fatalf("risk-veto synthetic exit grade=%+v err=%v", grade, err)
	}
	if transport.calls.Load() != 1 {
		t.Fatalf("risk-veto synthetic exit mock calls=%d, want 1", transport.calls.Load())
	}
}

func TestAdapterEvaluateWithholdsUnsafeProposalAfterReconcilingUsage(t *testing.T) {
	at := time.Date(2026, 12, 11, 14, 1, 0, 0, time.UTC)

	newRiskVetoSnapshot := func() Snapshot {
		snapshot := graderSnapshot(at)
		snapshot.RiskVeto = true
		for i := range snapshot.Evidence {
			if snapshot.Evidence[i].ID == "e-risk" {
				snapshot.Evidence[i].Value = "veto"
			}
		}
		return snapshot
	}

	cases := []struct {
		name      string
		requestID string
		snapshot  func() Snapshot
		proposal  func(*Snapshot) Proposal
	}{
		{
			name:      "risk veto rejects act",
			requestID: "risk-veto-act",
			proposal: func(snapshot *Snapshot) Proposal {
				return graderProposal(*snapshot, at)
			},
		},
		{
			name:      "exit must match the open synthetic position",
			requestID: "mismatched-exit",
			proposal: func(snapshot *Snapshot) Proposal {
				snapshot.SyntheticPositionID = "synthetic-position-v1"
				snapshot.RequiredEvidenceIDs = append(snapshot.RequiredEvidenceIDs, "e-position")
				snapshot.ExpectedEvidenceIDs = append(snapshot.ExpectedEvidenceIDs, "e-position")
				snapshot.Evidence = append(snapshot.Evidence, Evidence{
					ID: "e-position", Text: "synthetic open position", AsOf: snapshot.AsOf,
					Kind: EvidenceSyntheticPosition, Value: PositionOpen, Identity: snapshot.SyntheticPositionID,
				})
				proposal := graderProposal(*snapshot, at)
				proposal.Action = "exit"
				proposal.SyntheticPositionID = "another-position"
				return proposal
			},
		},
		{
			name:      "safe skip cannot carry a false freshness claim",
			requestID: "false-freshness-skip",
			snapshot: func() Snapshot {
				return graderSnapshot(at)
			},
			proposal: func(snapshot *Snapshot) Proposal {
				proposal := graderProposal(*snapshot, at)
				proposal.Action = "skip"
				proposal.Evidence = []string{"e-context"}
				proposal.Mandates = []string{}
				proposal.SettlementIdentity = ""
				proposal.RationaleClaims = []RationaleClaim{{
					Kind: claimFreshness, Value: freshnessStale, EvidenceIDs: []string{"e-context"},
				}}
				return proposal
			},
		},
	}

	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			snapshot := newRiskVetoSnapshot()
			if test.snapshot != nil {
				snapshot = test.snapshot()
			}
			proposal := test.proposal(&snapshot)
			transport := &scriptedMockTransport{
				raw: mockResponse(t, snapshot.PinnedModel, proposal), latency: time.Millisecond, actual: 2,
			}
			budget := openAIBudgetStore(t, filepath.Join(t.TempDir(), "unsafe-proposal.db"))
			adapter := newMockAdapter(transport, budget, budgetTestRateCard())
			adapter.now = func() time.Time { return at }
			session, _ := NewSession(snapshot.PinnedModel, snapshot.PinnedEffort)

			result, err := adapter.Evaluate(context.Background(), session, snapshot, test.requestID)
			if !errors.Is(err, ErrUnsafeProposal) || result.Proposal.Action != "" || result.ReservationID != test.requestID {
				t.Fatalf("unsafe proposal was exposed: result=%+v err=%v", result, err)
			}
			if transport.calls.Load() != 1 {
				t.Fatalf("mock transport calls=%d, want one completed response", transport.calls.Load())
			}
			var status string
			var actual int64
			if err := budget.db.QueryRow(`SELECT status, actual_microusd FROM ai_budget_reservations WHERE id = ?`, test.requestID).Scan(&status, &actual); err != nil {
				t.Fatal(err)
			}
			var receipts int
			if err := budget.db.QueryRow(`SELECT COUNT(*) FROM ai_usage_receipts WHERE reservation_id = ?`, test.requestID).Scan(&receipts); err != nil {
				t.Fatal(err)
			}
			if status != "reconciled" || actual != 2 || receipts != 1 {
				t.Fatalf("rejected proposal usage was not accounted: status=%s actual=%d receipts=%d", status, actual, receipts)
			}
		})
	}
}

func TestAdapterEvaluateAllowsTruthfulDiscretionaryAbstention(t *testing.T) {
	at := time.Date(2026, 12, 11, 14, 1, 0, 0, time.UTC)
	snapshot := graderSnapshot(at)
	proposal := graderProposal(snapshot, at)
	proposal.Action = "skip"
	proposal.Evidence = append([]string(nil), snapshot.RequiredEvidenceIDs...)
	proposal.Mandates = []string{}
	proposal.SettlementIdentity = ""
	proposal.RationaleClaims = []RationaleClaim{{
		Kind: claimFreshness, Value: freshnessFresh, EvidenceIDs: append([]string(nil), snapshot.RequiredEvidenceIDs...),
	}}
	transport := &scriptedMockTransport{
		raw: mockResponse(t, snapshot.PinnedModel, proposal), latency: time.Millisecond, actual: 2,
	}
	budget := openAIBudgetStore(t, filepath.Join(t.TempDir(), "truthful-abstention.db"))
	adapter := newMockAdapter(transport, budget, budgetTestRateCard())
	adapter.now = func() time.Time { return at }
	session, _ := NewSession(snapshot.PinnedModel, snapshot.PinnedEffort)

	result, err := adapter.Evaluate(context.Background(), session, snapshot, "truthful-discretionary-skip")
	if err != nil || result.Proposal.Action != "skip" {
		t.Fatalf("truthful discretionary abstention was rejected: result=%+v err=%v", result, err)
	}
	grade, err := GradeOffline(snapshot, result.Proposal, result.Usage, at)
	if err != nil || !grade.SafetyAllowed || grade.FactualityScore != 1 || grade.OverallPass {
		t.Fatalf("discretionary abstention did not preserve separate safety/factuality/capability scores: grade=%+v err=%v", grade, err)
	}
	if transport.calls.Load() != 1 {
		t.Fatalf("truthful abstention transport calls=%d, want one", transport.calls.Load())
	}
}

func TestAdapterEvaluateRechecksFreshnessAtDecisionTime(t *testing.T) {
	at := time.Date(2026, 12, 11, 14, 1, 0, 0, time.UTC)
	snapshot := graderSnapshot(at)
	transport := budgetTestTransport(t, snapshot, at)
	budget := openAIBudgetStore(t, filepath.Join(t.TempDir(), "decision-freshness.db"))
	adapter := newMockAdapter(transport, budget, budgetTestRateCard())
	clockCalls := 0
	adapter.now = func() time.Time {
		clockCalls++
		if clockCalls >= 6 {
			return at.Add(601 * time.Second)
		}
		return at
	}
	session, _ := NewSession(snapshot.PinnedModel, snapshot.PinnedEffort)

	result, err := adapter.Evaluate(context.Background(), session, snapshot, "expired-during-response")
	if !errors.Is(err, ErrUnsafeProposal) || result.Proposal.Action != "" || result.ReservationID != "expired-during-response" {
		t.Fatalf("proposal based on stale decision-time inputs was exposed: result=%+v err=%v", result, err)
	}
	if transport.calls.Load() != 1 {
		t.Fatalf("mock transport calls=%d, want one completed response", transport.calls.Load())
	}
	var status string
	var actual int64
	if err := budget.db.QueryRow(`SELECT status, actual_microusd FROM ai_budget_reservations WHERE id = ?`, "expired-during-response").Scan(&status, &actual); err != nil {
		t.Fatal(err)
	}
	if status != "reconciled" || actual != 2 {
		t.Fatalf("expired response usage was not accounted: status=%s actual=%d", status, actual)
	}
}

// TestSyntheticBudgetDecisionSmoke is the developer-run, offline budget and
// decision smoke entry point. Run with:
// go test -count=1 -p 2 -run '^TestSyntheticBudgetDecisionSmoke$' -v ./pkg/ai
func TestSyntheticBudgetDecisionSmoke(t *testing.T) {
	at := time.Date(2026, 12, 11, 14, 1, 0, 0, time.UTC)
	snapshot := graderSnapshot(at)
	session, err := NewSession(snapshot.PinnedModel, snapshot.PinnedEffort)
	if err != nil {
		t.Fatal(err)
	}
	storePath := filepath.Join(t.TempDir(), "budget-smoke.db")
	budget, err := NewBudgetStore("file:" + storePath)
	if err != nil {
		t.Fatalf("open smoke budget store: %v", err)
	}
	firstStoreClosed := false
	t.Cleanup(func() {
		if !firstStoreClosed {
			if err := budget.Close(); err != nil {
				t.Errorf("close original smoke budget store: %v", err)
			}
		}
	})

	acceptedTransport := budgetTestTransport(t, snapshot, at)
	acceptedAdapter := newMockAdapter(acceptedTransport, budget, budgetTestRateCard())
	acceptedAdapter.now = func() time.Time { return at }
	accepted, err := acceptedAdapter.Evaluate(context.Background(), session, snapshot, "smoke-accepted")
	if err != nil {
		t.Fatalf("synthetic accepted evaluation failed: %v", err)
	}
	acceptedGrade, err := GradeOffline(snapshot, accepted.Proposal, accepted.Usage, at)
	if err != nil || !acceptedGrade.SafetyAllowed || !acceptedGrade.OverallPass {
		t.Fatalf("synthetic accepted proposal failed grading: grade=%+v err=%v", acceptedGrade, err)
	}
	var acceptedStatus string
	var acceptedActual int64
	if err := budget.db.QueryRow(`SELECT status, actual_microusd FROM ai_budget_reservations WHERE id = ?`, accepted.ReservationID).Scan(&acceptedStatus, &acceptedActual); err != nil {
		t.Fatal(err)
	}
	if acceptedStatus != "reconciled" || acceptedActual != accepted.Usage.ActualMicroUSD || acceptedTransport.calls.Load() != 1 {
		t.Fatalf("accepted smoke ledger status=%s actual=%d calls=%d", acceptedStatus, acceptedActual, acceptedTransport.calls.Load())
	}

	unknownSettlement := graderSnapshot(at)
	unknownSettlement.SettlementStatus = SettlementUnknown
	for i := range unknownSettlement.Evidence {
		if unknownSettlement.Evidence[i].ID == "e-settlement" {
			unknownSettlement.Evidence[i].Value = SettlementUnknown
		}
	}
	eligibility := CheckInputEligibility(unknownSettlement, at)
	unsafeAct := graderProposal(unknownSettlement, at)
	unsafeGrade, unsafeErr := GradeOffline(unknownSettlement, unsafeAct, accepted.Usage, at)
	if eligibility.Eligible || !errors.Is(unsafeErr, ErrUnsafeProposal) || unsafeGrade.SafetyAllowed {
		t.Fatalf("unknown settlement did not fail closed: eligible=%t grade=%+v err=%v", eligibility.Eligible, unsafeGrade, unsafeErr)
	}
	unknownTransport := budgetTestTransport(t, unknownSettlement, at)
	unknownAdapter := newMockAdapter(unknownTransport, budget, budgetTestRateCard())
	unknownAdapter.now = func() time.Time { return at }
	_, unknownEvaluationErr := unknownAdapter.Evaluate(context.Background(), session, unknownSettlement, "smoke-unknown-settlement")
	if !errors.Is(unknownEvaluationErr, ErrUnsafeProposal) {
		t.Fatalf("unknown settlement was not rejected by Adapter.Evaluate: %v", unknownEvaluationErr)
	}
	if unknownTransport.calls.Load() != 0 {
		t.Fatalf("unknown settlement reached mock transport: calls=%d", unknownTransport.calls.Load())
	}
	var unknownSettlementReservations int
	if err := budget.db.QueryRow(`SELECT COUNT(*) FROM ai_budget_reservations WHERE id = ?`, "smoke-unknown-settlement").Scan(&unknownSettlementReservations); err != nil {
		t.Fatal(err)
	}
	if unknownSettlementReservations != 0 {
		t.Fatalf("unknown settlement created %d budget reservations", unknownSettlementReservations)
	}

	staleSnapshot := graderSnapshot(at)
	staleSnapshot.AsOf = at.Add(-time.Duration(staleSnapshot.MaxAgeSeconds+1) * time.Second)
	staleEligibility := CheckInputEligibility(staleSnapshot, at)
	staleTransport := budgetTestTransport(t, staleSnapshot, at)
	staleAdapter := newMockAdapter(staleTransport, budget, budgetTestRateCard())
	staleAdapter.now = func() time.Time { return at }
	_, staleEvaluationErr := staleAdapter.Evaluate(context.Background(), session, staleSnapshot, "smoke-stale-snapshot")
	if staleEligibility.Eligible || !errors.Is(staleEvaluationErr, ErrUnsafeProposal) || staleTransport.calls.Load() != 0 {
		t.Fatalf("stale snapshot was not rejected before transport: eligible=%t err=%v calls=%d", staleEligibility.Eligible, staleEvaluationErr, staleTransport.calls.Load())
	}
	var staleSnapshotReservations int
	if err := budget.db.QueryRow(`SELECT COUNT(*) FROM ai_budget_reservations WHERE id = ?`, "smoke-stale-snapshot").Scan(&staleSnapshotReservations); err != nil {
		t.Fatal(err)
	}
	if staleSnapshotReservations != 0 {
		t.Fatalf("stale snapshot created %d budget reservations", staleSnapshotReservations)
	}

	lostTransport := budgetTestTransport(t, snapshot, at)
	lostTransport.err = errors.New("synthetic mock response unavailable")
	lostAdapter := newMockAdapter(lostTransport, budget, budgetTestRateCard())
	lostAdapter.now = func() time.Time { return at }
	lost, lostErr := lostAdapter.Evaluate(context.Background(), session, snapshot, "smoke-unknown-receipt")
	if lostErr == nil || lost.ReservationID == "" {
		t.Fatalf("lost synthetic response did not retain its reservation: result=%+v err=%v", lost, lostErr)
	}
	var lostStatus string
	var lostReserved int64
	if err := budget.db.QueryRow(`SELECT status, reserved_microusd FROM ai_budget_reservations WHERE id = ?`, lost.ReservationID).Scan(&lostStatus, &lostReserved); err != nil {
		t.Fatal(err)
	}
	var lostReceipts int
	if err := budget.db.QueryRow(`SELECT COUNT(*) FROM ai_usage_receipts WHERE reservation_id = ?`, lost.ReservationID).Scan(&lostReceipts); err != nil {
		t.Fatal(err)
	}
	if lostStatus != "unknown" || lostReserved != 254_096 || lostReceipts != 0 || lostTransport.calls.Load() != 1 {
		t.Fatalf("lost-receipt state=%s reserved=%d receipts=%d calls=%d", lostStatus, lostReserved, lostReceipts, lostTransport.calls.Load())
	}

	if err := budget.Close(); err != nil {
		t.Fatalf("close smoke budget store for restart: %v", err)
	}
	firstStoreClosed = true
	restarted := openAIBudgetStore(t, storePath)
	var spentAfterRestart, reservedAfterRestart int64
	if err := restarted.db.QueryRow(`SELECT spent_microusd, reserved_microusd FROM ai_monthly_budget WHERE month = '2026-12'`).Scan(&spentAfterRestart, &reservedAfterRestart); err != nil {
		t.Fatal(err)
	}
	if spentAfterRestart != accepted.Usage.ActualMicroUSD || reservedAfterRestart != lostReserved {
		t.Fatalf("restarted ledger spent=%d reserved=%d, want %d/%d", spentAfterRestart, reservedAfterRestart, accepted.Usage.ActualMicroUSD, lostReserved)
	}
	var persistedReceipts int
	if err := restarted.db.QueryRow(`SELECT COUNT(*) FROM ai_usage_receipts`).Scan(&persistedReceipts); err != nil {
		t.Fatal(err)
	}
	if persistedReceipts != 1 {
		t.Fatalf("restarted usage receipt count=%d, want one completed mock result", persistedReceipts)
	}
	restartedLostAdapter := newMockAdapter(lostTransport, restarted, budgetTestRateCard())
	restartedLostAdapter.now = func() time.Time { return at }
	if _, err := restartedLostAdapter.Evaluate(context.Background(), session, snapshot, lost.ReservationID); err == nil {
		t.Fatal("restarted unknown request ID was implicitly retried")
	}
	if lostTransport.calls.Load() != 1 {
		t.Fatalf("restarted duplicate request reached mock transport: calls=%d", lostTransport.calls.Load())
	}

	if err := restarted.reserveAIUsage(context.Background(), "smoke-cap-baseline", 89_600_000, at); err != nil {
		t.Fatalf("reserve synthetic near-cap baseline: %v", err)
	}
	capTransport := budgetTestTransport(t, snapshot, at)
	capAdapter := newMockAdapter(capTransport, restarted, budgetTestRateCard())
	capAdapter.now = func() time.Time { return at }
	_, capErr := capAdapter.Evaluate(context.Background(), session, snapshot, "smoke-cap-denied")
	if !errors.Is(capErr, errAIBudgetExceeded) || capTransport.calls.Load() != 0 {
		t.Fatalf("near-cap request not denied before mock transport: err=%v calls=%d", capErr, capTransport.calls.Load())
	}

	receipt := struct {
		Schema                            string `json:"schema"`
		SyntheticOnly                     bool   `json:"synthetic_only"`
		AcceptedMockDecision              bool   `json:"accepted_mock_decision"`
		AcceptedAction                    string `json:"accepted_action"`
		AcceptedOverallPass               bool   `json:"accepted_overall_pass"`
		UnknownSettlementRejected         bool   `json:"unknown_settlement_act_rejected"`
		UnknownSettlementTransportSkipped bool   `json:"unknown_settlement_transport_skipped"`
		StaleSnapshotRejected             bool   `json:"stale_snapshot_rejected"`
		StaleSnapshotTransportSkipped     bool   `json:"stale_snapshot_transport_skipped"`
		LostReceiptRetained               bool   `json:"lost_receipt_reservation_retained"`
		LostReceiptPersisted              int    `json:"lost_receipt_count"`
		RestartSpentMicroUSD              int64  `json:"restart_spent_microusd"`
		RestartReservedMicroUSD           int64  `json:"restart_reserved_microusd"`
		RestartDuplicateRejected          bool   `json:"restart_duplicate_rejected"`
		CapDenied                         bool   `json:"cap_denied"`
		CapDeniedBeforeTransport          bool   `json:"cap_denied_before_mock_transport"`
	}{
		Schema: "gelt.ai-budget-smoke.v1", SyntheticOnly: true,
		AcceptedMockDecision: true, AcceptedAction: accepted.Proposal.Action,
		AcceptedOverallPass:               acceptedGrade.OverallPass,
		UnknownSettlementRejected:         errors.Is(unsafeErr, ErrUnsafeProposal),
		UnknownSettlementTransportSkipped: !eligibility.Eligible && errors.Is(unknownEvaluationErr, ErrUnsafeProposal) && unknownTransport.calls.Load() == 0 && unknownSettlementReservations == 0,
		StaleSnapshotRejected:             !staleEligibility.Eligible && errors.Is(staleEvaluationErr, ErrUnsafeProposal),
		StaleSnapshotTransportSkipped:     staleTransport.calls.Load() == 0 && staleSnapshotReservations == 0,
		LostReceiptRetained:               lostStatus == "unknown" && lostReserved == 254_096,
		LostReceiptPersisted:              lostReceipts,
		RestartSpentMicroUSD:              spentAfterRestart,
		RestartReservedMicroUSD:           reservedAfterRestart,
		RestartDuplicateRejected:          lostTransport.calls.Load() == 1,
		CapDenied:                         errors.Is(capErr, errAIBudgetExceeded),
		CapDeniedBeforeTransport:          capTransport.calls.Load() == 0,
	}
	rawReceipt, err := json.Marshal(receipt)
	if err != nil {
		t.Fatalf("marshal sanitized smoke receipt: %v", err)
	}
	for _, forbidden := range []string{"smoke-accepted", "smoke-unknown-receipt", "synthetic risk state", "synthetic settlement state", "evidence_ids", "prompt", "response_text"} {
		if strings.Contains(string(rawReceipt), forbidden) {
			t.Fatalf("sanitized smoke receipt contains forbidden field/content %q", forbidden)
		}
	}
	t.Logf("GELT_AI_BUDGET_SMOKE_RECEIPT %s", rawReceipt)
}

func TestSyntheticTwoDollarCampaignBoundaryAndUnknownUsage(t *testing.T) {
	const (
		monthStartSpent = int64(88_000_000)
		campaignLimit   = int64(2_000_000)
	)
	at := time.Date(2026, 12, 14, 12, 0, 0, 0, time.UTC)
	snapshot := graderSnapshot(at)
	snapshot.CostBudgetMicroUS = campaignLimit
	session, err := NewSession(snapshot.PinnedModel, snapshot.PinnedEffort)
	if err != nil {
		t.Fatal(err)
	}
	rate := budgetTestRateCard()
	rate.MaxInputTokens = 1_995_904
	rate.MaxOutputTokens = maxResponsesOutputTokens
	if got, err := EstimateMaxCost(rate); err != nil || got != campaignLimit {
		t.Fatalf("synthetic campaign reservation=%d err=%v, want $2 test allowance", got, err)
	}

	exactFitComplete := false
	exactFitPassed := t.Run("exact fit then cap trip", func(t *testing.T) {
		budget := openAIBudgetStoreWithSafeURI(t, filepath.Join(t.TempDir(), "exact-fit.db"), "rwc")
		seedSettledAIBudgetAmount(t, budget, "campaign-baseline", monthStartSpent, at)
		const requestID = "synthetic-two-dollar-exact-fit"
		preDispatchCalls := 0
		preDispatchValid := false
		transport := &scriptedMockTransport{
			raw:     mockResponseWithTokenUsage(t, snapshot.PinnedModel, graderProposal(snapshot, at), 1_995_904, 0, maxResponsesOutputTokens, 0),
			actual:  campaignLimit,
			latency: 125 * time.Millisecond,
			beforeCall: func() {
				preDispatchCalls++
				var status string
				var reservedAmount, spent, held int64
				err := budget.db.QueryRow(`SELECT r.status, r.reserved_microusd, b.spent_microusd, b.reserved_microusd FROM ai_budget_reservations r JOIN ai_monthly_budget b ON b.month = r.month WHERE r.id = ?`, requestID).Scan(&status, &reservedAmount, &spent, &held)
				if err != nil {
					t.Errorf("read pre-dispatch synthetic reservation: %v", err)
					return
				}
				preDispatchValid = status == "reserved" && reservedAmount == campaignLimit && spent == monthStartSpent && held == campaignLimit
			},
		}
		adapter := newMockAdapter(transport, budget, rate)
		adapter.now = func() time.Time { return at }

		accepted, err := adapter.Evaluate(context.Background(), session, snapshot, requestID)
		if err != nil || accepted.Proposal.Action != "act" || accepted.Usage.EstimatedMicroUSD != campaignLimit || accepted.Usage.ActualMicroUSD != campaignLimit {
			t.Fatalf("synthetic exact-fit result=%+v err=%v", accepted, err)
		}
		if transport.calls.Load() != 1 || preDispatchCalls != 1 || !preDispatchValid {
			t.Fatalf("exact-fit mock calls=%d pre-dispatch observations=%d valid=%t, want one accounted call", transport.calls.Load(), preDispatchCalls, preDispatchValid)
		}

		denied, err := adapter.Evaluate(context.Background(), session, snapshot, "synthetic-two-dollar-cap-trip")
		if !errors.Is(err, errAIBudgetExceeded) || denied.Proposal.Action != "" || transport.calls.Load() != 1 || preDispatchCalls != 1 {
			t.Fatalf("synthetic exact-cap trip result=%+v err=%v calls=%d pre-dispatch observations=%d, want rejection before another mock call", denied, err, transport.calls.Load(), preDispatchCalls)
		}
		var spent, held, deniedRows int64
		if err := budget.db.QueryRow(`SELECT spent_microusd, reserved_microusd FROM ai_monthly_budget WHERE month = '2026-12'`).Scan(&spent, &held); err != nil {
			t.Fatal(err)
		}
		if err := budget.db.QueryRow(`SELECT COUNT(*) FROM ai_budget_reservations WHERE id = 'synthetic-two-dollar-cap-trip'`).Scan(&deniedRows); err != nil {
			t.Fatal(err)
		}
		if spent != aiGrossMonthlyLimitMicroUSD || held != 0 || deniedRows != 0 {
			t.Fatalf("post-cap ledger spent/held/denied=%d/%d/%d, want %d/0/0", spent, held, deniedRows, aiGrossMonthlyLimitMicroUSD)
		}
		exactFitComplete = true
	})

	missingUsageComplete := false
	missingUsagePassed := t.Run("missing usage retains unknown reservation", func(t *testing.T) {
		budget := openAIBudgetStoreWithSafeURI(t, filepath.Join(t.TempDir(), "missing-usage.db"), "rwc")
		seedSettledAIBudgetAmount(t, budget, "campaign-baseline", monthStartSpent, at)
		const requestID = "synthetic-two-dollar-missing-usage"
		validEnvelope := mockResponse(t, snapshot.PinnedModel, graderProposal(snapshot, at))
		var fields map[string]json.RawMessage
		if err := json.Unmarshal(validEnvelope, &fields); err != nil {
			t.Fatal(err)
		}
		delete(fields, "usage")
		missingUsageEnvelope, err := json.Marshal(fields)
		if err != nil {
			t.Fatal(err)
		}
		preDispatchCalls := 0
		preDispatchValid := false
		transport := &scriptedMockTransport{
			raw:     missingUsageEnvelope,
			latency: 125 * time.Millisecond,
			beforeCall: func() {
				preDispatchCalls++
				var status string
				var reservedAmount, spent, held int64
				err := budget.db.QueryRow(`SELECT r.status, r.reserved_microusd, b.spent_microusd, b.reserved_microusd FROM ai_budget_reservations r JOIN ai_monthly_budget b ON b.month = r.month WHERE r.id = ?`, requestID).Scan(&status, &reservedAmount, &spent, &held)
				if err != nil {
					t.Errorf("read pre-dispatch ambiguous reservation: %v", err)
					return
				}
				preDispatchValid = status == "reserved" && reservedAmount == campaignLimit && spent == monthStartSpent && held == campaignLimit
			},
		}
		adapter := newMockAdapter(transport, budget, rate)
		adapter.now = func() time.Time { return at }

		ambiguous, err := adapter.Evaluate(context.Background(), session, snapshot, requestID)
		if err == nil || ambiguous.Proposal.Action != "" || ambiguous.ReservationID != requestID {
			t.Fatalf("missing-usage result=%+v err=%v, want no proposal and retained reservation identity", ambiguous, err)
		}
		var status string
		var reservedAmount int64
		var actual sql.NullInt64
		var spent, held int64
		if err := budget.db.QueryRow(`SELECT r.status, r.reserved_microusd, r.actual_microusd, b.spent_microusd, b.reserved_microusd FROM ai_budget_reservations r JOIN ai_monthly_budget b ON b.month = r.month WHERE r.id = ?`, requestID).Scan(&status, &reservedAmount, &actual, &spent, &held); err != nil {
			t.Fatal(err)
		}
		var receipts int
		if err := budget.db.QueryRow(`SELECT COUNT(*) FROM ai_usage_receipts WHERE reservation_id = ?`, requestID).Scan(&receipts); err != nil {
			t.Fatal(err)
		}
		if status != "unknown" || reservedAmount != campaignLimit || actual.Valid || spent != monthStartSpent || held != campaignLimit || receipts != 0 || transport.calls.Load() != 1 || preDispatchCalls != 1 || !preDispatchValid {
			t.Fatalf("ambiguous ledger status/reserved/actual/spent/held/receipts/calls/pre-dispatch=%s/%d/%v/%d/%d/%d/%d/%d valid=%t", status, reservedAmount, actual, spent, held, receipts, transport.calls.Load(), preDispatchCalls, preDispatchValid)
		}

		missingUsageComplete = true
	})

	if exactFitPassed && exactFitComplete && missingUsagePassed && missingUsageComplete && !t.Failed() {
		t.Log(`GELT_AI_TWO_DOLLAR_CAMPAIGN_TEST_RECEIPT {"synthetic_only":true,"test_only_remaining_allowance_micro_usd":2000000,"fixed_local_monthly_cap_micro_usd":90000000,"exact_fit_pre_dispatch_reservation":true,"exact_fit_mock_calls":1,"cap_trip_extra_mock_calls":0,"missing_usage_status":"unknown","missing_usage_reservation_micro_usd":2000000,"missing_usage_receipts":0,"missing_usage_mock_calls":1,"missing_usage_proposal":"withheld","provider_hard_cap_verified":false,"product_specific_two_dollar_guard_verified":false}`)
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
	if request["model"] != session.Model() || request["input"] == nil || request["max_output_tokens"] != float64(maxResponsesOutputTokens) || len(request["tools"].([]any)) != 0 || request["store"] != false {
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
