package shadow

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"gelt/internal/money"
)

func exact(t *testing.T, s string) money.Decimal {
	t.Helper()
	v, err := money.Parse(s)
	if err != nil {
		t.Fatal(err)
	}
	return v
}

func TestExactCapitalRestart(t *testing.T) {
	for _, capUSD := range []int64{90, 100} {
		path := filepath.Join(t.TempDir(), "trades")
		budget := money.Int(capUSD)
		for i, v := range []money.Decimal{exact(t, "0.1"), exact(t, "0.2"), budget.Sub(exact(t, "0.3"))} {
			trade := ShadowTrade{ID: fmt.Sprint(i), PlanName: fmt.Sprint(i), Symbol: "BTC", Status: "OPEN", AmountUSD: v}
			if err := NewStore(path, "").ReserveTrade(trade, budget); err != nil {
				t.Fatal(err)
			}
		}
		for _, delta := range []string{"0.000001", "0.00000000000000000001"} {
			trade := ShadowTrade{ID: "over", PlanName: "over", Symbol: "BTC", Status: "OPEN", AmountUSD: exact(t, delta)}
			if err := NewStore(path, "").ReserveTrade(trade, budget); !errors.Is(err, ErrInsufficientShadowCapital) {
				t.Fatalf("%d plus %s: %v", capUSD, delta, err)
			}
			if err := NewStore(path, "").VerifyCapitalReservation(budget.Add(trade.AmountUSD)); !errors.Is(err, ErrInvalidShadowReservation) {
				t.Fatalf("budget drift: %v", err)
			}
		}
	}
}

func TestExactJournalReplay(t *testing.T) {
	path := filepath.Join(t.TempDir(), "journal")
	raw := []byte(`[{"id":"a","plan_name":"p","status":"CLOSED","pnl_usd":0.1,"quantity":"0.000207381","entry_price":1,"market_price":"1","fill_price":1,"exit_price":1,"entry_time":"2026-01-01T00:00:00Z","exit_time":"2026-01-02T00:00:00Z","slippage_usd":"0.000000520","extra":1},{"id":"b","plan_name":"p","status":"CLOSED","pnl_usd":"0.2"},{"id":"c","plan_name":"p","status":"CLOSED","pnl_usd":-0.29999999999999999999}]`)
	if err := os.WriteFile(path, raw, 0600); err != nil {
		t.Fatal(err)
	}
	for range 12 {
		store := NewStore(path, "")
		trades, err := store.Load()
		if err != nil {
			t.Fatal(err)
		}
		perf, err := store.GetPerformance("")
		if err != nil || len(perf) != 1 || perf[0].TotalPnLUSD != exact(t, "0.00000000000000000001") {
			t.Fatalf("%v %v", perf, err)
		}
		rows, err := store.LoadRecordedStatusForReport()
		if err != nil || len(rows) != 3 || rows[0].RecordedSlippageUSD == nil || *rows[0].RecordedSlippageUSD != exact(t, "0.00000052") || rows[0].Quantity != exact(t, "0.000207381") {
			t.Fatalf("%v %v", rows, err)
		}
		if err = store.save(trades); err != nil {
			t.Fatal(err)
		}
	}
}

func TestExactRunnerRestartAndBreakers(t *testing.T) {
	path := filepath.Join(t.TempDir(), "journal")
	now := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
	var control ExactPaperRunnerControl
	raw := `{"schema_version":1,"initialized":true,"account_id":"11111111-2222-4333-8444-555555555555","updated_at":"2026-12-01T12:00:00Z","session_date":"2026-12-01","day_start_equity_usd":"100.00000000000000000001","high_water_equity_usd":100.00000000000000000001,"breaker_tripped":false,"lockout_latched":false,"reconciliation_pending":false}`
	if err := json.Unmarshal([]byte(raw), &control); err != nil {
		t.Fatal(err)
	}
	if err := NewStore(path, "").SaveExactPaperRunnerControl(control); err != nil {
		t.Fatal(err)
	}
	got, err := NewStore(path, "").LoadExactPaperRunnerControl()
	if err != nil || got.DayStartEquityUSD != exact(t, "100.00000000000000000001") {
		t.Fatal(got, err)
	}
	if _, err := NewStore(path, "").LoadPaperRunnerControl(); err == nil {
		t.Fatal("lossy legacy read")
	}
	if err := NewStore(path, "").LatchPaperRunnerLockout(now, "operator_kill_switch"); err != nil {
		t.Fatal(err)
	}
	latched, err := NewStore(path, "").LoadExactPaperRunnerControl()
	if err != nil || !latched.LockoutLatched || latched.HighWaterEquityUSD != got.HighWaterEquityUSD {
		t.Fatal(latched, err)
	}
	state := PaperRunnerRiskState{Healthy: true, ObservedAt: now, EquityUSD: money.Int(90), DayStartEquityUSD: got.DayStartEquityUSD, HighWaterEquityUSD: got.HighWaterEquityUSD, ExistingPositionRiskUSD: exact(t, "89.90000000000000000001")}
	limits := PaperRunnerRiskLimits{MaxStateAge: time.Minute, MaxOpenOrders: 1, MaxDailyLossUSD: money.Int(10), MaxDrawdownPercent: money.Int(10), MaxPositionRiskUSD: money.Int(90)}
	gate := EvaluatePaperRunnerGate(now, state, limits, PaperRunnerCandidate{StructureValid: true, QuoteAt: now, MaximumLossUSD: exact(t, "0.1")})
	if gate.Allowed || len(gate.Reasons) != 3 || gate.DailyLossUSD != exact(t, "10.00000000000000000001") || gate.ProjectedPositionRiskUSD != exact(t, "90.00000000000000000001") {
		t.Fatalf("%+v", gate)
	}
}

func TestSparseRecordedDecimalsAndExtensionMetadata(t *testing.T) {
	for _, raw := range []string{
		`[{"id":"old","status":"CLOSED","pnl_usd":0.1,"exit_price":null}]`,
		`[{"id":"old","status":"CLOSED","pnl_usd":0.1,"extra":{"Status":"metadata"}}]`,
	} {
		t.Run(raw, func(t *testing.T) {
			for _, read := range []func([]byte) ([]RecordedStatusEntry, error){ReplayRecordedStatus, replayRecordedStatusForReport} {
				rows, err := read([]byte(raw))
				if err != nil || len(rows) != 1 || rows[0].RecordedPnLUSD == nil || *rows[0].RecordedPnLUSD != exact(t, "0.1") || rows[0].RecordedSlippageUSD != nil {
					t.Fatalf("legacy replay: %v %v", rows, err)
				}
			}
		})
	}
}
