//go:build legacy_parked

package agent

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"gelt/pkg/macro"
)

func TestAntigravityAgentClient_Dispatch(t *testing.T) {
	// Create a mock server to return a sample InteractionResponse
	expectedResponse := InteractionResponse{
		SessionID: "test-session",
		Artifact:  "{\"test\":\"data\"}",
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			t.Errorf("Expected POST request, got %s", r.Method)
		}
		if r.Header.Get("Content-Type") != "application/json" {
			t.Errorf("Expected Content-Type application/json, got %s", r.Header.Get("Content-Type"))
		}
		if r.Header.Get("Authorization") != "Bearer test-api-key" {
			t.Errorf("Expected Authorization header, got %s", r.Header.Get("Authorization"))
		}

		w.WriteHeader(http.StatusOK)
		if err := json.NewEncoder(w).Encode(expectedResponse); err != nil {
			t.Errorf("failed to encode mock response: %v", err)
		}
	}))
	defer server.Close()

	// Initialize the client with the mock server URL
	client := NewAntigravityAgentClient(Config{
		Endpoint: server.URL,
		APIKey:   "test-api-key",
	})

	// Dispatch a payload
	payload := InteractionPayload{
		SessionID: "test-session",
		Prompt:    "analyze market",
	}
	resp, err := client.Dispatch(context.Background(), payload)
	if err != nil {
		t.Fatalf("Dispatch failed: %v", err)
	}

	// Verify the response
	if resp.SessionID != expectedResponse.SessionID {
		t.Errorf("Expected SessionID %s, got %s", expectedResponse.SessionID, resp.SessionID)
	}
	if resp.Artifact != expectedResponse.Artifact {
		t.Errorf("Expected Artifact %s, got %s", expectedResponse.Artifact, resp.Artifact)
	}
}

func TestWriteRegimeMatrix(t *testing.T) {
	// Create a test-owned temporary home directory.
	tempHome := t.TempDir()

	// Override the HOME and USERPROFILE environment variables for cross-platform test safety
	t.Setenv("HOME", tempHome)
	t.Setenv("USERPROFILE", tempHome)

	// Define a test matrix
	matrix := macro.RegimeMatrix{
		Score:           75.5,
		MarketSentiment: 80.0,
		VolatilityFlags: map[string]bool{"high_vol": true},
		AssetBiases:     map[string]float64{"BTC": 1.5},
	}

	// Write the matrix
	if err := WriteRegimeMatrix(matrix); err != nil {
		t.Fatalf("WriteRegimeMatrix failed: %v", err)
	}

	// Verify the file was created and contains the correct data
	geltDir := filepath.Join(tempHome, ".gelt")
	path := filepath.Join(geltDir, "regime_matrix.json")
	if _, err := os.Stat(path); os.IsNotExist(err) {
		t.Fatalf("Expected file %s to exist", path)
	}

	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("Failed to read file %s: %v", path, err)
	}

	var readMatrix macro.RegimeMatrix
	if err := json.Unmarshal(data, &readMatrix); err != nil {
		t.Fatalf("Failed to unmarshal file data: %v", err)
	}

	if readMatrix.Score != matrix.Score {
		t.Errorf("Expected Score %f, got %f", matrix.Score, readMatrix.Score)
	}
	if readMatrix.MarketSentiment != matrix.MarketSentiment {
		t.Errorf("Expected MarketSentiment %f, got %f", matrix.MarketSentiment, readMatrix.MarketSentiment)
	}
	if !readMatrix.VolatilityFlags["high_vol"] {
		t.Errorf("Expected VolatilityFlags[\"high_vol\"] to be true")
	}
	if readMatrix.AssetBiases["BTC"] != 1.5 {
		t.Errorf("Expected AssetBiases[\"BTC\"] to be 1.5, got %f", readMatrix.AssetBiases["BTC"])
	}
}

func TestTurnKeysAndRetryPayloads(t *testing.T) {
	type record struct{ key, body string }
	calls := make(chan record, 16)
	var count atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, err := io.ReadAll(r.Body)
		if err != nil {
			t.Error(err)
		}
		calls <- record{r.Header.Get("Idempotency-Key"), string(body)}
		switch count.Add(1) {
		case 1, 3:
			w.WriteHeader(http.StatusServiceUnavailable)
		case 2:
			_, _ = io.WriteString(w, `{"session_id":"second","tool_calls":[{"Name":"InertFixture"}]}`)
		default:
			_, _ = io.WriteString(w, `{"artifact":"complete"}`)
		}
	}))
	defer server.Close()
	c := NewIdempotentAntigravityAgentClient(Config{Endpoint: server.URL})
	result, err := c.Dispatch(t.Context(), InteractionPayload{Prompt: "first"})
	if err != nil || result.Artifact != "complete" || len(calls) != 4 {
		t.Fatalf("result=%v err=%v calls=%d", result, err, len(calls))
	}
	a, b, d, e := <-calls, <-calls, <-calls, <-calls
	if a.key == "" || d.key == "" || a.key == d.key || a != b || d != e || a.body == d.body || !strings.Contains(d.body, "Unknown tool: InertFixture") {
		t.Fatal("expected two distinct turns, each retried byte-for-byte with its own key")
	}
}

func TestAgentRetryPolicy(t *testing.T) {
	for _, tc := range []struct {
		name     string
		status   int
		header   string
		verified bool
		attempts int
	}{
		{"rate limited", 429, "2", true, 3},
		{"unavailable", 503, "date", true, 3},
		{"unverified", 429, "2", false, 1},
		{"unverified unavailable", 503, "2", false, 1},
		{"permanent", 403, "", true, 1},
		{"ambiguous", 502, "", true, 1},
		{"beyond deadline", 503, "60", true, 1},
		{"overflow", 503, "9999999999999999999999999", true, 1},
		{"malformed", 503, "later", true, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				c := newClient(Config{Endpoint: "http://synthetic.test/?secret", APIKey: "secret"}, tc.verified)
				var times []time.Time
				c.httpClient.Transport = responseTransportFunc(func(r *http.Request) (*http.Response, error) {
					deadline, ok := r.Context().Deadline()
					if !ok || time.Until(deadline) > turnTimeout || r.GetBody != nil || r.Header.Get("Idempotency-Key") == "" {
						t.Fatal("missing deadline/key or implicit replay enabled")
					}
					times = append(times, time.Now())
					w := httptest.NewRecorder()
					header := tc.header
					if header == "date" {
						header = time.Now().UTC().Add(2 * time.Second).Format(http.TimeFormat)
					}
					if header != "" {
						w.Header().Set("Retry-After", header)
					}
					http.Error(w, "secret", tc.status)
					return w.Result(), nil
				})
				_, err := c.Dispatch(t.Context(), InteractionPayload{})
				if err == nil || strings.Contains(err.Error(), "secret") || len(times) != tc.attempts {
					t.Fatalf("calls=%d error=%v", len(times), err)
				}
				for i := 1; i < len(times); i++ {
					if times[i].Sub(times[i-1]) != 2*time.Second {
						t.Fatalf("Retry-After ignored: %v", times)
					}
				}
			})
		})
	}
}

func TestCancelAgentBackoff(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		c := newClient(Config{Endpoint: "http://synthetic.test"}, true)
		calls := 0
		c.httpClient.Transport = responseTransportFunc(func(r *http.Request) (*http.Response, error) {
			calls++
			w := httptest.NewRecorder()
			w.Header().Set("Retry-After", "10")
			w.WriteHeader(http.StatusTooManyRequests)
			return w.Result(), nil
		})
		done := make(chan error, 1)
		go func() { _, err := c.Dispatch(ctx, InteractionPayload{}); done <- err }()
		synctest.Wait()
		before := time.Now()
		cancel()
		if err := <-done; !errors.Is(err, context.Canceled) || calls != 1 || time.Since(before) != 0 {
			t.Fatalf("calls=%d err=%v", calls, err)
		}
	})
}

func TestAgentDoesNotReplayAmbiguousTransportOrRedirect(t *testing.T) {
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		http.Redirect(w, r, "/other", http.StatusTemporaryRedirect)
	}))
	defer server.Close()
	c := newClient(Config{Endpoint: server.URL}, true)
	if _, err := c.Dispatch(t.Context(), InteractionPayload{}); err == nil || calls.Load() != 1 {
		t.Fatalf("redirect calls=%d err=%v", calls.Load(), err)
	}
	c.httpClient.Transport = responseTransportFunc(func(*http.Request) (*http.Response, error) {
		calls.Add(1)
		return nil, errors.New("secret")
	})
	if _, err := c.Dispatch(t.Context(), InteractionPayload{}); err == nil || strings.Contains(err.Error(), "secret") || calls.Load() != 2 {
		t.Fatalf("transport calls=%d err=%v", calls.Load(), err)
	}
}

type trackedErrorBody struct {
	*strings.Reader
	closed int
}

func (b *trackedErrorBody) Close() error { b.closed++; return nil }

func TestAgentRetryLogsRedactAndBoundBodies(t *testing.T) {
	var logs strings.Builder
	previous := slog.Default()
	slog.SetDefault(slog.New(slog.NewJSONHandler(&logs, nil)))
	defer slog.SetDefault(previous)

	c := newClient(Config{Endpoint: "http://synthetic.test/?url-secret", APIKey: t.Name()}, true)
	var bodies []*trackedErrorBody
	var key string
	statuses := []int{429, 503, 429}
	c.httpClient.Transport = responseTransportFunc(func(r *http.Request) (*http.Response, error) {
		key = r.Header.Get("Idempotency-Key")
		w := httptest.NewRecorder()
		w.Header().Set("Retry-After", "0")
		w.WriteHeader(statuses[len(bodies)])
		resp := w.Result()
		text := `{"error":"arbitrary-value","detail":"` + r.Header.Get("Authorization") + key + strings.Repeat("x", 1024) + `"}`
		body := &trackedErrorBody{Reader: strings.NewReader(text)}
		bodies = append(bodies, body)
		resp.Body = body
		return resp, nil
	})
	_, err := c.Dispatch(t.Context(), InteractionPayload{Prompt: "prompt-secret"})
	if err == nil || len(bodies) != 3 || key == "" {
		t.Fatal("expected three attempts and exhaustion")
	}
	for _, secret := range []string{"arbitrary-value", "url-secret", t.Name(), "prompt-secret", "Bearer", key} {
		if strings.Contains(logs.String(), secret) || strings.Contains(err.Error(), secret) {
			t.Fatal("sensitive data in failure output")
		}
	}
	lines := strings.Split(strings.TrimSpace(logs.String()), "\n")
	if len(lines) != 3 {
		t.Fatalf("got %d log records", len(lines))
	}
	for i, body := range bodies {
		if body.closed != 1 || body.Size()-int64(body.Len()) != errorExcerptLimit {
			t.Fatalf("attempt %d body limit or close count", i+1)
		}
		var row struct {
			Class, Action, Excerpt string
			Status, Attempt        int
		}
		if err := json.Unmarshal([]byte(lines[i]), &row); err != nil {
			t.Fatal(err)
		}
		if row.Status != statuses[i] || row.Attempt != i+1 || row.Class != []string{"rate_limited", "unavailable", "rate_limited"}[i] || row.Action != []string{"retry", "retry", "exhausted"}[i] || row.Excerpt != "redacted_at_limit" {
			t.Fatalf("unexpected log fields on attempt %d", i+1)
		}
	}
}
