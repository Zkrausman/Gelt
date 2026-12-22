package server

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"gelt/pkg/config"
	"gelt/pkg/shadow"
)

func TestDashboardRecurringShadowPnL(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	dir, err := config.UserJournalsDir()
	if err != nil {
		t.Fatal(err)
	}
	s := &TelemetryServer{mux: http.NewServeMux()}
	s.setupRoutes()
	// $50 at $3 buys 50/3 units. Closing at $4 or $2 earns or loses $50/3.
	for _, tc := range []struct {
		exit, pnl string
		want      string
	}{
		{"4", "50/3", "16.67"}, {"2", "-50/3", "-16.67"}, {"3", "0", "0.00"},
	} {
		raw := `[{"id":"buy","plan_name":"test","symbol":"TEST","status":"CLOSED","amount_usd":50,"entry_price":3,"quantity":"50/3","exit_price":` + tc.exit + `,"pnl_usd":"` + tc.pnl + `"}]`
		if err := os.WriteFile(filepath.Join(dir, "shadow_journal.json"), []byte(raw), 0600); err != nil {
			t.Fatal(err)
		}
		rr := httptest.NewRecorder()
		s.mux.ServeHTTP(rr, httptest.NewRequest(http.MethodGet, "/api/v1/shadow", nil))
		t.Logf("dashboard %s", rr.Body.String())
		var rows []struct {
			PnL *string `json:"total_pnl_usd"`
		}
		if rr.Code != http.StatusOK || json.Unmarshal(rr.Body.Bytes(), &rows) != nil || len(rows) != 1 || rows[0].PnL == nil || *rows[0].PnL != tc.want {
			t.Errorf("expected fixed-scale string %v, got %s", tc.want, rr.Body.String())
		}
		plans, err := shadow.DefaultStore().GetPerformance("test")
		if err != nil || len(plans) != 1 || plans[0].TotalPnLUSD.String() != tc.pnl {
			t.Fatalf("lost exact P&L: %v, %v", plans, err)
		}
	}
}

type riskPositionTransport struct{}

const riskFixtureURL = "https://risk-fixture.invalid/telemetry"

func (riskPositionTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	if req.Body != nil {
		if err := req.Body.Close(); err != nil {
			return nil, err
		}
	}
	if req.Method != http.MethodPost || req.URL.String() != riskFixtureURL {
		return nil, errors.New("unexpected risk fixture request")
	}
	w := httptest.NewRecorder()
	_, _ = w.Write([]byte(`{"result":{"positions":[{"symbol":"TEST","quantity":"0.0002072479","unrealized_pnl":"-50/3"},{"symbol":"ZERO","quantity":0,"unrealized_pnl":0}]}}`))
	return w.Result(), nil
}

func TestRiskPositionWire(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	// Keep this test serial. The telemetry client uses the default transport.
	original := http.DefaultTransport
	http.DefaultTransport = riskPositionTransport{}
	t.Cleanup(func() { http.DefaultTransport = original })
	dir := filepath.Join(home, ".gelt")
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	// Keep LoadAppConfig from migrating the legacy handler fixture.
	if err := os.WriteFile(filepath.Join(dir, "mcp.json"), []byte("{}"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "gelt_mcp.json"), []byte(`{"server_url":"`+riskFixtureURL+`"}`), 0600); err != nil {
		t.Fatal(err)
	}
	s := &TelemetryServer{mux: http.NewServeMux()}
	s.setupRoutes()
	rr := httptest.NewRecorder()
	s.mux.ServeHTTP(rr, httptest.NewRequest(http.MethodGet, "/api/v1/risk", nil))
	var data struct {
		Positions []map[string]string `json:"active_positions"`
	}
	if rr.Code != http.StatusOK || json.Unmarshal(rr.Body.Bytes(), &data) != nil || len(data.Positions) != 2 {
		t.Fatal(rr.Body.String())
	}
	for i, want := range []struct{ symbol, qty, pnl string }{{"TEST", "0.000207248", "-16.67"}, {"ZERO", "0.000000000", "0.00"}} {
		got := data.Positions[i]
		if got["symbol"] != want.symbol || got["qty"] != want.qty || got["unrealized_pnl"] != want.pnl || got["atr_stop"] != "0.00" {
			t.Error(got)
		}
	}
}
