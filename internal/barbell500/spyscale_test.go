package barbell500

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"reflect"
	"testing"

	"gelt/internal/money"
)

const batch19Pin = "f9d2480892af1e078732d9f21a55bc9be4e3ac63840a720924fbca90c95536eb"

type batch19Stats struct {
	Initial                    string `json:"initial_usd"`
	Final                      string `json:"final_usd"`
	Net                        string
	MaxDD                      string `json:"max_dd"`
	Fees                       string `json:"fees_usd"`
	Half                       int    `json:"half_sessions"`
	Quarter                    int    `json:"quarter_sessions"`
	Hard, Peak, Sides, Refused int
}

type batch19Case struct {
	Window, Start, End string
	Cap, Stress        int
	Baseline, Scaled   batch19Stats
}

func batch19Oracle(t *testing.T) []batch19Case {
	t.Helper()
	data, err := os.ReadFile("../../docs/research/batch19-maker-crisis-alpha.json")
	if err != nil || fmt.Sprintf("%x", sha256.Sum256(data)) != batch19Pin {
		t.Fatal("Batch 19 pin mismatch", err)
	}
	var doc struct {
		Status, Route, Scope string
		Tier3Locked          bool `json:"tier3_locked"`
		ETF                  struct {
			Signature string
			Cases     []batch19Case
		}
	}
	if json.Unmarshal(data, &doc) != nil || doc.Status != "NOT_QUALIFIED" || doc.Route != Route || !doc.Tier3Locked ||
		doc.Scope != "Train+Val" || doc.ETF.Signature != "macro6_lowvol_60_crisis_vol_target" || len(doc.ETF.Cases) != 18 {
		t.Fatal("unexpected Batch 19 scope")
	}
	seen := map[string]bool{}
	for _, r := range doc.ETF.Cases {
		key := fmt.Sprintf("%s/%d/%d", r.Window, r.Cap, r.Stress)
		if seen[key] || (r.Cap != 225 && r.Cap != 450) || r.Stress < 1 || r.Stress > 3 ||
			(r.Window != "full" && r.Window != "common" && r.Window != "bear_2022") {
			t.Fatal("invalid case", key)
		}
		seen[key] = true
	}
	return doc.ETF.Cases
}

func TestBatch19Oracle(t *testing.T) {
	t.Parallel()
	for _, r := range batch19Oracle(t) {
		if r.Cap == 225 && (r.Scaled.Hard != 0 || r.Scaled.Peak != 0 || r.Scaled.Quarter != r.Scaled.Refused) {
			t.Fatal("unexpected scaled 225 behavior", r.Window, r.Stress)
		}
	}
}

func TestSPYNearestRanks(t *testing.T) {
	t.Parallel()
	prior := make([]money.Decimal, spyHistory)
	for i := range prior {
		prior[i] = money.Int(int64(i + 1))
	}
	for _, tc := range []struct {
		v    string
		want int64
	}{
		{"227", 1}, {"227.000000000000000001", 2},
		{"250", 2}, {"250.000000000000000001", 4},
	} {
		if got := spyDivisor(money.MustParse(tc.v), prior); got != tc.want {
			t.Errorf("variance %s: divisor %d", tc.v, got)
		}
	}
	if spyDivisor(money.Int(300), prior[:251]) != 1 {
		t.Fatal("scaled during warm-up")
	}
}

func TestSPYCompletedWindows(t *testing.T) {
	t.Parallel()
	rows := make([]bar, 280)
	for i := range rows {
		rows[i].close = money.Int(100)
	}
	p := panel{rows: map[string][]bar{"SPY": rows}}
	rows[272].close = money.Int(110)
	plan := spyPlan(p)
	if plan[272].divisor != 1 || plan[273].divisor != 4 {
		t.Fatal("first reference window off by one")
	}
	rows[273].close = money.Int(1000)
	if spyPlan(p)[273] != plan[273] {
		t.Fatal("decision close affected sizing")
	}
	// One jump creates twenty identical high windows. With two previous
	// highs, the third is still above rank 250. The fourth ties that rank.
	for i := 272; i < len(rows); i++ {
		rows[i].close = money.Int(110)
	}
	plan = spyPlan(p)
	if plan[275].divisor != 4 || plan[276].divisor != 2 {
		t.Fatal("current window included in its own ranks")
	}
}

func TestSPYFundResizes(t *testing.T) {
	t.Parallel()
	rows := make([]bar, 7)
	for i := range rows {
		rows[i].open = money.Int(100)
	}
	f := spyFund{sleeve: book(panel{rows: map[string][]bar{"GLD": rows}}, 1), divisor: 1}
	step := func(i int, divisor int64, sides int) {
		t.Helper()
		before := f.value(i).Add(f.fees)
		if err := f.rebalance(i, spyDecision{"GLD", divisor}, capUSD); err != nil || f.sides != sides || f.mark.Add(f.fees) != before {
			t.Fatalf("step %d: sides=%d cash=%s err=%v", i, f.sides, f.cash.String(), err)
		}
	}
	step(0, 1, 1)
	full := f.units
	step(1, 2, 2)
	if f.units.Mul(money.Int(2)) != full || f.switches != 1 {
		t.Fatal("trim did not reach half")
	}
	step(2, 1, 3)
	if f.units.Cmp(full.Quo(money.Int(2))) <= 0 || !f.cash.IsZero() {
		t.Fatal("top-up not bounded by available cash")
	}
	rows[3].open = money.Int(150)
	step(3, 1, 3) // no rebalance on price drift alone
	step(4, 4, 4)
	step(5, 4, 4)
	if f.refused != 2 || f.held != "" || !f.units.IsZero() {
		t.Fatal("quarter target did not fall back to cash")
	}
	step(6, 2, 5)
	if f.held != "GLD" || f.switches != 3 {
		t.Fatal("failed to re-enter after recovery")
	}
}

func TestSPYFundTrimBandAndDust(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		gross string
		sides int
	}{
		{"125", 0}, {"125.000000000000000001", 1},
	} {
		rows := []bar{{}, {open: money.MustParse(tc.gross)}}
		f := spyFund{sleeve: book(panel{rows: map[string][]bar{"GLD": rows}}, 1), divisor: 1}
		f.held, f.units = "GLD", one
		// A fee-inclusive half cap of 100.05 targets exactly 100.
		if err := f.rebalance(1, spyDecision{"GLD", 2}, money.MustParse("200.1")); err != nil || f.sides != tc.sides {
			t.Fatalf("strict trim band %s: %v sides=%d", tc.gross, err, f.sides)
		}
		rows[1].open = money.Int(9)
		if f.rebalance(1, spyDecision{divisor: 4}, capUSD) == nil {
			t.Fatal("accepted dust liquidation")
		}
	}
}

func TestSPYFlatReferenceAndSafety(t *testing.T) {
	t.Parallel()
	etf, crypto := synthetic(false), synthetic(true)
	// The shared fixture includes an intentional SPY spike for exclusion tests.
	for _, row := range etf.Bars["SPY"] {
		row[1] = "100"
	}
	for _, mode := range []Mode{Audit, EnforceBreaker} {
		want, err := ReplayWithLowVol(etf, crypto, mode)
		if err != nil {
			t.Fatal(err)
		}
		got, err := ReplayWithSPYScale(etf, crypto, mode)
		if err != nil || !reflect.DeepEqual(got, want) {
			t.Fatalf("flat SPY changed mode %d: %v", mode, err)
		}
	}
	if _, err := ReplayWithSPYScale(etf, crypto, Mode(2)); err == nil {
		t.Fatal("accepted unknown mode")
	}
	etf.Tier3Locked = false
	if _, err := ReplayWithSPYScale(etf, crypto, Audit); err == nil {
		t.Fatal("accepted unlocked ETF")
	}
	etf.Tier3Locked = true
	etf.Bars["SPY"][10][1] = "0"
	if _, err := ReplayWithSPYScale(etf, crypto, Audit); err == nil {
		t.Fatal("accepted invalid SPY warm-up")
	}
}
