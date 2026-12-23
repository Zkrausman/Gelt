package etfshadow

import (
	"testing"
	"time"

	"gelt/internal/money"
)

func history(t *testing.T, n int) Tape {
	t.Helper()
	dates, err := Sessions(time.Date(2025, 12, 31, 22, 0, 0, 0, time.UTC))
	if err != nil || len(dates) != 250 {
		t.Fatalf("calendar: %d %v", len(dates), err)
	}
	tape := Tape{Calendar: Calendar, AsOf: dates[n-1].Add(16 * time.Hour), Tier3Locked: true, Route: Route, Bars: map[string][]Bar{}}
	for _, s := range Symbols() {
		for _, at := range dates[:n] {
			tape.Bars[s] = append(tape.Bars[s], Bar{at, money.Int(100), money.Int(100)})
		}
	}
	return tape
}

func TestExchangeCalendar(t *testing.T) {
	for _, tc := range []struct{ at, want string }{
		{"2025-07-03T16:59:59Z", "2025-07-02T04:00:00Z"},
		{"2025-07-03T17:00:00Z", "2025-07-03T04:00:00Z"},
		{"2025-07-06T21:00:00Z", "2025-07-03T04:00:00Z"},
		{"2026-11-27T17:59:59Z", "2026-11-25T05:00:00Z"},
		{"2026-11-27T18:00:00Z", "2026-11-27T05:00:00Z"},
		{"2027-07-06T19:59:59Z", "2027-07-02T04:00:00Z"},
		{"2027-07-06T20:00:00Z", "2027-07-06T04:00:00Z"},
	} {
		at, _ := time.Parse(time.RFC3339, tc.at)
		dates, err := Sessions(at)
		if err != nil || dates[len(dates)-1].Format(time.RFC3339) != tc.want {
			t.Fatal(tc)
		}
	}
	if _, err := Sessions(time.Date(2028, 1, 4, 0, 0, 0, 0, time.UTC)); err == nil {
		t.Fatal("extrapolated")
	}
}

func TestHistoryAndLocks(t *testing.T) {
	for i, mutate := range []func(*Tape){
		func(v *Tape) { v.Route = "other" }, func(v *Tape) { v.Tier3Locked = false }, func(v *Tape) { v.Calendar = "unknown" },
		func(v *Tape) { v.Bars["QQQ"][42].At = v.Bars["QQQ"][41].At },
		func(v *Tape) { v.Bars["GLD"][55].Open = money.Int(0) },
		func(v *Tape) { delete(v.Bars, "SPY") },
		func(v *Tape) { v.AsOf = v.AsOf.Add(time.Hour) },
		func(v *Tape) {
			for s, r := range v.Bars {
				v.Bars[s] = append(r[:3], r[4:]...)
			}
		},
	} {
		v := history(t, 125)
		now := v.AsOf
		mutate(&v)
		if _, err := Simulate(v, now); err == nil {
			t.Fatalf("accepted mutation %d", i)
		}
	}
	for n := 119; n <= 121; n++ {
		v := history(t, n)
		v.Bars["QQQ"][n-1].Close = money.Int(101)
		b, err := Simulate(v, v.AsOf)
		if n == 119 {
			if err == nil {
				t.Fatal("short history")
			}
			continue
		}
		if err != nil || len(b[0].Decisions) != n-120 || b[0].Equity != money.Int(225) {
			t.Fatal(n, err)
		}
		if n == 121 {
			d := b[0].Decisions[0]
			if d.Target != "QQQ" || d.Execution != nil || d.Held != "" {
				t.Fatal(d)
			}
		}
	}
}

func TestRotation(t *testing.T) {
	v := history(t, 132)
	v.Bars["SPY"][120].Close = money.Int(999)
	v.Bars["QQQ"][120].Close = money.Int(110)
	v.Bars["GLD"][120].Close = money.Int(110)
	v.Bars["GLD"][121].Open = money.Int(137)
	v.Bars["GLD"][121].Close = money.Int(1)
	v.Bars["GLD"][126].Open = money.Int(163)
	v.Bars["SMH"][125].Close = money.MustParse("100.00000000000000001")
	v.Bars["SMH"][131].Open = money.Int(80)
	books, err := Simulate(v, v.AsOf)
	if err != nil || len(books) != 6 {
		t.Fatal(err)
	}
	for i, b := range books {
		if b.Sleeve != money.Int(int64(225*(1+i/3))) || b.BPS != int64(5*(1+i%3)) || len(b.Decisions) != 3 {
			t.Fatal(b)
		}
		a, s, c := b.Decisions[0], b.Decisions[1], b.Decisions[2]
		if a.Held != "GLD" || a.Shares.Mul(money.Int(137)) != a.Bought || !a.Execution.Equal(v.Bars["GLD"][121].At) || s.Held != "SMH" || s.Sold != a.Shares.Mul(money.Int(163)) || s.Cash.Sign() <= 0 || c.Held != "" || c.Sold != s.Shares.Mul(money.Int(80)) || b.Equity != c.Cash {
			t.Fatal(b)
		}
		cash := b.Sleeve
		for _, d := range b.Decisions {
			gross := d.Sold.Add(d.Bought)
			if d.Fees != gross.Mul(money.Int(b.BPS)).Quo(money.Int(10000)) || cash.Add(d.Sold).Sub(d.Bought).Sub(d.Fees) != d.Cash || d.Cash.Sign() < 0 {
				t.Fatal(d)
			}
			cash = d.Cash
		}
	}
}

func TestEntryLimitsAndHold(t *testing.T) {
	if entryAllowed(money.MustParse("99.99"), money.Int(0)) || entryAllowed(money.Int(100), money.MustParse("75.01")) || !entryAllowed(money.Int(100), money.Int(75)) {
		t.Fatal("entry boundary")
	}
	v := history(t, 125)
	p := position{cash: money.Int(225)}
	cap, rate := p.cash, money.MustParse("0.001")
	p.fill(v, 121, cap, rate, &Decision{Target: "QQQ"})
	before := p
	p.fill(v, 121, cap, rate, &Decision{Target: "GLD"})
	p.fill(v, 122, cap, rate, &Decision{Target: "QQQ"})
	if p != before || p.held != "QQQ" {
		t.Fatal("intraday exit or resize")
	}
	v.Bars["QQQ"][122].Open = money.Int(5)
	p.fill(v, 122, cap, rate, &Decision{Target: "GLD"})
	if p.held != "" || p.cash.Sign() <= 0 || p.cash.Cmp(money.Int(25)) >= 0 {
		t.Fatal("dust blocked exit or funded entry")
	}
}

func TestLookbackAndCadence(t *testing.T) {
	v := history(t, 127)
	v.Bars["TLT"][0].Close = money.Int(80)
	v.Bars["QQQ"][1].Close = money.Int(20)
	v.Bars["QQQ"][121].Close = money.Int(2000)
	v.Bars["GLD"][5].Close = money.Int(50)
	v.Bars["XLE"][6].Close = money.Int(10)
	v.Bars["SPY"][126].Close = money.Int(150)
	books, err := Simulate(v, v.AsOf)
	if err != nil {
		t.Fatal(err)
	}
	b := books[0]
	if len(b.Decisions) != 2 || b.Decisions[0].Held != "TLT" || b.Decisions[1].Held != "GLD" || b.SPYEquity != money.MustParse("337.5") {
		t.Fatal(b)
	}
}
