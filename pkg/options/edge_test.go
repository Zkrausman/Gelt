package options

import (
	"errors"
	"testing"

	"gelt/pkg/pricing"
)

func TestEdgeOptionAdmission(t *testing.T) {
	limits := DefaultOptionsRiskLimits()
	for _, tc := range []struct {
		name        string
		days        int
		premium, iv float64
		allow       bool
	}{
		{"expired", -1, 1, 20, false}, {"expiry", 0, 1, 20, false}, {"zero_premium", 14, 0, 20, false},
		{"zero_iv", 14, 2, 0, true}, {"negative_iv", 14, 1, -1, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := OptionContract{Type: Call, Strike: 100, DaysToExpiry: tc.days, Premium: tc.premium, ImpliedVolPct: tc.iv}
			if err := limits.ValidateOptionTrade(c, 1); (err == nil) != tc.allow {
				t.Fatalf("allow=%v, got %v", tc.allow, err)
			}
		})
	}
}

func TestEdgeOptionGreeks(t *testing.T) {
	// At these extreme spots and a short binary-exact tenor, the normal tails
	// round to zero. Zero rates and dividends leave intrinsic value.
	for _, tc := range []struct {
		kind                    pricing.OptionType
		spot, price, delta, rho float64
	}{
		{pricing.Call, 10000, 9900, 1, 100.0 / 1024}, {pricing.Put, 10000, 0, 0, 0},
		{pricing.Put, 1, 99, -1, -100.0 / 1024}, {pricing.Call, 1, 0, 0, 0},
	} {
		in := pricing.Inputs{Option: tc.kind, Spot: tc.spot, Strike: 100, Volatility: 0.2}
		got, err := pricing.Calculate(in)
		if err != nil || got != (pricing.Result{Price: tc.price}) {
			t.Fatalf("maturity %+v: %+v %v", in, got, err)
		}
		in.Years = 1.0 / 1024
		got, err = pricing.Calculate(in)
		if err != nil || got != (pricing.Result{Price: tc.price, Delta: tc.delta, Rho: tc.rho, GreeksAvailable: true}) {
			t.Fatalf("short tenor %+v: %+v %v", in, got, err)
		}
	}
	for _, in := range []pricing.Inputs{
		{Option: pricing.Call, Spot: 100, Strike: 100, Years: -1, Volatility: 0.2},
		{Option: pricing.Put, Spot: 100, Strike: 100, Years: 1, Volatility: 0},
		{Option: pricing.Call, Spot: 0, Strike: 100, Years: 1, Volatility: 0.2},
	} {
		if got, err := pricing.Calculate(in); !errors.Is(err, pricing.ErrModelDomain) || got != (pricing.Result{}) {
			t.Fatal(in, got, err)
		}
	}
}

func TestEdgeExpirationPayoff(t *testing.T) {
	// A long straddle costs $500. Terminal spot can be zero even though
	// the pre-expiry pricing model requires a strictly positive spot.
	s := pricing.OptionStructure{Kind: pricing.Straddle, Legs: []pricing.StructureLeg{
		{Option: pricing.Call, Strike: 100, Premium: 3, Multiplier: 100, Quantity: 1},
		{Option: pricing.Put, Strike: 100, Premium: 2, Multiplier: 100, Quantity: 1},
	}}
	for _, tc := range []struct{ spot, pnl float64 }{{0, 9500}, {95, 0}, {100, -500}, {105, 0}, {10000, 989500}} {
		if got, err := pricing.PayoffAtExpiration(s, tc.spot); err != nil || got != tc.pnl {
			t.Fatal(tc, got, err)
		}
	}
	if _, err := pricing.PayoffAtExpiration(s, -1); !errors.Is(err, pricing.ErrModelDomain) {
		t.Fatal(err)
	}
}
