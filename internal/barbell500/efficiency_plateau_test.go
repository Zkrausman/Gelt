//go:build legacy_batches

package barbell500

import (
	"slices"
	"testing"

	"gelt/internal/money"
)

func TestERPlateauProtocol(t *testing.T) {
	t.Parallel()
	rules := plateauRules()
	ids := []string{"control_capped_core", "er20_020", "er15_020", "er25_020", "er20_015", "er20_022"}
	if len(rules) != len(ids) {
		t.Fatal(rules)
	}
	for k, r := range rules {
		if r.ID != ids[k] || r.Period != []int{0, 20, 15, 25, 20, 20}[k] ||
			r.Minimum != money.MustParse([]string{"0", "0.20", "0.20", "0.20", "0.15", "0.22"}[k]) {
			t.Fatal(k, r)
		}
		if k == 0 {
			continue
		}
		j := r.Period + 2
		rows := make([]bar, j+1)
		for i := range rows {
			rows[i].close = money.Int(100)
		}
		if r.admits(rows, j) || r.admits(rows, r.Period) {
			t.Fatal("flat or incomplete", r)
		}
		// Absolute path 200, signed move -2*minimum percent.
		rows[0].close, rows[j].close = one, money.Int(999)
		delta := r.Minimum.Mul(money.Int(100))
		for i := 2; i < j-1; i++ {
			rows[i].close = money.Int(200).Sub(delta)
		}
		rows[j-1].close = money.Int(100).Sub(delta.Mul(money.Int(2)))
		if !r.admits(rows, j) || r.admits(rows, r.Period) {
			t.Fatal("boundary or lookahead", r)
		}
		rows[j-1].close = rows[j-1].close.Add(money.MustParse("0.000000000000000001"))
		if r.admits(rows, j) {
			t.Fatal("rounded up", r)
		}
		if r.Period == 20 && efficiency20(rows, j).Cmp(r.Minimum) >= 0 {
			t.Fatal("Batch 45 boundary", r)
		}
	}
}

func TestERPlateauEntryOnly(t *testing.T) {
	t.Parallel()
	for _, r := range plateauRules()[1:] {
		m := efficiencyMarket(t)
		// TLT fails at rotation, then clears from cash. The zero
		// displacement on the next open must not sell the position.
		m.e.rows["GLD"][m.first+2].open = one
		m.e.rows["TLT"][m.first+4].open = money.Int(110)
		a, err := r.replay(m, 1)
		if err != nil || a.vetoes != 1 || a.rotations != 0 || a.lead[0].switches != 4 ||
			a.audit.Halted || a.audit.Final.Cmp(money.Int(520)) <= 0 {
			t.Fatal(r, err, a.vetoes)
		}
		m.e.rows["GLD"][m.first+1].open = money.Int(60)
		a, err = r.replay(m, 1)
		if err != nil || !a.audit.Halted || a.vetoes != 0 || a.lead[0].sides != 2 {
			t.Fatal("breaker", r, err)
		}
	}
}

func TestERPlateauImmediateDefense(t *testing.T) {
	t.Parallel()
	tape := synthetic(false)
	j, _ := slices.BinarySearch(tape.Sessions, int64(bearStart))
	tape.Bars["SPY"][j-1][1] = "101"
	tape.Bars["SPY"][j-2][1] = "99"
	tape.Bars["QQQ"][j-1][1], tape.Bars["QQQ"][j][1] = "110", "111"
	tape.Bars["QQQ"][j+2][0] = "1"
	tape.Bars["GLD"][j+1][1] = "130"
	e, err := parse(tape, false)
	if err != nil {
		t.Fatal(err)
	}
	plan := planDefense(e, tape.Sessions, cappedCore)
	if plan.symbols[j] != "QQQ" || !plan.days[j+1].veto || plan.symbols[j+2] != "GLD" {
		t.Fatal("SPY equality must veto QQQ immediately and leave GLD eligible", plan.symbols[j:j+3])
	}
	m := overlayMarket{first: j, dates: tape.Sessions[j : j+4], e: e, policy: pathPolicy{defense: &plan, window: 20}}
	for _, r := range plateauRules() {
		a, err := r.replay(m, 1)
		if err != nil || a.audit.Halted || a.vetoes != 0 || a.lead[0].switches != 4 || a.rotations != 0 {
			t.Fatal("defense delayed, globally applied or counted as ER", r, err)
		}
	}
}

func TestERPlateauScreen(t *testing.T) {
	t.Parallel()
	e, c := conjunctionFixture()
	tapes := [3]Tape{e, c, c}
	for k, tape := range tapes {
		for _, ts := range []int64{end, end + day} {
			bad := tapes
			bad[k].Sessions = slices.Clone(tape.Sessions)
			bad[k].Sessions[1] = ts
			if out, err := plateauScreen(bad, nil); err != errCutoff || len(out.Rows) != 0 {
				t.Fatal("late interior bar", k, err)
			}
		}
	}
	// Only the 25-change window sees this round trip.
	j, _ := slices.BinarySearch(e.Sessions, int64(bearStart))
	e.Bars["GLD"][j-23][1], e.Bars["GLD"][j-1][1] = "130", "101"
	report, err := plateauScreen(tapes, nil)
	if err != nil {
		t.Fatal(err)
	}
	if report.Holdout || !report.Synthetic || !report.EnforceBreaker || !report.Locked ||
		report.Status != "NOT_QUALIFIED" || report.Route != Route || report.Neighbors != 4 ||
		len(report.Rows) != 54 || len(report.Concordance) != 15 {
		t.Fatal("incomplete or unsafe screen")
	}
	for k, row := range report.Rows {
		if row.ID != report.Rules[k%6].ID || row.Stress != int64(k/6%3+1) ||
			row.Venue != []string{"etf_only", "coinbase", "alpaca"}[k/18] ||
			k%6 == 0 && (row.Delta.Net != "0" || row.Vetoes != 0) ||
			k%6 == 1 && (row.Center.Net != "0" || row.Center.DD != "0" || row.VetoDelta != 0) {
			t.Fatal(k, row)
		}
	}
	if report.Rows[3].VetoDelta != 1 || report.Rows[3].Center.Fees == "0" || report.Rows[2].VetoDelta != 0 {
		t.Fatal("window or center difference", report.Rows[3])
	}
	for _, p := range report.Concordance {
		if !p.Net || !p.DD {
			t.Fatal("identical venues", p)
		}
	}
}
