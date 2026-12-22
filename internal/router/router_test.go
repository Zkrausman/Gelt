package router

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"

	"gelt/internal/lifecycle"
	"gelt/internal/money"
)

const fixture = `{"inventory":{"BTC":"0.300207247","ETH":"2"},"sleeves":{
 "a":{"rule_digest":"one","units":{"BTC":"0.1","ETH":"1.25"}},
 "b":{"rule_digest":"two","units":{"BTC":"0.2","ETH":"0.75"}}}}`

func simulation() lifecycle.Simulation {
	snap := lifecycle.Snapshot{Schema: "gelt.lifecycle.snapshot.v1", Mode: "replay", Policy: "lifecycle.policy.v2", Locked: true,
		Stages: map[string]string{"a": "demoted", "b": "paper_allocated"}, Allocations: map[string]money.Decimal{"b": money.MustParse("0.45")}, Cash: money.MustParse("0.55")}
	return lifecycle.Simulation{Snapshot: snap, Latest: map[string]lifecycle.Receipt{
		"a": {ID: "a", Seq: 1, Key: "key1", Mode: snap.Mode, Policy: snap.Policy, Digest: "one", From: "paper_allocated", To: "demoted", Reason: "ALPHA_DECAY"},
		"b": {ID: "b", Seq: 2, Key: "key2", Mode: snap.Mode, Policy: snap.Policy, Digest: "two", From: "shadow_active", To: "paper_allocated", Reason: "POLICY_PASSED"},
	}}
}

func TestScopedExecution(t *testing.T) {
	for _, origin := range []string{"paper_allocated", "live_allocated"} {
		sim := simulation()
		r := sim.Latest["a"]
		r.From = origin
		sim.Latest["a"] = r
		plan, err := execute(sim, []byte(fixture))
		if err != nil {
			t.Fatal(err)
		}
		a, b := plan.Sleeves["a"], plan.Sleeves["b"]
		if !plan.Locked || a.Route != ShadowOnly || a.Action != "DEMOTE" || !a.Halt || len(a.Positions) != 0 || a.Flattened["BTC"].String() != "0.1" || a.Flattened["ETH"].String() != "1.25" || !a.Weight.IsZero() {
			t.Fatal(a)
		}
		if b.Route != Paper || b.Action != "PROMOTE" || b.Weight.String() != "0.45" || b.Halt || b.Positions["BTC"].String() != "0.2" || b.Positions["ETH"].String() != "0.75" {
			t.Fatal(b)
		}
		if plan.Inventory["BTC"].Sub(b.Positions["BTC"]).String() != OwnerBTCFloor || plan.Inventory["ETH"] != b.Positions["ETH"] {
			t.Fatal(plan)
		}
	}
}

func TestAtomicRejection(t *testing.T) {
	for _, change := range [][2]string{
		{"0.300207247", "0.3002072469999999999999"}, {`"ETH":"2"`, `"ETH":"1.99"`}, {"0.1", "-0.1"}, {"two", "one"},
		{`"a":`, `"c":`}, {`"BTC":"0.1"`, `"BTC":"1","BTC":"0.1"`}, {`"ETH":"2"`, `"ETH":"2","owner_grant_digest":"x"`},
	} {
		if plan, err := execute(simulation(), []byte(strings.Replace(fixture, change[0], change[1], 1))); err == nil || plan.Sleeves != nil {
			t.Fatal(change, plan, err)
		}
	}
	sim := simulation()
	l, err := newLedger([]byte(fixture), sim)
	if err != nil {
		t.Fatal(err)
	}
	if err = l.ApplyAllocation("a", money.MustParse("0.4")); err != nil {
		t.Fatal(err)
	}
	l.Inventory["BTC"] = money.MustParse(OwnerBTCFloor)
	before, err := json.Marshal(l)
	if err != nil {
		t.Fatal(err)
	}
	if err = l.FlattenSleeveToZero("a"); err == nil {
		t.Fatal("reserved BTC consumed")
	}
	after, err := json.Marshal(l)
	if err != nil || !bytes.Equal(before, after) {
		t.Fatal("partial flatten", err)
	}
	sim.Snapshot.Locked = false
	if _, err := execute(sim, []byte(fixture)); !errors.Is(err, lifecycle.ErrTier3) {
		t.Fatal(err)
	}
	sim.Snapshot.Locked = true
	r := sim.Latest["b"]
	r.From, r.To = "paper_allocated", "live_allocated"
	sim.Latest["b"] = r
	sim.Snapshot.Stages["b"] = r.To
	if plan, err := execute(sim, []byte(fixture)); !errors.Is(err, lifecycle.ErrTier3) || plan.Sleeves != nil {
		t.Fatal(plan, err)
	}
}

func TestHoldAndCommittedDemotion(t *testing.T) {
	for _, old := range []bool{true, false} {
		sim := simulation()
		if old {
			sim.PriorSeq = 2
		} else {
			for id, r := range sim.Latest {
				r.From, r.Reason = r.To, "HOLD"
				sim.Latest[id] = r
			}
		}
		plan, err := execute(sim, []byte(fixture))
		if err != nil {
			t.Fatal(err)
		}
		a, b := plan.Sleeves["a"], plan.Sleeves["b"]
		if !a.Halt || a.Route != ShadowOnly || !a.Weight.IsZero() || a.Action != "DEMOTE" || len(a.Positions) != 0 || a.Flattened["BTC"].String() != "0.1" || a.Flattened["ETH"].String() != "1.25" {
			t.Fatal(a)
		}
		if b.Route != ShadowOnly || !b.Halt || !b.Weight.IsZero() || b.Action != "HOLD" || len(b.Positions) != 2 {
			t.Fatal(b)
		}
		if plan.Inventory["BTC"].String() != "0.200207247" || plan.Inventory["ETH"].String() != "0.75" {
			t.Fatal(plan)
		}
		// The same history with a reconciled ledger must not flatten twice.
		var p portfolio
		if err := json.Unmarshal([]byte(fixture), &p); err != nil {
			t.Fatal(err)
		}
		p.Inventory = plan.Inventory
		p.Sleeves["a"] = position{Digest: "one", Units: units{"BTC": money.Int(0)}}
		raw, err := json.Marshal(p)
		if err != nil {
			t.Fatal(err)
		}
		replay, err := execute(sim, raw)
		if err != nil || replay.Sleeves["a"].Action != "HOLD" || replay.Sleeves["a"].Flattened != nil || replay.Inventory["BTC"] != plan.Inventory["BTC"] {
			t.Fatal(replay, err)
		}
	}
}

func TestWholeBatchBeyondRecentWindow(t *testing.T) {
	sim := simulation()
	p := portfolio{Inventory: units{"BTC": money.MustParse("0.300207247")}, Sleeves: map[string]position{}}
	sim.Snapshot.Stages = map[string]string{}
	sim.Snapshot.Allocations = nil
	sim.Snapshot.Cash = money.Int(1)
	sim.Latest = map[string]lifecycle.Receipt{}
	for i := range 30 {
		id := fmt.Sprint(i)
		r := lifecycle.Receipt{ID: id, Seq: i + 1, Key: id, Digest: id, Mode: "replay", Policy: sim.Snapshot.Policy, From: "paper_allocated", To: "demoted", Reason: "FAST_BREAK"}
		sim.Latest[id] = r
		sim.Snapshot.Stages[id] = r.To
		if i >= 10 {
			sim.Snapshot.Recent = append(sim.Snapshot.Recent, r)
		}
		p.Sleeves[id] = position{Digest: id, Units: units{"BTC": money.MustParse("0.01")}}
	}
	raw, err := json.Marshal(p)
	if err != nil {
		t.Fatal(err)
	}
	plan, err := execute(sim, raw)
	if err != nil || len(plan.Sleeves) != 30 || plan.Inventory["BTC"].String() != OwnerBTCFloor {
		t.Fatal(plan, err)
	}
}
