package risk

import (
	"math"
	"testing"
	"time"

	"gelt/internal/money"
	"gelt/pkg/config"
	"gelt/pkg/notify"
	"gelt/pkg/options"
)

func TestValidateTrade(t *testing.T) {
	limits := DefaultRiskLimits(nil)

	// Test valid trade
	err := limits.ValidateTrade("AAPL", 100.0, 5000.0)
	if err != nil {
		t.Fatalf("expected valid trade, got error: %v", err)
	}

	// Test trade exceeding max trade USD
	err = limits.ValidateTrade("TSLA", 1000.0, 10000.0)
	if err == nil {
		t.Fatalf("expected error for exceeding MaxTradeUsd, got nil")
	}

	// Test trade exceeding position percentage limit
	err = limits.ValidateTrade("NVDA", 400.0, 5000.0) // 8% > 5%
	if err == nil {
		t.Fatalf("expected error for exceeding MaxPositionPct, got nil")
	}
}

func TestGetAdaptiveRiskGuardrails(t *testing.T) {
	spy := GetAdaptiveRiskGuardrails("SPY", nil)
	if spy.StopLossPct != 0.35 || spy.TargetProfitPct != 0.70 {
		t.Errorf("expected 0.35%% stop and 0.70%% target for SPY, got %.2f%% / %.2f%%", spy.StopLossPct, spy.TargetProfitPct)
	}

	qqq := GetAdaptiveRiskGuardrails("QQQ", nil)
	if qqq.StopLossPct != 0.50 || qqq.TargetProfitPct != 1.00 {
		t.Errorf("expected 0.50%% stop and 1.00%% target for QQQ, got %.2f%% / %.2f%%", qqq.StopLossPct, qqq.TargetProfitPct)
	}

	equity := GetAdaptiveRiskGuardrails("NVDA", nil)
	if equity.StopLossPct != 1.50 || equity.TargetProfitPct != 3.00 {
		t.Errorf("expected 1.50%% stop and 3.00%% target for NVDA, got %.2f%% / %.2f%%", equity.StopLossPct, equity.TargetProfitPct)
	}
}

func TestIsPreCloseWindow(t *testing.T) {
	loc, _ := time.LoadLocation("America/New_York")
	t350 := time.Date(2026, 7, 24, 15, 52, 0, 0, loc)
	if !IsPreCloseWindow(t350) {
		t.Errorf("expected 3:52 PM ET to be in pre-close window")
	}

	t200 := time.Date(2026, 7, 24, 14, 0, 0, 0, loc)
	if IsPreCloseWindow(t200) {
		t.Errorf("expected 2:00 PM ET not to be in pre-close window")
	}
}

func TestEquityRiskProfileRejection(t *testing.T) {
	profile := DefaultEquityRiskProfile() // MaxTradeUsd = $10.00

	// Valid $8.00 equity trade
	if err := profile.ValidateEquityTrade("AAPL", 8.00, 50.00); err != nil {
		t.Errorf("expected $8.00 trade to pass, got error: %v", err)
	}

	// $12.00 equity trade MUST be rejected
	err := profile.ValidateEquityTrade("AAPL", 12.00, 50.00)
	if err == nil {
		t.Fatalf("expected $12.00 equity trade to be rejected, got nil error")
	}
}

func TestOptionsRiskProfileNominalExposure(t *testing.T) {
	profile := DefaultOptionsRiskProfile() // MaxContractsPerTrade = 1, MaxDailyLossPct = 20.0%

	contract := options.OptionContract{
		Symbol:        "SPY260814C00500000",
		Underlying:    "SPY",
		Type:          options.Call,
		Strike:        500.0,
		Premium:       1.50, // $1.50 premium
		DaysToExpiry:  14,   // 14 DTE
		Delta:         0.50,
		ImpliedVolPct: 35.0,
	}

	// $1.50 options contract MUST be accepted with $150 nominal exposure
	nominal, err := profile.ValidateOptionsTrade(contract, 1, 10.00) // $10 projected loss < $30 max loss (20% of $150)
	if err != nil {
		t.Fatalf("expected $1.50 option contract to be accepted, got error: %v", err)
	}

	if nominal != 150.00 {
		t.Errorf("expected $150.00 nominal exposure for $1.50 contract, got $%.2f", nominal)
	}

	// Test loss limit rejection: $40 projected loss > 20% of $150 ($30 max loss) MUST be rejected before transmission
	_, errLoss := profile.ValidateOptionsTrade(contract, 1, 40.00)
	if errLoss == nil {
		t.Fatalf("expected options order violating percentage loss limit to be rejected, got nil error")
	}
}

func TestRiskValidatorsRejectNonFiniteFinancialInputs(t *testing.T) {
	t.Run("equity amount", func(t *testing.T) {
		if err := DefaultEquityRiskProfile().ValidateEquityTrade("AAPL", math.NaN(), 50); err == nil {
			t.Fatal("NaN equity amount must be rejected")
		}
	})

	t.Run("trade amount", func(t *testing.T) {
		if err := DefaultRiskLimits(nil).ValidateTrade("AAPL", math.NaN(), 50); err == nil {
			t.Fatal("NaN trade amount must be rejected")
		}
	})

	t.Run("option premium", func(t *testing.T) {
		profile := DefaultOptionsRiskProfile()
		contract := options.OptionContract{Premium: math.NaN(), DaysToExpiry: 30, ImpliedVolPct: 30}
		if exposure, err := profile.ValidateOptionsTrade(contract, 1, 1); err == nil {
			t.Fatalf("NaN option premium accepted: exposure=%v", exposure)
		}
	})

	t.Run("projected loss", func(t *testing.T) {
		profile := DefaultOptionsRiskProfile()
		contract := options.OptionContract{Premium: 1.5, DaysToExpiry: 30, ImpliedVolPct: 30}
		if _, err := profile.ValidateOptionsTrade(contract, 1, math.NaN()); err == nil {
			t.Fatal("NaN projected loss must be rejected")
		}
	})
}

func BenchmarkIsPreCloseWindow(b *testing.B) {
	loc, _ := time.LoadLocation("America/New_York")
	t := time.Date(2026, 7, 24, 15, 52, 0, 0, loc)
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		IsPreCloseWindow(t)
	}
}

func init() {
	// Disable delivery and ambient webhook lookup. Risk tests need no socket.
	notify.DefaultDispatcher.SetEndpoint("")
}

func TestTestAccountRiskLimitsClamping(t *testing.T) {
	cfg := &config.AppConfig{
		Risk: config.RiskConfig{
			MaxPositionPct:     money.Int(30), // Should clamp to 20.0
			DefaultStopLossPct: money.Int(4),
		},
	}
	limits := TestAccountRiskLimits(cfg)
	if limits.MaxPositionPct != 20.0 {
		t.Fatalf("expected MaxPositionPct to clamp to 20.0, got %f", limits.MaxPositionPct)
	}
	if limits.StopLossPct != 4.0 {
		t.Fatalf("expected StopLossPct to be 4.0, got %f", limits.StopLossPct)
	}

	cfgZero := &config.AppConfig{
		Risk: config.RiskConfig{
			MaxPositionPct: money.Int(0), // Should fallback to default 20.0
		},
	}
	limitsZero := TestAccountRiskLimits(cfgZero)
	if limitsZero.MaxPositionPct != 20.0 {
		t.Fatalf("expected MaxPositionPct to fallback to 20.0 for zero config, got %f", limitsZero.MaxPositionPct)
	}
}

func TestGetAdaptiveRiskGuardrailsValidation(t *testing.T) {
	cfg := &config.AppConfig{
		Risk: config.RiskConfig{
			DefaultStopLossPct: money.MustParse("3.5"),
			PerSymbolStopLoss: map[string]float64{
				"SPY":  -1.0, // Should be rejected, fallback to DefaultStopLossPct
				"QQQ":  0.0,  // Should be rejected, fallback to DefaultStopLossPct
				"AAPL": 1.5,  // Should be accepted
			},
		},
	}

	spyProfile := GetAdaptiveRiskGuardrails("SPY", cfg)
	if spyProfile.StopLossPct != 3.5 {
		t.Fatalf("expected SPY StopLossPct to fallback to 3.5 due to negative config, got %f", spyProfile.StopLossPct)
	}

	qqqProfile := GetAdaptiveRiskGuardrails("QQQ", cfg)
	if qqqProfile.StopLossPct != 3.5 {
		t.Fatalf("expected QQQ StopLossPct to fallback to 3.5 due to zero config, got %f", qqqProfile.StopLossPct)
	}

	aaplProfile := GetAdaptiveRiskGuardrails("AAPL", cfg)
	if aaplProfile.StopLossPct != 1.5 {
		t.Fatalf("expected AAPL StopLossPct to be 1.5, got %f", aaplProfile.StopLossPct)
	}

	tslaProfile := GetAdaptiveRiskGuardrails("TSLA", cfg) // NVDA fallback should be ignored, fall back to DefaultStopLossPct since it's not configured
	if tslaProfile.StopLossPct != 3.5 {
		t.Fatalf("expected TSLA StopLossPct to fallback to 3.5 due to missing config, got %f", tslaProfile.StopLossPct)
	}
}

func TestBacktestRepeatabilityIndependentOfConfig(t *testing.T) {
	// Verify that calling TestAccountRiskLimits(nil) is fully deterministic
	// and doesn't read from the global environment.
	limits1 := TestAccountRiskLimits(nil)
	limits2 := TestAccountRiskLimits(nil)

	if limits1.MaxPositionPct != limits2.MaxPositionPct || limits1.StopLossPct != limits2.StopLossPct {
		t.Fatalf("TestAccountRiskLimits(nil) is not deterministic: %v != %v", limits1, limits2)
	}
	if limits1.MaxPositionPct != 20.0 {
		t.Fatalf("expected deterministic MaxPositionPct to be 20.0, got %f", limits1.MaxPositionPct)
	}
}

func TestTradeExactPositionBoundary(t *testing.T) {
	limits := RiskLimits{MaxTradeUsd: 10, MaxPositionPct: 7}
	if err := limits.ValidateTrade("fixture", 0.07, 1); err != nil {
		t.Fatalf("equal position limit: %v", err)
	}
	if err := limits.ValidateTrade("fixture", math.Nextafter(0.07, 1), 1); err == nil {
		t.Fatal("above position limit accepted")
	}
	if err := limits.ValidateTrade("fixture", 10, 0); err != nil {
		t.Fatalf("zero portfolio policy: %v", err)
	}
	limits.MaxPositionPct = 0
	if err := limits.ValidateTrade("fixture", math.SmallestNonzeroFloat64, math.MaxFloat64); err == nil {
		t.Fatal("positive position rounded to zero")
	}
}

func TestAdaptiveStopPrecedence(t *testing.T) {
	for _, symbol := range []string{"SPY", "QQQ", "AAPL", "NVDA"} {
		defaults := GetAdaptiveRiskGuardrails(symbol, nil)
		stops := map[string]float64{symbol: 0.125, defaults.AssetClass: 0.25}
		cfg := &config.AppConfig{Risk: config.RiskConfig{PerSymbolStopLoss: stops, DefaultStopLossPct: money.MustParse("0.5")}}
		check := func(want float64) {
			t.Helper()
			got := GetAdaptiveRiskGuardrails(symbol, cfg)
			if got.StopLossPct != want || got.TargetProfitPct != defaults.TargetProfitPct || got.AssetClass != defaults.AssetClass {
				t.Fatalf("%s: got %+v, want stop %v", symbol, got, want)
			}
		}
		check(0.125)
		stops[symbol] = math.Inf(1)
		check(0.25)
		stops[defaults.AssetClass] = math.NaN()
		check(0.5)
		cfg.Risk.DefaultStopLossPct = money.Int(-1)
		check(defaults.StopLossPct)
	}
}

func TestExactTradeLimits(t *testing.T) {
	for _, tc := range []struct {
		name  string
		check func(maxTrade, maxPct, amount, portfolio float64) error
	}{
		{"equity", func(maxTrade, maxPct, amount, portfolio float64) error {
			return (EquityRiskProfile{MaxTradeUsd: maxTrade, MaxPositionPct: maxPct}).ValidateEquityTrade("fixture", amount, portfolio)
		}},
		{"portfolio", func(maxTrade, maxPct, amount, portfolio float64) error {
			return (RiskLimits{MaxTradeUsd: maxTrade, MaxPositionPct: maxPct}).ValidateTrade("fixture", amount, portfolio)
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			for _, test := range []struct {
				maxTrade, maxPct, amount, portfolio float64
				allow                               bool
			}{
				{1, 7, math.Nextafter(0.07, 0), 1, true},
				{1, 7, 0.07, 1, true},
				{1, 7, math.Nextafter(0.07, 1), 1, false},
				{0.07, 0, 0.07, 0, true},
				{0.07, 0, math.Nextafter(0.07, 1), 0, false},
				{1, 0, math.SmallestNonzeroFloat64, math.MaxFloat64, false},
				{math.MaxFloat64, 100, math.MaxFloat64, math.MaxFloat64, true},
				{math.MaxFloat64, math.MaxFloat64, math.MaxFloat64, math.SmallestNonzeroFloat64, false},
				{1, 10, 0, 1, false}, {0, 10, 1, 1, false},
			} {
				if err := tc.check(test.maxTrade, test.maxPct, test.amount, test.portfolio); (err == nil) != test.allow {
					t.Errorf("%+v: %v", test, err)
				}
			}
			for _, bad := range []float64{-1, math.NaN(), math.Inf(-1), math.Inf(1)} {
				if tc.check(bad, 10, 1, 10) == nil || tc.check(1, bad, 1, 10) == nil || tc.check(1, 10, bad, 10) == nil || tc.check(1, 10, 1, bad) == nil {
					t.Errorf("accepted invalid input %v", bad)
				}
			}
		})
	}
}

func TestExactOptionLimits(t *testing.T) {
	profile := DefaultOptionsRiskProfile()
	contract := options.OptionContract{Premium: 0.03, DaysToExpiry: profile.MinDTE, ImpliedVolPct: profile.MaxImpliedVolPct}
	for _, tc := range []struct {
		pct, loss float64
		allow     bool
	}{
		{30, 0.9, true}, // Binary 3 * 0.3 rounds below the limit.
		{7, math.Nextafter(0.21, 0), true}, {7, 0.21, true},
		{7, math.Nextafter(0.21, 1), false}, // Binary 3 * 0.07 rounds up.
		{0, 0, true}, {0, math.SmallestNonzeroFloat64, false},
	} {
		profile.MaxDailyLossPct = tc.pct
		got, err := profile.ValidateOptionsTrade(contract, 1, tc.loss)
		if tc.allow && (err != nil || got != 3) || !tc.allow && (err == nil || got != 0) {
			t.Errorf("%+v: exposure %v, error %v", tc, got, err)
		}
	}
	profile.MaxDailyLossPct = 20
	profile.MaxContractsPerTrade = 3
	contract.Premium = 0.29
	if got, err := profile.ValidateOptionsTrade(contract, 3, 17.4); err != nil || got != 87 {
		t.Errorf("multi-contract tie: %v %v", got, err)
	}
	reject := func(p OptionsRiskProfile, c options.OptionContract, q int, loss float64) {
		t.Helper()
		if got, err := p.ValidateOptionsTrade(c, q, loss); err == nil || got != 0 {
			t.Errorf("accepted %+v %+v quantity %d loss %v: %v %v", p, c, q, loss, got, err)
		}
	}
	reject(profile, contract, 0, 0)
	reject(profile, contract, 4, 0)
	// On 64-bit platforms the rounded public exposure must not inflate the cap.
	if q := int64(1<<53 + 3); q <= math.MaxInt {
		p, c := profile, contract
		p.MaxContractsPerTrade = int(q)
		p.MaxDailyLossPct = 100
		c.Premium = 0.01
		reject(p, c, int(q), 9007199254740996)
		if got, err := p.ValidateOptionsTrade(c, int(q), 9007199254740994); err != nil || got != 9007199254740996 {
			t.Errorf("large quantity: %v %v", got, err)
		}
	}
	c := contract
	c.DaysToExpiry--
	reject(profile, c, 1, 0)
	c = contract
	c.ImpliedVolPct = math.Nextafter(profile.MaxImpliedVolPct, 100)
	reject(profile, c, 1, 0)
	for _, bad := range []float64{-1, math.NaN(), math.Inf(-1), math.Inf(1)} {
		p := profile
		p.MaxDailyLossPct = bad
		reject(p, contract, 1, 0)
		p = profile
		p.MaxImpliedVolPct = bad
		reject(p, contract, 1, 0)
		c = contract
		c.Premium = bad
		reject(profile, c, 1, 0)
		c = contract
		c.ImpliedVolPct = bad
		reject(profile, c, 1, 0)
		reject(profile, contract, 1, bad)
	}
	c = contract
	c.Premium = 0
	reject(profile, c, 1, 0)
	c.Premium = math.MaxFloat64
	reject(profile, c, 1, 0)
	c.Premium = 2
	profile.MaxDailyLossPct = math.MaxFloat64
	reject(profile, c, 1, 0)
}

func TestExactRiskOverrides(t *testing.T) {
	for _, v := range []float64{math.NaN(), math.Inf(-1), math.Inf(1), -1, 0, math.SmallestNonzeroFloat64, math.Nextafter(20, 0), 20, math.Nextafter(20, 21)} {
		cfg := &config.AppConfig{Risk: config.RiskConfig{MaxPositionPct: money.Ratio(v), DefaultStopLossPct: money.Ratio(v)}}
		full, small := DefaultRiskLimits(cfg), TestAccountRiskLimits(cfg)
		if !cfg.Risk.MaxPositionPct.Valid() {
			if full.ValidateTrade("fixture", 1, 100) == nil || small != TestAccountRiskLimits(nil) || full.StopLossPct != 3 {
				t.Errorf("nonfinite override %v: %+v %+v", v, full, small)
			}
		} else if v > 0 {
			if full.MaxPositionPct != v || small.MaxPositionPct != min(v, 20) || full.StopLossPct != v || small.StopLossPct != v {
				t.Errorf("override %v: %+v %+v", v, full, small)
			}
		} else if full != DefaultRiskLimits(nil) || small != TestAccountRiskLimits(nil) {
			t.Errorf("invalid override %v: %+v %+v", v, full, small)
		}
	}
}

func TestDecimalPositionBoundary(t *testing.T) {
	cfg := &config.AppConfig{}
	cfg.Risk.MaxPositionPct = money.MustParse("19.999999999999999999")
	for _, limits := range []RiskLimits{DefaultRiskLimits(cfg), TestAccountRiskLimits(cfg)} {
		if limits.ValidateTrade("fixture", 10, 50) == nil || limits.ValidateTrade("fixture", 9, 50) != nil {
			t.Fatalf("position rounded across exact cap: %+v", limits)
		}
	}
	cfg.Risk.MaxPositionPct = money.MustParse("20.000000000000000001")
	if TestAccountRiskLimits(cfg).MaxPositionPct != 20 {
		t.Fatal("test account exceeded its cap")
	}
}

func TestUnrepresentableStopFallback(t *testing.T) {
	for _, stop := range []money.Decimal{money.MustParse("1e-400"), money.Ratio(math.Inf(1))} {
		cfg := &config.AppConfig{Risk: config.RiskConfig{DefaultStopLossPct: stop}}
		if DefaultRiskLimits(cfg).StopLossPct != 3 || TestAccountRiskLimits(cfg).StopLossPct != 3 ||
			GetAdaptiveRiskGuardrails("SPY", cfg) != GetAdaptiveRiskGuardrails("SPY", nil) {
			t.Fatalf("unusable stop replaced default: %s", stop)
		}
	}
}
