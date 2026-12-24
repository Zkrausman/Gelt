package barbell500

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"math/big"
	"os"
	"os/exec"
	"slices"
	"testing"

	"gelt/internal/money"
)

const batch17Digest = "64de1d7730dcfcbe3a469747483b36629915a6e4eec7f821581e61cf77b854b6"

type batch17Episode struct {
	Count int
	Dates []string
}

type batch17Row struct {
	Strategy, Crypto, Venue string
	Lag, Stress             int
	Final                   string `json:"final_usd"`
	ETFTrips                int    `json:"etf_trips"`
	CryptoTrips             int    `json:"crypto_trips"`
	ETFFees                 string `json:"etf_fees_usd"`
	CryptoFees              string `json:"crypto_fees_usd"`
	Account                 struct {
		Exact      map[string]string
		Hard, Peak batch17Episode
	}
}

// Check the frozen oracle even on hosts without the private Train+Val cache.
func batch17Oracle(t *testing.T) map[string][3]batch17Row {
	t.Helper()
	data, err := os.ReadFile("../../docs/research/batch17-decorrelation-volcap-bench.json")
	if err != nil || fmt.Sprintf("%x", sha256.Sum256(data)) != batch17Digest {
		t.Fatal("Batch 17 report pin mismatch", err)
	}
	var report struct {
		Status, Route, Scope string
		Tier3Locked          bool `json:"tier3_locked"`
		HoldoutAccessed      bool `json:"holdout_accessed"`
		Days                 int
		Barbell              []batch17Row
	}
	if json.Unmarshal(data, &report) != nil || report.Status != "NOT_QUALIFIED" ||
		report.Route != Route || report.Scope != "Train+Val" || !report.Tier3Locked ||
		report.HoldoutAccessed || report.Days != (end-start)/day {
		t.Fatal("unexpected Batch 17 scope")
	}
	rows := make(map[string][3]batch17Row)
	for _, r := range report.Barbell {
		if r.Strategy != "macro6_lowvol_60" || r.Crypto != "crypto_55_20_volcap" || r.Lag != 0 {
			continue
		}
		tiers := rows[r.Venue]
		if (r.Venue != "coinbase" && r.Venue != "alpaca") || r.Stress < 1 || r.Stress > 3 || tiers[r.Stress-1].Stress != 0 {
			t.Fatal("unexpected or duplicate Batch 17 scenario")
		}
		tiers[r.Stress-1] = r
		rows[r.Venue] = tiers
	}
	for _, venue := range []string{"coinbase", "alpaca"} {
		for _, r := range rows[venue] {
			if r.Stress == 0 {
				t.Fatal("missing Batch 17 scenario", venue)
			}
		}
	}
	return rows
}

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
	t.Run("PinnedTrainVal", func(t *testing.T) {
		if os.Getenv("GELT_BATCH17_PARITY") != "1" {
			t.Skip("requires approved local Train+Val cache and GELT_BATCH17_PARITY=1")
		}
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
	})
}
