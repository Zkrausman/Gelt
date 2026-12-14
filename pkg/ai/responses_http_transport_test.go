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

func TestResponsesHTTPTransportUsesOnlyInjectedFixedEndpointOnce(t *testing.T) {
	at := time.Date(2026, 12, 14, 12, 0, 0, 0, time.UTC)
	snapshot, session, _, raw, _, err := syntheticSmokeFixture(at)
	if err != nil {
		t.Fatal(err)
	}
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
	snapshot, session, _, _, _, err := syntheticSmokeFixture(at)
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
	budget := openAIBudgetStore(t, filepath.Join(t.TempDir(), "wire-cap.sqlite"))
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

func TestResponsesHTTPTransportRejectsAmbiguousAndOversizedOutcomes(t *testing.T) {
	at := time.Date(2026, 12, 14, 12, 0, 0, 0, time.UTC)
	snapshot, session, _, exact, missingUsage, err := syntheticSmokeFixture(at)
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
	outputTokens, _ := json.Marshal(maxResponsesOutputTokens + 1)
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
	}{
		{name: "http status", status: http.StatusBadGateway, contentType: responsesContentType, body: exact},
		{name: "content type", status: http.StatusOK, contentType: "text/plain", body: exact},
		{name: "missing usage", status: http.StatusOK, contentType: responsesContentType, body: missingUsage},
		{name: "output exceeds request maximum", status: http.StatusOK, contentType: responsesContentType, body: oversizedRaw},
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
			if err == nil || len(got) != 0 || calls.Load() != 1 {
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
	session, _ := NewSession("gpt-6.1-terra", "high")
	if _, err := adapter.Evaluate(context.Background(), session, Snapshot{}, "synthetic-provider-gate-check"); !errors.Is(err, ErrProviderCapOff) || calls.Load() != 0 {
		t.Fatalf("provider gate err=%v calls=%d, want cap-off before transport", err, calls.Load())
	}
}

type providerTransportFunc func(context.Context, []byte) ([]byte, time.Duration, int64, error)

func (f providerTransportFunc) RoundTrip(ctx context.Context, body []byte) ([]byte, time.Duration, int64, error) {
	return f(ctx, body)
}
