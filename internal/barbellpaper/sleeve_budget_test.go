package barbellpaper

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"strings"
	"testing"
	"time"
)

func funded(t *testing.T) (forward, accountFixture) {
	t.Helper()
	f, s := sample(t, openTime)
	s.Equity, s.Cash = "100000.00", "99980.00"
	s.Positions = []position{{"BTC/USD", OwnerBTCFloor, OwnerBTCFloor, "100000.000000000"}}
	return f, accountFixture{s, &SleeveBudget{
		RealizedPnLUSD: "0.00", FeesPaidUSD: "0.00", Positions: []SleevePosition{},
	}}
}

func previewSleeve(t *testing.T, f forward, a accountFixture, px Pricing) Plan {
	t.Helper()
	p, err := px.Reconcile(encoded(t, f), encoded(t, a))
	if err != nil || p.Sleeve == nil || !p.Locked || p.Origin != origin {
		t.Fatal(err, p)
	}
	return p
}

func simulateSleeve(t *testing.T, dir string, f forward, a accountFixture, replies script) Plan {
	t.Helper()
	var out bytes.Buffer
	err := Simulate(t.Context(), encoded(t, f), encoded(t, a), encoded(t, replies), dir, &out)
	var result struct {
		Plan Plan `json:"plan"`
	}
	if err != nil || json.Unmarshal(out.Bytes(), &result) != nil || result.Plan.Sleeve == nil {
		t.Fatal(err, out.String())
	}
	return result.Plan
}

func TestSleeveBudgetBreaker(t *testing.T) {
	t.Parallel()
	f, a := funded(t)
	f.ETFHeld, f.CryptoHeld = "", ""
	for _, tc := range []struct {
		loss, equity string
		breach       bool
	}{
		{"-74.99", "425.01", false},
		{"-74.999999999999999999", "425.000000000000000001", false},
		{"-75.00", "425.00", true},
		{"-75.000000000000000001", "424.999999999999999999", true},
	} {
		t.Run(tc.equity, func(t *testing.T) {
			dir := t.TempDir()
			root := journal(t, dir)
			a.Equity, a.Budget.RealizedPnLUSD = "99925.00", tc.loss
			p := simulateSleeve(t, dir, f, a, script{})
			if p.Breaker != tc.breach || len(p.Intents) != 0 || p.Sleeve.VirtualEquity != tc.equity ||
				p.Sleeve.VirtualCash != tc.equity || p.Sleeve.MarketValueUSD != "0.00" {
				t.Fatal(p, p.Sleeve)
			}
			raw := checkLatch(t, root, tc.breach)
			if !tc.breach {
				return
			}
			l, err := loadLatch(root)
			if err != nil || l.Equity != "425.00" || l.At != a.At {
				t.Fatal(l, err)
			}
			a.Budget.RealizedPnLUSD = "-40.00"
			a.At = a.At.Add(time.Second)
			rebound := simulateSleeve(t, dir, f, a, script{})
			if !rebound.Breaker || rebound.Sleeve.VirtualEquity != "460.00" ||
				!bytes.Equal(raw, checkLatch(t, root, true)) {
				t.Fatal("orderless rebound released or replaced the original latch")
			}
		})
	}
}

func TestSleeveBudgetClosedSessionReboot(t *testing.T) {
	t.Parallel()
	f, s := overnight(t)
	s.Equity, s.Cash = "99925.00", "99750.00"
	a := accountFixture{s, &SleeveBudget{
		InitialUSD: "500.00", RealizedPnLUSD: "-24.75", FeesPaidUSD: "0.25",
		Positions: []SleevePosition{{"GLD", "1", "225.00"}},
	}}
	dir := t.TempDir()
	root := journal(t, dir)
	p := simulateSleeve(t, dir, f, a, script{})
	if !p.Breaker || len(p.Intents) != 1 || p.Intents[0].Deferred != "NYSE_CLOSED" ||
		p.Sleeve.VirtualCash != "250.00" || p.Sleeve.MarketValueUSD != "175.00" || p.Sleeve.VirtualEquity != "425.00" {
		t.Fatal(p, p.Sleeve)
	}
	first := checkLatch(t, root, true)
	f, a.snapshot = nextOpen(t)
	a.Equity, a.Cash = "99960.00", "99750.00"
	dry := previewSleeve(t, f, a, Pricing{})
	if dry.Breaker || dry.Sleeve.VirtualEquity != "460.00" {
		t.Fatal(dry)
	}
	flat := f
	flat.ETFHeld, flat.CryptoHeld = "", ""
	o := *previewSleeve(t, flat, a, Pricing{}).Intents[0].Order
	lookup := script{{URL: query(o), Code: 200, Body: encoded(t, acknowledgement{o.ID, o.Symbol, o.Side, "new"})}}
	for range 2 {
		reboot := simulateSleeve(t, dir, f, a, lookup)
		if !reboot.Breaker || len(reboot.Intents) != 1 || !reboot.Intents[0].Priority ||
			reboot.Intents[0].Order.ID != o.ID || o.Side != "sell" || o.Qty.String() != "1.000000000" ||
			!bytes.Equal(first, checkLatch(t, root, true)) {
			t.Fatal(reboot)
		}
	}
}

func TestSleeveBudgetNetBTC(t *testing.T) {
	t.Parallel()
	f, a := funded(t)
	f.ETFHeld = ""
	a.Positions[0] = position{"BTC/USD", "0.0022022470001", "0.0022022470001", "100000.000000001"}
	a.Budget.Positions = []SleevePosition{{"BTC/USD", "0.0019950000001", "199.50"}}
	a.Budget.FeesPaidUSD = "0.50"
	p := previewSleeve(t, f, a, Pricing{})
	if p.Sleeve.VirtualCash != "300.00" || p.Sleeve.MarketValueUSD != "199.5000000100019950000001" ||
		p.Sleeve.VirtualEquity != "499.5000000100019950000001" || p.Intents[0].Order.Notional.String() != "25.49" {
		t.Fatal(p, p.Sleeve)
	}
	f.State, f.Trips = "breaker_halted", 1
	p = previewSleeve(t, f, a, Pricing{})
	if !p.Breaker || len(p.Intents) != 1 || p.Intents[0].Order.Qty.String() != "0.001995000" {
		t.Fatal(p)
	}
	a.Positions[0].Available = "0.002202246"
	if got := previewSleeve(t, f, a, Pricing{}).Intents[0]; got.Order != nil || got.Deferred != "INVENTORY_HELD" {
		t.Fatal(got)
	}
}

func TestSleeveBudgetCashCeiling(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		cash, pnl, etf, crypto, remaining string
	}{
		{"99980.00", "0.00", "225.00", "225.00", "50.00"},
		{"99980.00", "100.00", "225.00", "225.00", "150.00"},
		{"99980.00", "-74.99", "225.00", "150.01", "50.00"},
		{"99980.00", "-74.999", "225.00", "150.00", "50.001"},
		{"380.129", "0.00", "225.00", "155.12", "119.88"},
		{"375.00", "0.00", "225.00", "150.00", "125.00"},
		{"374.99", "0.00", "225.00", "ENTRY_FLOOR", "275.00"},
		{"100.00", "0.00", "100.00", "CASH_OR_PRECISION", "400.00"},
		{"99.99", "0.00", "ENTRY_FLOOR", "ENTRY_FLOOR", "500.00"},
		{"-1.00", "0.00", "CASH_OR_PRECISION", "CASH_OR_PRECISION", "500.00"},
	} {
		f, a := funded(t)
		a.Cash, a.Budget.RealizedPnLUSD = tc.cash, tc.pnl
		p := previewSleeve(t, f, a, Pricing{})
		if p.Breaker || p.Sleeve.InitialUSD != "500.00" || len(p.Intents) != 2 || p.Remaining.String() != tc.remaining {
			t.Fatal(tc, p)
		}
		for j, want := range []string{tc.etf, tc.crypto} {
			i := p.Intents[j]
			got := i.Deferred
			if i.Order != nil {
				got = i.Order.Notional.String()
			}
			if got != want {
				t.Fatal(tc, i.Symbol, got)
			}
		}
	}
}

func TestSleeveBudgetLimitFloor(t *testing.T) {
	t.Parallel()
	f, a := funded(t)
	a.Cash = "100.00"
	px := prices(t, touch("GLD", "99.99", "100.000000001"))
	p := previewSleeve(t, f, a, px)
	if p.Intents[0].Deferred != "ENTRY_FLOOR" || p.Intents[0].Order != nil || p.Remaining.String() != "500.00" {
		t.Fatal(p)
	}
	a.Cash = "100.01"
	p = previewSleeve(t, f, a, px)
	if p.Intents[0].Order.Qty.String() != "1.000099999" || p.Remaining.String() != "399.990000098999900001" {
		t.Fatal(p)
	}
}

func TestSleeveBudgetRejectsAmbiguity(t *testing.T) {
	t.Parallel()
	for name, mutate := range map[string]func(*accountFixture){
		"negative":          func(a *accountFixture) { a.Budget.InitialUSD = "-1.00" },
		"unfunded":          func(a *accountFixture) { a.Budget.InitialUSD = "0.00" },
		"oversized":         func(a *accountFixture) { a.Budget.InitialUSD = "500.01" },
		"negative cash":     func(a *accountFixture) { a.Budget.RealizedPnLUSD = "-275.01" },
		"negative fee":      func(a *accountFixture) { a.Budget.FeesPaidUSD = "-0.01" },
		"nondecimal":        func(a *accountFixture) { a.Budget.RealizedPnLUSD = "1e4" },
		"missing ledger":    func(a *accountFixture) { a.Budget.Positions = nil },
		"missing lot":       func(a *accountFixture) { a.Budget.Positions = []SleevePosition{} },
		"missing account":   func(a *accountFixture) { a.Positions = a.Positions[:1] },
		"extra lot":         func(a *accountFixture) { a.Budget.Positions[0].Qty = "1.000000001" },
		"missing basis":     func(a *accountFixture) { a.Budget.Positions[0].CostBasisUSD = "" },
		"unknown symbol":    func(a *accountFixture) { a.Budget.Positions[0].Symbol = "DOGE/USD" },
		"duplicate lot":     func(a *accountFixture) { a.Budget.Positions = append(a.Budget.Positions, a.Budget.Positions[0]) },
		"duplicate holding": func(a *accountFixture) { a.Positions = append(a.Positions, a.Positions[1]) },
		"owner lot": func(a *accountFixture) {
			a.Budget.Positions = append(a.Budget.Positions, SleevePosition{"BTC/USD", OwnerBTCFloor, "20.00"})
		},
		"below floor": func(a *accountFixture) { a.Positions[0].Qty, a.Positions[0].Available = "0.000207246", "0.000207246" },
		"bad equity":  func(a *accountFixture) { a.Equity = "NaN" },
		"bad cash":    func(a *accountFixture) { a.Cash = "" },
	} {
		t.Run(name, func(t *testing.T) {
			f, a := funded(t)
			a.Positions = append(a.Positions, position{"GLD", "1.000000000", "1.000000000", "225.000000000"})
			a.Budget.Positions = []SleevePosition{{"GLD", "1", "225.00"}}
			mutate(&a)
			if _, err := Reconcile(encoded(t, f), encoded(t, a)); !errors.Is(err, errInput) {
				t.Fatal("accepted inconsistent ledger", err)
			}
		})
	}
	f, a := funded(t)
	for _, fragment := range []string{`"initial_usd":"",`, `"fees_paid_usd":"0.00",`, `"virtual_cash":"900.00",`} {
		raw := strings.Replace(string(encoded(t, a)), `"sleeve_budget":{`, `"sleeve_budget":{`+fragment, 1)
		if _, err := Reconcile(encoded(t, f), []byte(raw)); err == nil {
			t.Fatal(fragment)
		}
	}
}

func TestSleeveBudgetPostAndLatchOrdering(t *testing.T) {
	t.Parallel()
	f, a := funded(t)
	f.ETFHeld, f.CryptoHeld = "", ""
	for _, triggerFirst := range []bool{false, true} {
		dir := t.TempDir()
		root := journal(t, dir)
		a.Budget.RealizedPnLUSD = "0.00"
		before := encoded(t, a)
		a.Budget.RealizedPnLUSD = "-75.00"
		want := a.At
		var post []byte
		if triggerFirst {
			before = encoded(t, a)
			post = encoded(t, a.snapshot)
		} else {
			a.At = a.At.Add(time.Second)
			want = a.At
			post = encoded(t, a)
		}
		err := SimulateWithPost(t.Context(), encoded(t, f), before, post, []byte("[]"), dir, io.Discard)
		if err == nil {
			t.Fatal("accepted unproven post")
		}
		l, err := loadLatch(root)
		if err != nil || l.At != want || l.Equity != "425.00" {
			t.Fatal("lost trigger before later failure", l, err)
		}
	}
}

func TestSleeveBudgetOmitted(t *testing.T) {
	t.Parallel()
	f, a := funded(t)
	// Publisher metadata must never opt an account into virtual accounting.
	f.Episodes = []json.RawMessage{encoded(t, openingLedger{*a.Budget})}
	a.Equity = "425.00"
	legacy := encoded(t, a.snapshot)
	if !bytes.Equal(legacy, encoded(t, accountFixture{snapshot: a.snapshot})) {
		t.Fatal("legacy snapshot encoding changed")
	}
	want := plan(t, f, a.snapshot)
	if !want.Breaker || want.Sleeve != nil || bytes.Contains(encoded(t, want), []byte("sleeve_budget")) {
		t.Fatal(want)
	}
	dir := t.TempDir()
	var out bytes.Buffer
	if err := Simulate(t.Context(), encoded(t, f), legacy, []byte("[]"), dir, &out); err != nil {
		t.Fatal(err)
	}
	expected := `{"plan":` + string(encoded(t, want)) + `,"mock_results":{}}` + "\n"
	if out.String() != expected {
		t.Fatal(out.String())
	}
}

func TestSleeveBudgetOpeningReplay(t *testing.T) {
	t.Parallel()
	f, a := funded(t)
	f.ETFHeld = ""
	a.Cash = "150.00"
	o := *previewSleeve(t, f, a, Pricing{}).Intents[0].Order
	if o.Notional.String() != "150.00" {
		t.Fatal(o)
	}
	dir := t.TempDir()
	root := journal(t, dir)
	simulateSleeve(t, dir, f, a, script{report(t, o, "new", "0", "0", "0")})
	c, err := loadCycle(root)
	if err != nil || c.Before.Cash != "150.00" || c.Before.Equity != "100000.00" ||
		len(c.Orders) != 1 || c.Orders[0].Order.Notional.String() != "150.00" {
		t.Fatal("failed to replay with original budget and raw balances", c, err)
	}
	checkClaim(t, dir, true)

	// $150 buys 0.0015 BTC. A 25 bp fee costs 0.00000375 BTC,
	// leaving 0.00149625 units plus the original owner floor.
	a.At = a.At.Add(time.Second)
	a.Cash = "0.00"
	a.Positions[0].Qty, a.Positions[0].Available = "0.001703497", "0.001703497"
	a.Budget.Positions = []SleevePosition{{"BTC/USD", "0.00149625", "149.625"}}
	a.Budget.FeesPaidUSD = "0.375"
	terminal := script{report(t, o, "filled", "0.0015", "100000", "25")}
	for _, change := range []string{"raw", "virtual", "both", "omitted"} {
		bad := a
		b := *a.Budget
		bad.Budget = &b
		switch change {
		case "raw":
			bad.Cash = "0.01"
		case "virtual":
			b.RealizedPnLUSD = "0.01"
		case "both":
			bad.Cash, b.RealizedPnLUSD = "0.01", "0.01"
		case "omitted":
			bad.Budget = nil
		}
		err := Simulate(t.Context(), encoded(t, f), encoded(t, bad), encoded(t, terminal), dir, io.Discard)
		if err == nil {
			t.Fatal("released with mismatched balances", change)
		}
		checkClaim(t, dir, true)
	}
	p := simulateSleeve(t, dir, f, a, terminal)
	if p.Sleeve.VirtualCash != "350.00" || p.Sleeve.VirtualEquity != "499.625" || p.Remaining.String() != "350.00" {
		t.Fatal(p, p.Sleeve)
	}
	checkClaim(t, dir, false)
}

func TestSleeveBudgetCapsAndRotation(t *testing.T) {
	t.Parallel()
	f, a := funded(t)
	f.ETF, f.Crypto = "150.00", "300.00"
	p := previewSleeve(t, f, a, Pricing{})
	if p.Intents[1].Order.Notional.String() != "225.00" || p.Remaining.String() != "125.00" {
		t.Fatal(p)
	}
	f.ETF, f.Crypto = "300.00", "150.00"
	p = previewSleeve(t, f, a, Pricing{})
	if p.Intents[0].Order.Notional.String() != "225.00" || p.Remaining.String() != "125.00" {
		t.Fatal(p)
	}
	// Mark appreciation cannot be spent before the exit settles.
	a.Positions = append(a.Positions, position{"TLT", "1.000000000", "1.000000000", "400.000000000"})
	a.Budget.Positions = []SleevePosition{{"TLT", "1", "225.00"}}
	a.Budget.RealizedPnLUSD = "-100.00"
	p = previewSleeve(t, f, a, Pricing{})
	if p.Sleeve.VirtualEquity != "575.00" || p.Remaining.String() != "175.00" ||
		p.Intents[0].Order.Side != "sell" || p.Intents[1].Deferred != "AWAIT_EXIT" || p.Intents[2].Deferred != "ENTRY_FLOOR" {
		t.Fatal(p)
	}
}
