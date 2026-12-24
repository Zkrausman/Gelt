//go:build batch17_trainval

package barbell500

import (
	"encoding/json"
	"math/big"
	"os/exec"
	"slices"
	"testing"

	"gelt/internal/money"
)

// Use the same pinned, no-follow loader as Batch 17. Authenticate the
// reader's scope against the frozen report before opening the fixed inputs.
// Transfer only open/close tapes over stdout, never to a repository fixture.
const batch17Inputs = `
import json, os, sys
sys.path.insert(0, os.getcwd())
from research.campaigns import batch11_orthogonal_bench_trainval as reader
with open("docs/research/batch17-decorrelation-volcap-bench.json") as f:
    pins = json.load(f)["inputs"]
b = reader.b
reader.require(b.END == 1757548800 and b.b8.MACRO == "trainval-macro-etf-6-1d"
               and set(b.VENUES) == {"coinbase", "alpaca"}
               and pins["macro"] == b.b8.PIN and pins["sessions"] == b.b8.SESSION_PIN
               and pins["venues"] == json.loads(json.dumps(reader.PINS)), "pin drift")
macro, panels = reader.inputs()
def tape(source, panel):
    dates = [r["ts"] for r in next(iter(panel.values()))]
    reader.require(max(dates) < b.END and all(
        [r["ts"] for r in rows] == dates for rows in panel.values()), "calendar")
    return dict(source=source, route="ROUTE_SHADOW_ONLY", tier3_locked=True,
                sessions=dates, bars={s:[[r["o"],r["c"]] for r in rows]
                                      for s,rows in panel.items()})
json.dump({s:tape(s,p) for s,p in {"macro":macro, **panels}.items()}, sys.stdout)
`

func compareBatch17(t *testing.T, run Run, want batch17Row) {
	t.Helper()
	check := func(field string, got money.Decimal, exact string) {
		t.Helper()
		a, ok := new(big.Rat).SetString(got.String())
		b, valid := new(big.Rat).SetString(exact)
		if !ok || !valid || a.Cmp(b) != 0 {
			t.Fatalf("%s stress %d: %s differs from Python Fraction", want.Venue, want.Stress, field)
		}
	}
	check("final", run.Final, want.Final)
	check("net", run.Final.Quo(money.Int(500)).Sub(one), want.Account.Exact["net"])
	check("max_dd", run.MaxDD, want.Account.Exact["max_dd"])
	check("ETF fees", run.Fees[0], want.ETFFees)
	check("crypto fees", run.Fees[1], want.CryptoFees)
	matches := func(got []string, episode batch17Episode) bool {
		return len(got) == episode.Count && slices.Equal(got, episode.Dates)
	}
	if run.Stress != int64(want.Stress) || run.Sides != [2]int{2 * want.ETFTrips, 2 * want.CryptoTrips} ||
		!matches(run.Hard, want.Account.Hard) || !matches(run.Peak, want.Account.Peak) ||
		run.Dust != 0 || run.Halted || len(run.Flattened) != 0 {
		t.Fatalf("%s stress %d: trade or breaker mismatch", want.Venue, want.Stress)
	}
	t.Logf("%s stress %d: exact Fraction parity, drift 0.000000", want.Venue, want.Stress)
}

func TestBatch17Parity(t *testing.T) {
	oracle := batch17Oracle(t)
	cmd := exec.CommandContext(t.Context(), "python3", "-I", "-B", "-c", batch17Inputs)
	cmd.Dir = "../.."
	cmd.Env = []string{"PATH=/usr/bin:/bin"}
	data, err := cmd.Output()
	if err != nil {
		t.Fatal("Batch 17 pinned reader failed", err)
	}
	var tapes map[string]Tape
	if json.Unmarshal(data, &tapes) != nil || len(tapes) != 3 || tapes["macro"].Source != "macro" {
		t.Fatal("invalid Batch 17 panels")
	}
	for _, venue := range []string{"coinbase", "alpaca"} {
		result, err := ReplayWithLowVol(tapes["macro"], tapes[venue], Audit)
		if err != nil || result.Source != venue || !result.Tier3Locked || result.Route != Route || len(result.Runs) != 3 {
			t.Fatal("Batch 17 replay failed", venue, err)
		}
		for i, run := range result.Runs {
			compareBatch17(t, run, oracle[venue][i])
		}
	}
}
