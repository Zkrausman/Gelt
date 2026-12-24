//go:build batch23_trainval

package barbell500

import (
	"encoding/json"
	"math/big"
	"os/exec"
	"testing"

	"gelt/internal/money"
)

// Authenticate the exact report and airlocked Batch 11 inputs before deriving
// the center vectors with the original Fraction simulator. Only the process
// pipe carries bars. The published six-place statistics are a secondary check.
const batch23Oracle = `
import hashlib, json, os, sys
sys.path.insert(0, os.getcwd())
from research.campaigns import batch23_btcgate_invvol_trainval as trial
from research.campaigns import batch11_orthogonal_bench_trainval as reader
b, require = reader.b, reader.require
sys.addaudithook(b.offline)
with open("docs/research/batch23-btcgate-invvol.json", "rb") as f:
    raw = f.read()
require(hashlib.sha256(raw).hexdigest() == "1749781497d51d4b90699cc338ed360dbfbc0cb14481663093da4374ce96e096", "report")
report = json.loads(raw)
pins = report["inputs"]
require(b.END == 1757548800 and b.b8.MACRO == "trainval-macro-etf-6-1d"
        and b.VENUES == ("coinbase", "alpaca") and str(b.b7.BASE) == pins["root"]
        and pins["macro"] == b.b8.PIN and pins["sessions"] == b.b8.SESSION_PIN
        and pins["crypto"] == json.loads(json.dumps(reader.PINS))
        and all(pins["source"][v] == b.b7.PINS[f"trainval-{v}-1d"][0] for v in b.VENUES), "pin drift")
macro, panels = reader.inputs()
sessions = trial.prior.aligned(macro, panels)
_, picks = trial.prior.fund_plan(macro, sessions, trial.prior.CENTER[1])
def tape(source, panel):
    return dict(source=source, tier3_locked=True, route="ROUTE_SHADOW_ONLY",
                sessions=[r["ts"] for r in next(iter(panel.values()))],
                bars={s:[[r["o"],r["c"]] for r in rows] for s,rows in panel.items()})
cases = []
for venue, panel in panels.items():
    choices = trial.spot_choices(panel)
    signals = trial.prior.signals(panel, b.DATES, trial.prior.CENTER[0])
    for lag in (0, 1):
        frames = list(trial.frames(macro, panel, sessions, b.DATES, picks, choices, lag))
        for stress in (1, 2, 3):
            spot, _ = trial.base.replay(panel, b.DATES, [signals.get(t) for t in b.DATES],
                            [trial.F(1)]*len(b.DATES), b.DATES, stress, lag, spot=True)
            funds, _ = trial.base.replay(macro, sessions, picks, [trial.F(1)]*len(sessions), b.DATES, stress, lag)
            path, books, events, allocation, _ = trial.simulate(frames, stress, lag, None, 20, trial.risk_schedule(funds,spot))
            metrics = trial.base.stats(path)
            ref = next(x for x in report["cases"] if (x["venue"],x["lag"],x["stress"])==(venue,lag,stress))
            row = ref["grid"][report["centers"]["barbell500_invvol_bounded"]]
            require(trial.prior.display(metrics)==row["metrics"] and allocation==row["allocation"], "oracle drift")
            cases.append(dict(venue=venue, lag=lag, stress=stress, final=str(path[-1]), dd=str(metrics[1]),
                 fees=[str(x.fees) for x in books], switches=[len(x) for x in events],
                 sides=[x.entries*2+x.adds+x.trims for x in books], hard=metrics[2], peak=metrics[3]))
json.dump(dict(tapes={s:tape(s,p) for s,p in {"macro":macro, **panels}.items()}, cases=cases), sys.stdout)
`

func TestBatch23Parity(t *testing.T) {
	cmd := exec.CommandContext(t.Context(), "python3", "-ISB", "-c", batch23Oracle)
	cmd.Dir = "../.."
	cmd.Env = []string{"PATH=/usr/bin:/bin"}
	data, err := cmd.Output()
	if err != nil {
		t.Fatal("pinned Batch 23 oracle failed", err)
	}
	var oracle struct {
		Tapes map[string]Tape
		Cases []struct {
			Venue, Final, DD        string
			Lag, Stress, Hard, Peak int
			Fees                    [2]string
			Sides, Switches         [2]int
		}
	}
	if json.Unmarshal(data, &oracle) != nil || len(oracle.Tapes) != 3 || len(oracle.Cases) != 12 ||
		oracle.Tapes["macro"].Source != "macro" {
		t.Fatal("invalid oracle")
	}
	for _, venue := range []string{"coinbase", "alpaca"} {
		etf, crypto := oracle.Tapes["macro"], oracle.Tapes[venue]
		if crypto.Source != venue {
			t.Fatal("source mismatch")
		}
		for _, lag := range []int{0, 1} {
			var result Result
			if lag == 0 {
				result, err = ReplayWithInvVol(etf, crypto, Audit)
			} else {
				result, err = replayInvVol(etf, crypto, Audit, lag)
			}
			if err != nil || len(result.Runs) != 3 {
				t.Fatal(venue, lag, err)
			}
			matches := 0
			for _, ref := range oracle.Cases {
				if ref.Venue != venue || ref.Lag != lag {
					continue
				}
				matches++
				if ref.Stress != matches {
					t.Fatal("missing or repeated stress tier")
				}
				run := result.Runs[matches-1]
				check := func(name string, got money.Decimal, want string) {
					t.Helper()
					a, ok := new(big.Rat).SetString(got.String())
					b, valid := new(big.Rat).SetString(want)
					if !ok || !valid || a.Cmp(b) != 0 {
						t.Fatalf("%s lag %d tier %d: %s Fraction mismatch", venue, lag, matches, name)
					}
				}
				check("final", run.Final, ref.Final)
				check("max DD", run.MaxDD, ref.DD)
				check("ETF fees", run.Fees[0], ref.Fees[0])
				check("crypto fees", run.Fees[1], ref.Fees[1])
				if run.Stress != int64(matches) || run.Sides != ref.Sides || run.Switches != ref.Switches ||
					len(run.Hard) != ref.Hard || len(run.Peak) != ref.Peak || run.Halted || run.Dust != 0 || len(run.Flattened) != 0 {
					t.Fatal("trade or breaker mismatch", venue, lag, matches)
				}
				t.Logf("%s lag %d tier %d: exact Fraction drift 0.000000", venue, lag, matches)
			}
			if matches != 3 {
				t.Fatal("missing cases")
			}
		}
	}
}
