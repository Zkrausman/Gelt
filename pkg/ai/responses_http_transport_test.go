//go:build legacy_parked

package ai

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

type responseTransportFunc func(*http.Request) (*http.Response, error)

func (f responseTransportFunc) RoundTrip(req *http.Request) (*http.Response, error) {
	return f(req)
}

type responsesBodyCloseError struct {
	reader     io.Reader
	closeErr   error
	closeCalls atomic.Int32
}

func (b *responsesBodyCloseError) Read(p []byte) (int, error) {
	return b.reader.Read(p)
}

func (b *responsesBodyCloseError) Close() error {
	b.closeCalls.Add(1)
	return b.closeErr
}

func TestResponsesHTTPTransportUsesOnlyInjectedFixedEndpointOnce(t *testing.T) {
	at := time.Date(2026, 12, 14, 12, 0, 0, 0, time.UTC)
	snapshot := graderSnapshot(at)
	session, err := NewSession(snapshot.PinnedModel, snapshot.PinnedEffort)
	if err != nil {
		t.Fatal(err)
	}
	raw := mockResponseWithTokenUsage(t, session.Model(), graderProposal(snapshot, at), 10, 0, 2, 0)
	body, err := buildResponsesRequest(session, snapshot)
	if err != nil {
		t.Fatal(err)
	}
	var calls atomic.Int32
	fake := responseTransportFunc(func(req *http.Request) (*http.Response, error) {
		calls.Add(1)
		if req.Method != http.MethodPost || req.URL.String() != responsesEndpoint || req.Header.Get("Authorization") != "Bearer injected-test-only-key" || req.Header.Get("Content-Type") != responsesContentType || req.Header.Get("Accept") != responsesContentType {
			return nil, errors.New("unexpected request shape")
		}
		requestBody, err := io.ReadAll(req.Body)
		if err != nil || !bytes.Equal(requestBody, body) {
			return nil, errors.New("unexpected request body")
		}
		return &http.Response{
			StatusCode: http.StatusOK, Header: http.Header{"Content-Type": []string{responsesContentType}},
			Body: io.NopCloser(bytes.NewReader(raw)), ContentLength: int64(len(raw)), Request: req,
		}, nil
	})
	transport, err := newResponsesHTTPTransport("injected-test-only-key", fake)
	if err != nil {
		t.Fatal(err)
	}
	got, _, actual, err := transport.RoundTrip(context.Background(), body)
	if err != nil || !bytes.Equal(got, raw) || actual != 0 || calls.Load() != 1 {
		t.Fatalf("RoundTrip got %d bytes, synthetic amount=%d calls=%d err=%v", len(got), actual, calls.Load(), err)
	}
}

func TestResponsesHTTPTransportRejectsUnboundedRequestBeforeRoundTrip(t *testing.T) {
	at := time.Date(2026, 12, 14, 12, 0, 0, 0, time.UTC)
	snapshot := graderSnapshot(at)
	session, err := NewSession(snapshot.PinnedModel, snapshot.PinnedEffort)
	if err != nil {
		t.Fatal(err)
	}
	body, err := buildResponsesRequest(session, snapshot)
	if err != nil {
		t.Fatal(err)
	}
	var request map[string]any
	if err := json.Unmarshal(body, &request); err != nil {
		t.Fatal(err)
	}
	request["max_output_tokens"] = float64(maxResponsesOutputTokens + 1)
	body, err = json.Marshal(request)
	if err != nil {
		t.Fatal(err)
	}
	var calls atomic.Int32
	transport, err := newResponsesHTTPTransport("injected-test-only-key", responseTransportFunc(func(*http.Request) (*http.Response, error) {
		calls.Add(1)
		return nil, errors.New("must not be called")
	}))
	if err != nil {
		t.Fatal(err)
	}
	if _, _, _, err := transport.RoundTrip(context.Background(), body); err == nil || calls.Load() != 0 {
		t.Fatalf("unbounded request error=%v calls=%d, want reject before transport", err, calls.Load())
	}
}

func TestResponsesHTTPTransportRequiresExplicitStoreFalse(t *testing.T) {
	at := time.Date(2026, 12, 14, 12, 0, 0, 0, time.UTC)
	snapshot := graderSnapshot(at)
	session, err := NewSession(snapshot.PinnedModel, snapshot.PinnedEffort)
	if err != nil {
		t.Fatal(err)
	}
	body, err := buildResponsesRequest(session, snapshot)
	if err != nil {
		t.Fatal(err)
	}
	for _, test := range []struct {
		name  string
		store json.RawMessage
	}{
		{name: "missing"},
		{name: "true", store: json.RawMessage("true")},
	} {
		t.Run(test.name, func(t *testing.T) {
			var request map[string]json.RawMessage
			if err := json.Unmarshal(body, &request); err != nil {
				t.Fatal(err)
			}
			if test.store == nil {
				delete(request, "store")
			} else {
				request["store"] = test.store
			}
			body, err := json.Marshal(request)
			if err != nil {
				t.Fatal(err)
			}
			var calls atomic.Int32
			transport, err := newResponsesHTTPTransport("injected-test-only-key", responseTransportFunc(func(*http.Request) (*http.Response, error) {
				calls.Add(1)
				return nil, errors.New("unexpected dispatch")
			}))
			if err != nil {
				t.Fatal(err)
			}
			if _, _, _, err := transport.RoundTrip(context.Background(), body); !errors.Is(err, errResponsesHTTPRejected) || calls.Load() != 0 {
				t.Fatalf("store=%s error=%v calls=%d", test.name, err, calls.Load())
			}
		})
	}
}

func TestAdapterWireOutputLimitMatchesWorstCaseReservation(t *testing.T) {
	at := time.Date(2026, 12, 14, 12, 0, 0, 0, time.UTC)
	snapshot := graderSnapshot(at)
	session, err := NewSession(snapshot.PinnedModel, snapshot.PinnedEffort)
	if err != nil {
		t.Fatal(err)
	}
	rateCard := RateCard{
		Model: session.Model(), Effort: session.Effort(), Version: "small-output-card-v1", Source: "offline-test-fixture",
		InputMicroUSDPerMillion: 1_000_000, OutputMicroUSDPerMillion: 1_000_000,
		MaxInputTokens: 100, MaxOutputTokens: 1,
	}
	budget := openAIBudgetStoreWithSafeURI(t, filepath.Join(t.TempDir(), "wire-cap.sqlite"), "rwc")
	response := mockResponseWithTokenUsage(t, session.Model(), graderProposal(snapshot, at), 100, 0, 1, 0)
	var calls atomic.Int32
	fake := responseTransportFunc(func(req *http.Request) (*http.Response, error) {
		calls.Add(1)
		var request struct {
			MaxOutputTokens int64 `json:"max_output_tokens"`
		}
		if err := json.NewDecoder(req.Body).Decode(&request); err != nil || request.MaxOutputTokens != rateCard.MaxOutputTokens {
			return nil, errors.New("wire output cap did not match rate card")
		}
		var status string
		var reserved int64
		if err := budget.db.QueryRow(`SELECT status, reserved_microusd FROM ai_budget_reservations WHERE id = ?`, "synthetic-small-output-cap").Scan(&status, &reserved); err != nil || status != "reserved" || reserved != 101 {
			return nil, errors.New("worst-case reservation was not durable before fake request")
		}
		return &http.Response{
			StatusCode: http.StatusOK, Header: http.Header{"Content-Type": []string{responsesContentType}},
			Body: io.NopCloser(bytes.NewReader(response)), ContentLength: int64(len(response)), Request: req,
		}, nil
	})
	httpTransport, err := newResponsesHTTPTransport("injected-test-only-key", fake)
	if err != nil {
		t.Fatal(err)
	}
	adapter := newMockAdapter(&responsesHTTPMockTransport{transport: httpTransport, session: session, snapshotVersion: snapshot.Version, rateCard: rateCard}, budget, rateCard)
	adapter.now = func() time.Time { return at }
	result, err := adapter.Evaluate(context.Background(), session, snapshot, "synthetic-small-output-cap")
	if err != nil || result.Usage.EstimatedMicroUSD != 101 || result.Usage.ActualMicroUSD != 101 || calls.Load() != 1 {
		t.Fatalf("Evaluate usage=%+v calls=%d err=%v", result.Usage, calls.Load(), err)
	}
}

func TestHTTPMockPreservesReportedOverrunWhenProposalIsInvalidAcrossReopen(t *testing.T) {
	at := time.Date(2026, 12, 14, 12, 0, 0, 0, time.UTC)
	snapshot := graderSnapshot(at)
	session, err := NewSession(snapshot.PinnedModel, snapshot.PinnedEffort)
	if err != nil {
		t.Fatal(err)
	}
	rateCard := RateCard{
		Model: session.Model(), Effort: session.Effort(), Version: "small-output-card-v1", Source: "offline-test-fixture",
		InputMicroUSDPerMillion: 1_000_000, OutputMicroUSDPerMillion: 1_000_000,
		MaxInputTokens: 100, MaxOutputTokens: 1,
	}
	maxCost, err := EstimateMaxCost(rateCard)
	if err != nil || maxCost != 101 {
		t.Fatalf("worst-case reservation=%d err=%v, want 101 microUSD", maxCost, err)
	}
	// The provider-reported usage is independently parseable and costs 201
	// microUSD, but the proposal is invalid. The usage liability must survive
	// proposal rejection and keep future admission paused after reopening.
	response := mockResponseWithTokenUsage(t, session.Model(), Proposal{}, 200, 0, 1, 0)
	path := filepath.Join(t.TempDir(), "reported-overrun.sqlite")
	dsn, err := knownOverrunSQLiteDSN(path, "rwc")
	if err != nil {
		t.Fatal(err)
	}
	budget, err := NewBudgetStore(dsn)
	if err != nil {
		t.Fatal(err)
	}
	open := true
	t.Cleanup(func() {
		if open {
			if err := budget.Close(); err != nil {
				t.Errorf("close initial budget store: %v", err)
			}
		}
	})
	var calls atomic.Int32
	fake := responseTransportFunc(func(req *http.Request) (*http.Response, error) {
		calls.Add(1)
		return &http.Response{
			StatusCode: http.StatusOK, Header: http.Header{"Content-Type": []string{responsesContentType}},
			Body: io.NopCloser(bytes.NewReader(response)), ContentLength: int64(len(response)), Request: req,
		}, nil
	})
	httpTransport, err := newResponsesHTTPTransport("injected-test-only-key", fake)
	if err != nil {
		t.Fatal(err)
	}
	transport := &responsesHTTPMockTransport{transport: httpTransport, session: session, snapshotVersion: snapshot.Version, rateCard: rateCard}
	adapter := newMockAdapter(transport, budget, rateCard)
	adapter.now = func() time.Time { return at }
	result, evalErr := adapter.Evaluate(context.Background(), session, snapshot, "reported-overrun-invalid-proposal")
	if !errors.Is(evalErr, errAIUsageOverrun) || result.ReservationID != "reported-overrun-invalid-proposal" || result.Proposal.Action != "" || calls.Load() != 1 {
		t.Fatalf("invalid proposal overrun result=%+v calls=%d err=%v", result, calls.Load(), evalErr)
	}
	assertHTTPReportedOverrunLedger(t, budget, "reported-overrun-invalid-proposal", 101, 201)
	if _, err := adapter.Evaluate(context.Background(), session, snapshot, "same-store-follow-up"); !errors.Is(err, errAIBudgetPaused) {
		t.Fatalf("same-store follow-up error=%v, want paused ledger", err)
	}
	if calls.Load() != 1 {
		t.Fatalf("same-store follow-up reached HTTP fake; calls=%d", calls.Load())
	}
	if err := budget.Close(); err != nil {
		t.Fatal(err)
	}
	open = false

	reopened := openAIBudgetStoreWithSafeURI(t, path, "rw")
	assertHTTPReportedOverrunLedger(t, reopened, "reported-overrun-invalid-proposal", 101, 201)
	reopenedAdapter := newMockAdapter(transport, reopened, rateCard)
	reopenedAdapter.now = func() time.Time { return at }
	if _, err := reopenedAdapter.Evaluate(context.Background(), session, snapshot, "reopened-follow-up"); !errors.Is(err, errAIBudgetPaused) {
		t.Fatalf("reopened follow-up error=%v, want durable pause", err)
	}
	if calls.Load() != 1 {
		t.Fatalf("reopened follow-up reached HTTP fake; calls=%d", calls.Load())
	}
}

func TestHTTPMockPreservesReportedOverrunWhenBodyCloseFailsAcrossReopen(t *testing.T) {
	at := time.Date(2026, 12, 14, 12, 0, 0, 0, time.UTC)
	snapshot := graderSnapshot(at)
	session, err := NewSession(snapshot.PinnedModel, snapshot.PinnedEffort)
	if err != nil {
		t.Fatal(err)
	}
	rateCard := RateCard{
		Model: session.Model(), Effort: session.Effort(), Version: "body-close-overrun-card-v1", Source: "offline-test-fixture",
		InputMicroUSDPerMillion: 1_000_000, OutputMicroUSDPerMillion: 1_000_000,
		MaxInputTokens: 100, MaxOutputTokens: 1,
	}
	maxCost, err := EstimateMaxCost(rateCard)
	if err != nil || maxCost != 101 {
		t.Fatalf("worst-case reservation=%d err=%v, want 101 microUSD", maxCost, err)
	}
	response := mockResponseWithTokenUsage(t, session.Model(), graderProposal(snapshot, at), 200, 0, 1, 0)
	path := filepath.Join(t.TempDir(), "body-close-overrun.sqlite")
	dsn, err := knownOverrunSQLiteDSN(path, "rwc")
	if err != nil {
		t.Fatal(err)
	}
	budget, err := NewBudgetStore(dsn)
	if err != nil {
		t.Fatal(err)
	}
	open := true
	t.Cleanup(func() {
		if open {
			if err := budget.Close(); err != nil {
				t.Errorf("close initial budget store: %v", err)
			}
		}
	})
	body := &responsesBodyCloseError{reader: bytes.NewReader(response), closeErr: errors.New("synthetic response body close failure")}
	var calls atomic.Int32
	fake := responseTransportFunc(func(req *http.Request) (*http.Response, error) {
		calls.Add(1)
		return &http.Response{
			StatusCode: http.StatusOK, Header: http.Header{"Content-Type": []string{responsesContentType}},
			Body: body, ContentLength: int64(len(response)), Request: req,
		}, nil
	})
	httpTransport, err := newResponsesHTTPTransport("injected-test-only-key", fake)
	if err != nil {
		t.Fatal(err)
	}
	transport := &responsesHTTPMockTransport{transport: httpTransport, session: session, snapshotVersion: snapshot.Version, rateCard: rateCard}
	adapter := newMockAdapter(transport, budget, rateCard)
	adapter.now = func() time.Time { return at }
	result, evalErr := adapter.Evaluate(context.Background(), session, snapshot, "body-close-overrun")
	if !errors.Is(evalErr, errAIUsageOverrun) || result.ReservationID != "body-close-overrun" || result.Proposal.Action != "" || calls.Load() != 1 || body.closeCalls.Load() != 1 {
		t.Fatalf("body-close overrun result=%+v calls=%d closes=%d err=%v", result, calls.Load(), body.closeCalls.Load(), evalErr)
	}
	assertHTTPReportedOverrunLedger(t, budget, "body-close-overrun", 101, 201)
	if err := budget.Close(); err != nil {
		t.Fatal(err)
	}
	open = false

	reopened := openAIBudgetStoreWithSafeURI(t, path, "rw")
	assertHTTPReportedOverrunLedger(t, reopened, "body-close-overrun", 101, 201)
	reopenedAdapter := newMockAdapter(transport, reopened, rateCard)
	reopenedAdapter.now = func() time.Time { return at }
	if _, err := reopenedAdapter.Evaluate(context.Background(), session, snapshot, "body-close-overrun-follow-up"); !errors.Is(err, errAIBudgetPaused) {
		t.Fatalf("reopened follow-up error=%v, want durable pause", err)
	}
	if calls.Load() != 1 {
		t.Fatalf("reopened follow-up reached HTTP fake; calls=%d", calls.Load())
	}
}

func assertHTTPReportedOverrunLedger(t *testing.T, budget *BudgetStore, requestID string, reservedWant, actualWant int64) {
	t.Helper()
	var status string
	var reserved, actual, spent, held, paused, receipts int64
	err := budget.db.QueryRow(`
		SELECT r.status, r.reserved_microusd, r.actual_microusd,
			b.spent_microusd, b.reserved_microusd, s.paused,
			(SELECT COUNT(*) FROM ai_usage_receipts WHERE reservation_id = r.id)
		FROM ai_budget_reservations r
		JOIN ai_monthly_budget b ON b.month = r.month
		CROSS JOIN ai_budget_admission_state s
		WHERE r.id = ?`, requestID).Scan(&status, &reserved, &actual, &spent, &held, &paused, &receipts)
	if err != nil {
		t.Fatalf("read HTTP reported-overrun ledger: %v", err)
	}
	if status != "reconciled" || reserved != reservedWant || actual != actualWant || spent != actualWant || held != 0 || paused != 1 || receipts != 0 {
		t.Fatalf("HTTP overrun status/reserved/actual/spent/held/paused/receipts=%s/%d/%d/%d/%d/%d/%d", status, reserved, actual, spent, held, paused, receipts)
	}
}

func TestHTTPMockDistinguishesMissingUsageFromTransportFailure(t *testing.T) {
	at := time.Date(2026, 12, 14, 12, 0, 0, 0, time.UTC)
	snapshot := graderSnapshot(at)
	session, err := NewSession(snapshot.PinnedModel, snapshot.PinnedEffort)
	if err != nil {
		t.Fatal(err)
	}
	rateCard := RateCard{
		Model: session.Model(), Effort: session.Effort(), Version: "usage-evidence-card-v1", Source: "offline-test-fixture",
		InputMicroUSDPerMillion: 1_000_000, OutputMicroUSDPerMillion: 1_000_000,
		MaxInputTokens: 100, MaxOutputTokens: 1,
	}
	valid := mockResponseWithTokenUsage(t, session.Model(), graderProposal(snapshot, at), 50, 0, 1, 0)
	var missingFields map[string]json.RawMessage
	if err := json.Unmarshal(valid, &missingFields); err != nil {
		t.Fatal(err)
	}
	delete(missingFields, "usage")
	missingUsage, err := json.Marshal(missingFields)
	if err != nil {
		t.Fatal(err)
	}
	quotedUsageResponse := func(field, token string) []byte {
		t.Helper()
		var root map[string]json.RawMessage
		if err := json.Unmarshal(valid, &root); err != nil {
			t.Fatal(err)
		}
		var usage map[string]json.RawMessage
		if err := json.Unmarshal(root["usage"], &usage); err != nil {
			t.Fatal(err)
		}
		usage[field] = json.RawMessage("\"" + token + "\"")
		root["usage"], err = json.Marshal(usage)
		if err != nil {
			t.Fatal(err)
		}
		response, err := json.Marshal(root)
		if err != nil {
			t.Fatal(err)
		}
		return response
	}
	usageWithRawCounts := func(input, output string, omitInput, omitOutput bool) []byte {
		t.Helper()
		var root map[string]json.RawMessage
		if err := json.Unmarshal(valid, &root); err != nil {
			t.Fatal(err)
		}
		var usage map[string]json.RawMessage
		if err := json.Unmarshal(root["usage"], &usage); err != nil {
			t.Fatal(err)
		}
		if omitInput {
			delete(usage, "input_tokens")
		} else {
			usage["input_tokens"] = json.RawMessage(input)
		}
		if omitOutput {
			delete(usage, "output_tokens")
		} else {
			usage["output_tokens"] = json.RawMessage(output)
		}
		root["usage"], err = json.Marshal(usage)
		if err != nil {
			t.Fatal(err)
		}
		response, err := json.Marshal(root)
		if err != nil {
			t.Fatal(err)
		}
		return response
	}

	for _, test := range []struct {
		name          string
		response      []byte
		transportErr  error
		wantUsageErr  error
		wantPause     bool
		wantLatchCode string
	}{
		{name: "missing usage", response: missingUsage, wantUsageErr: errResponsesUsageUnavailable},
		{name: "quoted input token retains ordinary unknown reservation", response: quotedUsageResponse("input_tokens", "200"), wantUsageErr: errResponsesUsageUnavailable},
		{name: "quoted output token retains ordinary unknown reservation", response: quotedUsageResponse("output_tokens", "200"), wantUsageErr: errResponsesUsageUnavailable},
		{name: "genuine final cost overflow latches reservation", response: usageWithRawCounts("9223372036854775807", "1", false, false), wantUsageErr: errResponsesUsageCostUncomputable, wantPause: true, wantLatchCode: aiUnquantifiedReasonCost},
		{name: "unrepresentable input integer latches reservation", response: usageWithRawCounts("9223372036854775808", "1", false, false), wantUsageErr: errResponsesUsageTokenUnrepresentable, wantPause: true, wantLatchCode: aiUnquantifiedReasonUsageCount},
		{name: "unrepresentable output integer latches reservation", response: usageWithRawCounts("1", "9223372036854775808", false, false), wantUsageErr: errResponsesUsageTokenUnrepresentable, wantPause: true, wantLatchCode: aiUnquantifiedReasonUsageCount},
		{name: "oversized input plus missing output is ordinary unknown", response: usageWithRawCounts("9223372036854775808", "", false, true), wantUsageErr: errResponsesUsageUnavailable},
		{name: "oversized output plus missing input is ordinary unknown", response: usageWithRawCounts("", "9223372036854775808", true, false), wantUsageErr: errResponsesUsageUnavailable},
		{name: "oversized input plus quoted output is ordinary unknown", response: usageWithRawCounts("9223372036854775808", `"1"`, false, false), wantUsageErr: errResponsesUsageUnavailable},
		{name: "oversized output plus quoted input is ordinary unknown", response: usageWithRawCounts(`"1"`, "9223372036854775808", false, false), wantUsageErr: errResponsesUsageUnavailable},
		{name: "oversized input plus malformed output is ordinary unknown", response: usageWithRawCounts("9223372036854775808", "true", false, false), wantUsageErr: errResponsesUsageUnavailable},
		{name: "oversized output plus malformed input is ordinary unknown", response: usageWithRawCounts("true", "9223372036854775808", false, false), wantUsageErr: errResponsesUsageUnavailable},
		{name: "malformed input with valid output is ordinary unknown", response: usageWithRawCounts("true", "1", false, false), wantUsageErr: errResponsesUsageUnavailable},
		{name: "malformed output with valid input is ordinary unknown", response: usageWithRawCounts("1", "true", false, false), wantUsageErr: errResponsesUsageUnavailable},
		{name: "transport error", transportErr: errors.New("synthetic injected transport failure")},
	} {
		t.Run(test.name, func(t *testing.T) {
			budget := openAIBudgetStoreWithSafeURI(t, filepath.Join(t.TempDir(), "usage-evidence.sqlite"), "rwc")
			var calls atomic.Int32
			fake := responseTransportFunc(func(req *http.Request) (*http.Response, error) {
				calls.Add(1)
				if test.transportErr != nil {
					return nil, test.transportErr
				}
				return &http.Response{
					StatusCode: http.StatusOK, Header: http.Header{"Content-Type": []string{responsesContentType}},
					Body: io.NopCloser(bytes.NewReader(test.response)), ContentLength: int64(len(test.response)), Request: req,
				}, nil
			})
			httpTransport, err := newResponsesHTTPTransport("injected-test-only-key", fake)
			if err != nil {
				t.Fatal(err)
			}
			adapter := newMockAdapter(&responsesHTTPMockTransport{transport: httpTransport, session: session, snapshotVersion: snapshot.Version, rateCard: rateCard}, budget, rateCard)
			adapter.now = func() time.Time { return at }
			result, evalErr := adapter.Evaluate(context.Background(), session, snapshot, "usage-evidence")
			if evalErr == nil || result.Proposal.Action != "" || result.ReservationID != "usage-evidence" || (test.wantUsageErr != nil && !errors.Is(evalErr, test.wantUsageErr)) || calls.Load() != 1 {
				t.Fatalf("usage evidence result=%+v calls=%d error=%v", result, calls.Load(), evalErr)
			}
			var status string
			var reserved, actual, spent, held int64
			if err := budget.db.QueryRow(`SELECT status, reserved_microusd, COALESCE(actual_microusd, -1) FROM ai_budget_reservations WHERE id = ?`, result.ReservationID).Scan(&status, &reserved, &actual); err != nil {
				t.Fatalf("read unknown-usage reservation: %v", err)
			}
			wantReservation, err := EstimateMaxCost(rateCard)
			if err != nil {
				t.Fatal(err)
			}
			if err := budget.db.QueryRow(`SELECT spent_microusd, reserved_microusd FROM ai_monthly_budget WHERE month = '2026-12'`).Scan(&spent, &held); err != nil {
				t.Fatalf("read unknown-usage monthly ledger: %v", err)
			}
			var paused, receipts, latches, unquantified int
			if err := budget.db.QueryRow(`SELECT paused FROM ai_budget_admission_state WHERE singleton = 1`).Scan(&paused); err != nil {
				t.Fatalf("read unknown-usage pause state: %v", err)
			}
			if err := budget.db.QueryRow(`SELECT COUNT(*) FROM ai_usage_receipts WHERE reservation_id = ?`, result.ReservationID).Scan(&receipts); err != nil {
				t.Fatalf("count unknown-usage receipts: %v", err)
			}
			if err := budget.db.QueryRow(`SELECT COUNT(*) FROM ai_budget_overrun_latches WHERE reservation_id = ?`, result.ReservationID).Scan(&latches); err != nil {
				t.Fatalf("count unknown-usage overrun latches: %v", err)
			}
			if err := budget.db.QueryRow(`SELECT COUNT(*) FROM ai_budget_unquantified_latches WHERE reservation_id = ?`, result.ReservationID).Scan(&unquantified); err != nil {
				t.Fatalf("count unquantified usage latches: %v", err)
			}
			wantUnquantified := 0
			if test.wantLatchCode != "" {
				wantUnquantified = 1
				var month, reason string
				var latchReserved int64
				if err := budget.db.QueryRow(`SELECT month, reserved_microusd, reason FROM ai_budget_unquantified_latches WHERE reservation_id = ?`, result.ReservationID).Scan(&month, &latchReserved, &reason); err != nil {
					t.Fatalf("read reservation-scoped unquantified latch: %v", err)
				}
				if month != "2026-12" || latchReserved != wantReservation || reason != test.wantLatchCode {
					t.Fatalf("unquantified latch identity month/reserved/reason=%s/%d/%s", month, latchReserved, reason)
				}
			}
			wantPaused := 0
			if test.wantPause {
				wantPaused = 1
			}
			if status != "unknown" || reserved != wantReservation || actual != -1 || spent != 0 || held != wantReservation || paused != wantPaused || receipts != 0 || latches != 0 || unquantified != wantUnquantified {
				t.Fatalf("usage state status/reserved/actual/spent/held/paused/receipts/overruns/unquantified=%s/%d/%d/%d/%d/%d/%d/%d/%d, want unknown/%d/-1/0/%d/%d/0/0/%d", status, reserved, actual, spent, held, paused, receipts, latches, unquantified, wantReservation, wantReservation, wantPaused, wantUnquantified)
			}
		})
	}
}

func TestHTTPMockPreservesUsageOnRejectedHTTPStatus(t *testing.T) {
	at := time.Date(2026, 12, 14, 12, 0, 0, 0, time.UTC)
	snapshot := graderSnapshot(at)
	session, err := NewSession(snapshot.PinnedModel, snapshot.PinnedEffort)
	if err != nil {
		t.Fatal(err)
	}
	rateCard := RateCard{
		Model: session.Model(), Effort: session.Effort(), Version: "rejected-status-card-v1", Source: "offline-test-fixture",
		InputMicroUSDPerMillion: 1_000_000, OutputMicroUSDPerMillion: 1_000_000,
		MaxInputTokens: 100, MaxOutputTokens: 1,
	}
	response := mockResponseWithTokenUsage(t, session.Model(), graderProposal(snapshot, at), 200, 0, 1, 0)
	body, err := buildResponsesRequestWithMaxOutput(session, snapshot, rateCard.MaxOutputTokens)
	if err != nil {
		t.Fatal(err)
	}
	var calls atomic.Int32
	fake := responseTransportFunc(func(req *http.Request) (*http.Response, error) {
		calls.Add(1)
		return &http.Response{
			StatusCode: http.StatusBadGateway, Header: http.Header{"Content-Type": []string{responsesContentType}},
			Body: io.NopCloser(bytes.NewReader(response)), ContentLength: int64(len(response)), Request: req,
		}, nil
	})
	httpTransport, err := newResponsesHTTPTransport("injected-test-only-key", fake)
	if err != nil {
		t.Fatal(err)
	}
	mockTransport := &responsesHTTPMockTransport{transport: httpTransport, session: session, snapshotVersion: snapshot.Version, rateCard: rateCard}
	raw, _, actual, err := mockTransport.RoundTrip(context.Background(), body)
	if !errors.Is(err, errResponsesHTTPRejected) || !bytes.Equal(raw, response) || actual != 201 || calls.Load() != 1 {
		t.Fatalf("rejected HTTP response usage cost=%d calls=%d err=%v, want 201 microUSD from one fake call", actual, calls.Load(), err)
	}
}

func TestReportedUsageCostOverflowHasDistinctClassification(t *testing.T) {
	model, err := NewSession("gpt-6.1-terra", "high")
	if err != nil {
		t.Fatal(err)
	}
	card := RateCard{
		Model: model.Model(), Effort: model.Effort(), Version: "overflow-card-v1", Source: "offline-test-fixture",
		InputMicroUSDPerMillion: 1_000_000, OutputMicroUSDPerMillion: 1_000_000,
		MaxInputTokens: 100, MaxOutputTokens: 1,
	}
	for _, test := range []struct {
		name         string
		inputRaw     string
		outputRaw    string
		omitInput    bool
		omitOutput   bool
		missingUsage bool
		wantCost     int64
		wantError    error
	}{
		{name: "intermediate multiplication overflow with representable final cost", inputRaw: "9223372036854775807", outputRaw: "0", wantCost: maxInt64},
		{name: "genuine final cost overflow", inputRaw: "9223372036854775807", outputRaw: "1", wantError: errResponsesUsageCostUncomputable},
		{name: "input token count outside int64 with valid output", inputRaw: "9223372036854775808", outputRaw: "1", wantError: errResponsesUsageTokenUnrepresentable},
		{name: "output token count outside int64 with valid input", inputRaw: "1", outputRaw: "9223372036854775808", wantError: errResponsesUsageTokenUnrepresentable},
		{name: "oversized input plus missing output remains unavailable", inputRaw: "9223372036854775808", omitOutput: true, wantError: errResponsesUsageUnavailable},
		{name: "oversized output plus missing input remains unavailable", outputRaw: "9223372036854775808", omitInput: true, wantError: errResponsesUsageUnavailable},
		{name: "oversized input plus quoted output remains unavailable", inputRaw: "9223372036854775808", outputRaw: `"1"`, wantError: errResponsesUsageUnavailable},
		{name: "oversized output plus quoted input remains unavailable", inputRaw: `"1"`, outputRaw: "9223372036854775808", wantError: errResponsesUsageUnavailable},
		{name: "oversized input plus malformed output remains unavailable", inputRaw: "9223372036854775808", outputRaw: "true", wantError: errResponsesUsageUnavailable},
		{name: "oversized output plus malformed input remains unavailable", inputRaw: "true", outputRaw: "9223372036854775808", wantError: errResponsesUsageUnavailable},
		{name: "malformed input with valid output remains unavailable", inputRaw: "true", outputRaw: "1", wantError: errResponsesUsageUnavailable},
		{name: "malformed output with valid input remains unavailable", inputRaw: "1", outputRaw: "true", wantError: errResponsesUsageUnavailable},
		{name: "quoted input plus oversized output remains unavailable", inputRaw: `"1"`, outputRaw: "9223372036854775808", wantError: errResponsesUsageUnavailable},
		{name: "quoted output plus oversized input remains unavailable", inputRaw: "9223372036854775808", outputRaw: `"1"`, wantError: errResponsesUsageUnavailable},
		{name: "quoted input token is missing usage", inputRaw: `"200"`, outputRaw: "1", wantError: errResponsesUsageUnavailable},
		{name: "quoted output token is missing usage", inputRaw: "1", outputRaw: `"1"`, wantError: errResponsesUsageUnavailable},
		{name: "missing usage", inputRaw: "1", missingUsage: true, wantError: errResponsesUsageUnavailable},
	} {
		t.Run(test.name, func(t *testing.T) {
			raw := mockResponseWithTokenUsage(t, model.Model(), Proposal{}, 0, 0, 0, 0)
			var root map[string]json.RawMessage
			if err := json.Unmarshal(raw, &root); err != nil {
				t.Fatal(err)
			}
			if test.inputRaw != "" || test.outputRaw != "" || test.omitInput || test.omitOutput {
				var usage map[string]json.RawMessage
				if err := json.Unmarshal(root["usage"], &usage); err != nil {
					t.Fatal(err)
				}
				if test.omitInput {
					delete(usage, "input_tokens")
				} else if test.inputRaw != "" {
					usage["input_tokens"] = json.RawMessage(test.inputRaw)
				}
				if test.omitOutput {
					delete(usage, "output_tokens")
				} else if test.outputRaw != "" {
					usage["output_tokens"] = json.RawMessage(test.outputRaw)
				}
				root["usage"], err = json.Marshal(usage)
				if err != nil {
					t.Fatal(err)
				}
			}
			if test.missingUsage {
				delete(root, "usage")
			}
			raw, err = json.Marshal(root)
			if err != nil {
				t.Fatal(err)
			}
			got, err := estimateReportedResponsesUsageCost(raw, model, card)
			if test.wantError != nil {
				if !errors.Is(err, test.wantError) || got != 0 {
					t.Fatalf("reported usage cost=%d error=%v, want %v", got, err, test.wantError)
				}
				return
			}
			if err != nil || got != test.wantCost {
				t.Fatalf("reported usage cost=%d error=%v, want %d", got, err, test.wantCost)
			}
		})
	}
}

func TestBudgetAdmissionDistinguishesOrdinaryExhaustionFromPause(t *testing.T) {
	at := time.Date(2026, 12, 14, 12, 0, 0, 0, time.UTC)
	snapshot := graderSnapshot(at)
	session, err := NewSession(snapshot.PinnedModel, snapshot.PinnedEffort)
	if err != nil {
		t.Fatal(err)
	}
	rateCard := RateCard{
		Model: session.Model(), Effort: session.Effort(), Version: "admission-class-card-v1", Source: "offline-test-fixture",
		InputMicroUSDPerMillion: 1_000_000, OutputMicroUSDPerMillion: 1_000_000,
		MaxInputTokens: 100, MaxOutputTokens: 1,
	}
	for _, test := range []struct {
		name          string
		pauseLedger   bool
		wantPausedErr bool
	}{
		{name: "ordinary cap exhaustion"},
		{name: "durable pause", pauseLedger: true, wantPausedErr: true},
	} {
		t.Run(test.name, func(t *testing.T) {
			budget := openAIBudgetStoreWithSafeURI(t, filepath.Join(t.TempDir(), "admission-class.sqlite"), "rwc")
			if test.pauseLedger {
				if err := budget.reserveAIUsage(context.Background(), "known-overrun", 100, at); err != nil {
					t.Fatal(err)
				}
				if err := budget.recordKnownAIUsageOverrun(context.Background(), "known-overrun", 100, 101); err != nil {
					t.Fatal(err)
				}
			} else if err := budget.reserveAIUsage(context.Background(), "fill-gross-cap", aiGrossMonthlyLimitMicroUSD, at); err != nil {
				t.Fatal(err)
			}
			transport := &scriptedMockTransport{raw: mockResponse(t, session.Model(), graderProposal(snapshot, at))}
			adapter := newMockAdapter(transport, budget, rateCard)
			adapter.now = func() time.Time { return at }
			_, err := adapter.Evaluate(context.Background(), session, snapshot, "admission-class-attempt")
			if !errors.Is(err, errAIBudgetExceeded) || errors.Is(err, errAIBudgetPaused) != test.wantPausedErr || transport.calls.Load() != 0 {
				t.Fatalf("admission error=%v calls=%d wantPaused=%t", err, transport.calls.Load(), test.wantPausedErr)
			}
		})
	}
}

func TestResponsesHTTPTransportRejectsAmbiguousAndOversizedOutcomes(t *testing.T) {
	at := time.Date(2026, 12, 14, 12, 0, 0, 0, time.UTC)
	snapshot := graderSnapshot(at)
	session, err := NewSession(snapshot.PinnedModel, snapshot.PinnedEffort)
	if err != nil {
		t.Fatal(err)
	}
	exact := mockResponseWithTokenUsage(t, session.Model(), graderProposal(snapshot, at), 10, 0, 2, 0)
	var missingUsageFields map[string]json.RawMessage
	if err := json.Unmarshal(exact, &missingUsageFields); err != nil {
		t.Fatal(err)
	}
	delete(missingUsageFields, "usage")
	missingUsage, err := json.Marshal(missingUsageFields)
	if err != nil {
		t.Fatal(err)
	}
	body, err := buildResponsesRequest(session, snapshot)
	if err != nil {
		t.Fatal(err)
	}
	var oversized map[string]json.RawMessage
	if err := json.Unmarshal(exact, &oversized); err != nil {
		t.Fatal(err)
	}
	var usage map[string]json.RawMessage
	if err := json.Unmarshal(oversized["usage"], &usage); err != nil {
		t.Fatal(err)
	}
	outputTokens, err := json.Marshal(maxResponsesOutputTokens + 1)
	if err != nil {
		t.Fatal(err)
	}
	usage["output_tokens"] = outputTokens
	oversized["usage"], err = json.Marshal(usage)
	if err != nil {
		t.Fatal(err)
	}
	oversizedRaw, err := json.Marshal(oversized)
	if err != nil {
		t.Fatal(err)
	}
	tests := []struct {
		name        string
		status      int
		contentType string
		body        []byte
		wantRaw     bool
	}{
		{name: "http status", status: http.StatusBadGateway, contentType: responsesContentType, body: exact, wantRaw: true},
		{name: "content type", status: http.StatusOK, contentType: "text/plain", body: exact, wantRaw: true},
		{name: "missing usage", status: http.StatusOK, contentType: responsesContentType, body: missingUsage, wantRaw: true},
		{name: "output exceeds request maximum", status: http.StatusOK, contentType: responsesContentType, body: oversizedRaw, wantRaw: true},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			var calls atomic.Int32
			fake := responseTransportFunc(func(req *http.Request) (*http.Response, error) {
				calls.Add(1)
				return &http.Response{
					StatusCode: test.status, Header: http.Header{"Content-Type": []string{test.contentType}},
					Body: io.NopCloser(bytes.NewReader(test.body)), ContentLength: int64(len(test.body)), Request: req,
				}, nil
			})
			transport, err := newResponsesHTTPTransport("injected-test-only-key", fake)
			if err != nil {
				t.Fatal(err)
			}
			got, _, _, err := transport.RoundTrip(context.Background(), body)
			if err == nil || (len(got) != 0) != test.wantRaw || calls.Load() != 1 {
				t.Fatalf("RoundTrip returned %d bytes, calls=%d, err=%v; want fail closed after one fake call", len(got), calls.Load(), err)
			}
			if strings.Contains(err.Error(), string(test.body)) {
				t.Fatal("transport error exposed untrusted response body")
			}
		})
	}
}

func TestResponsesTransportConstructorAndProviderGateFailClosed(t *testing.T) {
	if _, err := newResponsesHTTPTransport("", responseTransportFunc(func(*http.Request) (*http.Response, error) { return nil, nil })); err == nil {
		t.Fatal("empty synthetic key accepted")
	}
	if _, err := newResponsesHTTPTransport("injected-test-only-key", nil); err == nil {
		t.Fatal("nil RoundTripper accepted")
	}
	if providerHardCapVerified {
		t.Fatal("provider hard-cap verification changed without the separate owner/operations gate")
	}
	var calls atomic.Int32
	provider := providerTransportFunc(func(context.Context, []byte) ([]byte, time.Duration, int64, error) {
		calls.Add(1)
		return nil, 0, 0, nil
	})
	adapter := Adapter{provider: provider}
	session, err := NewSession("gpt-6.1-terra", "high")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := adapter.Evaluate(context.Background(), session, Snapshot{}, "synthetic-provider-gate-check"); !errors.Is(err, ErrProviderCapOff) || calls.Load() != 0 {
		t.Fatalf("provider gate err=%v calls=%d, want cap-off before transport", err, calls.Load())
	}
}

type providerTransportFunc func(context.Context, []byte) ([]byte, time.Duration, int64, error)

func (f providerTransportFunc) RoundTrip(ctx context.Context, body []byte) ([]byte, time.Duration, int64, error) {
	return f(ctx, body)
}
