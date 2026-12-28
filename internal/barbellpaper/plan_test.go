package barbellpaper

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"gelt/internal/router"
	"gelt/internal/shadowfleet"
)

func encoded(t *testing.T, v any) []byte {
	t.Helper()
	raw, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

func sample(t *testing.T, instant string) (forward, snapshot) {
	t.Helper()
	at, err := time.Parse(time.RFC3339, instant)
	if err != nil {
		t.Fatal(err)
	}
	bar := at.Truncate(24 * time.Hour)
	dates, err := sessions(bar)
	if err != nil || len(dates) < 60 {
		t.Fatal(err)
	}
	f := forward{Schema: "gelt.barbell.forward.v1", CryptoSHA: strings.Repeat("1", 64), ETFSHA: strings.Repeat("2", 64),
		Strategy: "barbell500-volcap-lowvol-invvol", Mode: "invvol", State: "active", AsOf: bar, Locked: true, Route: "ROUTE_SHADOW_ONLY",
		Status: "NOT_QUALIFIED", Equity: "500.00", Reserve: "50.00", ETF: "225.00", Crypto: "225.00", MaxDD: "0.000000",
		ETFHeld: "GLD", CryptoHeld: "BTC/USD", Bars: 90, ETFBars: 60, CryptoFirst: bar.AddDate(0, 0, -90),
		ETFFirst: dates[len(dates)-60].Truncate(24 * time.Hour), Episodes: []json.RawMessage{}}
	return f, snapshot{At: at, Equity: "500.00", Cash: "500.00", Positions: []position{}}
}

func plan(t *testing.T, f forward, s snapshot) Plan {
	t.Helper()
	p, err := Reconcile(encoded(t, f), encoded(t, s))
	if err != nil {
		t.Fatal(err)
	}
	return p
}

const openTime = "2025-07-02T13:30:00Z"

func TestDualBook(t *testing.T) {
	t.Parallel()
	if maxBars != shadowfleet.CoinbaseLimit {
		t.Fatal("publisher bound mismatch")
	}
	f, s := sample(t, openTime)
	p := plan(t, f, s)
	if !p.Locked || p.Breaker || len(p.Intents) != 2 || p.Remaining.String() != "50.00" {
		t.Fatal(p)
	}
	a, b := p.Intents[0].Order, p.Intents[1].Order
	if a.Symbol != "GLD" || b.Symbol != "BTC/USD" || a.TIF != "day" || b.TIF != "gtc" ||
		a.Notional.String() != "225.00" || b.Notional.String() != "225.00" || a.ID == b.ID {
		t.Fatal(a, b)
	}
	f.ETF, f.Crypto = "300.00", "150.00"
	p = plan(t, f, s)
	if p.Remaining.String() != "125.00" || p.Intents[1].Order.ID == b.ID {
		t.Fatal(p)
	}
	f.ETF, f.Crypto = "225.00", "225.00"
	s.Cash = "424.99"
	p = plan(t, f, s)
	if p.Intents[1].Deferred != "ENTRY_FLOOR" || p.Remaining.String() != "199.99" {
		t.Fatal(p)
	}
	s.Cash = "425.00"
	p = plan(t, f, s)
	if p.Intents[1].Order.Notional.String() != "150.00" || p.Remaining.String() != "50.00" {
		t.Fatal(p)
	}
	s.Cash = "149.99"
	if p = plan(t, f, s); p.Intents[0].Deferred != "ENTRY_FLOOR" || p.Remaining.String() != s.Cash {
		t.Fatal(p)
	}
}

func TestExchangeClock(t *testing.T) {
	t.Parallel()
	for instant, want := range map[string]bool{
		"2025-07-02T13:29:59Z": false, openTime: true, "2025-07-02T19:59:59Z": true, "2025-07-02T20:00:00Z": false,
		"2025-07-03T16:59:59Z": true, "2025-07-03T17:00:00Z": false, "2025-07-04T16:00:00Z": false,
		"2025-07-05T15:00:00Z": false, "2026-01-05T14:29:59Z": false, "2026-01-05T14:30:00Z": true,
		"2026-04-03T15:30:00Z": false, "2027-11-26T18:00:00Z": false,
	} {
		f, s := sample(t, instant)
		p := plan(t, f, s)
		if (p.Intents[0].Order != nil) != want || !want && p.Intents[0].Deferred != "NYSE_CLOSED" || p.Intents[1].Order == nil {
			t.Fatal(instant, p)
		}
	}
	if nyseOpen(time.Date(2028, 1, 4, 15, 0, 0, 0, time.UTC)) {
		t.Fatal("calendar extrapolation")
	}
}

func TestBreakerAndInventory(t *testing.T) {
	t.Parallel()
	if OwnerBTCFloor != router.OwnerBTCFloor {
		t.Fatal("owner floor mismatch")
	}
	f, s := sample(t, openTime)
	s.Equity, s.Cash = "425.00", "49.00"
	s.Positions = []position{{"GLD", "1.750000000", "1.750000000", "100.000000000"},
		{"BTC/USD", "0.002207247", "0.002207247", "100000.000000000"}}
	p := plan(t, f, s)
	if !p.Breaker || len(p.Intents) != 2 || p.Remaining.String() != "49.00" {
		t.Fatal(p)
	}
	for j, want := range []string{"0.002000000", "1.750000000"} {
		i := p.Intents[j]
		if !i.Priority || i.Order.Side != "sell" || i.Order.Qty.String() != want || i.Target.String() != "0.00" {
			t.Fatal(i)
		}
	}
	s.Equity, s.Cash = "-1.00", "-2.00"
	if p = plan(t, f, s); !p.Breaker || len(p.Intents) != 2 || p.Intents[0].Order == nil {
		t.Fatal(p)
	}
	s.Positions[1].Available = "0.002207246"
	if plan(t, f, s).Intents[0].Deferred != "INVENTORY_HELD" {
		t.Fatal("pending debit consumed floor")
	}
	for _, q := range []string{"0.000207247", "0.000207246"} {
		s.Positions[1].Qty, s.Positions[1].Available = q, q
		if p = plan(t, f, s); len(p.Intents) != 1 || p.Intents[0].Symbol != "GLD" {
			t.Fatal(p)
		}
	}
	s.Equity = "425.01"
	if plan(t, f, s).Breaker {
		t.Fatal("premature breaker")
	}
	f.State, f.Trips = "breaker_halted", 1
	s.At = s.At.Add(9 * time.Hour)
	if p = plan(t, f, s); !p.Breaker || !p.Intents[0].Priority || p.Intents[0].Deferred != "NYSE_CLOSED" {
		t.Fatal(p)
	}
}

func TestExitDustAndRotation(t *testing.T) {
	t.Parallel()
	f, s := sample(t, openTime)
	f.ETFHeld = ""
	s.Positions = []position{{"BTC/USD", "0.002357248", "0.002357248", "100000.000000000"}}
	if plan(t, f, s).Intents[0].Deferred != "CRYPTO_MINIMUM" {
		t.Fatal("sub-minimum top up")
	}
	s.Positions[0].Qty, s.Positions[0].Available = "0.002357247", "0.002357247"
	if plan(t, f, s).Intents[0].Order.Notional.String() != "10.00" {
		t.Fatal("minimum")
	}
	f.CryptoHeld = "ETH/USD"
	p := plan(t, f, s)
	if !p.Intents[0].Priority || p.Intents[0].Order.Qty.String() != "0.002150000" || p.Intents[1].Deferred != "AWAIT_EXIT" {
		t.Fatal(p)
	}
	s.Positions[0].Qty, s.Positions[0].Available = "0.000307246", "0.000307246"
	if p = plan(t, f, s); p.Intents[0].Deferred != "CRYPTO_MINIMUM" || !p.Intents[0].Priority {
		t.Fatal(p)
	}
	s.Positions = []position{{"ETH/USD", "1.000000000", "1.000000000", "301.000000000"}}
	if p = plan(t, f, s); p.Intents[0].Order.Qty.String() != "0.252491694" {
		t.Fatal(p)
	}
}

func TestRejectAmbiguity(t *testing.T) {
	t.Parallel()
	f, s := sample(t, openTime)
	for _, change := range []func(*forward, *snapshot){
		func(f *forward, _ *snapshot) { f.Locked = false },
		func(f *forward, _ *snapshot) { f.ETFHeld = "SPY" },
		func(f *forward, _ *snapshot) { f.Crypto = "225.01" },
		func(f *forward, _ *snapshot) { f.CryptoHeld = "DOGE/USD" },
		func(_ *forward, s *snapshot) { s.At = s.At.Add(24 * time.Hour) },
		func(_ *forward, s *snapshot) {
			s.Positions = []position{{"GLD", "1.000000000", "1.000000001", "1.000000000"}}
		},
	} {
		a, b := f, s
		change(&a, &b)
		if _, err := Reconcile(encoded(t, a), encoded(t, b)); err == nil {
			t.Fatal(a, b)
		}
	}
	dup := strings.Replace(string(encoded(t, s)), `"equity"`, `"equity":"400.00","equity"`, 1)
	if _, err := Reconcile(encoded(t, f), []byte(dup)); err == nil {
		t.Fatal("duplicate equity")
	}
}
