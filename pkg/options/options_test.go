package options

import (
	"math"
	"testing"
)

func TestValidateOptionTrade(t *testing.T) {
	limits := DefaultOptionsRiskLimits()

	// Test valid option trade
	validContract := OptionContract{
		Symbol:        "AAPL260821C00200000",
		Underlying:    "AAPL",
		Type:          Call,
		Strike:        200.0,
		Premium:       1.50, // $150 total cost
		DaysToExpiry:  30,
		Delta:         0.45,
		ImpliedVolPct: 25.0,
	}

	err := limits.ValidateOptionTrade(validContract, 1)
	if err != nil {
		t.Fatalf("expected valid option trade, got error: %v", err)
	}

	// Test short DTE failure (e.g. 0DTE or 5 DTE < 14 DTE limit)
	shortDTEContract := validContract
	shortDTEContract.DaysToExpiry = 5
	err = limits.ValidateOptionTrade(shortDTEContract, 1)
	if err == nil {
		t.Fatalf("expected error for DTE < 14, got nil")
	}

	// Test high premium failure ($2.50 * 100 = $250 > $200 limit)
	expensiveContract := validContract
	expensiveContract.Premium = 2.50
	err = limits.ValidateOptionTrade(expensiveContract, 1)
	if err == nil {
		t.Fatalf("expected error for premium > $200, got nil")
	}
}

func TestValidateOptionTradeRejectsInvalidPremiumAndVolatility(t *testing.T) {
	limits := DefaultOptionsRiskLimits()
	valid := OptionContract{
		Premium:       1.50,
		DaysToExpiry:  30,
		ImpliedVolPct: 25,
	}

	for _, tc := range []struct {
		name   string
		mutate func(*OptionContract)
	}{
		{name: "negative premium", mutate: func(c *OptionContract) { c.Premium = -1 }},
		{name: "zero premium", mutate: func(c *OptionContract) { c.Premium = 0 }},
		{name: "finite premium whose total cost overflows", mutate: func(c *OptionContract) { c.Premium = math.MaxFloat64 }},
		{name: "NaN premium", mutate: func(c *OptionContract) { c.Premium = math.NaN() }},
		{name: "positive infinite premium", mutate: func(c *OptionContract) { c.Premium = math.Inf(1) }},
		{name: "negative infinite premium", mutate: func(c *OptionContract) { c.Premium = math.Inf(-1) }},
		{name: "negative IV", mutate: func(c *OptionContract) { c.ImpliedVolPct = -1 }},
		{name: "NaN IV", mutate: func(c *OptionContract) { c.ImpliedVolPct = math.NaN() }},
		{name: "positive infinite IV", mutate: func(c *OptionContract) { c.ImpliedVolPct = math.Inf(1) }},
		{name: "negative infinite IV", mutate: func(c *OptionContract) { c.ImpliedVolPct = math.Inf(-1) }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			contract := valid
			tc.mutate(&contract)
			err := limits.ValidateOptionTrade(contract, 1)
			if err == nil {
				t.Fatalf("ValidateOptionTrade accepted invalid premium/IV: premium=%v IV=%v", contract.Premium, contract.ImpliedVolPct)
			}
			if tc.name == "finite premium whose total cost overflows" && err.Error() != "invalid computed option contract cost" {
				t.Fatalf("overflow error = %q, want invalid computed option contract cost", err)
			}
		})
	}
}

func TestValidateOptionTradeRejectsInvalidNumericLimits(t *testing.T) {
	contract := OptionContract{Premium: 1, DaysToExpiry: 30, ImpliedVolPct: 20}
	for _, tc := range []struct {
		name   string
		mutate func(*OptionsRiskLimits)
	}{
		{name: "NaN premium limit", mutate: func(l *OptionsRiskLimits) { l.MaxContractPremiumUsd = math.NaN() }},
		{name: "zero premium limit", mutate: func(l *OptionsRiskLimits) { l.MaxContractPremiumUsd = 0 }},
		{name: "negative premium limit", mutate: func(l *OptionsRiskLimits) { l.MaxContractPremiumUsd = -1 }},
		{name: "infinite premium limit", mutate: func(l *OptionsRiskLimits) { l.MaxContractPremiumUsd = math.Inf(1) }},
		{name: "negative infinite premium limit", mutate: func(l *OptionsRiskLimits) { l.MaxContractPremiumUsd = math.Inf(-1) }},
		{name: "NaN IV limit", mutate: func(l *OptionsRiskLimits) { l.MaxImpliedVolPct = math.NaN() }},
		{name: "negative infinite IV limit", mutate: func(l *OptionsRiskLimits) { l.MaxImpliedVolPct = math.Inf(-1) }},
		{name: "negative IV limit", mutate: func(l *OptionsRiskLimits) { l.MaxImpliedVolPct = -1 }},
		{name: "infinite IV limit", mutate: func(l *OptionsRiskLimits) { l.MaxImpliedVolPct = math.Inf(1) }},
		{name: "negative DTE limit", mutate: func(l *OptionsRiskLimits) { l.MinDTE = -1 }},
		{name: "zero contract limit", mutate: func(l *OptionsRiskLimits) { l.MaxContractsPerTrade = 0 }},
		{name: "negative contract limit", mutate: func(l *OptionsRiskLimits) { l.MaxContractsPerTrade = -1 }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			limits := DefaultOptionsRiskLimits()
			tc.mutate(&limits)
			if err := limits.ValidateOptionTrade(contract, 1); err == nil {
				t.Fatal("ValidateOptionTrade accepted invalid numeric limits")
			}
		})
	}
}
