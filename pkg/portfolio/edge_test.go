package portfolio_test

import (
	"reflect"
	"slices"
	"testing"

	"gelt/internal/money"
	"gelt/pkg/portfolio"
)

func TestEdgeDriftBand(t *testing.T) {
	// Equity is 100 and the asset is exactly half of it. Keep every
	// comparison in Decimal, including changes below display precision.
	p := portfolio.DriftPolicy{Band: money.MustParse("0.01")}
	for _, tc := range []struct {
		target, side string
		trade        bool
	}{
		{"0.489999999999999999999", "sell", true},
		{"0.49", "sell", false},
		{"0.490000000000000000001", "sell", false},
		{"0.509999999999999999999", "buy", false},
		{"0.51", "buy", false},
		{"0.510000000000000000001", "buy", true},
	} {
		t.Run(tc.target, func(t *testing.T) {
			a := driftAsset("AAA", "5", "10", tc.target)
			plan, err := portfolio.PlanDrift(money.Int(50), []portfolio.DriftAsset{a}, p)
			if err != nil {
				t.Fatal(err)
			}
			if !tc.trade {
				if len(plan.Trades) != 0 || len(plan.Skipped) != 1 || plan.Skipped[0].Reason != portfolio.DriftWithinBand || plan.Skipped[0].Side != tc.side || plan.CashAfter != money.Int(50) {
					t.Fatalf("expected unchanged cash within inclusive band: %+v", plan)
				}
				return
			}
			if len(plan.Trades) != 1 || len(plan.Skipped) != 0 {
				t.Fatalf("expected one trade: %+v", plan)
			}
			tr := plan.Trades[0]
			if tr.Side != tc.side || tr.Reason != portfolio.DriftOutsideBand || tr.Notional != money.MustParse("1.0000000000000000001") {
				t.Fatalf("unexpected boundary trade: %+v", tr)
			}
		})
	}
}

func TestEdgeZeroEquityAndSingleAsset(t *testing.T) {
	a := driftAsset("AAA", "0", "3", "1")
	for _, assets := range [][]portfolio.DriftAsset{nil, {a}} {
		if plan, err := portfolio.PlanDrift(money.Int(0), assets, portfolio.DriftPolicy{}); err == nil || len(plan.Trades) != 0 {
			t.Fatalf("expected refusal at zero equity: %+v", plan)
		}
	}
	plan, err := portfolio.PlanDrift(money.Int(10), []portfolio.DriftAsset{a}, portfolio.DriftPolicy{})
	if err != nil || len(plan.Trades) != 1 || plan.Trades[0].Side != "buy" || plan.Trades[0].Quantity != money.Int(10).Quo(money.Int(3)) || !plan.CashAfter.IsZero() {
		t.Fatalf("single asset: %+v, %v", plan, err)
	}
	a.Quantity = plan.Trades[0].Quantity
	again, err := portfolio.PlanDrift(plan.CashAfter, []portfolio.DriftAsset{a}, portfolio.DriftPolicy{})
	if err != nil || again.Equity != money.Int(10) || len(again.Trades) != 0 || len(again.Skipped) != 1 || again.Skipped[0].Side != "" {
		t.Fatalf("fully allocated portfolio should hold: %+v, %v", again, err)
	}
}

func TestEdgeExactTargetAllocation(t *testing.T) {
	// The targets and reserve sum to exactly one before display rounding.
	sixth := money.Int(1).Quo(money.Int(6))
	p := portfolio.DriftPolicy{MinCashReserve: sixth}
	a, b := driftAsset("Z", "9", "10", "0"), driftAsset("A", "0", "7", "0")
	a.TargetWeight, b.TargetWeight = sixth, money.Int(2).Quo(money.Int(3))
	assets := []portfolio.DriftAsset{a, b}
	original := slices.Clone(assets)
	plan, err := portfolio.PlanDrift(money.Int(30), assets, p)
	if err != nil || !slices.Equal(assets, original) || len(plan.Trades) != 2 || len(plan.Skipped) != 0 {
		t.Fatalf("unexpected plan or modified input: %+v, %v", plan, err)
	}
	sale, buy := plan.Trades[0], plan.Trades[1]
	if sale.Symbol != a.Symbol || sale.Side != "sell" || buy.Symbol != b.Symbol || buy.Side != "buy" {
		t.Fatalf("sale must fund purchase: %+v", plan.Trades)
	}
	left := a.Quantity.Sub(sale.Quantity).Mul(a.Price)
	right := b.Quantity.Add(buy.Quantity).Mul(b.Price)
	if plan.Equity != money.Int(120) || left != money.Int(20) || right != money.Int(80) || plan.Reserve != money.Int(20) ||
		plan.CashAfter != plan.Reserve || left.Add(right).Add(plan.CashAfter) != plan.Equity {
		t.Fatalf("targets and cash did not conserve starting equity: %+v", plan)
	}
	for range 2 {
		slices.Reverse(assets)
		got, err := portfolio.PlanDrift(money.Int(30), assets, p)
		if err != nil || !reflect.DeepEqual(got, plan) {
			t.Fatalf("plan changed with input order: %+v, %v", got, err)
		}
	}
	assets[0].TargetWeight = a.TargetWeight.Add(money.MustParse("1e-21"))
	if _, err := portfolio.PlanDrift(money.Int(30), assets, p); err == nil {
		t.Fatal("accepted targets above the reserve limit")
	}
}
