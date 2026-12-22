package robinhood

import (
	"io"
	"net/http"
	"strings"
	"testing"

	"gelt/pkg/store"
)

func TestEdgeSandboxOrder(t *testing.T) {
	journal, err := store.NewStore(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := journal.Close(); err != nil {
			t.Error(err)
		}
	})
	cfg := &MCPConfig{IsSandbox: true}
	if r, err := ExecuteSandboxOrder(nil, "TEST", 1, 10, "BUY", journal); err == nil || r != nil {
		t.Fatal("missing config", r, err)
	}
	if r, err := ExecuteSandboxOrder(cfg, "TEST", 1, 10, "BUY", nil); err == nil || r != nil {
		t.Fatal("missing journal", r, err)
	}
	if r, err := ExecuteSandboxOrder(cfg, "TEST", 0.25, 10, "BUY", journal); err != nil || r == nil || r.Status != "FILLED" || r.FillPrice != 40 || r.Quantity != 0.25 {
		t.Fatal(r, err)
	}
	// Characterize the current dry-run simulator's missing quantity guard.
	if r, err := ExecuteSandboxOrder(cfg, "TEST", 0, 10, "BUY", journal); err != nil || r == nil || r.Status != "FILLED" || r.FillPrice != 0 || r.Quantity != 0 {
		t.Fatal(r, err)
	}
}

type edgeQuoteTransport struct {
	body  string
	calls int
}

func (m *edgeQuoteTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	m.calls++
	_ = r.Body.Close()
	return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(m.body)), Request: r}, nil
}

func TestEdgeMCPQuoteResponses(t *testing.T) {
	// No listener or network fallback. Keep the override scoped to this serial test.
	prior := http.DefaultTransport
	mock := &edgeQuoteTransport{}
	http.DefaultTransport = mock
	t.Cleanup(func() { http.DefaultTransport = prior })
	cfg := &MCPConfig{ServerURL: "fixture://quote"}
	mock.body = `{"jsonrpc":"2.0","id":1,"result":{"price":"10.000000000000000001"}}`
	if q, err := FetchLiveQuote(cfg, "TEST"); err != nil || q == nil || q.LastPrice.String() != "10.000000000000000001" || mock.calls != 1 {
		t.Fatal(q, err)
	}
	for _, tc := range []struct{ name, body, want string }{
		{"truncated", `{"result":`, "failed to decode quote response"},
		{"rpc_error", `{"error":{"code":1,"message":"fixture"}}`, "MCP error: fixture"},
		{"missing", `{"result":{}}`, "no valid price"},
		{"bad_content", `{"result":{"content":[{"text":"not JSON"}]}}`, "no valid price"},
		{"invalid_price", `{"result":{"price":"NaN","ask_price":"10"}}`, "invalid quote price"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			mock.body = tc.body
			before := mock.calls
			q, err := FetchLiveQuote(cfg, "TEST")
			if q != nil || err == nil || !strings.HasPrefix(err.Error(), tc.want) || mock.calls != before+1 {
				t.Fatal(q, err, mock.calls)
			}
		})
	}
}
