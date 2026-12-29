package barbell500

import (
	"slices"
	"testing"

	"gelt/internal/money"
)

func TestTrend200WarmupAndExactBoundary(t *testing.T) {
	t.Parallel()
	rows := make([]bar, 202)
	for j := range rows {
		rows[j].close = money.Int(100)
	}
	p := panel{rows: map[string][]bar{"GLD": rows}}
	rows[198].close = money.Int(110)
	if lowVolWinner(p, 199) != "GLD" || trend200Winner(p, 199) != "" {
		t.Fatal("a ranked winner must wait for 200 completed closes")
	}
	rows[198].close = money.Int(100)
	rows[199].close = money.Int(110)
	// 2090 + 198*100 + 110 = 200*110. Move only the oldest close
	// by one unit at the tape's finest precision. Today's close is poison.
	rows[200].close = money.Int(99999)
	for _, tc := range []struct{ oldest, want string }{
		{"2089.999999999999999999", "GLD"},
		{"2090", ""},
		{"2090.000000000000000001", ""},
	} {
		rows[0].close = money.MustParse(tc.oldest)
		if got := trend200Winner(p, 200); got != tc.want {
			t.Errorf("oldest %s: got %q, want %q", tc.oldest, got, tc.want)
		}
	}
	// The previous oldest close has rolled out, while the new one is
	// ordinary. A change strictly after the decision cannot affect it.
	rows[200].close = money.Int(111)
	rows[201].close = money.Int(99999)
	if trend200Winner(p, 200) != "" || trend200Winner(p, 201) != "GLD" {
		t.Fatal("window did not advance by one completed session")
	}
}

func TestTrend200VetoAfterRanking(t *testing.T) {
	t.Parallel()
	e := synthetic(false)
	i := slices.Index(e.Sessions, int64(start+day))
	// Tied GLD wins alphabetically but fails its own SMA. QQQ passes.
	e.Bars["GLD"][i-190][1] = "2200"
	p, err := parse(e, false)
	if err != nil {
		t.Fatal(err)
	}
	if lowVolWinner(p, i) != "GLD" || trend200Winner(p, i) != "" {
		t.Fatal("veto must go to cash without substituting the runner-up")
	}
	delete(p.rows, "GLD")
	if trend200Winner(p, i) != "QQQ" {
		t.Fatal("runner-up was not independently eligible")
	}
}

// GLD stays the positive-gain winner at the first three opens. An old
// spike raises the SMA above 110 but below 120. The fourth open sees a
// flat 120-session gain. BTC's later quiet entry distinguishes the fees.
func trend200Fixture() (Tape, Tape, int) {
	e, c := synthetic(false), synthetic(true)
	i := slices.Index(e.Sessions, int64(start+day))
	e.Bars["QQQ"][i-1][1], e.Bars["QQQ"][i+4][1] = "100", "100"
	gld := e.Bars["GLD"]
	gld[i-190][1] = "2200"
	gld[i-1][1], gld[i][1], gld[i+1][1] = "120", "110", "120"
	gld[i+1][0], gld[i+3][0] = "110", "120"
	c.Bars["BTC/USD"][57][0] = "100"
	return e, c, i
}

func TestTrend200OpenSequence(t *testing.T) {
	t.Parallel()
	e, _, i := trend200Fixture()
	p, err := parse(e, false)
	if err != nil {
		t.Fatal(err)
	}
	for j, want := range []string{"GLD", "", "GLD", ""} {
		if j < 3 && lowVolWinner(p, i+j) != "GLD" {
			t.Fatalf("ranking changed at open %d", j)
		}
		if got := trend200Winner(p, i+j); got != want {
			t.Fatalf("open %d: got %q, want %q", j, got, want)
		}
	}
}

func TestTrend200PeakOnlyLatch(t *testing.T) {
	t.Parallel()
	e, c, i := trend200Fixture()
	gld := e.Bars["GLD"]
	// Mark up from 100 to 150, then fall to 100. Equity is still near
	// $500 but the drop from the high exceeds 15%. Sell next session.
	gld[i][1], gld[i+1][0] = "120", "150"
	for _, replay := range []replayFunc{ReplayWithTrend200Fixed, ReplayWithTrend200InvVol} {
		result, err := replay(e, c, EnforceBreaker)
		if err != nil || len(result.Runs) != 3 {
			t.Fatalf("peak-only replay: %v", err)
		}
		for _, r := range result.Runs {
			if !r.Halted || len(r.Hard) != 0 || !slices.Equal(r.Peak, []string{"2023-03-08"}) ||
				r.Flattened["GLD"] != "2023-03-09" || r.Sides != [2]int{2, 0} {
				t.Fatalf("peak-only latch: %+v", r)
			}
		}
	}
}

func TestTrend200Refusals(t *testing.T) {
	t.Parallel()
	e, c := synthetic(false), synthetic(true)
	for _, replay := range []replayFunc{ReplayWithTrend200Fixed, ReplayWithTrend200InvVol} {
		if _, err := replay(e, c, Mode(2)); err == nil {
			t.Fatal("accepted invalid breaker mode")
		}
		bad := e
		bad.Source = "macro"
		if _, err := replay(bad, c, Audit); err == nil {
			t.Fatal("accepted mixed sources")
		}
		bad = e
		bad.Tier3Locked = false
		if _, err := replay(bad, c, Audit); err == nil {
			t.Fatal("accepted unlocked ETF")
		}
		bad = c
		bad.Route = ""
		if _, err := replay(e, bad, Audit); err == nil {
			t.Fatal("accepted missing crypto route")
		}
	}
}
