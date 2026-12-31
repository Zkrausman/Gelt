//go:build legacy_batches

package barbell500

import (
	"os"
	"slices"
	"testing"
	"time"

	"gelt/internal/money"
)

func weeklyDates(t *testing.T, dates ...string) []int64 {
	t.Helper()
	var sessions []int64
	for _, date := range dates {
		at, err := time.Parse(time.DateOnly, date)
		if err != nil {
			t.Fatal(err)
		}
		sessions = append(sessions, at.Unix())
	}
	return sessions
}

func TestWeeklyCalendar(t *testing.T) {
	t.Parallel()
	// Monday holiday, closed Wednesday, Friday holiday, then an ISO
	// week spanning New Year with Wednesday closed.
	dates := weeklyDates(t, "2024-01-16", "2024-01-17", "2024-01-18", "2024-01-19",
		"2024-03-25", "2024-03-26", "2024-03-27", "2024-03-28",
		"2024-06-17", "2024-06-18", "2024-06-20", "2024-06-21",
		"2024-12-30", "2024-12-31", "2025-01-02", "2025-01-03")
	want := map[weeklyRule][]int{monWeekly: {0, 4, 8, 12}, wedWeekly: {1, 6, 10, 14}, friWeekly: {3, 7, 11, 15}}
	for _, r := range weeklyRules {
		for i := range dates {
			if r.scheduled(dates, i) != (r == dailyBaseline || slices.Contains(want[r], i)) {
				t.Fatal(r, i)
			}
		}
	}
}

func weeklyMarket(t *testing.T) overlayMarket {
	t.Helper()
	dates := weeklyDates(t, "2022-01-03", "2022-01-04", "2022-01-05", "2022-01-06", "2022-01-07", "2022-01-10", "2022-01-11")
	e := panel{rows: map[string][]bar{}}
	for _, s := range []string{"GLD", "TLT", "QQQ", "SPY"} {
		for range dates {
			e.rows[s] = append(e.rows[s], bar{money.Int(100), money.Int(100)})
		}
	}
	plan := defensePlan{variant: cappedCore, symbols: []string{"GLD", "TLT", "TLT", "TLT", "TLT", "TLT", "TLT"}}
	return overlayMarket{e: e, dates: dates, first: 0, policy: pathPolicy{defense: &plan, window: 20}}
}

func TestWeeklyActualSwitchAndFees(t *testing.T) {
	t.Parallel()
	m := weeklyMarket(t)
	for i := range m.dates {
		m.e.rows["TLT"][i].open = money.Int(100 + int64(i))
	}
	for r, entry := range map[weeklyRule]int{dailyBaseline: 1, monWeekly: 5, wedWeekly: 2, friWeekly: 4} {
		for tier := int64(1); tier <= 3; tier++ {
			a, err := r.replay(m, m.dates, tier)
			if err != nil {
				t.Fatal(err)
			}
			cost := money.Int(5 * tier).Quo(money.Int(10000))
			first := capUSD.Quo(one.Add(cost))
			second := first.Mul(one.Sub(cost)).Quo(one.Add(cost))
			sale := second.Mul(money.Int(106)).Quo(money.Int(100 + int64(entry)))
			fees := first.Mul(money.Int(2)).Add(second).Add(sale).Mul(cost)
			if a.rotations != 1 || a.lead[0].switches != 3 || a.lead[0].fees != fees ||
				a.audit.Final != money.Int(275).Add(sale.Mul(one.Sub(cost))) {
				t.Fatal(r, tier, a.audit.Final, a.lead[0].fees, fees)
			}
		}
	}
	if m.policy.defense.symbols[1] != "TLT" {
		t.Fatal("altered frozen plan")
	}
}

func TestWeeklyVetoAndCash(t *testing.T) {
	t.Parallel()
	etf, _ := signedFixture()
	first, _ := slices.BinarySearch(etf.Sessions, int64(bearStart))
	j := first + 1 // Tuesday
	etf.Bars["QQQ"][j-1][1] = "110"
	etf.Bars["SPY"][j][1] = "150" // current close must not rescue yesterday's tie
	e, err := parse(etf, false)
	if err != nil {
		t.Fatal(err)
	}
	plan := planDefense(e, etf.Sessions, cappedCore)
	if !plan.days[j].veto || plan.symbols[j] != "" {
		t.Fatal("missing SPY equality veto")
	}
	for _, r := range weeklyRules[1:] {
		if r.target(e, etf.Sessions, j, "GLD", plan.symbols[j]) != "" ||
			r.target(e, etf.Sessions, j, "GLD", "TLT") != "GLD" ||
			r.target(e, etf.Sessions, j, "", "TLT") != "TLT" {
			t.Fatal("flat, hold or cash entry", r)
		}
		for _, held := range []string{"QQQ", "SMH", "XLE"} {
			if r.target(e, etf.Sessions, j, held, "TLT") != "" {
				t.Fatal("unsafe incumbent", r, held)
			}
		}
		m := weeklyMarket(t)
		m.policy.defense.symbols[1] = ""
		m.e.rows["GLD"][2].open = one // unprotected hold would crash
		a, err := r.replay(m, m.dates, 1)
		if err != nil || a.audit.Halted || a.rotations != 0 || a.lead[0].switches != 4 {
			t.Fatal("cash exit deferred", r, err)
		}
	}
}

func TestWeeklyImmediateBreaker(t *testing.T) {
	t.Parallel()
	for _, r := range weeklyRules {
		m := weeklyMarket(t)
		// Tuesday's gross is exactly $150. A one-day delay would
		// double the exit proceeds and miss the $425 boundary.
		m.e.rows["GLD"][1].open = money.Int(150).Mul(money.MustParse("1.0005")).Mul(money.Int(100)).Quo(capUSD)
		m.e.rows["GLD"][2].open = money.Int(200)
		a, err := r.replay(m, m.dates, 1)
		if err != nil || !a.audit.Halted || a.audit.Final != money.MustParse("424.925") ||
			a.rotations != 0 || a.lead[0].sides != 2 || !slices.Equal(a.audit.Hard, []string{"2022-01-04"}) {
			t.Fatal("late hard exit", r, err, a)
		}
		m = weeklyMarket(t)
		m.policy.defense.symbols[1] = "GLD"
		m.e.rows["GLD"][1].open = money.Int(150)
		m.e.rows["GLD"][2].open = money.Int(100)
		a, err = r.replay(m, m.dates, 1)
		if err != nil || !a.audit.Halted || len(a.audit.Hard) != 0 || len(a.audit.Peak) != 1 || a.lead[0].sides != 2 {
			t.Fatal("peak latch", r, err)
		}
	}
}

func TestWeeklyFeePreemptionAndDust(t *testing.T) {
	t.Parallel()
	m := weeklyMarket(t)
	a := newOverlay(m, overlayAllocations[0], 1)
	a.lead[1].cash, a.lead[1].mark = money.MustParse("150.10"), money.MustParse("150.10")
	if err := weeklyOpen(a, m, 1, 1, -1); err != nil || !a.audit.Halted || a.lead[0].sides != 0 || a.audit.Final != money.MustParse("425.1") {
		t.Fatal(err, a.audit)
	}
	m.e.rows["GLD"][1].open = one
	if _, err := monWeekly.replay(m, m.dates, 1); err == nil {
		t.Fatal("sub-$10 exit accepted")
	}
}

func TestWeeklyAttributionAndParity(t *testing.T) {
	t.Parallel()
	m := weeklyMarket(t)
	m.e.rows["TLT"][5].open = money.Int(120)
	trades, err := batch39Trades(m)
	if err != nil || len(trades) != 4 || trades[0].Exit != "2022-01-04" || trades[3].Entry != "2022-01-10" || trades[3].Buy != "120" {
		t.Fatal(err, trades)
	}
	for k, rule := range switchRules[:2] {
		run, err := rule.replay(m, 2)
		if err != nil {
			t.Fatal(err)
		}
		var net, fees money.Decimal
		for _, trade := range trades[2*k : 2*k+2] {
			if trade.Rule != rule.ID {
				t.Fatal(trade)
			}
			net = net.Add(weeklyRatio(t, trade.Net))
			fees = fees.Add(weeklyRatio(t, trade.Fees))
		}
		if net != run.audit.Final.Sub(money.Int(500)) || fees != run.lead[0].fees {
			t.Fatal(net, fees)
		}
		if k == 0 {
			daily, err := dailyBaseline.replay(m, m.dates, 2)
			if err != nil || daily.minus(run).Net != "0" || daily.minus(run).DD != "0" || daily.minus(run).Fees != "0" {
				t.Fatal("baseline drift", err)
			}
		}
	}
}

func weeklyRatio(t *testing.T, s string) money.Decimal {
	t.Helper()
	var x money.Decimal
	if err := x.UnmarshalJSON([]byte(`"` + s + `"`)); err != nil {
		t.Fatal(err, s)
	}
	return x
}

func TestWeeklyCutoff(t *testing.T) {
	t.Parallel()
	for _, ts := range []int64{end, end + day} {
		m := weeklyMarket(t)
		m.dates[1] = ts
		if _, err := friWeekly.replay(m, m.dates, 1); err != errCutoff {
			t.Fatal("accepted cutoff", err)
		}
	}
	if _, err := WeeklyCadenceScreen("/tmp/bad", "x", "y"); err != errStage {
		t.Fatal(err)
	}
	dir := privateStage(t)
	var paths [3]string
	for i, name := range []string{"macro", "coinbase", "alpaca"} {
		paths[i] = dir + "/" + name + "-" + switchExports[i].full + ".json"
	}
	if err := os.WriteFile(paths[0], make([]byte, switchExports[0].size), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := WeeklyCadenceScreen(paths[0], paths[1], paths[2]); err != errCutoff {
		t.Fatal("unverified calendar", err)
	}
}

func TestWeeklyScreenParity(t *testing.T) {
	t.Parallel()
	etf, crypto := conjunctionFixture()
	j := slices.Index(etf.Sessions, int64(start+day))
	first, _ := slices.BinarySearch(etf.Sessions, int64(bearStart))
	for _, i := range []int{first, j} {
		etf.Bars["GLD"][i-1][1], etf.Bars["GLD"][i+1][0] = "110", "105"
	}
	got, err := weeklyScreen([3]Tape{etf, crypto, crypto}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if got.Schema != "gelt.batch41.weekly-cadence.v1" || !got.Synthetic || !got.Locked || !got.EnforceBreaker ||
		got.Holdout || got.Route != Route || got.Status != "NOT_QUALIFIED" || got.Width != 4 ||
		len(got.Rules) != 4 || len(got.Rows) != 36 || len(got.Attribution) != 2 {
		t.Fatal("incomplete or unsafe report")
	}
	for i, row := range got.Rows {
		want := []string{"daily_baseline", "mon_weekly", "wed_weekly", "fri_weekly"}[i%4]
		if string(row.ID) != want || row.ID != got.Rules[i%4] || row.Stress != int64(i/4%3+1) ||
			row.Venue != []string{"etf_only", "coinbase", "alpaca"}[i/12] || i >= 12 && row.Bars != 921 {
			t.Fatal(i, row)
		}
		if i%4 == 0 && (row.Metrics.Switches != 2 || row.Delta.Net != "0" || row.Delta.DD != "0" || row.Delta.Fees != "0" || row.Delta.Switches != 0) {
			t.Fatal("control mismatch", row)
		}
	}
}
