package barbell500

import (
	"slices"
	"testing"

	"gelt/internal/money"
)

func lowVolRows(last int64) []bar {
	rows := make([]bar, 121)
	for j := range rows {
		rows[j].close = money.Int(100)
	}
	rows[120].close = money.Int(last)
	return rows
}

func TestLowVolFractionVectors(t *testing.T) {
	t.Parallel()
	// Batch 14 score() with Python Fraction. All unlisted closes are 100.
	for _, tc := range []struct {
		base, first, penultimate, last int64
		want                           string
	}{
		{100, 100, 100, 110, "400/19"},
		{100, 100, 80, 120, "1600/571"},
		{97, 101, 103, 117, "173155854400000000/3717842359505851"},
		{100, 101, 100, 110, "4080400/197739"},
	} {
		rows := lowVolRows(tc.last)
		rows[0].close = money.Int(tc.base)
		rows[100].close = money.Int(tc.first)
		rows[119].close = money.Int(tc.penultimate)
		// Shift by one and poison both sides of the completed history.
		rows = append([]bar{{}}, rows...)
		rows = append(rows, bar{}, bar{})
		if got := lowVolScore(rows, 122).String(); got != tc.want {
			t.Errorf("%+v: got %s", tc, got)
		}
	}
}

func TestLowVolIneligible(t *testing.T) {
	t.Parallel()
	rows := lowVolRows(110)
	for _, i := range []int{-1, 0, 120, 122} {
		if !lowVolScore(rows, i).IsZero() {
			t.Errorf("accepted index %d", i)
		}
	}
	for _, j := range []int{0, 50, 100, 119, 120} {
		for _, bad := range []int64{0, -1} {
			rows := lowVolRows(110)
			rows[j].close = money.Int(bad)
			if !lowVolScore(rows, 121).IsZero() {
				t.Errorf("accepted close %d at %d", bad, j)
			}
		}
	}
	flat := lowVolRows(100)
	flat[0].close = money.Int(90) // positive gain but no recent variance
	if !lowVolScore(flat, 121).IsZero() {
		t.Fatal("accepted zero variance")
	}
	for _, last := range []int64{99, 100} {
		rows := lowVolRows(last)
		rows[119].close = money.Int(90)
		if !lowVolScore(rows, 121).IsZero() {
			t.Fatal("accepted nonpositive gain")
		}
	}
}

func TestLowVolWinner(t *testing.T) {
	t.Parallel()
	p := panel{rows: map[string][]bar{
		"GLD": lowVolRows(110), "QQQ": lowVolRows(120), "SMH": lowVolRows(110),
		"SPY": lowVolRows(110), "TLT": lowVolRows(100), "XLE": lowVolRows(99),
	}}
	p.rows["SPY"][0].close = one             // strongest, excluded
	p.rows["QQQ"][119].close = money.Int(80) // highest eligible gain, weaker score
	if got := lowVolWinner(p, 121); got != "GLD" {
		t.Fatalf("tie: %q", got)
	}
	p.rows["SMH"][0].close = money.MustParse("99.999999999999999999")
	if got := lowVolWinner(p, 121); got != "SMH" {
		t.Fatalf("strict improvement: %q", got)
	}
}

func TestReplayWithLowVol(t *testing.T) {
	t.Parallel()
	etf, crypto := synthetic(false), synthetic(true)
	i := slices.Index(etf.Sessions, int64(start+day))
	etf.Bars["QQQ"][i-2][1] = "80"
	etf.Bars["QQQ"][i-1][1] = "120"
	// GLD wins despite QQQ's larger gain, then drops 50% at the next
	// open. Audit records the breach after the daily exit at that open.
	auditResult, err := ReplayWithLowVol(etf, crypto, Audit)
	if err != nil || auditResult.Route != Route || !auditResult.Tier3Locked || len(auditResult.Runs) != 3 {
		t.Fatalf("audit: %+v, %v", auditResult, err)
	}
	// Fraction ledger: two ETF round trips (50% loss, then flat),
	// one BTC round trip (30% loss). The volatile ETH breakout is vetoed.
	want := []string{"284395193300/891112667", "319888369700/1005007003", "365521521700/1151446583"}
	for j, run := range auditResult.Runs {
		if run.Halted || run.Sides != [2]int{4, 2} || run.Final.String() != want[j] {
			t.Fatalf("audit tier %d: %+v", j+1, run)
		}
	}

	// Keep GLD through the breach. Enforced liquidation must happen
	// at the next open and recovery must not admit new entries.
	etf.Bars["GLD"][i][1] = "111"
	enforced, err := ReplayWithLowVol(etf, crypto, EnforceBreaker)
	if err != nil || len(enforced.Runs) != 3 {
		t.Fatal(err)
	}
	for _, run := range enforced.Runs {
		if !run.Halted || run.Flattened["GLD"] != "2023-03-08" || run.Sides != [2]int{2, 0} {
			t.Fatalf("breaker: %+v", run)
		}
	}
	if _, err := ReplayWithLowVol(etf, crypto, Mode(2)); err == nil {
		t.Fatal("accepted unknown mode")
	}
	crypto.Tier3Locked = false
	if _, err := ReplayWithLowVol(etf, crypto, Audit); err == nil {
		t.Fatal("accepted unlocked tape")
	}
}
