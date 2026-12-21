package portfolio_test

import (
	"bytes"
	"encoding/json"
	"math"
	"reflect"
	"slices"
	"testing"

	"gelt/internal/money"
	"gelt/pkg/portfolio"
)

func driftAsset(symbol, qty, price, target string) portfolio.DriftAsset {
	return portfolio.DriftAsset{Symbol: symbol, Quantity: money.MustParse(qty), Price: money.MustParse(price), TargetWeight: money.MustParse(target), BenefitRate: money.MustParse("0.03")}
}

func TestDriftHurdles(t *testing.T) {
	d := money.MustParse
	p := portfolio.DriftPolicy{Band: d("0.01"), MinNotional: money.Int(10), FeeRate: d("0.01"), SlippageRate: d("0.005")}
	for _, c := range []struct {
		target, benefit string
		reason          portfolio.DriftReason
	}{
		{"0.21", "0.03", portfolio.DriftWithinBand},
		{"0.19", "0.03", portfolio.DriftWithinBand},
		{"0.2", "0.03", portfolio.DriftWithinBand},
		{"0.299999999999999999999", "0.03", portfolio.DriftBelowMinimum},
		{"0.1", "0.029999999999999999999", portfolio.DriftFeeDrag},
		{"0.3", "0.03", portfolio.DriftOutsideBand},
	} {
		a := driftAsset("AAA", "2", "10", c.target)
		a.BenefitRate = d(c.benefit)
		plan, err := portfolio.PlanDrift(money.Int(80), []portfolio.DriftAsset{a}, p)
		if err != nil {
			t.Fatal(err)
		}
		if c.reason == portfolio.DriftOutsideBand {
			if len(plan.Trades) != 1 || plan.Trades[0].Reason != c.reason || plan.CashAfter != d("69.85") {
				t.Fatal(plan)
			}
		} else if len(plan.Trades) != 0 || len(plan.Skipped) != 1 || plan.Skipped[0].Reason != c.reason || plan.CashAfter != money.Int(80) || !plan.Fees.IsZero() || !plan.Slippage.IsZero() {
			t.Fatalf("target %s: %+v", c.target, plan)
		}
	}
}

func TestDriftExactConservationAndOrdering(t *testing.T) {
	d := money.MustParse
	p := portfolio.DriftPolicy{MinCashReserve: d("0.1"), FeeRate: d("0.01"), SlippageRate: d("0.005")}
	assets := []portfolio.DriftAsset{driftAsset("Z", "0", "7", "0.4"), driftAsset("Y", "6", "10", "0"), driftAsset("A", "0", "3", "0.5"), driftAsset("B", "4", "10", "0")}
	original := slices.Clone(assets)
	plan, err := portfolio.PlanDrift(money.Int(0), assets, p)
	if err != nil || !slices.Equal(assets, original) {
		t.Fatal(plan, err)
	}
	slices.Reverse(assets)
	again, err := portfolio.PlanDrift(money.Int(0), assets, p)
	if err != nil || !reflect.DeepEqual(plan, again) {
		t.Fatal(again, err)
	}
	if len(plan.Trades) != 4 || plan.CashAfter != money.Int(10) || plan.Reserve != plan.CashAfter || plan.Trades[3].Reason != portfolio.DriftCashReserve {
		t.Fatal(plan)
	}
	remaining := plan.CashAfter
	fees, slip := money.Int(0), money.Int(0)
	for i, name := range []string{"sell B", "sell Y", "buy A", "buy Z"} {
		tr := plan.Trades[i]
		if tr.Side+" "+tr.Symbol != name {
			t.Fatal(tr)
		}
		for _, a := range assets {
			if a.Symbol != tr.Symbol {
				continue
			}
			if a.Price.Mul(tr.Quantity) != tr.Notional {
				t.Fatal(tr)
			}
			qty := a.Quantity.Add(tr.Quantity)
			if tr.Side == "sell" {
				qty = a.Quantity.Sub(tr.Quantity)
			}
			remaining = remaining.Add(qty.Mul(a.Price))
		}
		fees = fees.Add(tr.Notional.Mul(p.FeeRate))
		slip = slip.Add(tr.Notional.Mul(p.SlippageRate))
	}
	if fees != plan.Fees || slip != plan.Slippage || remaining.Add(fees).Add(slip) != money.Int(100) || plan.Trades[2].Quantity.String() != "50/3" {
		t.Fatal(plan)
	}
}

func TestDriftBTCGuard(t *testing.T) {
	d := money.MustParse
	p := portfolio.DriftPolicy{ProtectBTC: true}
	for _, s := range []string{"BTC", "btc/usd", "BTC-USD", "BTCUSD", " BTC_USD ", "XBT/USD"} {
		for _, qty := range []string{"0.000207246", "0.000207247", "0.000307246", "0.000307247"} {
			a := driftAsset(s, qty, "100000", "0")
			plan, err := portfolio.PlanDrift(money.Int(1), []portfolio.DriftAsset{a}, p)
			if err != nil {
				t.Fatal(err)
			}
			if qty == "0.000307247" {
				if len(plan.Trades) != 1 || plan.Trades[0].Reason != portfolio.DriftBTCFloor || a.Quantity.Sub(plan.Trades[0].Quantity) != d("0.000207247") {
					t.Fatal(plan)
				}
			} else if len(plan.Trades) != 0 || len(plan.Skipped) != 1 {
				t.Fatal(plan)
			}
		}
	}
}

func TestDriftCashFloor(t *testing.T) {
	d := money.MustParse
	p := portfolio.DriftPolicy{MinCashReserve: d("0.2"), MinNotional: money.Int(10)}
	assets := []portfolio.DriftAsset{driftAsset("AAA", "8", "10", "0.75"), driftAsset("BBB", "0", "1", "0.05")}
	plan, err := portfolio.PlanDrift(money.Int(20), assets, p)
	if err != nil || len(plan.Trades) != 0 || len(plan.Skipped) != 2 || plan.Skipped[1].Reason != portfolio.DriftCashReserve {
		t.Fatal(plan, err)
	}
	assets[1].TargetWeight = d("0.05000000000000000001")
	if _, err = portfolio.PlanDrift(money.Int(20), assets, p); err == nil {
		t.Fatal("accepted excess target")
	}
	assets[1].TargetWeight = d("0.05")
	if _, err = portfolio.PlanDrift(money.Int(19), assets, p); err == nil {
		t.Fatal("accepted unfunded reserve")
	}
}

func TestDriftValidation(t *testing.T) {
	a := driftAsset("BTC", "1", "100", "0")
	for _, other := range []portfolio.DriftAsset{driftAsset("XBT-USD", "1", "100", "0"), driftAsset("BTCUSDT", "1", "100", "0"), driftAsset("A", "1", "0", "0"), driftAsset("A", "-1", "1", "0"), driftAsset("A", "1", "1", "-1"), {Symbol: "A", Price: money.Ratio(math.NaN())}} {
		if _, err := portfolio.PlanDrift(money.Int(0), []portfolio.DriftAsset{a, other}, portfolio.DriftPolicy{}); err == nil {
			t.Fatal(other)
		}
	}
	for _, p := range []portfolio.DriftPolicy{{MinNotional: money.Int(-1)}, {MinCashReserve: money.Int(2)}, {FeeRate: money.Int(1)}, {Band: money.Int(-1)}} {
		if _, err := portfolio.PlanDrift(money.Int(1), nil, p); err == nil {
			t.Fatal(p)
		}
	}
}

func TestDriftWire(t *testing.T) {
	a := driftAsset("A", "0", "3", "0.5")
	a.BenefitRate = money.Int(1).Quo(money.Int(3))
	p := portfolio.DriftPolicy{MinCashReserve: a.BenefitRate}
	plan, err := portfolio.PlanDrift(money.Int(100), []portfolio.DriftAsset{a}, p)
	if err != nil || len(plan.Trades) != 1 {
		t.Fatal(plan, err)
	}
	raw, err := json.Marshal([]any{a, p, plan, plan.Trades[0]})
	if err != nil || bytes.Contains(raw, []byte("/")) || !bytes.Contains(raw, []byte(`"quantity":"16.666666666666666667"`)) || !bytes.Contains(raw, []byte(`"fees":"0.000000000000000000"`)) {
		t.Fatal(string(raw), err)
	}
}

func TestDriftUSDPairMinimum(t *testing.T) {
	planBuy := func(symbol string, cash int64) (portfolio.DriftPlan, error) {
		a := driftAsset(symbol, "0", "1", "1")
		return portfolio.PlanDrift(money.Int(cash), []portfolio.DriftAsset{a}, portfolio.DriftPolicy{})
	}
	for _, symbol := range []string{"ETHUSD", " ethusd "} {
		if plan, err := planBuy(symbol, 5); err == nil || len(plan.Trades) != 0 {
			t.Fatalf("ambiguous pair %q accepted: %+v, %v", symbol, plan, err)
		}
	}
	plan, err := planBuy("ETH/USD", 5)
	if err != nil || len(plan.Trades) != 0 || len(plan.Skipped) != 1 || plan.Skipped[0].Reason != portfolio.DriftBelowMinimum {
		t.Fatalf("below minimum: %+v, %v", plan, err)
	}
	plan, err = planBuy("ETH/USD", 10)
	if err != nil || len(plan.Trades) != 1 || plan.Trades[0].Notional != money.Int(10) || plan.Trades[0].Side != "buy" {
		t.Fatalf("at minimum: %+v, %v", plan, err)
	}
}
