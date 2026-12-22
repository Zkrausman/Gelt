package health

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"reflect"
	"strings"
	"testing"
	"testing/synctest"

	"gelt/pkg/robinhood"
)

type edgeTransport string

func (body edgeTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	reply := "{}"
	if req.Body != nil {
		var rpc robinhood.MCPRequest
		decodeErr := json.NewDecoder(req.Body).Decode(&rpc)
		if err := req.Body.Close(); err != nil {
			return nil, err
		}
		if decodeErr != nil {
			return nil, decodeErr
		}
		switch {
		case rpc.Method == "ping":
		case rpc.Method == "tools/call" && rpc.Params.Name == "get_account":
			reply = string(body)
		default:
			return nil, fmt.Errorf("unexpected method %q", rpc.Method)
		}
	}
	return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(reply))}, nil
}

func TestEdgeDiagnostics(t *testing.T) {
	// Serial subtests restore the process transport before any parallel test runs.
	for _, tc := range []struct {
		name, reply string
		healthy     bool
		message     string
	}{
		{"healthy", `{"result":{"buying_power":100}}`, true, "Healthy (BP: $100.00)"},
		{"degraded", `{"result":{"buying_power":"99.99"}}`, false, "Insufficient Buying Power (BP: $99.99 < $100.00)"},
		{"invalid", `{"result":{"buying_power":"NaN"}}`, false, "Invalid buying power value"},
		{"error", `{"error":{"code":1,"message":"fixture unavailable"}}`, false, "MCP Error: fixture unavailable"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			old := http.DefaultTransport
			http.DefaultTransport = edgeTransport(tc.reply)
			defer func() { http.DefaultTransport = old }()
			cfg := &robinhood.MCPConfig{ServerURL: "https://fixture.invalid", AuthToken: "fixture", AccountID: "synthetic"}
			status := "FAIL"
			if tc.healthy {
				status = "PASS"
			}
			want := HealthReport{MCPReachable: true, OAuthValid: true, AccountHealth: tc.healthy, Checks: []CheckResult{
				{Name: "MCP Server Pulse", Status: "PASS", Message: "Reachable"},
				{Name: "OAuth State", Status: "PASS", Message: "Token Active and Valid"},
				{Name: "Account Health", Status: status, Message: tc.message},
			}}
			// Virtual time keeps the measured latencies deterministic without editing reports.
			synctest.Test(t, func(t *testing.T) {
				var first string
				for i := 0; i < 2; i++ {
					got := RunPreMarketCheck(cfg)
					if !reflect.DeepEqual(got, want) {
						t.Fatalf("got %+v, want %+v", got, want)
					}
					wire, err := json.Marshal(got)
					if err != nil {
						t.Fatal(err)
					}
					if i == 1 && string(wire) != first {
						t.Fatalf("JSON changed from %s to %s", first, wire)
					}
					first = string(wire)
				}
			})
		})
	}
}
