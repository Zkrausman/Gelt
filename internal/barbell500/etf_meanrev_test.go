package barbell500

import (
	"bytes"
	"encoding/json"
	"os"
	"os/exec"
	"testing"

	"gelt/internal/money"
)

// Only the physically separate Batch 8 macro directory. Never call the
// multi-asset preflight or inspect any other data inventory.
const dipOracle = `
import json, os, sys
sys.path.insert(0,os.getcwd())
from research.campaigns import batch11_orthogonal_bench_trainval as reader
b = reader.b.b8
sys.addaudithook(reader.b.offline)
require = reader.require
require(str(b.prior.BASE)=="/home/zack/.local/share/gelt-datalake"
    and b.MACRO=="trainval-macro-etf-6-1d"
    and b.PIN=="165c03412c7f95dc1b7c49aee76907492cfc0f7030984a6d7539fee3d8d5b5cf"
    and b.SESSION_PIN=="e23a50e1dacba71c99d59689fa6a3b4a2072da4dc29ab6d1eddeba37f3a15bbd","pin drift")
with b.prior.directory(b.prior.BASE / b.MACRO) as root:
    reader.private(root.stat(),directory=True)
    reader.private((root/"manifest.json").lstat())
    meta=b.macro_header(root)
    require(meta["end"]==1757548800 and meta["end_exclusive_utc"]=="2025-09-11T00:00:00Z"
        and meta["timeframe"]=="1d" and meta["holdout_materialized"] is False,"cutoff")
    for pin in meta["trainval"].values():
        reader.private((root/(pin+".json")).lstat())
    macro=b.macro(root,meta)
    json.dump(dict(source="macro",tier3_locked=True,route="ROUTE_SHADOW_ONLY",sessions=meta["sessions"],
        bars={s:[[r["o"],r["c"]] for r in rows] for s,rows in macro.items()}),sys.stdout)
`

func TestBatch34PinnedETF(t *testing.T) {
	if os.Getenv("GELT_BATCH34_TRAINVAL") != "1" {
		t.Parallel()
	}
	raw, err := os.ReadFile("../../docs/research/batch34-orthogonal-meanrev-and-options.json")
	var evidence struct {
		ETF json.RawMessage `json:"etf"`
	}
	var saved ETFMeanReversion
	if err != nil || json.Unmarshal(raw, &evidence) != nil || json.Unmarshal(evidence.ETF, &saved) != nil ||
		saved.Source != "macro" || !saved.Tier3Locked || saved.Route != Route || saved.Qualification != "NOT_QUALIFIED" || len(saved.Runs) != 6 {
		t.Fatal("invalid Batch 34 report")
	}
	for i, r := range saved.Runs {
		if r.Stress != int64(i%3+1) || r.MeanReversion.Trips == 0 || r.LowVol.Trips == 0 || r.Correlation == nil ||
			r.Last >= "2025-09-11" || r.Sessions < 250 {
			t.Fatal("incomplete window", i)
		}
	}
	if os.Getenv("GELT_BATCH34_TRAINVAL") != "1" {
		return
	}
	cmd := exec.CommandContext(t.Context(), "python3", "-ISB", "-c", dipOracle)
	cmd.Dir = "../.."
	cmd.Env = []string{"PATH=/usr/bin:/bin"}
	data, err := cmd.Output()
	if err != nil {
		t.Fatal("pinned ETF reader failed", err)
	}
	var tape Tape
	if json.Unmarshal(data, &tape) != nil || tape.Source != "macro" {
		t.Fatal("invalid ETF input")
	}
	report, err := ReplayETFMeanReversion(tape)
	if err != nil || len(report.Runs) != 6 {
		t.Fatal(err)
	}
	got, err := json.Marshal(report)
	if err != nil {
		t.Fatal(err)
	}
	var want bytes.Buffer
	if json.Compact(&want, evidence.ETF) != nil || !bytes.Equal(got, want.Bytes()) {
		t.Fatal("ETF evidence drift")
	}
	t.Log("verified 6 pinned ETF runs")
}

func TestDipPearson(t *testing.T) {
	t.Parallel()
	x := []money.Decimal{money.Int(1), money.Int(2), money.Int(3)}
	y := []money.Decimal{money.Int(3), money.Int(2), money.Int(1)}
	if r, err := dipPearson(x, y); err != nil || r == nil || *r != "-1.000000000" {
		t.Fatal(r, err)
	}
	if r, err := dipPearson(x, []money.Decimal{one, one, one}); err != nil || r != nil {
		t.Fatal("constant return series", err)
	}
}

func TestDipEntryTimingAndSizing(t *testing.T) {
	t.Parallel()
	p, err := parse(synthetic(false), false)
	if err != nil {
		t.Fatal(err)
	}
	const i = 300
	// Equal losses, including a larger SPY pullback. The two latest
	// changes are -0.9, +0.1, exactly RSI 10.
	for _, s := range []string{"GLD", "QQQ", "SPY"} {
		for j, v := range []string{"103", "102", "101.1", "101.2"} {
			p.rows[s][i-4+j].close = money.MustParse(v)
		}
	}
	p.rows["SPY"][i-4].close = money.Int(120)
	d := dipEntry(p, i)
	if d.symbol != "GLD" || d.budget.Sign() <= 0 || d.budget.Cmp(capUSD) > 0 {
		t.Fatal(d)
	}
	p.rows["GLD"][i] = bar{money.Int(1), money.Int(500)}
	p.rows["GLD"][i+1].close = money.Int(2000)
	if dipEntry(p, i) != d {
		t.Fatal("future prices changed the entry")
	}
	p.rows["GLD"][i-1].close = money.MustParse("101.20000000000001")
	if dipEntry(p, i).symbol != "QQQ" {
		t.Fatal("RSI above threshold")
	}
	p.rows["QQQ"][i-1].close = money.Int(100)
	if dipEntry(p, i).symbol != "" || dipEntry(p, 199).symbol != "" {
		t.Fatal("trend or warmup bypass")
	}
	// 24% annualized volatility halves the 12% allocation.
	v := money.MustParse("0.24")
	variance := v.Mul(v).Mul(money.Int(400)).Quo(money.Int(252))
	if dipBudget(variance) != money.MustParse("112.5") || dipBudget(variance.Add(money.MustParse("0.00000000000001"))) != money.MustParse("112.49") ||
		dipBudget(money.Int(0)).Sign() != 0 || dipBudget(money.MustParse("0.001")) != capUSD {
		t.Fatal("vol budget")
	}
}

func TestDipOpenExitAndFloor(t *testing.T) {
	t.Parallel()
	p, err := parse(synthetic(false), false)
	if err != nil {
		t.Fatal(err)
	}
	const i = 300
	for _, hold := range []int{1, 5} {
		b := book(p, 1)
		d := dipPlan{symbol: "GLD", budget: money.MustParse("100.049")}
		if err := dipStep(b, i-1, d, false, false); err != nil || b.sides != 0 {
			t.Fatal("sub-floor entry")
		}
		d.budget = money.MustParse("100.05")
		for j := -2; j <= 5; j++ {
			p.rows["GLD"][i+j].close = money.Int(int64(110 - j))
		}
		p.rows["GLD"][i+hold-1].close = money.Int(120)
		if hold == 5 {
			p.rows["GLD"][i+4].close = money.Int(106)
		}
		for j := 0; j <= hold; j++ {
			if err := dipStep(b, i+j, d, false, false); err != nil {
				t.Fatal(err)
			}
			if j < hold && (b.held != "GLD" || b.sides != 1 || b.units != one) {
				t.Fatal("entry or hold", j)
			}
		}
		if b.held != "" || b.sides != 2 || b.fees != money.MustParse("0.1") || b.cash != money.MustParse("224.9") {
			t.Fatal("exit", hold, b.cash)
		}
	}
}

func TestDipCalendarAndLocks(t *testing.T) {
	t.Parallel()
	tape := synthetic(false)
	for _, mutate := range []func(*Tape){
		func(v *Tape) { v.Route = "other" }, func(v *Tape) { v.Tier3Locked = false },
		func(v *Tape) { v.Source = "other" }, func(v *Tape) { v.Sessions[len(v.Sessions)-1] = end },
	} {
		bad := tape
		mutate(&bad)
		if _, err := ReplayETFMeanReversion(bad); err == nil {
			t.Fatal("accepted invalid tape")
		}
	}
}

func TestDipGapExit(t *testing.T) {
	t.Parallel()
	p, err := parse(synthetic(false), false)
	if err != nil {
		t.Fatal(err)
	}
	const i = 300
	for _, hold := range []int{1, 2, 5} {
		b := book(p, 1)
		d := dipPlan{symbol: "GLD", budget: money.MustParse("100.05")}
		for j := -2; j <= 5; j++ {
			p.rows["GLD"][i+j] = bar{money.Int(100), money.Int(int64(110 - j))}
		}
		if hold == 1 {
			p.rows["GLD"][i].close = money.Int(120)
		}
		p.rows["GLD"][i+hold].open = money.Int(9)
		for j := 0; j <= hold; j++ {
			if err := dipStep(b, i+j, d, false, hold == 2 && j == hold); err != nil {
				t.Errorf("hold %d open %d: %v", hold, j, err)
				break
			}
		}
		if b.held != "" || b.sides != 2 || !b.units.IsZero() || b.cash != money.MustParse("133.9455") ||
			b.fees != money.MustParse("0.0545") {
			t.Errorf("hold %d: held %q, cash %s, costs %s", hold, b.held, b.cash, b.fees)
		}
	}
}
