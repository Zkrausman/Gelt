package barbell500

import (
	"slices"
	"testing"

	"gelt/internal/money"
)

func TestEfficiencyBoundaries(t *testing.T) {
	t.Parallel()
	rows := make([]bar, 23)
	for i := range rows {
		rows[i].close = money.Int(100)
	}
	if !efficiency20(rows, 21).IsZero() || !efficiency20(rows, 20).IsZero() {
		t.Fatal("flat or incomplete path")
	}
	rows[0].close = one
	rows[22].close = money.Int(999)
	e := panel{rows: map[string][]bar{"TLT": rows}}
	// The first and last changes of a 40-dollar path. Neither the
	// preceding outlier nor the still-forming close belongs in it.
	for k, delta := range []int64{0, 8, 10, 12} {
		for i := 2; i < 21; i++ {
			rows[i].close = money.Int(120 + delta/2)
		}
		rows[21].close = money.Int(100 + delta)
		want := money.Int(delta).Quo(money.Int(40))
		if efficiency20(rows, 22) != want || efficiencyRules[k].Minimum != want {
			t.Fatal(k, want)
		}
		for n, rule := range efficiencyRules {
			for _, held := range []string{"", "GLD", "TLT"} {
				got, veto := rule.target(e, 22, held, "TLT")
				if veto != (n > k && held != "TLT") || veto != (got == "") {
					t.Fatal(n, k, held, got, veto)
				}
			}
		}
	}
	rows[21].close = money.MustParse("111.999999999999999999")
	if _, veto := efficiencyRules[3].target(e, 22, "", "TLT"); !veto {
		t.Fatal("rounded up")
	}
	rows[21].close = money.Int(90)
	if efficiency20(rows, 22) != money.Int(10).Quo(money.Int(62)) {
		t.Fatal("negative displacement")
	}
}

func efficiencyMarket(t *testing.T) overlayMarket {
	t.Helper()
	tape := synthetic(false)
	j, _ := slices.BinarySearch(tape.Sessions, int64(bearStart))
	e, err := parse(tape, false)
	if err != nil {
		t.Fatal(err)
	}
	plan := defensePlan{variant: cappedCore, symbols: make([]string, len(tape.Sessions))}
	copy(plan.symbols[j:], []string{"GLD", "TLT", "TLT", "TLT", "TLT"})
	e.rows["GLD"][j-1].close = money.Int(110)
	e.rows["TLT"][j+1].close = money.Int(110)
	e.rows["TLT"][j+2].close = money.Int(100)
	return overlayMarket{first: j, dates: tape.Sessions[j : j+5], e: e, policy: pathPolicy{defense: &plan, window: 20}}
}

func TestEfficiencyCashAndReentry(t *testing.T) {
	t.Parallel()
	m := efficiencyMarket(t)
	// Flat TLT at the second open forces a sale to cash. Re-enter on
	// the third open, then retain TLT despite a zero-displacement path.
	m.e.rows["GLD"][m.first+2].open = one
	m.e.rows["TLT"][m.first+1].open = money.Int(200)
	m.e.rows["TLT"][m.first+4].open = money.Int(110)
	for _, rule := range efficiencyRules[1:] {
		a, err := rule.replay(m, 1)
		if err != nil {
			t.Fatal(err)
		}
		if a.vetoes != 1 || a.rotations != 0 || a.lead[0].switches != 4 || a.audit.Halted ||
			a.audit.Final.Cmp(money.Int(520)) <= 0 || m.policy.defense.symbols[m.first+1] != "TLT" {
			t.Fatal(rule, a.vetoes, a.audit, a.lead[0].switches)
		}
	}
}

func TestEfficiencySPYAndBreaker(t *testing.T) {
	t.Parallel()
	tape := synthetic(false)
	j, _ := slices.BinarySearch(tape.Sessions, int64(bearStart))
	tape.Bars["QQQ"][j-1][1] = "110"
	tape.Bars["SPY"][j][1] = "111"
	e, err := parse(tape, false)
	if err != nil {
		t.Fatal(err)
	}
	plan := planDefense(e, tape.Sessions, cappedCore)
	if !plan.days[j].veto {
		t.Fatal("SPY equality")
	}
	for _, rule := range efficiencyRules {
		if target, blocked := rule.target(e, j, "QQQ", plan.symbols[j]); target != "" || blocked {
			t.Fatal("SPY exit delayed or counted as ER")
		}
		m := efficiencyMarket(t)
		m.e.rows["GLD"][m.first+1].open = money.Int(60)
		a, err := rule.replay(m, 1)
		if err != nil {
			t.Fatal(err)
		}
		if !a.audit.Halted || len(a.audit.Hard) != 1 || a.lead[0].sides != 2 || a.vetoes != 0 {
			t.Fatal("breaker must preempt veto and re-entry", a.audit)
		}
	}
}

func TestEfficiencyScreen(t *testing.T) {
	t.Parallel()
	etf, crypto := conjunctionFixture()
	tapes := [3]Tape{etf, crypto, crypto}
	for k, tape := range tapes {
		for _, ts := range []int64{end, end + day} {
			bad := tapes
			bad[k].Sessions = slices.Clone(tape.Sessions)
			bad[k].Sessions[len(tape.Sessions)-1] = ts
			if out, err := efficiencyScreen(bad, nil); err != errCutoff || len(out.Rows) != 0 {
				t.Fatal("late bar", k, err)
			}
		}
	}
	first, _ := slices.BinarySearch(etf.Sessions, int64(bearStart))
	for _, j := range []int{first, slices.Index(etf.Sessions, int64(start+day))} {
		etf.Bars["GLD"][j-2][1] = "130"
		etf.Bars["GLD"][j-1][1] = "101"
	}
	report, err := efficiencyScreen(tapes, nil)
	if err != nil {
		t.Fatal(err)
	}
	if !report.Synthetic || !report.Locked || !report.EnforceBreaker || report.Holdout ||
		report.Route != Route || report.Status != "NOT_QUALIFIED" || report.Width != 4 ||
		len(report.Rows) != 36 || len(report.Concordance) != 9 {
		t.Fatal("incomplete or unsafe screen")
	}
	for i, row := range report.Rows {
		if row.ID != efficiencyRules[i%4].ID || row.Stress != int64(i/4%3+1) ||
			row.Venue != []string{"etf_only", "coinbase", "alpaca"}[i/12] ||
			i%4 == 0 && (row.Vetoes != 0 || row.Delta.Net != "0" || row.Delta.Fees != "0") {
			t.Fatal(i, row)
		}
	}
	for _, p := range report.Concordance {
		if !p.Net || !p.DD {
			t.Fatal("identical venues disagree", p)
		}
	}
}

func TestEfficiencyConcordance(t *testing.T) {
	t.Parallel()
	report := EfficiencyReport{Rows: []efficiencyRow{
		{Venue: "coinbase", ID: "er20_020", Stress: 1, Delta: switchMetrics{Net: "1/3", DD: "0"}},
		{Venue: "alpaca", ID: "er20_020", Stress: 1, Delta: switchMetrics{Net: "-1/3", DD: "0"}},
	}}
	report.pairVenues()
	if p := report.Concordance[0]; p.Net || !p.DD {
		t.Fatal(p)
	}
}
