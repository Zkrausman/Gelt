package risk

import (
	"gelt/internal/money"
	"slices"
	"testing"
	"time"
)

func governorFixture() (GovernorPolicy, GovernorSnapshot) {
	d := money.MustParse
	return GovernorPolicy{
			MaxGrossExposure: d("1"), MaxAssetWeight: d("0.50"), MaxClusterWeight: d("0.9"),
			MaxDailyLossBPS: d("300"), MaxRollingDrawdownBPS: d("500"), MinCashReserve: d("0.1"),
			CooldownBars: 2, MaxSnapshotAgeSeconds: 3600,
		}, GovernorSnapshot{
			AsOf: time.Unix(1700000000, 0), Bar: 10,
			Equity: d("1"), DayOpenEquity: d("1"), RollingPeakEquity: d("1"), Cash: d("0.60"),
			Positions: map[string]SpotMark{"BTC/USD": {d("0.10"), d("3")}, "ETH/USD": {d("0.1"), d("1")}, "SOL/USD": {d("0"), d("1")}},
		}
}

func testGovernor(t *testing.T, p GovernorPolicy) *Governor {
	t.Helper()
	g, err := NewGovernor(p)
	if err != nil {
		t.Fatal(err)
	}
	return g
}

func checkGovernor(t *testing.T, r GovernorDecision, a DecisionAction, qty money.Decimal, reason string) {
	t.Helper()
	if r.Action != a || r.ApprovedQty != qty || (reason != "" && !slices.Contains(r.ReasonCodes, reason)) {
		t.Fatalf("got %+v, want %s %s %s", r, a, qty, reason)
	}
}

func TestGovernorSizing(t *testing.T) {
	d := money.MustParse
	p, s := governorFixture()
	buy := SpotProposal{"BTC/USD", "BUY", d("0.35").Quo(d("3"))}
	g := testGovernor(t, p)
	r := g.PreTrade(s.AsOf, s, buy)
	checkGovernor(t, r, ScaleDown, d("0.2").Quo(d("3")), "MAX_ASSET_WEIGHT")
	if d("0.1").Add(r.ApprovedQty).Mul(d("3")) != d("0.50") {
		t.Fatal("inexact weight")
	}
	buy.Qty = r.ApprovedQty
	checkGovernor(t, g.PreTrade(s.AsOf, s, buy), Allow, buy.Qty, "")
	p.MaxClusterWeight = d("0.45")
	p.MaxGrossExposure = d("0.48")
	g = testGovernor(t, p)
	checkGovernor(t, g.PreTrade(s.AsOf, s, buy), ScaleDown, d("0.05").Quo(d("3")), "MAX_CLUSTER_WEIGHT")
	buy = SpotProposal{"SOL/USD", "BUY", d("0.3")}
	checkGovernor(t, g.PreTrade(s.AsOf, s, buy), ScaleDown, d("0.08"), "MAX_GROSS_EXPOSURE")
	p.MinCashReserve = d("0.599999999999999999999")
	checkGovernor(t, testGovernor(t, p).PreTrade(s.AsOf, s, buy), ScaleDown, d("1e-21"), "MIN_CASH_RESERVE")
	p.MinCashReserve = s.Cash
	checkGovernor(t, testGovernor(t, p).PreTrade(s.AsOf, s, buy), Block, d("0"), "MIN_CASH_RESERVE")
}

func TestGovernorLossAndSellOrdering(t *testing.T) {
	d := money.MustParse
	p, s := governorFixture()
	g := testGovernor(t, p)
	s.Equity, s.Cash = d("0.969"), d("0.569")
	buy := SpotProposal{"BTC/USD", "BUY", d("0.01")}
	sell := SpotProposal{"BTC/USD", "SELL", d("0.099792753")}
	checkGovernor(t, g.PostClose(s.AsOf, s), TripBreaker, d("0"), "DAILY_LOSS")
	checkGovernor(t, g.PreTrade(s.AsOf, s, buy), TripBreaker, d("0"), "DAILY_LOSS")
	checkGovernor(t, g.PreTrade(s.AsOf, s, sell), Allow, sell.Qty, "RISK_REDUCING_SELL")
	checkGovernor(t, g.PreTrade(s.AsOf.Add(3601*time.Second), s, sell), Block, d("0"), "STALE_EQUITY_SNAPSHOT")
	sell.Qty = sell.Qty.Add(d("1e-20"))
	checkGovernor(t, g.PreTrade(s.AsOf, s, sell), Block, d("0"), "OWNER_BTC_FLOOR_PROTECTED")
	sell = SpotProposal{"ETH/USD", "SELL", d("0.100000000000001")}
	checkGovernor(t, g.PreTrade(s.AsOf, s, sell), Block, d("0"), "INVALID_SALE")
	s.Equity, s.Cash = d("0.97"), d("0.57")
	s.Bar++
	s.AsOf = s.AsOf.Add(time.Hour)
	for range 3 {
		checkGovernor(t, g.PreTrade(s.AsOf, s, buy), Block, d("0"), "BREAKER_ACTIVE")
	}
	s.Bar++
	checkGovernor(t, g.PostClose(s.AsOf, s), Block, d("0"), "OUT_OF_ORDER_SNAPSHOT")
	s.AsOf = s.AsOf.Add(time.Hour)
	checkGovernor(t, g.PostClose(s.AsOf.Add(time.Hour+1), s), Block, d("0"), "STALE_EQUITY_SNAPSHOT")
	s.Positions["ETH/USD"] = SpotMark{d("0.51"), d("1")}
	s.Cash = d("0.16")
	checkGovernor(t, g.PostClose(s.AsOf, s), Block, d("0"), "BREAKER_ACTIVE")
	s.Positions["ETH/USD"] = SpotMark{d("0.1"), d("1")}
	s.Cash = d("0.57")
	checkGovernor(t, g.PreTrade(s.AsOf, s, buy), Allow, buy.Qty, "")
	s.Bar--
	checkGovernor(t, g.PreTrade(s.AsOf, s, buy), Block, d("0"), "OUT_OF_ORDER_SNAPSHOT")
}

func TestGovernorRollingLossOnSale(t *testing.T) {
	p, s := governorFixture()
	g := testGovernor(t, p)
	s.RollingPeakEquity = money.Int(2)
	sell := SpotProposal{"ETH/USD", "SELL", money.MustParse("0.1")}
	checkGovernor(t, g.PreTrade(s.AsOf, s, sell), Allow, sell.Qty, "ROLLING_DRAWDOWN")
	s.RollingPeakEquity = s.Equity
	checkGovernor(t, g.PostClose(s.AsOf, s), Block, money.Int(0), "BREAKER_ACTIVE")
}

func TestGovernorStress(t *testing.T) {
	d := money.MustParse
	p, s := governorFixture()
	s.Positions["ETH/USD"] = SpotMark{d("0.5"), d("1")}
	s.Cash = d("0.2")
	for _, reserve := range []money.Decimal{d("0.2"), d("0.200000000000001")} {
		p.MinCashReserve = reserve
		rows, err := testGovernor(t, p).EvaluateStress(s.AsOf, s)
		if err != nil || len(rows) != 3 {
			t.Fatalf("%v %v", rows, err)
		}
		for i, want := range []string{"0.84", "0.68", "0.52"} {
			n := int64(i + 1)
			if rows[i] != (GovernorStress{money.Int(-2000 * n), d(want), money.Int(1600 * n), reserve == s.Cash}) {
				t.Fatal(rows[i])
			}
		}
	}
}

func TestGovernorInvalidInputs(t *testing.T) {
	d := money.MustParse
	for _, mutate := range []func(*GovernorPolicy){
		func(p *GovernorPolicy) { p.MaxGrossExposure = d("1.00000000000000000001") },
		func(p *GovernorPolicy) { p.OwnerBTCFloor = d("0.000207246999") },
		func(p *GovernorPolicy) { p.CooldownBars = 0 },
		func(p *GovernorPolicy) { p.MaxSnapshotAgeSeconds = -1 },
		func(p *GovernorPolicy) { p.MinCashReserve = d("-1") },
		func(p *GovernorPolicy) { p.MaxDailyLossBPS = d("0") },
	} {
		p, _ := governorFixture()
		mutate(&p)
		if _, err := NewGovernor(p); err == nil {
			t.Fatal(p)
		}
	}
	for _, mutate := range []func(*GovernorSnapshot){
		func(s *GovernorSnapshot) { s.Equity = d("0") },
		func(s *GovernorSnapshot) { s.Equity = d("-1") },
		func(s *GovernorSnapshot) { s.Cash = d("0.7") },
		func(s *GovernorSnapshot) { s.RollingPeakEquity = d("0.99") },
		func(s *GovernorSnapshot) { delete(s.Positions, "BTC/USD") },
		func(s *GovernorSnapshot) { s.Positions["BTC/USD"] = SpotMark{d("0.0002"), d("1500")} },
		func(s *GovernorSnapshot) { s.Positions["SOL/USD"] = SpotMark{d("0"), d("-1")} },
		func(s *GovernorSnapshot) { s.Positions["BTC"] = SpotMark{d("0"), d("1")} },
		func(s *GovernorSnapshot) { s.AsOf = s.AsOf.Add(time.Second) },
	} {
		p, s := governorFixture()
		now := s.AsOf
		mutate(&s)
		g := testGovernor(t, p)
		checkGovernor(t, g.PreTrade(now, s, SpotProposal{"ETH/USD", "SELL", d("0.01")}), Block, d("0"), "")
		if _, err := g.EvaluateStress(now, s); err == nil {
			t.Fatal(s)
		}
	}
	p, s := governorFixture()
	p.OwnerBTCFloor = d("0.09")
	g := testGovernor(t, p)
	checkGovernor(t, g.PreTrade(s.AsOf, s, SpotProposal{"BTC/USD", "SELL", d("0.02")}), Block, d("0"), "OWNER_BTC_FLOOR_PROTECTED")
	checkGovernor(t, g.PostClose(s.AsOf.Add(time.Hour), s), Allow, d("0"), "")
	for _, q := range []SpotProposal{{"ETH/USD", "SELL", d("-1")}, {"BTC/USD", "sell", d("0.01")}, {"BTC", "BUY", d("1")}} {
		checkGovernor(t, g.PreTrade(s.AsOf, s, q), Block, d("0"), "INVALID_PROPOSAL")
	}
}

func TestGovernorRejectsOlderInventoryAfterFloorViolation(t *testing.T) {
	p, prior := governorFixture()
	g := testGovernor(t, p)
	d := money.MustParse
	checkGovernor(t, g.PostClose(prior.AsOf, prior), Allow, d("0"), "")
	_, latest := governorFixture()
	latest.Bar++
	latest.AsOf = prior.AsOf.Add(time.Minute)
	latest.Positions["BTC/USD"] = SpotMark{d("0.0002"), d("3")}
	latest.Cash = d("0.8994")
	checkGovernor(t, g.PostClose(latest.AsOf, latest), Block, d("0"), "OWNER_BTC_FLOOR_PROTECTED")
	sale := SpotProposal{"BTC/USD", "SELL", d("0.05")}
	checkGovernor(t, g.PreTrade(latest.AsOf, prior, sale), Block, d("0"), "OUT_OF_ORDER_SNAPSHOT")
}

func TestShadowUniverseIsolation(t *testing.T) {
	p, s := governorFixture()
	s.Positions = map[string]SpotMark{"LINK/USD": {money.Int(1), money.MustParse("0.4")}}
	checkGovernor(t, testGovernor(t, p).PostClose(s.AsOf, s), Block, money.Int(0), "INVALID_POSITION")
	p.AllowedSymbols = []string{"LINK/USD"}
	if _, err := NewGovernor(p); err == nil {
		t.Fatal("ordinary governor accepted custom symbols")
	}
	g, err := NewShadowGovernor(p)
	if err != nil {
		t.Fatal(err)
	}
	p.AllowedSymbols[0] = "BTC/USD"
	checkGovernor(t, g.PostClose(s.AsOf, s), Allow, money.Int(0), "")
	if _, err = g.EvaluateStress(s.AsOf, s); err != nil {
		t.Fatal(err)
	}
	p.AllowedSymbols = []string{"LINK/USD", "BTC/USD"}
	g, err = NewShadowGovernor(p)
	if err != nil {
		t.Fatal(err)
	}
	checkGovernor(t, g.PostClose(s.AsOf, s), Block, money.Int(0), "OWNER_BTC_FLOOR_PROTECTED")
	p.OwnerBTCFloor = money.MustParse("0.000207246")
	if _, err = NewShadowGovernor(p); err == nil {
		t.Fatal("accepted reduced positive floor")
	}
	for _, bad := range [][]string{nil, {"BTC/USD", "BTC/USD"}, {"DOGE/USD"}} {
		p.AllowedSymbols = bad
		p.OwnerBTCFloor = money.Int(0)
		if _, err = NewShadowGovernor(p); err == nil {
			t.Fatal(bad)
		}
	}
}
