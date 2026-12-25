package options

import (
	"encoding/json"
	"fmt"
	"slices"
	"testing"
	"time"

	"gelt/internal/money"
)

const (
	callShort = "SPY250221C00100000"
	callWing  = "SPY250221C00101000"
	putShort  = "SPY250221P00100000"
	putWing   = "SPY250221P00099000"
)

func creditTerms(t *testing.T, symbols ...string) ContractTerms {
	t.Helper()
	rows := map[string]json.RawMessage{}
	for _, symbol := range symbols {
		rows[symbol] = json.RawMessage(standardRow)
	}
	return testTerms(t, rows)
}

func creditDay(t *testing.T, day, short, long, sb, sa, lb, la string) Snapshot {
	t.Helper()
	first := chainQuote{Symbol: short, Bid: sb, Ask: sa}
	second := chainQuote{Symbol: long, Bid: lb, Ask: la}
	if short > long {
		first, second = second, first
	}
	return observed(t, day, 19, first, second)
}

func TestCreditVerticalNaturalForced(t *testing.T) {
	d := money.MustParse
	for _, pair := range [][2]string{{callShort, callWing}, {putShort, putWing}} {
		short, long := pair[0], pair[1]
		terms := creditTerms(t, short, long)
		records := []Snapshot{
			creditDay(t, "2025-02-04", short, long, "1", "1.05", "0.6", "0.7"),
			creditDay(t, "2025-02-05", short, long, "0.75", "0.8000000000000001", "0.6", "0.7"),
			creditDay(t, "2025-02-06", short, long, "0.65", "0.7", "0.6", "0.62"),
			// Original legs absent after forced close. No further trades.
			callObservation(t, "2025-02-07", 19, "3", "3.1"),
		}
		r, err := terms.ReplayCreditSnapshots(records, "SPY", d("100"), d("250"), d("0.65"), 15)
		if err != nil || r.CloseDTE != 15 || len(r.Marks) != len(records) || r.Kind != "credit" ||
			!r.Tier3Locked || r.Route != "ROUTE_SHADOW_ONLY" || r.OptionsLiveUnlockUSD != "2500.00" || r.Status != "NOT_QUALIFIED" {
			t.Fatal(r, err)
		}
		for i, mark := range r.Marks {
			b := mark.Book
			if mark.Name != records[i].Name || mark.At != records[i].At || b.Short != short || b.Long != long ||
				b.Width != d("100") || b.NetCredit != d("30") || b.Cash.Add(b.Basis) != r.InitialCash.Add(b.Realized) ||
				b.Equity != r.InitialCash.Add(b.Realized).Add(b.Unrealized) {
				t.Fatal(mark)
			}
			if i < 2 && (b.Remaining != 1 || b.GrossWidthCollateral != d("102.6") || b.NetRisk != d("72.6") ||
				b.Basis != d("-30") || b.FreeCash != d("147.4") || b.Cash != d("278.7") ||
				b.Fees != d("1.3") || b.Realized != d("-1.3")) {
				t.Fatal(mark)
			}
		}
		a, m, z := r.Marks[0].Book, r.Marks[1].Book, r.Marks[2].Book
		if a.NaturalClose != d("45") || a.Unrealized != d("-15") || a.Equity != d("233.7") ||
			m.NaturalClose != d("20.00000000000001") || m.Unrealized != d("9.99999999999999") ||
			z.NaturalClose != d("10") || z.Remaining != 0 || z.Fees != d("2.6") || z.Realized != d("17.4") ||
			!z.GrossWidthCollateral.IsZero() || !z.NetRisk.IsZero() || !z.Basis.IsZero() || !z.Unrealized.IsZero() ||
			z.Cash != d("267.4") || z.FreeCash != z.Cash || z.Equity != z.Cash || z != r.Marks[3].Book {
			t.Fatal(r)
		}
	}
}

func TestCreditVerticalGrossFundingAndFinal(t *testing.T) {
	d := money.MustParse
	for _, tc := range []struct {
		wing, cash, fee string
		ok              bool
	}{
		{callWing, "102.6", "0.65", true},
		{callWing, "102.59999999999999", "0.65", false},
		{callWing, "102.6", "0.6500000000000001", false},
		{"SPY250221C00102474", "5000", "0.65", true},  // $247.40 + fees
		{"SPY250221C00102475", "5000", "0.65", false}, // net risk $220.10
		{"SPY250221C00102500", "250", "0", true},
		{callWing, "250", "-0.01", false},
	} {
		records := []Snapshot{
			creditDay(t, "2025-02-06", callShort, tc.wing, "1", "1.05", "0.6", "0.7"),
			creditDay(t, "2025-02-07", callShort, tc.wing, "0.65", "0.7", "0.6", "0.62"),
		}
		r, err := creditTerms(t, callShort, tc.wing).ReplayCreditSnapshots(records, "SPY", d("100"), d(tc.cash), d(tc.fee), 2)
		if (err == nil) != tc.ok {
			t.Fatal(tc, r, err)
		}
		if tc.ok && (len(r.Marks) != 2 || r.Marks[0].Book.GrossWidthCollateral != r.RiskCap ||
			r.Marks[0].Book.FreeCash != r.InitialCash.Sub(r.RiskCap) || r.Marks[1].Book.Remaining != 0 ||
			r.Marks[1].Book.Cash != r.InitialCash.Add(d("20")).Sub(d(tc.fee).Mul(d("4")))) {
			t.Fatal(tc, r)
		}
	}
}

func TestCreditVerticalEntryRefusals(t *testing.T) {
	d := money.MustParse
	run := func(terms ContractTerms, entry Snapshot, closeDTE int) error {
		next := entry.At.AddDate(0, 0, 1).Format(time.DateOnly)
		exit := creditDay(t, next, callShort, callWing, "0.65", "0.7", "0.6", "0.62")
		r, err := terms.ReplayCreditSnapshots([]Snapshot{entry, exit}, "SPY", d("100"), d("250"), d("0.65"), closeDTE)
		if err != nil && len(r.Marks) > 0 {
			t.Fatal("invalid entry opened a position", r)
		}
		return err
	}
	terms := creditTerms(t, callShort, callWing)
	entry := func(day, bid string) Snapshot {
		return creditDay(t, day, callShort, callWing, bid, "1.1", "0.6", "0.7")
	}
	for _, tc := range []struct {
		date, bid string
		closeDTE  int
		ok        bool
	}{
		{"2025-02-07", "1", 2, true}, {"2025-02-08", "1", 2, false},
		{"2025-01-07", "1", 44, true}, {"2025-01-06", "1", 2, false},
		{"2025-02-06", "1", 1, false}, {"2025-02-06", "1", 15, false},
		{"2025-01-07", "1", 45, false}, {"2025-02-06", "0.7", 2, false},
		{"2025-02-06", "0.69", 2, false}, {"2025-02-06", "0", 2, false},
		{"2025-02-06", "1.11", 2, false},
	} {
		if (run(terms, entry(tc.date, tc.bid), tc.closeDTE) == nil) != tc.ok {
			t.Fatal(tc)
		}
	}
	for _, bad := range []string{callShort, callWing} {
		rows := map[string]json.RawMessage{callShort: json.RawMessage(standardRow), callWing: json.RawMessage(standardRow)}
		rows[bad] = json.RawMessage(`{"multiplier":"10","deliverable_shares":"10","adjusted":false}`)
		if run(testTerms(t, rows), entry("2025-02-06", "1"), 2) == nil {
			t.Fatal("accepted mini", bad)
		}
		delete(rows, bad)
		if run(testTerms(t, rows), entry("2025-02-06", "1"), 2) == nil {
			t.Fatal("missing terms", bad)
		}
	}
	for _, other := range []string{"QQQ250221C00101000", "SPY250228C00101000", "SPY250221P00101000"} {
		s := creditDay(t, "2025-02-06", callShort, other, "1", "1.1", "0.6", "0.7")
		if run(creditTerms(t, callShort, other), s, 2) == nil {
			t.Fatal("mismatched legs", other)
		}
	}
	middle := observed(t, "2025-02-06", 19,
		chainQuote{callShort, "1", "1.1", ""}, chainQuote{"SPY250221C00100500", "0.8", "0.9", ""},
		chainQuote{callWing, "0.6", "0.7", ""})
	if run(terms, middle, 2) == nil {
		t.Fatal("bridged unattested strike")
	}
}

func TestCreditVerticalUnresolved(t *testing.T) {
	d := money.MustParse
	terms := creditTerms(t, callShort, callWing, "SPY250221C00102000")
	pair := func(day string) Snapshot {
		return creditDay(t, day, callShort, callWing, "1", "1.05", "0.6", "0.7")
	}
	base := []Snapshot{pair("2025-02-04"), pair("2025-02-05"), pair("2025-02-06")}
	run := func(records []Snapshot) (CreditReplay, error) {
		return terms.ReplayCreditSnapshots(records, "SPY", d("100"), d("102.6"), d("0.65"), 2)
	}
	control, err := run(base)
	if err != nil || len(control.Marks) != 3 || control.Marks[2].Book.Remaining != 0 {
		t.Fatal(control, err)
	}
	refuse := func(records []Snapshot, i int) {
		t.Helper()
		r, err := run(records)
		if err == nil || !slices.Equal(r.Marks, control.Marks[:i]) || r.Marks[i-1].Book.Remaining != 1 ||
			r.Marks[i-1].Book.GrossWidthCollateral != d("102.6") || !r.Marks[i-1].Book.FreeCash.IsZero() {
			t.Fatal("lost held book or inferred a fill", r, err)
		}
	}
	refuse([]Snapshot{base[0], base[2]}, 1)
	refuse([]Snapshot{base[0], base[0]}, 1)
	for _, i := range []int{1, 2} {
		day := base[i].At.Format(time.DateOnly)
		for _, replacement := range []Snapshot{
			creditDay(t, day, callShort, "SPY250221C00102000", "1", "1.05", "0.6", "0.7"),
			creditDay(t, day, callWing, "SPY250221C00102000", "1", "1.05", "0.6", "0.7"),
			creditDay(t, day, callShort, callWing, "1", "0.95", "0.6", "0.7"),
			creditDay(t, day, callShort, callWing, "1", "1.05", "0", "0.7"),
			creditDay(t, day, callShort, callWing, "1", "1.05", "0.6", "0"),
			observed(t, day, 19, chainQuote{callShort, "1", "1.05", day + "T18:44:59Z"}, chainQuote{callWing, "0.6", "0.7", ""}),
		} {
			bad := slices.Clone(base)
			bad[i] = replacement
			refuse(bad, i)
		}
	}
	wide := func(day string) Snapshot {
		return creditDay(t, day, callShort, callWing, "1.55", "1.70", "0.60", "0.70")
	}
	refuse([]Snapshot{base[0], base[1], wide("2025-02-06")}, 2)
	marked, err := run([]Snapshot{base[0], wide("2025-02-05"), base[2]})
	if err != nil || marked.Marks[1].Book.NaturalClose != d("110") || marked.Marks[1].Book.Unrealized != d("-80") {
		t.Fatal("clamped natural mark", marked, err)
	}
}

func TestCreditVerticalTwoDTE(t *testing.T) {
	var tape []Snapshot
	for day := 7; day <= 20; day++ {
		tape = append(tape, creditDay(t, fmt.Sprintf("2025-02-%02d", day), putShort, putWing, "1", "1.05", "0.6", "0.7"))
	}
	terms := creditTerms(t, putShort, putWing)
	r, err := terms.ReplayCreditSnapshots(tape, "SPY", money.Int(100), money.Int(250), money.MustParse("0.65"), 2)
	if err != nil || len(r.Marks) != len(tape) || r.Marks[11].Book.Remaining != 1 ||
		r.Marks[12].Book.Remaining != 0 || r.Marks[13].Book != r.Marks[12].Book {
		t.Fatal(r, err)
	}
}
