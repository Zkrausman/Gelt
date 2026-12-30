//go:build legacy_batches

package barbell500

import (
	"slices"
	"testing"

	"gelt/internal/money"
)

func TestRankBufferScores(t *testing.T) {
	t.Parallel()
	e, err := parse(synthetic(false), false)
	if err != nil {
		t.Fatal(err)
	}
	const i = 220
	for _, s := range funds {
		rows := e.rows[s]
		rows[i-1].close = money.Int(110)
		rows[i].close = money.Int(999)
	}
	// A single 10% return contributes 19/40000 population variance.
	// The 60-session and 120-session leaders must be independent.
	gld, tlt := e.rows["GLD"], e.rows["TLT"]
	gld[i-121].close = money.Int(80)
	tlt[i-61].close = money.Int(90)
	e.rows["XLE"][i-121].close = money.Int(110)
	e.rows["SPY"][i-121].close = one
	e.rows["SPY"][i-61].close = one
	got := rankOpen(e, i)
	if !slices.Equal(got.order, []string{"GLD", "QQQ", "SMH", "TLT"}) || got.short != "TLT" ||
		lowVol60(gld, i) != money.Int(400).Quo(money.Int(19)) || !lowVol60(gld, 60).IsZero() {
		t.Fatal(got, lowVol60(gld, i))
	}
	tlt[i-61].close = money.Int(100)
	if rankOpen(e, i).short != "GLD" {
		t.Fatal("alphabetical tie")
	}
	tlt[i-61].close = money.MustParse("99.999999999999999999")
	if rankOpen(e, i).short != "TLT" {
		t.Fatal("rounded gain")
	}
	tlt[i-1].close = money.Int(100)
	if !lowVol60(tlt, i).IsZero() {
		t.Fatal("zero variance")
	}
}

func TestRankBufferTargets(t *testing.T) {
	t.Parallel()
	spy := make([]bar, 201)
	for i := range spy {
		spy[i].close = money.Int(100)
	}
	spy[199].close = money.Int(101)
	d := rankDay{[]string{"GLD", "QQQ", "TLT", "SMH"}, "TLT"}
	for _, tc := range []struct {
		held string
		want [4]string
	}{
		{"", [4]string{"GLD", "GLD", "GLD", ""}},
		{"QQQ", [4]string{"GLD", "QQQ", "QQQ", "QQQ"}},
		{"TLT", [4]string{"GLD", "GLD", "TLT", "TLT"}},
		{"SMH", [4]string{"GLD", "GLD", "GLD", "SMH"}},
		{"XLE", [4]string{"GLD", "GLD", "GLD", "XLE"}},
	} {
		for k, r := range []rankRule{rankControl, holdTop2, holdTop3, consensus} {
			if got := d.target(r, spy, 200, tc.held); got != tc.want[k] {
				t.Fatal(r, tc, got)
			}
		}
	}
	spy[199].close, spy[200].close = money.Int(100), money.Int(999)
	for _, equity := range []string{"QQQ", "SMH", "XLE"} {
		d.order[1] = equity
		for _, r := range []rankRule{rankControl, holdTop2, holdTop3, consensus} {
			want := "GLD"
			if r == consensus {
				want = ""
			}
			blocked := rankDay{[]string{equity, "TLT"}, equity}
			if d.target(r, spy, 200, equity) != want || blocked.target(r, spy, 200, "") != "" ||
				(rankDay{}).target(r, spy, 200, "TLT") != "" {
				t.Fatal("veto at equality or missing leader", r, equity)
			}
		}
	}
	d.short = "GLD"
	if d.target(consensus, spy, 200, "TLT") != "GLD" || d.target(consensus, spy, 200, "") != "GLD" {
		t.Fatal("defensive agreement")
	}
}

func TestRankBufferCandidateVeto(t *testing.T) {
	t.Parallel()
	spy := make([]bar, 200)
	for i := range spy {
		spy[i].close = money.Int(100)
	}
	d := rankDay{[]string{"QQQ", "GLD"}, "GLD"}
	for _, r := range []rankRule{holdTop2, holdTop3, consensus} {
		if got := d.target(r, spy, 200, "GLD"); got != "GLD" {
			t.Errorf("%s sold defensive incumbent on an unselected challenger: %q", r, got)
		}
	}
	if d.target(rankControl, spy, 200, "GLD") != "" {
		t.Fatal("control must veto QQQ")
	}
	d.short = "QQQ"
	if d.target(consensus, spy, 200, "GLD") != "" {
		t.Fatal("agreed but vetoed challenger")
	}
	d.order = []string{"QQQ", "SMH", "XLE", "GLD"}
	for _, r := range []rankRule{holdTop2, holdTop3} {
		if d.target(r, spy, 200, "GLD") != "" || d.target(r, spy, 200, "SMH") != "" {
			t.Fatal("vetoed challenger with displaced or unsafe incumbent", r)
		}
	}
}

func TestRankBufferReplay(t *testing.T) {
	t.Parallel()
	m := efficiencyMarket(t)
	ranks := make([]rankDay, len(m.policy.defense.symbols))
	ranks[m.first] = rankDay{[]string{"GLD"}, "GLD"}
	ranks[m.first+1] = rankDay{[]string{"TLT", "GLD"}, "GLD"}
	ranks[m.first+2] = rankDay{[]string{"TLT", "GLD"}, "TLT"}
	// Then an empty ranking forces cash before a large loss.
	m.e.rows["TLT"][m.first+4].open = one
	for _, rule := range []rankRule{rankControl, holdTop2, holdTop3, consensus} {
		a, err := rule.replayRanks(m, ranks, 2)
		rotations := 0
		if rule == rankControl || rule == consensus {
			rotations = 1
		}
		if err != nil || a.audit.Halted || a.rotations != rotations || a.lead[0].switches != rotations+2 {
			t.Fatal(rule, err, a.rotations)
		}
	}
	m.e.rows["GLD"][m.first+1].open = money.Int(60)
	for _, rule := range []rankRule{rankControl, holdTop2, holdTop3, consensus} {
		a, err := rule.replayRanks(m, ranks, 1)
		if err != nil || !a.audit.Halted || a.lead[0].sides != 2 || a.rotations != 0 {
			t.Fatal("breaker failed to preempt rotation or hold", rule, err)
		}
	}
}

func TestRankBufferScreen(t *testing.T) {
	t.Parallel()
	etf, crypto := conjunctionFixture()
	tapes := [3]Tape{etf, crypto, crypto}
	for k, tape := range tapes {
		for _, ts := range []int64{end, end + day} {
			bad := tapes
			bad[k].Sessions = slices.Clone(tape.Sessions)
			bad[k].Sessions[len(tape.Sessions)-1] = ts
			if out, err := rankScreen(bad, nil); err != errCutoff || len(out.Rows) != 0 {
				t.Fatal("late bar", k, err)
			}
		}
	}
	first, _ := slices.BinarySearch(etf.Sessions, int64(bearStart))
	etf.Bars["GLD"][first-1][1] = "110"
	etf.Bars["GLD"][first-61][1] = "120"
	report, err := rankScreen(tapes, nil)
	if err != nil || !report.Synthetic || !report.Locked || !report.EnforceBreaker || report.Holdout ||
		report.Route != Route || report.Status != "NOT_QUALIFIED" || report.Width != 4 ||
		len(report.Rows) != 36 || len(report.Concordance) != 9 {
		t.Fatal("incomplete or unsafe screen", err)
	}
	for i, row := range report.Rows {
		if row.ID != []rankRule{rankControl, holdTop2, holdTop3, consensus}[i%4] || row.Stress != int64(i/4%3+1) ||
			row.Venue != []string{"etf_only", "coinbase", "alpaca"}[i/12] ||
			i%4 == 0 && (row.Delta.Net != "0" || row.Delta.TotalFees != "0") ||
			i < 12 && (row.Metrics.TotalFees != row.Metrics.Fees || (row.ID == consensus) != (row.Metrics.Switches == 0)) {
			t.Fatal(i, row)
		}
	}
	for _, p := range report.Concordance {
		if !p.Net || !p.DD || p.ID == string(rankControl) {
			t.Fatal("identical venues disagree or control counted", p)
		}
	}
}
