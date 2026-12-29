package barbell500

import (
	"os"
	"slices"
	"testing"

	"gelt/internal/money"
)

func TestHysteresisRules(t *testing.T) {
	t.Parallel()
	if switchRules != [4]switchRule{{"baseline_1d", 1, 0}, {"min_hold_5d", 5, 0}, {"score_margin_25pct", 1, 25}, {"min_hold_5d_margin_25pct", 5, 25}} {
		t.Fatal(switchRules)
	}
	e := panel{rows: map[string][]bar{"GLD": lowVolRows(110), "TLT": lowVolRows(120)}}
	for _, r := range switchRules {
		// Equal completed scores. The frozen alphabetical winner is GLD.
		for _, age := range []int{1, 4, 5, 6} {
			want := "GLD"
			if age < r.Hold || r.Margin != 0 {
				want = "TLT"
			}
			if r.target(e, 121, 121-age, "TLT", "GLD") != want {
				t.Fatal(r, age)
			}
		}
		if r.target(e, 121, 120, "TLT", "") != "" || r.target(e, 121, -1, "", "GLD") != "GLD" {
			t.Fatal("cash", r)
		}
		if r.Margin > 0 && (!r.clears(money.Int(5), money.Int(4)) ||
			r.clears(money.MustParse("4.99999999999999999999"), money.Int(4))) {
			t.Fatal("threshold", r)
		}
	}
	e.rows["TLT"][119].close = money.Int(80)
	if switchRules[3].target(e, 121, 117, "TLT", "GLD") != "TLT" || switchRules[3].target(e, 121, 116, "TLT", "GLD") != "GLD" {
		t.Fatal("joint rule")
	}
}

func TestHysteresisVetoAndLatch(t *testing.T) {
	t.Parallel()
	tape := synthetic(false)
	first, _ := slices.BinarySearch(tape.Sessions, int64(bearStart))
	e, err := parse(tape, false)
	if err != nil {
		t.Fatal(err)
	}
	for _, symbol := range []string{"SMH", "QQQ", "XLE"} {
		for _, r := range switchRules {
			if r.target(e, first, first-1, symbol, "TLT") != "TLT" {
				t.Fatal("held veto", r, symbol)
			}
		}
	}
	e.rows["QQQ"][first-1].close = money.Int(110)
	frozen := planDefense(e, tape.Sessions, cappedCore)
	if !frozen.days[first].veto || frozen.symbols[first] != "" {
		t.Fatal("winner veto")
	}
	for i := first; i < first+8; i++ {
		frozen.symbols[i] = "GLD"
	}
	// A crash after one session. The next open liquidates even under
	// the joint hold and margin. No reentry participates in the rebound.
	e.rows["GLD"][first+1].open = money.Int(60)
	e.rows["GLD"][first+2].open = money.Int(55)
	e.rows["GLD"][first+3].open = money.Int(300)
	m := overlayMarket{e: e, dates: tape.Sessions[first : first+8], first: first, policy: pathPolicy{defense: &frozen}}
	control, err := frozen.bear(e, tape.Sessions[:first+8])
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range switchRules {
		a, err := r.replay(m, 1)
		if err != nil {
			t.Fatal(err)
		}
		ref := control.Tiers[0].Run
		if !a.matches(ref) || a.audit.Flattened["GLD"] != "2022-01-05" {
			t.Fatal("settlement mismatch", a.audit.Flattened)
		}
		ref.Flattened = map[string]string{"GLD": "2022-01-06"}
		if a.matches(ref) {
			t.Fatal("late exit matched")
		}
		b := a.lead[0]
		want := capUSD.Quo(money.MustParse("1.0005")).Mul(money.MustParse("0.55")).Mul(money.MustParse("0.9995")).Add(money.Int(275))
		if !a.audit.Halted || len(a.audit.Hard) != 1 || len(a.audit.Peak) != 1 || b.sides != 2 || a.audit.Final != want {
			t.Fatal(r, a.audit, b.sides)
		}
	}
}

func TestHysteresisSessionClock(t *testing.T) {
	t.Parallel()
	e := panel{rows: map[string][]bar{}}
	dates := []int64{bearStart, bearStart + day, bearStart + 4*day, bearStart + 5*day, bearStart + 6*day, bearStart + 7*day, bearStart + 8*day}
	for _, s := range []string{"GLD", "TLT"} {
		for i := range dates {
			v := money.Int(100)
			if s == "TLT" && i == 5 {
				v = money.Int(110)
			}
			e.rows[s] = append(e.rows[s], bar{v, one})
		}
	}
	plan := defensePlan{symbols: []string{"GLD", "TLT", "TLT", "TLT", "TLT", "TLT", "TLT"}}
	m := overlayMarket{e: e, first: 0, dates: dates, policy: pathPolicy{defense: &plan}}
	daily, err := switchRules[0].replay(m, 1)
	if err != nil {
		t.Fatal(err)
	}
	slow, err := switchRules[1].replay(m, 1)
	if err != nil {
		t.Fatal(err)
	}
	if slow.rotations != 1 || slow.lead[0].switches != 3 || slow.audit.Final.Cmp(daily.audit.Final) >= 0 || plan.symbols[1] != "TLT" {
		t.Fatal("hold clock or plan mutation")
	}
	delta := slow.minus(daily)
	if delta.Net != slow.audit.Final.Sub(daily.audit.Final).Quo(money.Int(5)).String() || delta.Fees == "0" || delta.Calmar == nil {
		t.Fatal(delta)
	}
}

func TestHysteresisAirlock(t *testing.T) {
	t.Parallel()
	dir := privateStage(t)
	if err := os.WriteFile(dir+"/macro.json", []byte("invalid synthetic header"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := ScreenETFHysteresis(dir+"/macro.json", dir+"/coinbase.json", dir+"/alpaca.json"); err != errStage {
		t.Fatal("generic leaf reached decoder", err)
	}
	var paths [3]string
	for i, name := range []string{"macro", "coinbase", "alpaca"} {
		paths[i] = dir + "/" + name + "-" + switchExports[i].full + ".json"
	}
	// A name and matching length alone cannot authorize price reads.
	if err := os.WriteFile(paths[0], make([]byte, switchExports[0].size), 0600); err != nil {
		t.Fatal(err)
	}
	if _, _, err := readSwitchInputs(paths); err != errCutoff {
		t.Fatal("unverified header", err)
	}
	paths[2] = dir + "/alpaca.json"
	if _, _, err := readSwitchInputs(paths); err != errStage {
		t.Fatal("paths checked too late", err)
	}
}
