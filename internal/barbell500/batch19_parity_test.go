//go:build batch19_trainval

package barbell500

import (
	"encoding/json"
	"math/big"
	"os/exec"
	"testing"
	"time"

	"gelt/internal/money"
)

// Only the authenticated macro prefix is needed for the standalone rows.
const batch19Macro = `
import json, os, sys
sys.path.insert(0, os.getcwd())
from research.campaigns import batch11_orthogonal_bench_trainval as reader
b = reader.b
with open("docs/research/batch19-maker-crisis-alpha.json") as f:
    pins = json.load(f)["inputs"]
reader.require(b.END == 1757548800 and b.b8.MACRO == "trainval-macro-etf-6-1d"
               and pins["macro"] == b.b8.PIN and pins["sessions"] == b.b8.SESSION_PIN, "pin drift")
with b.b7.directory(b.b7.BASE / b.b8.MACRO) as root:
    reader.private(root.stat(), directory=True)
    reader.private((root / "manifest.json").lstat())
    meta = b.b8.macro_header(root)
    reader.require(meta["end"] == b.END and meta["timeframe"] == "1d", "cutoff")
    for pin in meta["trainval"].values():
        reader.private((root / (pin+".json")).lstat())
    panel = b.b8.macro(root, meta)
json.dump(dict(source="macro", route="ROUTE_SHADOW_ONLY", tier3_locked=True,
               sessions=meta["sessions"], bars={s:[[r["o"],r["c"]] for r in rows]
                                               for s,rows in panel.items()}), sys.stdout)
`

type spySnapshot struct {
	equity, fees                  money.Decimal
	sides, refused, half, quarter int
}

// Common starts fresh. The bear interval instead inherits the full book,
// including positions and cash at the last mark before 2022.
func spyStandalone(t *testing.T, p panel, plan []spyDecision, first int64, cap, stress int, scaled bool) map[string]spySnapshot {
	t.Helper()
	capital := money.Int(int64(cap))
	f := spyFund{sleeve: book(p, int64(stress)), divisor: 1}
	f.cash, f.mark = capital, capital
	path := make(map[string]spySnapshot)
	half, quarter := 0, 0
	for ts := first; ts < end; ts += day {
		if i, ok := p.index[ts]; ok {
			d := plan[i]
			if !scaled {
				d.divisor = 1
			}
			if ts == end-day {
				d.symbol = ""
			}
			if err := f.rebalance(i, d, capital); err != nil {
				t.Fatalf("session %d: %v", i, err)
			}
			switch d.divisor {
			case 2:
				half++
			case 4:
				quarter++
			}
		}
		path[time.Unix(ts, 0).UTC().Format(time.DateOnly)] = spySnapshot{
			money.Int(500).Sub(capital).Add(f.mark), f.fees, f.sides, f.refused, half, quarter,
		}
	}
	if f.held != "" || !f.units.IsZero() || f.mark != f.cash {
		t.Fatal("unfinished ETF book")
	}
	return path
}

func checkSpyInterval(t *testing.T, path map[string]spySnapshot, r batch19Case, want batch19Stats) {
	t.Helper()
	from, to := path[r.Start], path[r.End]
	if from.equity.Sign() <= 0 || to.equity.Sign() <= 0 {
		t.Fatal("missing interval")
	}
	high := from.equity
	var worst money.Decimal
	hard, peak := 0, 0
	below, deep := false, false
	first, err := time.Parse(time.DateOnly, r.Start)
	if err != nil {
		t.Fatal(err)
	}
	for d := first; d.Format(time.DateOnly) <= r.End; d = d.AddDate(0, 0, 1) {
		mark := path[d.Format(time.DateOnly)].equity
		if mark.Cmp(money.Int(50)) < 0 {
			t.Fatal("missing mark or reserve breach")
		}
		if mark.Cmp(high) > 0 {
			high = mark
		}
		dd := one.Sub(mark.Quo(high))
		if dd.Cmp(worst) > 0 {
			worst = dd
		}
		h, p := mark.Cmp(money.Int(425)) <= 0, dd.Cmp(money.MustParse("0.15")) >= 0
		if h && !below {
			hard++
		}
		if p && !deep {
			peak++
		}
		below, deep = h, p
	}
	check := func(field string, actual money.Decimal, exact string) {
		t.Helper()
		a, ok := new(big.Rat).SetString(actual.String())
		b, valid := new(big.Rat).SetString(exact)
		if !ok || !valid || a.Cmp(b) != 0 {
			t.Fatalf("%s cap=%d stress=%d: %s drift", r.Window, r.Cap, r.Stress, field)
		}
	}
	check("initial", from.equity, want.Initial)
	check("final", to.equity, want.Final)
	check("net", to.equity.Quo(from.equity).Sub(one), want.Net)
	check("max_dd", worst, want.MaxDD)
	check("fees", to.fees.Sub(from.fees), want.Fees)
	if to.sides-from.sides != want.Sides || to.refused-from.refused != want.Refused ||
		to.half-from.half != want.Half || to.quarter-from.quarter != want.Quarter || hard != want.Hard || peak != want.Peak {
		t.Fatalf("%s cap=%d stress=%d: activity or episodes differ", r.Window, r.Cap, r.Stress)
	}
}

func TestBatch19Parity(t *testing.T) {
	cases := batch19Oracle(t)
	cmd := exec.CommandContext(t.Context(), "python3", "-I", "-B", "-c", batch19Macro)
	cmd.Dir = "../.."
	cmd.Env = []string{"PATH=/usr/bin:/bin"}
	raw, err := cmd.Output()
	if err != nil {
		t.Fatal("pinned macro reader", err)
	}
	var tape Tape
	if json.Unmarshal(raw, &tape) != nil || tape.Source != "macro" {
		t.Fatal("invalid ETF tape")
	}
	p, err := parse(tape, false)
	if err != nil {
		t.Fatal(err)
	}
	for i, ts := range tape.Sessions {
		p.index[ts] = i
	}
	plan := spyPlan(p)
	for _, cap := range []int{225, 450} {
		for stress := 1; stress <= 3; stress++ {
			for _, first := range []int64{tape.Sessions[0], start} {
				baseline := spyStandalone(t, p, plan, first, cap, stress, false)
				scaled := spyStandalone(t, p, plan, first, cap, stress, true)
				for _, r := range cases {
					if r.Cap != cap || r.Stress != stress || (r.Window == "common") != (first == start) {
						continue
					}
					checkSpyInterval(t, baseline, r, r.Baseline)
					checkSpyInterval(t, scaled, r, r.Scaled)
					t.Logf("%s cap=%d stress=%d baseline and scaled exact drift 0.000000", r.Window, cap, stress)
				}
			}
		}
	}
}
