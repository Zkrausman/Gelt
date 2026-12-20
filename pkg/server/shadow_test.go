package server

import (
	"encoding/json"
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
		want      float64
	}{
		{"4", "50/3", 50.0 / 3}, {"2", "-50/3", -50.0 / 3}, {"3", "0", 0},
	} {
		raw := `[{"id":"buy","plan_name":"test","symbol":"TEST","status":"CLOSED","amount_usd":50,"entry_price":3,"quantity":"50/3","exit_price":` + tc.exit + `,"pnl_usd":"` + tc.pnl + `"}]`
		if err := os.WriteFile(filepath.Join(dir, "shadow_journal.json"), []byte(raw), 0600); err != nil {
			t.Fatal(err)
		}
		rr := httptest.NewRecorder()
		s.mux.ServeHTTP(rr, httptest.NewRequest(http.MethodGet, "/api/v1/shadow", nil))
		t.Logf("dashboard %s", rr.Body.String())
		var rows []struct {
			PnL *float64 `json:"total_pnl_usd"`
		}
		if rr.Code != http.StatusOK || json.Unmarshal(rr.Body.Bytes(), &rows) != nil || len(rows) != 1 || rows[0].PnL == nil || *rows[0].PnL != tc.want {
			t.Errorf("expected numeric %v, got %s", tc.want, rr.Body.String())
		}
		plans, err := shadow.DefaultStore().GetPerformance("test")
		if err != nil || len(plans) != 1 || plans[0].TotalPnLUSD.String() != tc.pnl {
			t.Fatalf("lost exact P&L: %v, %v", plans, err)
		}
	}
}
