package health

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"gelt/pkg/robinhood"
)

func TestRunPreMarketCheck_Success(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == "GET" {
			// Ping
			w.WriteHeader(http.StatusOK)
			return
		}

		if r.Method == "POST" {
			var req robinhood.MCPRequest
			if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
				t.Errorf("decode mock MCP request: %v", err)
				w.WriteHeader(http.StatusBadRequest)
				return
			}

			if req.Method == "ping" {
				w.WriteHeader(http.StatusOK)
				return
			}

			if req.Method == "tools/call" && req.Params.Name == "get_account" {
				if got := req.Params.Arguments["account_number"]; got != "acct-test-001" {
					t.Errorf("account_number = %v, want configured synthetic test identifier", got)
				}
				resMap := map[string]interface{}{
					"buying_power": 150.00,
				}
				resBytes, err := json.Marshal(resMap)
				if err != nil {
					t.Errorf("marshal mock buying-power result: %v", err)
					w.WriteHeader(http.StatusInternalServerError)
					return
				}
				w.WriteHeader(http.StatusOK)
				resp := robinhood.MCPResponse{
					JSONRPC: "2.0",
					ID:      req.ID,
					Result:  resBytes,
				}
				if err := json.NewEncoder(w).Encode(resp); err != nil {
					t.Errorf("encode mock MCP response: %v", err)
				}
				return
			}
		}

		w.WriteHeader(http.StatusNotFound)
	}))
	defer server.Close()

	cfg := &robinhood.MCPConfig{
		ServerURL: server.URL,
		AuthToken: "valid_token",
		AccountID: "acct-test-001",
	}

	report := RunPreMarketCheck(cfg)

	if !report.MCPReachable {
		t.Errorf("Expected MCP to be reachable")
	}
	if !report.OAuthValid {
		t.Errorf("Expected OAuth to be valid")
	}
	if !report.AccountHealth {
		t.Errorf("Expected Account Health to be healthy")
	}
}

func TestRunPreMarketCheck_LowBuyingPower(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == "GET" {
			w.WriteHeader(http.StatusOK)
			return
		}
		if r.Method == "POST" {
			var req robinhood.MCPRequest
			if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
				t.Errorf("decode mock MCP request: %v", err)
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			if req.Method == "tools/call" && req.Params.Name == "get_account" {
				resMap := map[string]interface{}{
					"buying_power": 50.00,
				}
				resBytes, err := json.Marshal(resMap)
				if err != nil {
					t.Errorf("marshal mock buying-power result: %v", err)
					w.WriteHeader(http.StatusInternalServerError)
					return
				}
				w.WriteHeader(http.StatusOK)
				resp := robinhood.MCPResponse{
					JSONRPC: "2.0",
					ID:      req.ID,
					Result:  resBytes,
				}
				if err := json.NewEncoder(w).Encode(resp); err != nil {
					t.Errorf("encode mock MCP response: %v", err)
				}
				return
			}
		}
		w.WriteHeader(http.StatusNotFound)
	}))
	defer server.Close()

	cfg := &robinhood.MCPConfig{
		ServerURL: server.URL,
		AuthToken: "valid_token",
		AccountID: "acct-test-002",
	}

	report := RunPreMarketCheck(cfg)

	if !report.MCPReachable {
		t.Errorf("Expected MCP to be reachable")
	}
	if report.AccountHealth {
		t.Errorf("Expected Account Health to fail due to low buying power")
	}
}

func TestCheckAccountHealthRequiresConfiguredAccountID(t *testing.T) {
	requests := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests++
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()

	ok, message := checkAccountHealth(&robinhood.MCPConfig{ServerURL: server.URL})
	if ok {
		t.Fatal("checkAccountHealth succeeded without an account identifier")
	}
	if message != "Account identifier is not configured" {
		t.Fatalf("unexpected diagnostic: %q", message)
	}
	if requests != 0 {
		t.Fatalf("made %d HTTP requests without an account identifier", requests)
	}
}

func TestCheckAccountHealthRejectsInvalidBuyingPower(t *testing.T) {
	for _, tc := range []struct {
		name    string
		value   interface{}
		message string
	}{
		{name: "malformed string", value: "not-a-number", message: "Invalid buying power value"},
		{name: "NaN string", value: "NaN", message: "Invalid buying power value"},
		{name: "infinite string", value: "Inf", message: "Invalid buying power value"},
		{name: "wrong type", value: true, message: "Invalid buying power type"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			result, err := json.Marshal(map[string]interface{}{"buying_power": tc.value})
			if err != nil {
				t.Fatalf("marshal synthetic buying power: %v", err)
			}
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if err := json.NewEncoder(w).Encode(robinhood.MCPResponse{
					JSONRPC: "2.0",
					Result:  result,
				}); err != nil {
					t.Errorf("encode synthetic account response: %v", err)
				}
			}))
			defer server.Close()

			ok, message := checkAccountHealth(&robinhood.MCPConfig{
				ServerURL: server.URL,
				AccountID: "acct-test-invalid-bp",
			})
			if ok || message != tc.message {
				t.Fatalf("checkAccountHealth = (%v, %q), want (false, %q)", ok, message, tc.message)
			}
		})
	}
}
