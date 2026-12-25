package options

import (
	"encoding/json"
	"fmt"
	"reflect"
	"slices"
	"testing"
	"time"

	"gelt/internal/money"
)

const (
	nextShort = "SPY250228P00100000"
	nextLong  = "SPY250228P00099000"
)

func rollSPY(terms ContractTerms, tape []Snapshot, cash string, closeDTE, cooldown int) (RollingCreditPortfolioReplay, error) {
	return terms.ReplayRollingCreditPortfolio(tape, map[string]money.Decimal{"SPY": money.Int(100)}, []string{"SPY"},
		money.MustParse(cash), money.MustParse("0.65"), closeDTE, cooldown)
}

func TestRollingCreditCycles(t *testing.T) {
	d := money.MustParse
	terms := creditTerms(t, callShort, callWing, nextShort, nextLong)
	tape := []Snapshot{
		creditDay(t, "2025-02-05", callShort, callWing, "1", "1.05", "0.6", "0.7"),
		creditDay(t, "2025-02-06", callShort, callWing, "0.75", "0.8000000000000001", "0.6", "0.7"),
		creditDay(t, "2025-02-07", callShort, callWing, "0.65", "0.70", "0.6", "0.7"),
		creditDay(t, "2025-02-08", nextShort, nextLong, "1.4", "1.45", "0.6", "0.7"),
		creditDay(t, "2025-02-09", nextShort, nextLong, "1", "1.05", "0.6", "0.7"),
		creditDay(t, "2025-02-10", nextShort, nextLong, "1.1", "1.2000000000000001", "0.6", "0.7"),
	}
	r, err := rollSPY(terms, tape, "102.60", 14, 1)
	if err != nil || len(r.Marks) != len(tape) || r.Cycles["SPY"] != 2 || r.RiskCap != d("102.6") ||
		r.Kind != "credit" || r.Status != "NOT_QUALIFIED" || r.Route != "ROUTE_SHADOW_ONLY" || !r.Tier3Locked ||
		r.OptionsLiveUnlockUSD != "2500.00" || r.CloseDTE != 14 || r.CooldownSessions != 1 {
		t.Fatal(r, err)
	}
	for i, want := range []struct {
		free, cash, fees, realized, unrealized, equity string
		short                                          string
		open                                           bool
	}{
		{"0", "131.3", "1.3", "-1.3", "-15", "86.3", callShort, true},
		{"0", "131.3", "1.3", "-1.3", "9.99999999999999", "111.29999999999999", callShort, true},
		{"120", "120", "2.6", "17.4", "0", "120", callShort, false},
		{"120", "120", "2.6", "17.4", "0", "120", "", false},
		{"17.4", "148.7", "3.9", "16.1", "-15", "103.7", nextShort, true},
		{"87.39999999999999", "87.39999999999999", "5.2", "-15.20000000000001", "0", "87.39999999999999", nextShort, false},
	} {
		m := r.Marks[i]
		if m.Name != tape[i].Name || m.At != tape[i].At || m.FreeCash != d(want.free) || m.Cash != d(want.cash) ||
			m.Fees != d(want.fees) || m.Realized != d(want.realized) || m.Unrealized != d(want.unrealized) || m.Equity != d(want.equity) ||
			m.Cash.Add(m.Basis) != r.InitialCash.Add(m.Realized) || m.Equity != r.InitialCash.Add(m.Realized).Add(m.Unrealized) {
			t.Fatal(i, m)
		}
		if want.open {
			if m.GrossWidthCollateral != d("102.6") || m.NetRisk != d("72.6") || m.Basis != d("-30") {
				t.Fatal(i, m)
			}
		} else if !m.GrossWidthCollateral.IsZero() || !m.NetRisk.IsZero() || !m.Basis.IsZero() || m.FreeCash != m.Cash {
			t.Fatal(i, m)
		}
		if want.short == "" {
			if len(m.Positions) != 0 {
				t.Fatal("early re-entry", m)
			}
		} else if len(m.Positions) != 1 || m.Positions[0].Book.Short != want.short ||
			(m.Positions[0].Book.Remaining == 1) != want.open || m.Positions[0].Allocated != d("102.6") {
			t.Fatal(i, m)
		}
	}
	// The first eligible day after two intervening dates is the final
	// observation. No same-session round trip is allowed.
	longer, err := rollSPY(terms, tape, "102.60", 14, 2)
	if err != nil || longer.Cycles["SPY"] != 1 || len(longer.Marks[5].Positions) != 0 || longer.Marks[5].Cash != d("120") {
		t.Fatal(longer, err)
	}
	for _, missing := range []string{nextShort, nextLong} {
		partial, err := rollSPY(creditTerms(t, callShort, callWing, missing), tape, "102.6", 14, 1)
		if err == nil || partial.Cycles["SPY"] != 1 || !reflect.DeepEqual(partial.Marks, r.Marks[:4]) {
			t.Fatal("unverified re-entry", partial, err)
		}
	}
}

func TestRollingCreditTwoDTEAndLoss(t *testing.T) {
	var tape []Snapshot
	for day := 7; day <= 19; day++ {
		tape = append(tape, creditDay(t, fmt.Sprintf("2025-02-%02d", day), callShort, callWing, "1", "1.05", "0.6", "0.7"))
	}
	for day := 20; day <= 22; day++ {
		tape = append(tape, creditDay(t, fmt.Sprintf("2025-02-%02d", day), "SPY250321P00100000", "SPY250321P00099000", "1", "1.05", "0.6", "0.7"))
	}
	terms := creditTerms(t, callShort, callWing, "SPY250321P00100000", "SPY250321P00099000")
	for _, tc := range []struct {
		cash   string
		cycles int
	}{
		{"120.2", 2}, {"120.19999999999999", 1},
	} {
		r, err := rollSPY(terms, tape, tc.cash, 2, 1)
		if err != nil || len(r.Marks) != 16 || r.Cycles["SPY"] != tc.cycles || r.Marks[11].GrossWidthCollateral.IsZero() ||
			!r.Marks[12].GrossWidthCollateral.IsZero() || r.Marks[12].Realized != money.MustParse("-17.6") ||
			r.Marks[14].FreeCash.Sign() < 0 || (len(r.Marks[14].Positions) == 1) != (tc.cycles == 2) {
			t.Fatal(tc, r, err)
		}
	}
}

func TestRollingCreditSharedCollateral(t *testing.T) {
	d := money.MustParse
	const ibit = "IBIT250228C"
	const qqq = "QQQ250228C"
	const spy = "SPY250221C"
	pair := func(prefix, wing string) []chainQuote {
		return []chainQuote{{prefix + "00100000", "1", "1.05", ""}, {prefix + wing, "0.6", "0.7", ""}}
	}
	// SPY holds $102.60. QQQ uses the exact remaining $147.40.
	// IBIT appears on the close date and takes SPY's released budget.
	var tape []Snapshot
	for i := range 3 {
		var quotes []chainQuote
		if i > 0 {
			quotes = append(quotes, pair(ibit, "00101000")...)
		}
		quotes = append(quotes, pair(qqq, "00101448")...)
		if i < 2 {
			quotes = append(quotes, pair(spy, "00101000")...)
		}
		tape = append(tape, observed(t, fmt.Sprintf("2025-02-%02d", 6+i), 19, quotes...))
	}
	terms := creditTerms(t, ibit+"00100000", ibit+"00101000", qqq+"00100000", qqq+"00101448", callShort, callWing)
	roots := []string{"SPY", "QQQ", "IBIT"}
	spots := map[string]money.Decimal{"SPY": d("100"), "QQQ": d("101"), "IBIT": d("99")}
	run := func(cash string, order []string) RollingCreditPortfolioReplay {
		t.Helper()
		r, err := terms.ReplayRollingCreditPortfolio(tape, spots, order, d(cash), d("0.65"), 14, 1)
		if err != nil || len(r.Marks) != 3 {
			t.Fatal(r, err)
		}
		return r
	}
	r := run("5000", roots)
	if !slices.Equal(roots, []string{"SPY", "QQQ", "IBIT"}) || !reflect.DeepEqual(r, run("5000", []string{"IBIT", "SPY", "QQQ"})) {
		t.Fatal("root order affected allocation")
	}
	a, b, z := r.Marks[0], r.Marks[1], r.Marks[2]
	if r.RiskCap != d("250") || a.GrossWidthCollateral != d("250") || a.NetRisk != d("190") || a.FreeCash != d("4750") ||
		len(a.Positions) != 2 || a.Positions[0].Root != "QQQ" || a.Positions[1].Root != "SPY" ||
		b.GrossWidthCollateral != d("250") || b.FreeCash != d("4732.4") || b.Fees != d("5.2") || b.Realized != d("-20.2") ||
		len(b.Positions) != 3 || b.Positions[0].Root != "IBIT" || b.Positions[2].Book.Remaining != 0 ||
		z.Fees != d("7.8") || z.Cash != d("4947.2") || z.FreeCash != z.Cash || !z.GrossWidthCollateral.IsZero() ||
		r.Cycles["SPY"] != 1 || r.Cycles["QQQ"] != 1 || r.Cycles["IBIT"] != 1 {
		t.Fatal(r)
	}
	// With exactly $250, the realized loss prevents redeployment even
	// though the open QQQ premium inflates cash beyond the required amount.
	tight := run("250", roots)
	if tight.Cycles["IBIT"] != 0 || tight.Marks[1].FreeCash != d("85") || tight.Marks[1].GrossWidthCollateral != d("147.4") ||
		tight.Marks[2].Cash != d("214.8") {
		t.Fatal(tight)
	}
	// All three quoted from entry. Aggregate net risk fits, gross does not.
	quotes := append(pair(ibit, "00101000"), pair(qqq, "00101448")...)
	quotes = append(quotes, chainQuote{callShort, "1.2", "1.25", ""}, chainQuote{callWing, "0.6", "0.7", ""})
	all, err := terms.ReplayRollingCreditPortfolio([]Snapshot{observed(t, "2025-02-07", 19, quotes...), tape[2]}, spots, roots, d("5000"), d("0.65"), 2, 1)
	if err != nil || len(all.Marks) != 2 || all.Cycles["IBIT"] != 1 || all.Cycles["QQQ"] != 1 || all.Cycles["SPY"] != 0 ||
		all.Marks[0].GrossWidthCollateral != d("250") || all.Marks[0].FreeCash != d("4750") {
		t.Fatal(all, err)
	}
}

func TestRollingCreditUnresolved(t *testing.T) {
	const other = "SPY250221C00102000"
	const q1, q2 = "QQQ250221C00100000", "QQQ250221C00101000"
	terms := creditTerms(t, q1, q2, callShort, callWing, other)
	day := func(date string, short, long, bid, ask, wingBid string) Snapshot {
		return observed(t, date, 19, chainQuote{q1, "1", "1.05", ""}, chainQuote{q2, "0.6", "0.7", ""},
			chainQuote{short, bid, ask, ""}, chainQuote{long, wingBid, "0.7", ""})
	}
	base := []Snapshot{
		day("2025-02-05", callShort, callWing, "1", "1.05", "0.6"),
		day("2025-02-06", callShort, callWing, "1.55", "1.70", "0.6"),
		day("2025-02-07", callShort, callWing, "0.65", "0.70", "0.6"),
	}
	run := func(records []Snapshot) (RollingCreditPortfolioReplay, error) {
		return terms.ReplayRollingCreditPortfolio(records, map[string]money.Decimal{"QQQ": money.Int(100), "SPY": money.Int(100)},
			[]string{"SPY", "QQQ"}, money.MustParse("205.2"), money.MustParse("0.65"), 14, 1)
	}
	control, err := run(base)
	if err != nil || len(control.Marks) != 3 || control.Marks[1].Positions[1].Book.NaturalClose != money.Int(110) ||
		control.Marks[1].Positions[1].Book.Unrealized != money.Int(-80) || control.Cycles["SPY"] != 1 || control.Cycles["QQQ"] != 1 {
		t.Fatal(control, err)
	}
	refuse := func(tape []Snapshot, count int) {
		t.Helper()
		r, err := run(tape)
		if err == nil || !reflect.DeepEqual(r.Marks, control.Marks[:count]) || r.Cycles["SPY"] != 0 || r.Cycles["QQQ"] != 0 ||
			r.Marks[count-1].GrossWidthCollateral != money.MustParse("205.2") || !r.Marks[count-1].FreeCash.IsZero() {
			t.Fatal("partial settlement or inferred fill", r, err)
		}
	}
	refuse([]Snapshot{base[0], base[2]}, 1)
	refuse([]Snapshot{base[0], base[0]}, 1)
	for _, i := range []int{1, 2} {
		date := base[i].At.Format(time.DateOnly)
		for _, replacement := range []Snapshot{
			day(date, callShort, other, "1", "1.05", "0.6"), day(date, callWing, other, "1", "1.05", "0.6"),
			day(date, callShort, callWing, "1", "0.95", "0.6"), day(date, callShort, callWing, "1", "1.05", "0"),
			day(date, callShort, callWing, "0.4", "0.5", "0.6"),
		} {
			bad := slices.Clone(base)
			bad[i] = replacement
			refuse(bad, i)
		}
	}
	wide := day("2025-02-07", callShort, callWing, "1.55", "1.70", "0.6")
	refuse([]Snapshot{base[0], base[1], wide}, 2)
	// Also refuse a forced exit before the last observation.
	refuse([]Snapshot{base[0], base[1], wide, day("2025-02-08", callShort, callWing, "1", "1.05", "0.6")}, 2)
}

func TestRollingCreditEntryGuards(t *testing.T) {
	terms := creditTerms(t, callShort, callWing)
	first := func(bid string) Snapshot {
		return creditDay(t, "2025-02-06", callShort, callWing, bid, "2", "0.6", "0.7")
	}
	exit := creditDay(t, "2025-02-07", callShort, callWing, "0.65", "0.7", "0.6", "0.7")
	for _, bid := range []string{"0", "0.69", "0.7", "1.7", "2.01"} {
		if r, err := rollSPY(terms, []Snapshot{first(bid), exit}, "250", 2, 1); err == nil || len(r.Marks) != 0 {
			t.Fatal("invalid entry", bid, r, err)
		}
	}
	tape := []Snapshot{first("1"), exit}
	for _, bad := range []ContractTerms{{}, creditTerms(t, callShort), creditTerms(t, callWing),
		testTerms(t, map[string]json.RawMessage{callShort: json.RawMessage(standardRow),
			callWing: json.RawMessage(`{"multiplier":"100","deliverable_shares":"100","adjusted":true}`)})} {
		if _, err := rollSPY(bad, tape, "250", 2, 1); err == nil {
			t.Fatal("accepted unverified terms")
		}
	}
	for _, tc := range []struct{ n, dte, cooldown int }{
		{1, 2, 1}, {257, 2, 1}, {2, 1, 1}, {2, 45, 1}, {2, 2, 0}, {2, 2, -1},
	} {
		if _, err := rollSPY(terms, slices.Repeat(tape, 129)[:tc.n], "250", tc.dte, tc.cooldown); err == nil {
			t.Fatal(tc)
		}
	}
	for _, roots := range [][]string{nil, {"SPY", "SPY"}, {"DIA"}, {"SPY", "QQQ"}} {
		if _, err := terms.ReplayRollingCreditPortfolio(tape, map[string]money.Decimal{"SPY": money.Int(100)}, roots, money.Int(250), money.Int(0), 2, 1); err == nil {
			t.Fatal(roots)
		}
	}
}
