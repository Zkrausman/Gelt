package barbellpaper

import (
	"testing"
	"time"

	"gelt/internal/money"
)

func TestDryPaperSoak(t *testing.T) {
	r, err := SoakDryPaper()
	if err != nil || !r.DryRun || !r.Locked || r.SubmittedOrders != 0 ||
		r.OwnerFloor != "0.000207247" || r.Reserve != "50.00" || len(r.Sessions) != 7 {
		t.Fatal(r, err)
	}
	for n, s := range r.Sessions {
		if n > 0 && !s.At.After(r.Sessions[n-1].At) || s.At.Format("2006-01") != "2025-07" ||
			s.Latched != (n >= 4) || s.Latched != (s.Verdict == BreakerLatched) {
			t.Fatal(n, s)
		}
	}
	a, b, c, d := r.Sessions[0], r.Sessions[1], r.Sessions[2], r.Sessions[3]
	if a.GLD != "LIMIT_BUY" || a.BTC != "LIMIT_BUY" || a.Remaining != "50.00" ||
		b.Verdict != StaleQuote || b.GLD != "REFUSED" || b.BTC != "REFUSED" || b.Remaining != "175.00" ||
		c.GLD != "SPREAD_SPIKE_VETO" || c.Verdict != WideSpreadDeferred || c.BTC != "LIMIT_BUY" ||
		d.GLD != "NYSE_CLOSED" || d.BTC != "LIMIT_BUY" || d.Remaining != "150.00" {
		t.Fatal(a, b, c, d)
	}
	stop, rebound, open := r.Sessions[4], r.Sessions[5], r.Sessions[6]
	if stop.Equity != "425.00" || stop.BTC != "PRIORITY_SELL" || stop.GLD != "NYSE_CLOSED" ||
		rebound.At.Day() == stop.At.Day() || rebound.Equity != "500.00" || rebound.GLD != "NYSE_CLOSED" ||
		rebound.BTC != "PRIORITY_SELL" || open.GLD != "PRIORITY_SELL" || open.BTC != "PRIORITY_SELL" ||
		open.Remaining != "175.00" {
		t.Fatal(stop, rebound, open)
	}
	// Without the latch, the same wide book vetoes the routine BTC buy.
	control, err := dryPaperStep(rebound.Name, rebound.At, false)
	if err != nil || control.Latched || control.BTC != "SPREAD_SPIKE_VETO" || control.Verdict != WideSpreadDeferred {
		t.Fatal(control, err)
	}
	control, err = dryPaperStep(open.Name, open.At, false)
	if err != nil || control.Latched || control.BTC != "LIMIT_BUY" || control.Verdict != ApproveDryRun {
		t.Fatal(control, err)
	}
}

func TestDryPaperProjectedFloors(t *testing.T) {
	s := snapshot{At: time.Date(2025, 7, 11, 5, 0, 0, 0, time.UTC), Equity: "500.00", Cash: "175.00",
		Positions: []position{{"GLD", "1.000000000", "1.000000000", "125.000000000"},
			{"BTC/USD", "0.002207247", "0.002207247", "100000.000000000"}}}
	value := func(v string) *money.WireDecimal {
		w := wire(money.MustParse(v), 9)
		return &w
	}
	check := func(p Plan, want bool) {
		t.Helper()
		var row dryPaperSession
		if err := row.checkIntents(p, s); (err == nil) != want {
			t.Fatal(p, s, err)
		}
	}
	p := Plan{Breaker: true, Remaining: wire(money.Int(175), 2), Intents: []Intent{
		{Symbol: "GLD", Priority: true, Deferred: "NYSE_CLOSED"},
		{Symbol: "BTC/USD", Priority: true, Order: &Order{Symbol: "BTC/USD", Type: "market", Side: "sell", TIF: "gtc", Qty: value("0.002")}},
	}}
	check(p, true)
	p.Intents[1].Order.Qty = value("0.002000001")
	check(p, false)
	p.Intents[1] = Intent{Symbol: "BTC/USD", Priority: true, Deferred: "SPREAD_SPIKE_VETO"}
	check(p, false)
	s.At = s.At.Add(9 * time.Hour)
	p = Plan{Remaining: wire(money.Int(50), 2), Intents: []Intent{
		{Symbol: "GLD", Order: &Order{Symbol: "GLD", Type: "limit", Side: "buy", TIF: "day", Qty: value("0.8"), LimitPrice: value("125")}},
		{Symbol: "BTC/USD", Order: &Order{Symbol: "BTC/USD", Type: "limit", Side: "buy", TIF: "gtc", Qty: value("0.00025"), LimitPrice: value("100000")}},
	}}
	check(p, true)
	s.Cash = "174.999999999999999999"
	check(p, false) // still displays as 50.00
}
