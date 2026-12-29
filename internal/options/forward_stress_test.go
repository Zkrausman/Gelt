package options

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"gelt/internal/money"
)

func stressFixture(t *testing.T, series []Snapshot, spots map[string]money.Decimal, cash string, dte int) StressReport {
	t.Helper()
	r, err := ReplayForwardStress(series, spots, money.MustParse(cash), money.MustParse("0.655"), dte)
	if err != nil {
		t.Fatal(err)
	}
	want := StressLocks{"NOT_QUALIFIED", "ROUTE_SHADOW_ONLY", true, "2500.00", "0.00"}
	if r.StressLocks != want || r.Feed != "indicative" || r.CloseDTE != dte || r.InputSHA256 == "" {
		t.Fatal("invalid report", r)
	}
	for i, tier := range r.Tiers {
		if tier.StressLocks != want || tier.Multiplier != money.Int(int64(2+i)).Quo(money.Int(2)) ||
			tier.Open+tier.Closed+tier.SkippedWide+tier.SkippedBudget != len(tier.Rolls) {
			t.Fatal("invalid tier", tier)
		}
	}
	return r
}

func TestForwardStressExactFills(t *testing.T) {
	days, spots := ledgerSeries(t, "SPY")
	report := stressFixture(t, days, spots, "500", 2)
	base, err := ReplayForwardLedger(days, spots, money.Int(500), money.MustParse("0.655"), 2)
	if err != nil || report.InputSHA256 != base.InputSHA256 || report.Sessions != len(days) ||
		report.Tiers[0].Realized != base.Realized || report.Tiers[0].Drag != base.Drag {
		t.Fatal("natural ledger mismatch", err)
	}
	open := stressFixture(t, days[:2], spots, "500", 2)
	for i, want := range []struct{ entryAsk, entryBid, exitBid, exitAsk, pnl, drag, mark string }{
		{"1.5", "1", "1.8", "1.05", "22.38", "20", "-15"},
		{"1.525", "0.9875", "1.75", "1.0625", "12.38", "30", "-22.5"},
		{"1.55", "0.975", "1.7", "1.075", "2.38", "40", "-30"},
	} {
		tier := report.Tiers[i]
		roll := tier.Rolls[0]
		if tier.Realized != money.MustParse(want.pnl) || tier.Drag != money.MustParse(want.drag) ||
			tier.Cash != money.Int(500).Add(tier.Realized) || *tier.Equity != tier.Cash || !tier.Unrealized.IsZero() ||
			tier.Fees != money.MustParse("2.62") || tier.Due != 1 || tier.Closed != 1 || tier.Flattened != 1 ||
			roll.State != "CLOSED" || roll.Scheduled != "2025-02-19" || *roll.ClosedAt != days[7].At || *roll.CloseDTE != 2 ||
			*roll.EntryAsk != money.MustParse(want.entryAsk) || *roll.EntryBid != money.MustParse(want.entryBid) ||
			*roll.ExitBid != money.MustParse(want.exitBid) || *roll.ExitAsk != money.MustParse(want.exitAsk) {
			t.Fatal(tier)
		}
		pending := open.Tiers[i]
		if pending.Open != 1 || pending.Closed != 0 || pending.Due != 0 || pending.Flattened != 0 ||
			pending.Rolls[0].ClosedAt != nil || pending.Rolls[0].ExitBid != nil || pending.Rolls[0].CloseDTE != nil ||
			pending.Rolls[0].Scheduled != roll.Scheduled || *pending.Unrealized != money.MustParse(want.mark) ||
			pending.Fees != money.MustParse("1.31") || pending.ExitReserve != pending.Fees ||
			pending.Drag.Mul(money.Int(2)) != pending.Unrealized.Abs() {
			t.Fatal("truncated tape inferred an exit or charged mark drag", pending)
		}
	}
}

func TestForwardStressGapsStayEncumbered(t *testing.T) {
	for _, missing := range []int{1, 7} {
		days, spots := ledgerSeries(t, "IBIT", "SPY")
		for i := missing; i <= 7; i++ {
			days[i] = changeLedgerDay(t, days[i], func(r *chainRecord) { r.Quotes = r.Quotes[1:] })
		}
		r := stressFixture(t, days, spots, "500", 2)
		for _, tier := range r.Tiers {
			a, b := tier.Rolls[0], tier.Rolls[1]
			if r.LedgerHolds != 1 || tier.Due != 2 || tier.Closed != 1 || tier.Flattened != 1 ||
				tier.Open != 1 || tier.Unresolved != 1 || tier.GapSessions != 8-missing ||
				a.GapSessions != tier.GapSessions || a.State != "UNRESOLVED_HOLD" || a.Reason != "long_missing" ||
				*a.HeldAt != days[missing].At || a.ClosedAt != nil || a.CloseDTE != nil || a.ExitAsk != nil ||
				b.State != "CLOSED" || *b.ClosedAt != days[7].At || tier.Unrealized != nil || tier.Equity != nil ||
				tier.ExitReserve != money.MustParse("1.31") || tier.OpenRisk.Cmp(money.MustParse("52.62")) < 0 ||
				tier.Fees != money.MustParse("3.93") {
				t.Fatal(tier)
			}
		}
	}
	// A valid deadline quote cannot repair a gap earlier in the tape.
	days, spots := ledgerSeries(t, "SPY")
	days[1] = changeLedgerDay(t, days[1], func(r *chainRecord) { r.Quotes = []chainQuote{} })
	for _, tier := range stressFixture(t, days, spots, "500", 2).Tiers {
		if tier.Due != 1 || tier.GapSessions != 1 || tier.Flattened != 0 || tier.Closed != 0 ||
			tier.Rolls[0].ClosedAt != nil || tier.Unrealized != nil {
			t.Fatal("recovered without evidence", tier)
		}
	}
}

func TestForwardStressHolidayDeadline(t *testing.T) {
	// Wednesday expiry minus two lands on the Monday holiday. Friday is
	// the last executable date at five DTE. Tuesday is already too late.
	var days []Snapshot
	for _, day := range []int{5, 6, 7, 10, 11, 12, 13, 14, 18} {
		s := changeLedgerDay(t, ledgerFixture(t, day, "SPY"), func(r *chainRecord) {
			for i := range r.Quotes {
				r.Quotes[i].Symbol = strings.Replace(r.Quotes[i].Symbol, "250221", "250219", 1)
			}
		})
		days = append(days, s)
	}
	spots := map[string]money.Decimal{"SPY": money.Int(101)}
	for _, tier := range stressFixture(t, days, spots, "500", 2).Tiers {
		roll := tier.Rolls[0]
		if tier.Due != 1 || tier.Closed != 1 || tier.Flattened != 0 || *roll.CloseDTE != 5 ||
			roll.Scheduled != "2025-02-14" || *roll.ClosedAt != days[7].At {
			t.Fatal(tier)
		}
	}
	days[7] = changeLedgerDay(t, days[7], func(r *chainRecord) { r.Quotes = r.Quotes[:1] })
	for _, tier := range stressFixture(t, days, spots, "500", 2).Tiers {
		roll := tier.Rolls[0]
		if tier.Due != 1 || tier.Open != 1 || tier.Flattened != 0 || tier.Closed != 0 ||
			roll.Scheduled != "2025-02-14" || roll.Reason != "short_missing" || roll.ClosedAt != nil || roll.CloseDTE != nil {
			t.Fatal("inferred a holiday exit", tier)
		}
	}
}

func TestForwardStressEntryVetoAndFunding(t *testing.T) {
	days, spots := ledgerSeries(t, "SPY")
	r := stressFixture(t, days, spots, "56.37", 2)
	if r.Tiers[1].Closed != 1 || r.Tiers[2].SkippedBudget != 1 || r.Tiers[2].SkippedWide != 0 {
		t.Fatal("four-fee funding boundary", r)
	}
	days[0] = changeLedgerDay(t, days[0], func(r *chainRecord) { r.Quotes[0].Bid = "1.27" })
	r = stressFixture(t, days, spots, "500", 2)
	wide := r.Tiers[2]
	if r.Tiers[1].Closed != 1 || wide.SkippedWide != 1 || wide.SkippedBudget != 0 ||
		wide.Rolls[0].Reason != "relative_spread" || wide.Rolls[0].EntryAsk != nil || wide.Due != 0 ||
		wide.Rolls[0].Scheduled != "" || wide.Cash != money.Int(500) || !wide.Drag.IsZero() || !wide.Fees.IsZero() {
		t.Fatal(wide)
	}
}

func TestForwardStressUnexecutableBid(t *testing.T) {
	days, spots := ledgerSeries(t, "SPY")
	days[7] = changeLedgerDay(t, days[7], func(r *chainRecord) {
		r.Quotes[0].Bid, r.Quotes[0].Ask = "0.1", "0.5"
	})
	r := stressFixture(t, days, spots, "500", 2)
	if r.Tiers[0].Closed != 1 || r.Tiers[0].Realized != money.MustParse("-147.62") {
		t.Fatal("entry filter blocked a valid signed close", r.Tiers[0])
	}
	for _, tier := range r.Tiers[1:] {
		if tier.Due != 1 || tier.Flattened != 0 || tier.Unresolved != 1 || tier.Closed != 0 ||
			tier.Rolls[0].Reason != "nonpositive_widened_bid" || tier.Rolls[0].ExitBid != nil ||
			tier.Equity != nil || tier.OpenRisk.Sign() <= 0 {
			t.Fatal(tier)
		}
	}
}

func TestForwardStressProvenanceAndPrecision(t *testing.T) {
	days, spots := ledgerSeries(t, "SPY")
	late := changeLedgerDay(t, days[0], func(r *chainRecord) { r.Quotes[0].Ask = "1.5000000000000001" })
	late.At = late.At.Add(time.Nanosecond)
	// Keep both observations inside the fifteen minute freshness window.
	late = changeLedgerDay(t, late, func(r *chainRecord) {
		for i := range r.Quotes {
			r.Quotes[i].Timestamp = "2025-02-07T15:29:00Z"
		}
	})
	series := []Snapshot{days[0], late, days[1]}
	r := stressFixture(t, series, spots, "500", 4)
	if r.Sessions != 2 || *r.Tiers[1].Rolls[0].EntryAsk != money.MustParse("1.525000000000000125") ||
		r.Tiers[0].Rolls[0].Scheduled != "2025-02-14" {
		t.Fatal(r)
	}
	a, err := json.Marshal(r)
	if err != nil {
		t.Fatal(err)
	}
	b, err := json.Marshal(stressFixture(t, series[1:], spots, "500", 4))
	if err != nil || !bytes.Equal(a, b) {
		t.Fatal("unstable latest capture", err)
	}
	reject := func(input []Snapshot, dte int) {
		t.Helper()
		if _, err := ReplayForwardStress(input, spots, money.Int(500), money.Int(0), dte); err == nil {
			t.Fatal("accepted invalid stress input")
		}
	}
	reject(days, 1)
	reject(days, 45)
	reject([]Snapshot{days[0], days[2]}, 2)
	reject([]Snapshot{days[1], days[0]}, 2)
	reject([]Snapshot{days[0], days[0], days[1]}, 2)
	series[0].Name = "wrong.json"
	reject(series, 2)
	days[7].Data = []byte("{}")
	reject(days, 2)
}

func TestForwardStressInvalidOrUnfundedClose(t *testing.T) {
	for _, tc := range []struct {
		reason string
		change func(*chainRecord)
	}{
		{"long_stale", func(r *chainRecord) { r.Quotes[0].Timestamp = "2025-02-19T15:14:59Z" }},
		{"short_invalid_quote", func(r *chainRecord) { r.Quotes[1].Bid = "1.06" }},
		// The stressed credit would be inside the $5 strike width. The
		// observed $5.01 credit is impossible and must stay rejected.
		{"invalid_vertical", func(r *chainRecord) { r.Quotes[0].Bid, r.Quotes[0].Ask = "6.06", "6.26" }},
		{"insufficient_close_cash", func(r *chainRecord) { r.Quotes[0].Bid = "1" }},
	} {
		days, spots := ledgerSeries(t, "SPY")
		days[7] = changeLedgerDay(t, days[7], tc.change)
		r := stressFixture(t, days, spots, "60.12", 2)
		for i, tier := range r.Tiers {
			if tc.reason == "insufficient_close_cash" && i == 0 {
				if tier.Closed != 1 || tier.Cash != money.MustParse("2.50") {
					t.Fatal("funded close refused", tier)
				}
				continue
			}
			if tier.Rolls[0].Reason != tc.reason || tier.Due != 1 || tier.Closed != 0 ||
				tier.Flattened != 0 || tier.Open != 1 || tier.Unresolved != 1 ||
				tier.GapSessions != 0 || tier.Equity != nil || tier.ExitReserve != money.MustParse("1.31") {
				t.Fatal(tc.reason, tier)
			}
		}
	}
}
