package barbell500

import (
	"encoding/json"
	"flag"
	"os/exec"
	"slices"
	"testing"

	"gelt/internal/money"
)

func TestMonthMinBoundary(t *testing.T) {
	t.Parallel()
	rows := make([]bar, 23)
	for i := range rows {
		rows[i].close = money.Int(110)
	}
	rows[0].close, rows[1].close, rows[22].close = money.Int(1), money.Int(100), money.Int(2)
	for _, tc := range []struct {
		last string
		veto bool
	}{
		{"100.000000000000000001", false}, {"100", true}, {"99.999999999999999999", true},
	} {
		rows[21].close = money.MustParse(tc.last)
		if monthMinVeto(rows, 22) != tc.veto || monthMinVeto(rows, 20) {
			t.Fatal(tc)
		}
	}
}

func TestMonthMinOnlyVetoesSelectedWinner(t *testing.T) {
	t.Parallel()
	etf, _ := yearGapFixture()
	i := slices.Index(etf.Sessions, int64(start+day))
	// GLD has a large positive gain but its last completed close ties
	// the minimum. QQQ has a small positive score and would pass.
	for j := i - 21; j < i; j++ {
		etf.Bars["GLD"][j][1] = "111"
	}
	etf.Bars["GLD"][i-21][1], etf.Bars["GLD"][i-1][1] = "110", "110"
	etf.Bars["QQQ"][i-2][1], etf.Bars["QQQ"][i-1][1] = "130", "101"
	etf.Bars["GLD"][i][1] = "120"
	e, err := parse(etf, false)
	if err != nil {
		t.Fatal(err)
	}
	if lowVolWinner(e, i) != "GLD" || lowVolScore(e.rows["QQQ"], i).Sign() <= 0 || monthMinVeto(e.rows["QQQ"], i) {
		t.Fatal("fixture needs an eligible runner-up")
	}
	plan, winners, vetoes := monthMinPlan(e, etf.Sessions[:i+2])
	if winners != 2 || vetoes != 1 || plan[i] != "" || plan[i+1] != "GLD" {
		t.Fatal(winners, vetoes, plan[i:])
	}
	// Pre-window and final liquidation observations must not count.
	etf.Sessions[i], etf.Sessions[i+1] = start-day, end-day
	_, winners, vetoes = monthMinPlan(e, etf.Sessions[:i+2])
	if winners != 0 || vetoes != 0 {
		t.Fatal(winners, vetoes)
	}
}

var batch30Screen = flag.Bool("batch30-screen", false, "count winners on authorized pinned Train+Val only")

func TestMonthMinScreen(t *testing.T) {
	if !*batch30Screen {
		t.Parallel()
	}
	// A flat panel has no positive winner. Even though every close
	// ties the trailing minimum there must be no vetoes.
	flat, _ := yearGapFixture()
	e, err := parse(flat, false)
	if err != nil {
		t.Fatal(err)
	}
	if _, winners, vetoes := monthMinPlan(e, flat.Sessions); winners != 0 || vetoes != 0 {
		t.Fatal(winners, vetoes)
	}
	if *batch30Screen {
		t.Run("pinned", checkPinnedMonthMin)
	}
}

func checkPinnedMonthMin(t *testing.T) {
	// No path arguments. The Batch 11 reader authenticates all headers
	// and the exclusive cutoff before reading payloads.
	const reader = `
import os,sys
sys.path.insert(0,os.getcwd())
from research.campaigns import batch11_orthogonal_bench_trainval as b
from research.factory.ledger import encode
sys.addaudithook(b.b.offline)
b.require(b.b.END==1757548800 and b.b.b8.MACRO=="trainval-macro-etf-6-1d"
          and b.b.VENUES==("coinbase","alpaca"),"scope")
panel,_=b.inputs()
sys.stdout.buffer.write(encode(dict(source="macro",tier3_locked=True,route="ROUTE_SHADOW_ONLY",
    sessions=[r["ts"] for r in next(iter(panel.values()))],
    bars={s:[[r["o"],r["c"]] for r in rows] for s,rows in panel.items()})))
`
	cmd := exec.CommandContext(t.Context(), "python3", "-ISB", "-c", reader)
	cmd.Dir = "../.."
	cmd.Env = []string{"PATH=/usr/bin:/bin"}
	raw, err := cmd.Output()
	var etf Tape
	if err != nil || digest(raw) != "f0bfc56917144df71de247f902582754adae4bb6f1319ea02b47e1e3e782f09d" || json.Unmarshal(raw, &etf) != nil {
		t.Fatal("pinned ETF tape unavailable", err)
	}
	e, err := parse(etf, false)
	if err != nil {
		t.Fatal(err)
	}
	_, winners, vetoes := monthMinPlan(e, etf.Sessions)
	t.Logf("decisions=%d winners=%d vetoes=%d", len(e.index)-1, winners, vetoes)
	if len(e.index)-1 != 631 || winners != 631 || vetoes != 21 {
		t.Fatal("screen drift")
	}
}
