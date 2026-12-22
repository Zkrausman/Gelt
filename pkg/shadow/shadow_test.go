package shadow

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"gelt/internal/money"
)

func TestShadowStore(t *testing.T) {
	tempDir, err := os.MkdirTemp("", "gelt_shadow_test")
	if err != nil {
		t.Fatalf("failed to create temp dir: %v", err)
	}
	defer os.RemoveAll(tempDir)

	filePath := filepath.Join(tempDir, "shadow_journal.json")
	store := NewStore(filePath, filepath.Join(tempDir, "cycles.json"))

	trades, err := store.Load()
	if err != nil {
		t.Fatalf("expected empty load, got error: %v", err)
	}
	if len(trades) != 0 {
		t.Fatalf("expected 0 trades, got %d", len(trades))
	}

	// Add sample closed trade
	sample := ShadowTrade{
		ID:         "shadow-1",
		PlanName:   "RangeBoundDefensivePlan",
		Symbol:     "SPY",
		Side:       "buy",
		EntryPrice: money.Int(450),
		ExitPrice:  money.MustParse("452.25"),
		Quantity:   money.MustParse("0.022"),
		AmountUSD:  money.Int(10),
		PnLUSD:     money.MustParse("0.05"),
		PnLPct:     money.MustParse("0.5"),
		Status:     "CLOSED",
		EntryTime:  time.Now().Add(-50 * time.Minute),
		ExitTime:   time.Now().Add(-40 * time.Minute),
	}

	if err := store.addTrade(sample); err != nil {
		t.Fatalf("failed to add shadow trade: %v", err)
	}

	loaded, _ := store.Load()
	if len(loaded) != 1 {
		t.Fatalf("expected 1 loaded trade, got %d", len(loaded))
	}

	perf, err := store.GetPerformance("IntradayAlphaPlan")
	if err != nil {
		t.Fatalf("failed to get performance: %v", err)
	}

	if len(perf) != 1 {
		t.Fatalf("expected 1 plan performance entry, got %d", len(perf))
	}

	if perf[0].PlanName != "RangeBoundDefensivePlan" {
		t.Errorf("expected RangeBoundDefensivePlan, got %s", perf[0].PlanName)
	}
	if perf[0].WinRate != money.Int(100) {
		t.Errorf("expected 100%% win rate, got %.1f%%", perf[0].WinRate)
	}
	if !perf[0].ProfitFactor.IsZero() {
		t.Errorf("expected undefined all-win ProfitFactor to be suppressed as 0, got %.2f", perf[0].ProfitFactor)
	}
	if perf[0].AvgWin != money.MustParse("0.05") {
		t.Errorf("expected AvgWin 0.05, got %.2f", perf[0].AvgWin)
	}

	// Add loss trade and another win to test multi-trade metrics & MaxDrawdown
	sampleLoss := ShadowTrade{
		ID:         "shadow-2",
		PlanName:   "RangeBoundDefensivePlan",
		Symbol:     "QQQ",
		Side:       "buy",
		EntryPrice: money.Int(380),
		ExitPrice:  money.Int(375),
		Quantity:   money.MustParse("0.02"),
		AmountUSD:  money.MustParse("7.60"),
		PnLUSD:     money.MustParse("-0.10"),
		PnLPct:     money.MustParse("-1.3"),
		Status:     "CLOSED",
		EntryTime:  time.Now().Add(-30 * time.Minute),
		ExitTime:   time.Now().Add(-20 * time.Minute),
	}
	sampleWin2 := ShadowTrade{
		ID:         "shadow-3",
		PlanName:   "RangeBoundDefensivePlan",
		Symbol:     "AAPL",
		Side:       "buy",
		EntryPrice: money.Int(180),
		ExitPrice:  money.Int(185),
		Quantity:   money.MustParse("0.03"),
		AmountUSD:  money.MustParse("5.40"),
		PnLUSD:     money.MustParse("0.15"),
		PnLPct:     money.MustParse("2.7"),
		Status:     "CLOSED",
		EntryTime:  time.Now().Add(-10 * time.Minute),
		ExitTime:   time.Now(),
	}

	_ = store.addTrade(sampleLoss)
	_ = store.addTrade(sampleWin2)

	perf2, err := store.GetPerformance("IntradayAlphaPlan")
	if err != nil {
		t.Fatalf("failed to get performance: %v", err)
	}

	p := perf2[0]
	if p.TotalTrades != 3 {
		t.Errorf("expected 3 total trades, got %d", p.TotalTrades)
	}
	if p.WinCount != 2 {
		t.Errorf("expected 2 wins, got %d", p.WinCount)
	}
	if p.LossCount != 1 {
		t.Errorf("expected 1 loss, got %d", p.LossCount)
	}
	// Gross profit: 0.05 + 0.15 = 0.20
	// Gross loss: 0.10
	// Profit factor: 0.20 / 0.10 = 2.0
	if p.ProfitFactor != money.Int(2) {
		t.Errorf("expected ProfitFactor 2.0, got %.2f", p.ProfitFactor)
	}
	// Avg win: 0.20 / 2 = 0.10
	if p.AvgWin != money.MustParse("0.10") {
		t.Errorf("expected AvgWin 0.10, got %.2f", p.AvgWin)
	}
	// Avg loss: 0.10 / 1 = 0.10
	if p.AvgLoss != money.MustParse("0.10") {
		t.Errorf("expected AvgLoss 0.10, got %.2f", p.AvgLoss)
	}
	// Equity sequence: trade1 PnL +0.05 (cum=0.05, peak=0.05, dd=0), trade2 PnL -0.10 (cum=-0.05, peak=0.05, dd=0.10), trade3 PnL +0.15 (cum=0.10, peak=0.10, dd=0)
	// Max drawdown = 0.10
	if p.MaxDrawdown != money.MustParse("0.10") {
		t.Errorf("expected MaxDrawdown 0.10, got %.2f", p.MaxDrawdown)
	}
}

func TestUpdateTrades(t *testing.T) {
	tmpFile := filepath.Join(t.TempDir(), "shadow_update_test.json")
	store := NewStore(tmpFile, tmpFile+"_cycles.json")

	trade1 := ShadowTrade{ID: "t1", PnLUSD: money.Int(0), Status: "OPEN"}
	trade2 := ShadowTrade{ID: "t2", PnLUSD: money.Int(10), Status: "CLOSED"}

	err := store.addTrade(trade1)
	if err != nil {
		t.Fatalf("expected nil error, got %v", err)
	}
	_ = store.addTrade(trade2)

	// Update t1
	updatedTrade := trade1
	updatedTrade.PnLUSD = money.Int(50)

	err = store.updateTrades([]ShadowTrade{updatedTrade})
	if err != nil {
		t.Fatalf("expected nil error on update, got %v", err)
	}

	loaded, _ := store.Load()
	if len(loaded) != 2 {
		t.Fatalf("expected 2 trades, got %d", len(loaded))
	}

	if loaded[0].ID == "t1" && loaded[0].PnLUSD != money.Int(50) {
		t.Errorf("expected PnLUSD 50.0 for t1, got %v", loaded[0].PnLUSD)
	}
}

func TestUpdateTrades_DuplicateIDs(t *testing.T) {
	tmpFile := filepath.Join(t.TempDir(), "shadow_dup_update_test.json")
	store := NewStore(tmpFile, tmpFile+"_cycles.json")

	trade1 := ShadowTrade{ID: "dup1", Status: "OPEN"}
	trade2 := ShadowTrade{ID: "dup1", Status: "OPEN"}

	_ = store.addTrade(trade1)
	_ = store.addTrade(trade2)

	updated := trade1
	updated.Status = "CLOSED"

	err := store.updateTrades([]ShadowTrade{updated})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	loaded, _ := store.Load()
	for _, tr := range loaded {
		if tr.ID == "dup1" && tr.Status != "CLOSED" {
			t.Errorf("expected all duplicate trades with ID dup1 to be CLOSED, but found one still OPEN")
		}
	}
}

func TestSaveCycleResultGuarded(t *testing.T) {
	tempDir, err := os.MkdirTemp("", "gelt_shadow_cycles_test")
	if err != nil {
		t.Fatalf("failed to create temp dir: %v", err)
	}
	defer os.RemoveAll(tempDir)

	filePath := filepath.Join(tempDir, "shadow_journal.json")
	cyclesFilePath := filepath.Join(tempDir, "cycles.json")
	store := NewStore(filePath, cyclesFilePath)

	// Save a result
	res := EnsembleResult{
		CycleNumber:   1,
		EvalTime:      time.Now(),
		TotalDeployed: money.Int(1000),
		Signals: []EnsembleSignal{
			{Symbol: "BTC", Signal: "BUY", Score: 85.0},
		},
	}

	if err := store.SaveCycleResultGuarded(money.Int(1000), res); err != nil {
		t.Fatalf("SaveCycleResultGuarded failed: %v", err)
	}

	// Load it back
	results, err := store.LoadCycleResults()
	if err != nil {
		t.Fatalf("LoadCycleResults failed: %v", err)
	}

	if len(results) != 1 {
		t.Fatalf("Expected 1 result, got %d", len(results))
	}

	if results[0].CycleNumber != 1 || results[0].Signals[0].Symbol != "BTC" {
		t.Errorf("Loaded cycle result data mismatched: %+v", results[0])
	}
}

func TestShadowTradeNewFields(t *testing.T) {
	trade := ShadowTrade{
		ID:           "test-trade-new-fields",
		PlanName:     "IntradayAlphaPlan",
		Symbol:       "BTC",
		AssetClass:   "CRYPTO",
		Side:         "buy",
		EntryPrice:   money.MustParse("65097.5"),
		PeakPrice:    money.MustParse("65097.5"),
		MarketPrice:  money.Int(65000),
		FillPrice:    money.MustParse("65097.5"),
		Quantity:     money.MustParse("0.015"),
		AmountUSD:    money.MustParse("976.46"),
		SlippagePct:  money.MustParse("0.0015"),
		SlippageUSD:  money.MustParse("1.46"),
		Status:       "OPEN",
		IntradayOnly: false,
		SignalTime:   time.Now().Add(-10 * time.Minute),
		EntryTime:    time.Now().Add(-9 * time.Minute),
	}

	if trade.AssetClass != "CRYPTO" {
		t.Errorf("expected CRYPTO asset class, got %s", trade.AssetClass)
	}

	if trade.SlippagePct != money.MustParse("0.0015") {
		t.Errorf("expected 0.0015 slippage pct, got %v", trade.SlippagePct)
	}

	if trade.MarketPrice != money.Int(65000) {
		t.Errorf("expected 65000 market price, got %v", trade.MarketPrice)
	}
}

func TestPlanPerformanceWire(t *testing.T) {
	var record PlanPerformance
	if err := json.Unmarshal([]byte(`{"plan_name":"test","total_trades":3,"win_rate":62.5,"pnl_pct":-0.125,"profit_factor":1.75,"total_pnl_usd":"-50/3","avg_win":1.005,"avg_loss":-1.005,"max_drawdown":0}`), &record); err != nil {
		t.Fatal(err)
	}
	raw, err := json.Marshal(record)
	if err != nil {
		t.Fatal(err)
	}
	var out map[string]json.RawMessage
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatal(err)
	}
	for key, want := range map[string]string{"plan_name": `"test"`, "total_trades": "3", "win_rate": "62.5", "pnl_pct": "-0.125", "profit_factor": "1.75", "total_pnl_usd": `"-16.67"`, "avg_win": `"1.01"`, "avg_loss": `"-1.01"`, "max_drawdown": `"0.00"`} {
		if string(out[key]) != want {
			t.Errorf("%s: got %s, want %s", key, out[key], want)
		}
	}
	var round PlanPerformance
	if err := json.Unmarshal(raw, &round); err != nil || round.PlanName != "test" || round.TotalTrades != 3 || record.TotalPnLUSD.String() != "-50/3" || round.TotalPnLUSD.String() != "-16.67" {
		t.Fatalf("round trip: %+v, %v", round, err)
	}
	if round.WinRate != record.WinRate || round.PnLPct != record.PnLPct || round.ProfitFactor != record.ProfitFactor {
		t.Fatalf("ratio round trip: %+v", round)
	}
}

func TestExactShadowRatiosAndNumericProjection(t *testing.T) {
	dir := t.TempDir()
	store := NewStore(filepath.Join(dir, "trades.json"), filepath.Join(dir, "cycles.json"))
	var trades []ShadowTrade
	for i, price := range []int64{4, 0, 3} {
		trade := ShadowTrade{ID: string(rune('a' + i)), PlanName: "exact", Status: "CLOSED", EntryPrice: money.Int(3), Quantity: money.Int(1)}
		trade.markAt(money.Int(price))
		trades = append(trades, trade)
	}
	if err := store.save(trades); err != nil {
		t.Fatal(err)
	}
	loaded, err := store.Load()
	if err != nil || len(loaded) != 3 || loaded[0].PnLPct.String() != "100/3" {
		t.Fatalf("journal lost exact ratio: %+v, %v", loaded, err)
	}
	perf, err := store.GetPerformance("exact")
	if err != nil || len(perf) != 1 || perf[0].WinRate.String() != "100/3" || perf[0].ProfitFactor.String() != "1/3" || !perf[0].PnLPct.IsZero() {
		t.Fatalf("performance: %+v, %v", perf, err)
	}
	now := time.Unix(100, 0)
	state := PaperRunnerRiskState{ObservedAt: now, Healthy: true, EquityUSD: money.Int(2), DayStartEquityUSD: money.Int(3), HighWaterEquityUSD: money.Int(3)}
	limits := PaperRunnerRiskLimits{MaxOpenOrders: 1, MaxDailyLossUSD: money.Int(1), MaxDrawdownPercent: money.MustParse("33.33333333333333333333"), MaxPositionRiskUSD: money.Int(1), MaxQuoteAge: time.Minute, MaxStateAge: time.Minute}
	gate := EvaluatePaperRunnerGate(now, state, limits, PaperRunnerCandidate{StructureValid: true, QuoteAt: now, MaximumLossUSD: money.Int(1)})
	if gate.DrawdownPercent.String() != "100/3" || gate.CircuitBreakerStatus != "halted" {
		t.Fatalf("drawdown: %+v", gate)
	}
	perf[0].PnLPct = loaded[0].PnLPct
	for _, tc := range []struct {
		value     any
		key, want string
	}{
		{loaded[0], "pnl_pct", "33.33333333333333333333"},
		{perf[0], "pnl_pct", "33.33333333333333333333"},
		{perf[0], "win_rate", "33.33333333333333333333"},
		{perf[0], "profit_factor", "0.33333333333333333333"},
		{gate, "DrawdownPercent", "33.33333333333333333333"},
	} {
		raw, err := json.Marshal(tc.value)
		var fields map[string]json.RawMessage
		if err != nil || json.Unmarshal(raw, &fields) != nil || string(fields[tc.key]) != tc.want {
			t.Fatalf("%s: %s (%v)", tc.key, raw, err)
		}
	}
}
