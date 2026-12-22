package router

import (
	"cmp"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"math/rand/v2"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"gelt/internal/lifecycle"
)

type oracleRow map[string]any
type shock struct {
	Reason, Return, Drawdown, Slip, Health, Origin, Target, Grant string
	Days, Forward, Trades                                         int
}

var oracleEpoch = time.Date(2025, 1, 1, 0, 0, 0, 0, time.UTC)

func oracleJSON(t *testing.T, v any) []byte {
	raw, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

func oracleBar(t *testing.T, day int, events []shock, order []int) ([]byte, []byte, time.Time) {
	at := oracleEpoch.AddDate(0, 0, day)
	var fleet, evidence []oracleRow
	for _, i := range order {
		x := events[i]
		id := "abcde"[i : i+1]
		digest := strings.Repeat(id, 64)
		x.Health, x.Drawdown, x.Slip = cmp.Or(x.Health, "current"), cmp.Or(x.Drawdown, "0"), cmp.Or(x.Slip, "5")
		x.Forward, x.Trades = cmp.Or(x.Forward, 14), cmp.Or(x.Trades, 15)
		fleet = append(fleet, oracleRow{"strategy_id": id, "mode": "replay", "bar_ts": at, "Config": digest, "trade_from": oracleEpoch.AddDate(0, 0, -30),
			"Initial": "100", "Peak": "100", "Equity": "100", "Drawdown": x.Drawdown, "Bars": 31 + day, "Legs": []oracleRow{{"Symbol": "BTC/USD"}}, "Freshness": x.Health})
		e := oracleRow{"strategy_id": id, "mode": "replay", "bar_ts": at, "rule_digest": digest, "initial_stage": x.Origin, "target_stage": x.Target,
			"shadow_forward_days": x.Forward, "shadow_trades": x.Trades, "oos_days": 90, "closed_trades": 12, "net_expectancy_bps_2x": "120",
			"max_pairwise_corr": "0.19", "realized_slippage_bps": x.Slip, "modeled_slippage_bps": "5"}
		if x.Grant != "" {
			e["owner_grant_digest"] = x.Grant
		}
		if x.Days > 0 {
			var path []oracleRow
			for j := range x.Days {
				path = append(path, oracleRow{"bar_ts": at.AddDate(0, 0, j+1-x.Days), "return": x.Return, "slippage_bps": "5"})
			}
			e["decay"] = oracleRow{"backtest_days": 160, "backtest_end": at.AddDate(0, 0, -x.Days), "backtest_mean": "0", "backtest_sigma": "0.01", "forward": path}
		}
		evidence = append(evidence, e)
	}
	return oracleJSON(t, oracleRow{"Schema": "gelt.synthetic.replay.v1", "Source": oracleRow{"Mode": "replay", "SHA256": strings.Repeat("f", 64)}, "Fleet": fleet}), oracleJSON(t, evidence), at
}

// Inventory is counted independently in billionths of BTC, weights in 1e-8 units.
func oracleBook(t *testing.T, n, mask int) []byte {
	sleeves := oracleRow{}
	btc := 207247
	for i := range n {
		id := "abcde"[i : i+1]
		u := oracleRow{}
		if mask&(1<<i) != 0 {
			btc += i + 1
			u["BTC"] = fmt.Sprintf("0.%09d", i+1)
		}
		sleeves[id] = oracleRow{"rule_digest": strings.Repeat(id, 64), "units": u}
	}
	return oracleJSON(t, oracleRow{"inventory": oracleRow{"BTC": fmt.Sprintf("0.%09d", btc)}, "sleeves": sleeves})
}

func weightText(ticks int) string {
	return strings.TrimRight(strings.TrimRight(fmt.Sprintf("%d.%08d", ticks/100000000, ticks%100000000), "0"), ".")
}

func oracleCheck(t *testing.T, sim lifecycle.Simulation, plan Plan, mask int, pending map[string]string) {
	t.Helper()
	snap := sim.Snapshot
	if !snap.Locked || !plan.Locked || plan.Floor.String() != "0.000207247" || len(plan.Sleeves) != len(sim.Latest) {
		t.Fatal("lock/floor/coverage", plan)
	}
	n := len(snap.Allocations)
	share := min(60000000, 89999999/max(1, n))
	cash, btc := 100000000, 207247
	for id, r := range sim.Latest {
		i := int(id[0] - 'a')
		s := plan.Sleeves[id]
		weight := 0
		if r.To == "paper_allocated" {
			weight, n = share, n-1
		}
		cash -= weight
		if _, ok := snap.Allocations[id]; ok != (weight > 0) || snap.Allocations[id].String() != weightText(weight) {
			t.Fatal(id, snap.Allocations)
		}
		funded := mask&(1<<i) != 0
		flatten := pending[id] != "" && (funded || r.From != "demoted" && r.To == "demoted")
		promote := !flatten && r.From == "shadow_active" && r.To == "paper_allocated"
		qty := fmt.Sprintf("0.%09d", i+1)
		switch {
		case flatten:
			if s.Action != "DEMOTE" || s.ReceiptKey != pending[id] || len(s.Positions) != 0 || funded && (len(s.Flattened) != 1 || s.Flattened["BTC"].String() != qty) || !funded && len(s.Flattened) != 0 {
				t.Fatal(id, r, s)
			}
		case promote:
			if s.Action != "PROMOTE" || s.Route != "ROUTE_PAPER" || s.Halt || s.Weight != snap.Allocations[id] || pending[id] != "" && s.ZeroBefore != r.Key {
				t.Fatal(id, s)
			}
		default:
			if s.Action != "HOLD" || s.Flattened != nil {
				t.Fatal(id, s)
			}
		}
		if !funded && len(s.Positions) != 0 || !promote && (!s.Halt || s.Route != "ROUTE_SHADOW_ONLY" || !s.Weight.IsZero()) {
			t.Fatal(id, s)
		}
		if !flatten && funded {
			btc += i + 1
			if len(s.Positions) != 1 || s.Positions["BTC"].String() != qty {
				t.Fatal("sibling", id, s)
			}
		}
	}
	if n != 0 || cash < 0 || snap.Cash.String() != weightText(cash) || plan.Inventory["BTC"].String() != strings.TrimRight(fmt.Sprintf("0.%09d", btc), "0") {
		t.Fatal(cash, btc, snap.Cash, plan.Inventory)
	}
}

func TestDemotionOracle(t *testing.T) {
	var v struct {
		Seed     uint64
		Policy   oracleRow
		Breaches []shock
		Gates    [][4]int
	}
	raw, err := os.ReadFile("testdata/router_demotion_vectors.json")
	if err != nil || json.Unmarshal(raw, &v) != nil || len(v.Breaches) != 5 || len(v.Gates) != 6 {
		t.Fatal("goldens", err)
	}
	policy := oracleJSON(t, v.Policy)
	t.Run("origins", func(t *testing.T) {
		dir := t.TempDir()
		f, e, at := oracleBar(t, 0, []shock{{}}, []int{0})
		if n, err := lifecycle.Run(dir, policy, f, e, at); err != nil || n != 1 {
			t.Fatal(n, err)
		}
		for _, x := range v.Breaches {
			for _, tc := range []struct{ history, origin string }{{dir, ""}, {"", "live_allocated"}} {
				history, from := tc.history, cmp.Or(tc.origin, "paper_allocated")
				x.Origin = tc.origin
				f, e, at := oracleBar(t, 0, []shock{x}, []int{0})
				sim, err := lifecycle.Preview(history, policy, f, e, at)
				r := sim.Latest["a"]
				if err != nil || r.From != from || r.To != "demoted" || r.Reason != x.Reason || !r.At.Equal(at) {
					t.Fatal(x, from, r, err)
				}
				book := oracleBook(t, 1, 1)
				p, err := Simulate(history, policy, f, e, at, book)
				if err != nil || p.Sleeves["a"].Reason != x.Reason {
					t.Fatal(x, err, p)
				}
				oracleCheck(t, sim, p, 1, map[string]string{"a": r.Key})
				reserved := strings.Replace(string(book), "0.000207248", "0.000207247", 1)
				if refused, err := execute(sim, []byte(reserved)); err == nil || refused.Sleeves != nil || refused.Inventory != nil {
					t.Fatal("sleeve claimed reserved BTC", refused, err)
				}
			}
		}
	})
	t.Run("interleavings", func(t *testing.T) {
		rng := rand.New(rand.NewPCG(v.Seed, 1)) // #nosec G404 -- reproducible synthetic schedules only
		dir, history := t.TempDir(), ""
		stage := []string{"shadow_active", "shadow_active", "shadow_active", "shadow_active", "shadow_active"}
		clean := make([]int, len(stage))
		pending := map[string]string{}
		for day := range 10 {
			events := make([]shock, len(stage))
			for i, s := range stage {
				switch s {
				case "paper_allocated":
					if day == 1 && i < 2 || day > 1 && rng.IntN(3) == 0 {
						events[i] = v.Breaches[3+rng.IntN(2)]
					}
				case "demoted":
					if day == 2 && i == 0 || day > 4 && rng.IntN(8) == 0 {
						events[i].Health = "halted"
					} else if day > 4 && rng.IntN(4) == 0 {
						events[i].Health = "gap"
					}
				}
			}
			f, e, at := oracleBar(t, day, events, rng.Perm(len(stage)))
			sim, err := lifecycle.Preview(history, policy, f, e, at)
			if err != nil {
				t.Fatal(day, err)
			}
			for i, x := range events {
				id := "abcde"[i : i+1]
				r := sim.Latest[id]
				from := stage[i]
				switch {
				case from == "shadow_active":
					stage[i] = "paper_allocated"
				case x.Reason != "":
					stage[i], pending[id], clean[i] = "demoted", r.Key, 0
				case x.Health == "halted":
					stage[i] = "paused"
				case x.Health == "gap":
					clean[i] = 0
				case from == "demoted":
					clean[i]++
					if clean[i] == 2 {
						stage[i] = "shadow_active"
					}
				}
				if x.Reason != "" && r.Reason != x.Reason || r.From != from || r.To != stage[i] || sim.Snapshot.Stages[id] != stage[i] {
					t.Fatal(day, id, stage[i], r)
				}
			}
			for _, mask := range []int{31, 0, rng.IntN(32)} {
				p, err := execute(sim, oracleBook(t, len(stage), mask))
				if err != nil {
					t.Fatal(day, err)
				}
				oracleCheck(t, sim, p, mask, pending)
			}
			if n, err := lifecycle.Run(dir, policy, f, e, at); err != nil || n != len(stage) {
				t.Fatal(day, n, err)
			}
			history = dir
		}
	})
	for _, g := range v.Gates {
		v.Policy["min_shadow_forward_days"] = g[0]
		f, e, at := oracleBar(t, 0, []shock{{Forward: g[1], Trades: g[2]}}, []int{0})
		p, err := Simulate("", oracleJSON(t, v.Policy), f, e, at, oracleBook(t, 1, 0))
		if err != nil || p.Sleeves["a"].Action != []string{"HOLD", "PROMOTE"}[g[3]] {
			t.Fatal(g, p, err)
		}
	}
	t.Run("tenure", func(t *testing.T) { oracleAge(t, policy) })
}

func oracleAge(t *testing.T, policy []byte) {
	dir := t.TempDir()
	commit := func(day int, health string, want int) {
		f, e, at := oracleBar(t, day, []shock{{Health: health}}, []int{0})
		if n, err := lifecycle.Run(dir, policy, f, e, at); err != nil || n != want {
			t.Fatal(day, n, err)
		}
	}
	commit(0, "current", 1)
	// Model a complete synced suffix after the initial checkpoint. The real
	// restore path verifies every synthetic daily key before crediting day 89.
	file, err := os.OpenFile(filepath.Join(dir, "receipts.jsonl"), os.O_APPEND|os.O_WRONLY, 0) // #nosec G304 -- fixed journal in t.TempDir()
	if err != nil {
		t.Fatal(err)
	}
	for day := 1; day <= 88; day++ {
		at := oracleEpoch.AddDate(0, 0, day)
		r := lifecycle.Receipt{Schema: "gelt.lifecycle.receipt.v1", Seq: day + 1, At: at, ID: "a", Digest: strings.Repeat("a", 64), Mode: "replay", Policy: "lifecycle.policy.v2", From: "paper_allocated", To: "paper_allocated", Reason: "HOLD",
			Metrics: map[string]string{"bar_unix": fmt.Sprint(at.Unix()), "paper_days": fmt.Sprint(day)}}
		r.Key = fmt.Sprintf("%x", sha256.Sum256([]byte(r.ID+at.Format(time.RFC3339)+r.To+r.Digest)))
		if err := json.NewEncoder(file).Encode(r); err != nil {
			t.Fatal(err)
		}
	}
	if err := file.Close(); err != nil {
		t.Fatal(err)
	}
	check := func(day, age int, met string) {
		f, e, at := oracleBar(t, day, []shock{{}}, []int{0})
		sim, err := lifecycle.Preview(dir, policy, f, e, at)
		r := sim.Latest["a"]
		if err != nil || r.To != "paper_allocated" || r.Metrics["paper_days"] != fmt.Sprint(age) || r.Metrics["paper_age_met"] != met || r.Metrics["owner_gate_required"] != "1" {
			t.Fatal(day, r, err)
		}
	}
	commit(89, "current", 1)
	check(89, 89, "")
	check(90, 90, "1")
	for _, grant := range []string{"", strings.Repeat("b", 64)} {
		f, e, at := oracleBar(t, 90, []shock{{Target: "live_allocated", Grant: grant}}, []int{0})
		p, err := Simulate(dir, policy, f, e, at, oracleBook(t, 1, 0))
		if !errors.Is(err, lifecycle.ErrTier3) || err.Error() != "TIER3_LOCKED_OWNER_GATE" || p.Sleeves != nil {
			t.Fatal(p, err)
		}
	}
	commit(89, "gap", 0)
	commit(89, "current", 0)
	check(90, 1, "")
}
