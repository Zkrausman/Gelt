package options

import (
	"math"
	"reflect"
	"slices"
	"testing"

	"gelt/internal/money"
)

func TestRollingTwoCycles(t *testing.T) {
	d := money.MustParse
	second := func(day, bid, ask string) Snapshot {
		return observed(t, day, 19, portfolioPair("SPY", "250228", bid, ask)...)
	}
	records := []Snapshot{
		callObservation(t, "2025-02-06", 19, "2", "2.224"), // 15 DTE
		callObservation(t, "2025-02-07", 19, "3.1", "3.2"), // 14 DTE, $200 proceeds
		second("2025-02-10", "1.5", "1.6"),                 // eligible but cooling down
		second("2025-02-11", "2", "2.2240000000000001"),
		second("2025-02-12", "1.1", "1.2"), // final session, zero credit
	}
	run := func(cooldown int) RollingPortfolioReplay {
		t.Helper()
		got, err := ReplayRollingPortfolio(records, map[string]money.Decimal{"SPY": d("101")}, []string{"SPY"},
			d("250"), d("0.65"), 14, cooldown)
		if err != nil || len(got.Marks) != len(records) || got.CooldownSessions != cooldown {
			t.Fatal(got, err)
		}
		return got
	}
	got := run(1)
	if got.Cycles["SPY"] != 2 || !got.Tier3Locked || got.Route != "ROUTE_SHADOW_ONLY" ||
		got.OptionsLiveUnlockUSD != "2500.00" || got.CloseDTE != 14 || got.RiskCap != d("250") {
		t.Fatal(got)
	}
	for i, want := range []struct {
		cash, basis, fees, realized, unrealized, equity string
		positions                                       int
	}{
		{"126.3", "122.4", "1.3", "-1.3", "-32.4", "216.3", 1},
		{"325", "0", "2.6", "75", "0", "325", 1},
		{"325", "0", "2.6", "75", "0", "325", 0},
		{"201.29999999999999", "122.40000000000001", "3.9", "73.7", "-32.40000000000001", "291.29999999999999", 1},
		{"199.99999999999999", "0", "5.2", "-50.00000000000001", "0", "199.99999999999999", 1},
	} {
		m := got.Marks[i]
		if m.Name != records[i].Name || m.At != records[i].At || len(m.Positions) != want.positions ||
			m.Cash != d(want.cash) || m.Basis != d(want.basis) || m.Fees != d(want.fees) ||
			m.Realized != d(want.realized) || m.Unrealized != d(want.unrealized) || m.Equity != d(want.equity) ||
			m.Cash.Add(m.Basis) != got.InitialCash.Add(m.Realized) ||
			m.Equity != m.Cash.Add(m.Basis).Add(m.Unrealized) {
			t.Fatalf("incorrect ledger at session %d: %+v", i, m)
		}
		if i == 0 || i == 3 {
			if m.ExitReserve != d("1.3") || m.OpenRisk != m.Basis.Add(d("2.6")) || m.Positions[0].Book.Remaining != 1 {
				t.Fatal(m)
			}
		} else if !m.ExitReserve.IsZero() || !m.OpenRisk.IsZero() || want.positions == 1 && m.Positions[0].Book.Remaining != 0 {
			t.Fatal(m)
		}
	}
	if got.Marks[3].Positions[0].Book.Long != "SPY250228C00100000" {
		t.Fatal("second cycle used the wrong contract")
	}
	// A longer cooldown leaves only the final session. Never open then.
	for _, cooldown := range []int{2, math.MaxInt} {
		long := run(cooldown)
		if long.Cycles["SPY"] != 1 || len(long.Marks[3].Positions) != 0 || len(long.Marks[4].Positions) != 0 ||
			long.Marks[4].Cash != d("325") || long.Marks[4].Fees != d("2.6") {
			t.Fatal(long)
		}
	}
}

func TestRollingLaterEntryAndCap(t *testing.T) {
	d := money.MustParse
	roots := []string{"SPY", "QQQ", "IBIT"}
	spots := map[string]money.Decimal{"SPY": d("101"), "QQQ": d("101"), "IBIT": d("101")}
	session := func(day, ibitAsk, spyBid, spyAsk string) Snapshot {
		return observed(t, day, 19, slices.Concat(
			portfolioPair("IBIT", "250228", "2", ibitAsk),
			portfolioPair("QQQ", "250228", "2", "2.224"),
			portfolioPair("SPY", "250221", spyBid, spyAsk),
		)...)
	}
	records := []Snapshot{
		session("2025-02-06", "3.4740000000000001", "2", "2.224"),
		session("2025-02-07", "2.224", "2.35", "2.4"),
		session("2025-02-10", "2.224", "2", "2.224"),
	}
	run := func(cash string, order []string) RollingPortfolioReplay {
		t.Helper()
		got, err := ReplayRollingPortfolio(records, spots, order, d(cash), d("0.65"), 14, 1)
		if err != nil || len(got.Marks) != 3 {
			t.Fatal(got, err)
		}
		return got
	}
	got := run("5000", roots)
	if !slices.Equal(roots, []string{"SPY", "QQQ", "IBIT"}) || !reflect.DeepEqual(got, run("5000", []string{"QQQ", "IBIT", "SPY"})) {
		t.Fatal("root order changed or affects the result")
	}
	first, next, final := got.Marks[0], got.Marks[1], got.Marks[2]
	if got.RiskCap != d("250") || len(first.Positions) != 2 || first.Positions[0].Root != "QQQ" ||
		first.Positions[1].Root != "SPY" || first.OpenRisk != d("250") || first.ExitReserve != d("2.6") ||
		first.Cash != d("4752.6") || first.Basis != d("244.8") {
		t.Fatal(first)
	}
	// SPY frees its $125 allocation on the same day that IBIT becomes
	// affordable. QQQ must remain in its original position throughout.
	if len(next.Positions) != 3 || next.Positions[0].Root != "IBIT" || next.Positions[0].Book.Remaining != 1 ||
		next.Positions[1].Book != first.Positions[0].Book || next.Positions[2].Book.Remaining != 0 ||
		next.OpenRisk != d("250") || next.ExitReserve != d("2.6") || next.Fees != d("5.2") ||
		next.Cash != d("4752.6") || final.Cash != d("4930") || final.Fees != d("7.8") ||
		!final.OpenRisk.IsZero() || !reflect.DeepEqual(got.Cycles, map[string]int{"IBIT": 1, "QQQ": 1, "SPY": 1}) {
		t.Fatal(got)
	}

	// A zero-credit exit returns no free cash.
	records[1] = session("2025-02-07", "2.224", "1.1", "1.2")
	loss := run("250", roots)
	m := loss.Marks[1]
	if m.Cash != d("1.3") || m.ExitReserve != m.Cash || m.OpenRisk != d("125") ||
		loss.Cycles["IBIT"] != 0 || loss.Marks[2].Cash != d("90") {
		t.Fatal(loss)
	}
	// The account now has more than $125 cash but is one cent short
	// after protecting the other open book's $1.30 closing reserve.
	records[1] = session("2025-02-07", "2.224", "2.3499", "2.4")
	short := run("250", roots)
	if short.Marks[1].Cash != d("126.29") || short.Marks[1].ExitReserve != d("1.3") ||
		short.Cycles["IBIT"] != 0 || short.Marks[1].OpenRisk != d("125") {
		t.Fatal(short)
	}
	// A profitable close still cannot raise the initial risk ceiling.
	records[0] = callObservation(t, "2025-02-06", 19, "2", "2.224")
	records[1] = session("2025-02-07", "2.224", "4", "4.2")
	small := run("249.9999999999999999", roots)
	if small.RiskCap != small.InitialCash || small.Marks[0].OpenRisk != d("125") || small.Marks[1].OpenRisk != d("125") ||
		small.Marks[1].Cash.Cmp(d("250")) <= 0 || small.Cycles["SPY"] != 1 || small.Cycles["IBIT"] != 1 || small.Cycles["QQQ"] != 0 {
		t.Fatal(small)
	}
	if full := run("250", roots); full.Marks[1].OpenRisk != d("250") || full.Cycles["QQQ"] != 1 {
		t.Fatal(full)
	}
}

func TestRollingInitiallyIdleAndBestAdjacentPair(t *testing.T) {
	d := money.MustParse
	day := func(date, ask string) Snapshot {
		return observed(t, date, 19, slices.Concat(
			portfolioPair("SPY", "250221", "2", "3.4740000000000001"),
			portfolioPair("SPY", "250228", "2", ask),
			[]chainQuote{
				{Symbol: "SPY250307P00095000", Bid: "1", Ask: "1.1"},
				{Symbol: "SPY250307P00100000", Bid: "2", Ask: ask},
			},
		)...)
	}
	records := []Snapshot{day("2025-02-06", "3.5"), day("2025-02-07", "2.224"), day("2025-02-10", "2.3")}
	run := func(want string) {
		t.Helper()
		got, err := ReplayRollingPortfolio(records, map[string]money.Decimal{"SPY": d("101")}, []string{"SPY"}, d("500"), d("0.65"), 2, 1)
		if err != nil || len(got.Marks) != 3 || len(got.Marks[0].Positions) != 0 || got.Marks[0].Cash != got.InitialCash ||
			len(got.Marks[1].Positions) != 1 || got.Marks[1].Positions[0].Book.Long != want || got.Cycles["SPY"] != 1 {
			t.Fatal(got, err)
		}
	}
	run("SPY250228C00100000") // tied premium, collector order
	records[1] = observed(t, "2025-02-07", 19, slices.Concat(
		// At 13 DTE this cheaper pair cannot enter.
		portfolioPair("SPY", "250220", "1.5", "1.6"),
		portfolioPair("SPY", "250221", "2", "2.224"),
		[]chainQuote{
			{Symbol: "SPY250221P00095000", Bid: "1", Ask: "1.1"},
			{Symbol: "SPY250221P00100000", Bid: "2", Ask: "2.224"},
			{Symbol: "SPY250307P00095000", Bid: "1", Ask: "1.1"},
			{Symbol: "SPY250307P00100000", Bid: "2", Ask: "2.2239999999999999"},
		},
	)...)
	run("SPY250307P00100000")
}

func TestRollingRejectsInvalidSeries(t *testing.T) {
	i := money.Int
	first := callObservation(t, "2025-02-06", 19, "2", "2.224")
	last := callObservation(t, "2025-02-07", 19, "2", "2.224")
	valid := []Snapshot{first, last}
	spots := map[string]money.Decimal{"SPY": i(101)}
	roots := []string{"SPY"}
	reject := func(records []Snapshot, prices map[string]money.Decimal, symbols []string, cash, fee money.Decimal, closeDTE, cooldown int) {
		t.Helper()
		got, err := ReplayRollingPortfolio(records, prices, symbols, cash, fee, closeDTE, cooldown)
		if err == nil || !reflect.DeepEqual(got, RollingPortfolioReplay{}) {
			t.Fatalf("accepted or partial receipt: %+v", got)
		}
	}
	reject(valid[:1], spots, roots, i(250), i(0), 2, 1)
	reject(make([]Snapshot, 257), spots, roots, i(250), i(0), 2, 1)
	reject(valid, nil, nil, i(250), i(0), 2, 1)
	reject(valid, map[string]money.Decimal{"SPY": i(101), "QQQ": i(101)}, []string{"SPY", "SPY"}, i(250), i(0), 2, 1)
	reject(valid, map[string]money.Decimal{"DIA": i(101)}, []string{"DIA"}, i(250), i(0), 2, 1)
	reject(valid, map[string]money.Decimal{"QQQ": i(101)}, roots, i(250), i(0), 2, 1)
	reject(valid, spots, roots, i(0), i(0), 2, 1)
	reject(valid, spots, roots, i(250), i(-1), 2, 1)
	reject(valid, spots, roots, i(250), i(63), 2, 1)
	reject(valid, spots, roots, i(250), i(0), 1, 1)
	reject(valid, spots, roots, i(250), i(0), 45, 1)
	reject(valid, spots, roots, i(250), i(0), 2, 0)
	stale := portfolioPair("SPY", "250221", "2", "2.224")
	stale[0].Timestamp = "2025-02-07T18:44:59.999999999Z"
	for _, bad := range []Snapshot{
		first,
		callObservation(t, "2025-02-10", 19, "2", "2.224"),
		callObservation(t, "2025-02-07", 19, "0", "2.224"),
		callObservation(t, "2025-02-07", 19, "-1", "2.224"),
		callObservation(t, "2025-02-07", 19, "3", "2.224"),
		callObservation(t, "2025-02-07", 19, "1", "1.5"), // negative net exit
		observed(t, "2025-02-07", 19, stale...),
		observed(t, "2025-02-07", 19, portfolioPair("SPY", "250228", "2", "2.224")...),
	} {
		reject([]Snapshot{first, bad}, spots, roots, i(250), i(0), 2, 1)
	}
	for _, missing := range []int{0, 1} {
		quotes := portfolioPair("SPY", "250221", "2", "2.224")
		quotes = append(quotes[missing:missing+1:missing+1], portfolioPair("SPY", "250228", "2", "2.224")...)
		reject([]Snapshot{first, observed(t, "2025-02-07", 19, quotes...)}, spots, roots, i(250), i(0), 2, 1)
	}
}
