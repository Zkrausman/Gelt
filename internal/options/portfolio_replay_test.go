package options

import (
	"fmt"
	"reflect"
	"slices"
	"testing"

	"gelt/internal/money"
)

func portfolioPair(root, expiry, bid, ask string) []chainQuote {
	return []chainQuote{
		{Symbol: root + expiry + "C00100000", Bid: bid, Ask: ask},
		{Symbol: root + expiry + "C00105000", Bid: "1", Ask: "1.1"},
	}
}

func TestPortfolioSortedFunding(t *testing.T) {
	d := money.MustParse
	var quotes []chainQuote
	spots := map[string]money.Decimal{}
	for _, root := range []string{"IBIT", "QQQ", "SPY"} {
		quotes = append(quotes, portfolioPair(root, "250221", "2", "2.224")...)
		spots[root] = money.Int(101)
	}
	records := []Snapshot{observed(t, "2025-02-06", 19, slices.Clone(quotes)...), observed(t, "2025-02-07", 19, quotes...)}
	roots := []string{"SPY", "IBIT", "QQQ"}
	for _, tc := range []struct {
		cash, cap, committed string
		skipped              []string
	}{
		{"5000", "250", "250", []string{"SPY"}},
		{"250", "250", "250", []string{"SPY"}},
		{"249.9999999999999999", "249.9999999999999999", "125", []string{"QQQ", "SPY"}},
		{"125", "125", "125", []string{"QQQ", "SPY"}},
	} {
		t.Run(tc.cash, func(t *testing.T) {
			got, err := ReplayPortfolio(records, spots, roots, d(tc.cash), d("0.65"), 2)
			if err != nil || got.InitialCash != d(tc.cash) || got.RiskCap != d(tc.cap) ||
				got.Committed != d(tc.committed) || !slices.Equal(got.SkippedRoots, tc.skipped) || len(got.Marks) != 2 {
				t.Fatal(got, err)
			}
			if !slices.Equal(roots, []string{"SPY", "IBIT", "QQQ"}) {
				t.Fatal("modified caller roots")
			}
			again, err := ReplayPortfolio(records, spots, []string{"QQQ", "SPY", "IBIT"}, d(tc.cash), d("0.65"), 2)
			if err != nil || !reflect.DeepEqual(again, got) {
				t.Fatal("root order changed allocations", again, err)
			}
			open, closed := got.Marks[0], got.Marks[1]
			n := money.Int(int64(3 - len(tc.skipped)))
			if len(open.Positions) != 3-len(tc.skipped) || open.OpenRisk != got.Committed ||
				open.ExitReserve != n.Mul(d("1.30")) || open.Fees != open.ExitReserve ||
				open.Cash != got.InitialCash.Sub(n.Mul(d("123.7"))) || closed.Fees != n.Mul(d("2.60")) ||
				closed.Realized != n.Mul(d("-35")) || closed.Cash != got.InitialCash.Add(closed.Realized) ||
				closed.Equity != closed.Cash || !closed.ExitReserve.IsZero() || !closed.OpenRisk.IsZero() {
				t.Fatal(got)
			}
			for i, p := range open.Positions {
				if p.Root != []string{"IBIT", "QQQ"}[i] || p.Allocated != money.Int(125) ||
					p.Book.Cash != d("1.30") || p.Book.Debit != d("122.40") || p.Book.Remaining != 1 {
					t.Fatal(p)
				}
			}
		})
	}
}

func TestPortfolioIndependentClosures(t *testing.T) {
	d := money.MustParse
	var records []Snapshot
	for _, day := range []int{6, 7, 10, 11, 12, 13, 14, 18, 19, 20} {
		// IBIT opens at 14 DTE. Its final observed credit is zero.
		// QQQ cannot fit the remainder. SPY opens at 15 DTE and closes later.
		var quotes []chainQuote
		if day <= 18 {
			bid := "2"
			if day == 18 {
				bid = "1.1"
			}
			quotes = append(quotes, portfolioPair("IBIT", "250220", bid, "2.224")...)
		}
		quotes = append(quotes, portfolioPair("QQQ", "250221", "2", "2.2240000000000001")...)
		bid, ask := "2", "2.224"
		if day == 19 {
			bid, ask = "4", "4.2"
		}
		quotes = append(quotes, portfolioPair("SPY", "250221", bid, ask)...)
		records = append(records, observed(t, fmt.Sprintf("2025-02-%02d", day), 19, quotes...))
	}
	spots := map[string]money.Decimal{"SPY": money.Int(101), "IBIT": money.Int(100), "QQQ": money.Int(102)}
	got, err := ReplayPortfolio(records, spots, []string{"SPY", "IBIT", "QQQ"}, money.Int(250), d("0.65"), 2)
	if err != nil || len(got.Marks) != len(records) || !slices.Equal(got.SkippedRoots, []string{"QQQ"}) {
		t.Fatal(got, err)
	}
	refs := make(map[string]SnapshotReplay)
	for _, root := range []string{"IBIT", "SPY"} {
		ref, err := ReplaySnapshots(records, root, spots[root], money.Int(125), d("0.65"), 2)
		if err != nil {
			t.Fatal(err)
		}
		refs[root] = ref
	}
	for i, m := range got.Marks {
		if m.Name != records[i].Name || m.At != records[i].At || len(m.Positions) != 2 ||
			m.Cash.Add(m.Basis) != money.Int(250).Add(m.Realized) ||
			m.Equity != money.Int(250).Add(m.Realized).Add(m.Unrealized) {
			t.Fatal(m)
		}
		for j, root := range []string{"IBIT", "SPY"} {
			p := m.Positions[j]
			if p.Root != root || p.Book != refs[root].Marks[i].Book {
				t.Fatal(m)
			}
		}
	}
	partial, flat, after := got.Marks[7], got.Marks[8], got.Marks[9]
	if partial.Cash != d("1.30") || partial.OpenRisk != money.Int(125) || partial.ExitReserve != d("1.30") ||
		partial.Positions[0].Book.Realized != money.Int(-125) || partial.Positions[1].Book.Remaining != 1 ||
		flat.Cash != money.Int(290) || flat.Realized != money.Int(40) || flat.Fees != d("5.20") ||
		!flat.OpenRisk.IsZero() || !flat.ExitReserve.IsZero() || !reflect.DeepEqual(flat.Positions, after.Positions) {
		t.Fatal(partial, flat, after)
	}
}

func TestPortfolioRejectsInvalidRequests(t *testing.T) {
	i := money.Int
	valid := []Snapshot{callObservation(t, "2025-02-06", 19, "2", "2.224"), callObservation(t, "2025-02-07", 19, "2", "2.224")}
	spots := map[string]money.Decimal{"SPY": i(101)}
	roots := []string{"SPY"}
	reject := func(records []Snapshot, prices map[string]money.Decimal, symbols []string, cash, fee money.Decimal, closeDTE int) {
		t.Helper()
		got, err := ReplayPortfolio(records, prices, symbols, cash, fee, closeDTE)
		if err == nil || !reflect.DeepEqual(got, PortfolioReplay{}) {
			t.Fatalf("accepted or partial: %+v", got)
		}
	}
	reject(valid[:1], spots, roots, i(250), i(0), 2)
	reject(make([]Snapshot, 257), spots, roots, i(250), i(0), 2)
	reject(valid, nil, nil, i(250), i(0), 2)
	reject(valid, map[string]money.Decimal{"SPY": i(101), "QQQ": i(101)}, []string{"SPY", "SPY"}, i(250), i(0), 2)
	reject(valid, map[string]money.Decimal{"DIA": i(101), "SPY": i(101)}, []string{"DIA", "SPY"}, i(250), i(0), 2)
	reject(valid, map[string]money.Decimal{"QQQ": i(101)}, roots, i(250), i(0), 2)
	reject(valid, map[string]money.Decimal{"SPY": i(0)}, roots, i(250), i(0), 2)
	reject(valid, spots, roots, i(0), i(0), 2)
	reject(valid, spots, roots, i(250), i(-1), 2)
	reject(valid, spots, roots, i(250), i(63), 2)
	reject(valid, spots, roots, money.MustParse("124.9999999999999999"), money.MustParse("0.65"), 2)
	for _, closeDTE := range []int{1, 15, 45} {
		reject(valid, spots, roots, i(250), i(0), closeDTE)
	}
	for _, expiry := range []string{"250219", "250324"} {
		q := portfolioPair("SPY", expiry, "2", "2.224")
		reject([]Snapshot{observed(t, "2025-02-06", 19, q...), observed(t, "2025-02-07", 19, q...)}, spots, roots, i(250), i(0), 2)
	}
}
