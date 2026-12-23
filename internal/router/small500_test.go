package router

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"testing"
	"time"

	"gelt/internal/lifecycle"
	"gelt/internal/money"
)

var friday = time.Date(2026, 1, 9, 14, 0, 0, 0, time.UTC)

type model500 struct {
	book      PaperBook
	frames    []capitalFrame
	history   []lifecycle.Receipt
	inventory units
}

func (m *model500) step(t *testing.T, at time.Time, marks map[string]PaperMark, changes map[string]string, skip bool) PaperClose {
	t.Helper()
	c := lifecycle.Small500()
	s := lifecycle.Snapshot{Schema: "gelt.lifecycle.snapshot.v1", Mode: "replay", Policy: "lifecycle.policy.v2", Generated: at, Locked: true, Stages: map[string]string{}, Capital: &c}
	latest := map[string]lifecycle.Receipt{}
	for _, id := range slices.Sorted(maps.Keys(marks)) {
		from := m.book.sleeves[id].Stage
		if from == "" {
			from = "shadow_active"
		}
		seq := len(m.history) + len(s.Recent) + 1
		r := lifecycle.Receipt{ID: id, Mode: s.Mode, Policy: s.Policy, Seq: seq, Key: fmt.Sprint(seq), Digest: id, At: at, From: from, To: from, Reason: "HOLD", Metrics: map[string]string{"net_expectancy_bps_2x": "100"}}
		switch changes[id] {
		case "enter":
			r.To, r.Reason = "paper_allocated", "POLICY_PASSED"
		case "reset":
			r.To, r.Reason = "shadow_active", "COOLDOWN_COMPLETE"
		case "lead":
			r.Metrics["net_expectancy_bps_2x"] = "120"
		case "":
		default:
			r.To, r.Reason = "demoted", changes[id]
		}
		s.Stages[id], latest[id] = r.To, r
		s.Recent = append(s.Recent, r)
	}
	var err error
	s.Allocations, s.Cash, err = lifecycle.Concentrated(c, latest)
	if err != nil {
		t.Fatal(err)
	}
	if m.inventory == nil {
		m.inventory = units{"BTC": money.MustParse(OwnerBTCFloor)}
	}
	out, err := m.book.Advance(s, marks, func(i PaperIntent) PaperFill {
		if skip {
			return PaperFill{}
		}
		var price money.Decimal
		for _, mark := range marks {
			if mark.Symbol == i.Symbol {
				price = mark.Price
			}
		}
		key := baseAsset(i.Symbol)
		asset := key
		delta := i.Qty
		if i.Side == "sell" {
			asset = "USD"
			delta = money.Int(0).Sub(delta)
		}
		if !validMark(i.Symbol, nil) {
			asset = "USD"
		}
		after := m.inventory[key].Add(delta)
		m.inventory[key] = after
		return PaperFill{PaperIntent: i, Status: "filled", Account: "synthetic-paper", Filled: &i.Qty, Price: &price, Fee: &money.Decimal{}, FeeAsset: asset, Available: &after}
	})
	if err != nil || out.Risk.Cash.Sub(out.Risk.Reserved).Cmp(money.Int(50)) < 0 || out.Inventory["BTC"].Cmp(money.MustParse(OwnerBTCFloor)) < 0 {
		t.Fatal(err, out)
	}
	frame := capitalFrame{At: at, Marks: maps.Clone(marks), Fills: out.Fills}
	var digest string
	if len(m.frames) > 0 {
		digest = m.frames[len(m.frames)-1].Digest
	}
	raw, err := json.Marshal([]any{digest, s, frame.Marks, out})
	if err != nil {
		t.Fatal(err)
	}
	frame.Digest = fmt.Sprintf("%x", sha256.Sum256(raw))
	m.frames = append(m.frames, frame)
	m.history = append(m.history, s.Recent...)
	return out
}

func TestSmall500AccountBoundary(t *testing.T) {
	for _, price := range []string{"375.000000000000000001", "375", "374.999999999999999999", "9.99"} {
		var m model500
		marks := map[string]PaperMark{"a": {"BTC/USD", money.Int(450)}}
		out := m.step(t, friday, marks, map[string]string{"a": "enter"}, false)
		if out.Sleeves["a"].Units != money.Int(1) || out.Risk.Cash != money.Int(50) {
			t.Fatal(out)
		}
		marks["a"] = PaperMark{"BTC/USD", money.MustParse(price)}
		out = m.step(t, friday.Add(time.Hour), marks, nil, false)
		want := money.MustParse(price).Cmp(money.Int(375)) <= 0
		if out.Risk.Halted != want || out.Risk.Equity != money.MustParse(price).Add(money.Int(50)) {
			t.Fatal(out.Risk)
		}
		if price == "9.99" {
			if !out.Sleeves["a"].Flatten || len(out.Fills) != 0 {
				t.Fatal("dust lost")
			}
		} else if want != (out.Inventory["BTC"].String() == OwnerBTCFloor) {
			t.Fatal(out)
		}
		marks["a"] = PaperMark{"BTC/USD", money.Int(450)}
		out = m.step(t, friday.Add(2*time.Hour), marks, nil, false)
		if out.Risk.Halted != want || want && out.Inventory["BTC"].String() != OwnerBTCFloor {
			t.Fatal(out)
		}
	}
}

func TestSmall500RotationAndPending(t *testing.T) {
	var m model500
	marks := map[string]PaperMark{"a": {"BTC/USD", money.Int(225)}, "b": {"BTC/USD", money.Int(225)}, "c": {"ETH/USD", money.Int(225)}}
	out := m.step(t, friday, marks, map[string]string{"a": "enter", "b": "enter", "c": "enter"}, true)
	if out.Risk.Reserved != money.Int(450) || out.Sleeves["c"].Pending != nil {
		t.Fatal(out)
	}
	old := *out.Sleeves["b"].Pending
	*out.Sleeves["a"].Reserved = money.Int(0)
	out.Sleeves["b"].Pending.ClientID = "corrupted"
	lead := map[string]string{"c": "lead"}
	out = m.step(t, friday.Add(time.Hour), marks, lead, true)
	if out.Risk.Reserved != money.Int(450) || *out.Sleeves["b"].Pending != old || !out.Sleeves["b"].Flatten || out.Sleeves["c"].Pending != nil {
		t.Fatal(out)
	}
	out = m.step(t, friday.Add(2*time.Hour), marks, lead, false)
	if len(out.Fills) != 3 || out.Inventory["BTC"] != money.MustParse("1.000207247") || out.Sleeves["a"].Units != money.Int(1) || !out.Sleeves["c"].Units.IsZero() {
		t.Fatal(out)
	}
	out = m.step(t, friday.Add(3*time.Hour), marks, lead, false)
	if out.Sleeves["c"].Units != money.Int(1) || out.Risk.Cash != money.Int(50) {
		t.Fatal(out)
	}
	marks["a"] = PaperMark{"BTC/USD", money.Int(150)}
	marks["b"] = marks["a"]
	out = m.step(t, friday.Add(4*time.Hour), marks, lead, true)
	if !out.Risk.Halted || out.Sleeves["a"].Pending.Side != "sell" || out.Sleeves["c"].Pending.Side != "sell" {
		t.Fatal(out)
	}
	out = m.step(t, friday.Add(5*time.Hour), marks, lead, false)
	if len(out.Fills) != 2 || out.Inventory["BTC"].String() != OwnerBTCFloor || out.Risk.Cash != money.Int(425) {
		t.Fatal(out)
	}
}

func TestSmall500ETFReplay(t *testing.T) {
	marks := map[string]PaperMark{"a": {"SPY/ETF", money.Int(225)}, "b": {"QQQ/ETF", money.Int(225)}}
	var m model500
	both := func(reason string) map[string]string { return map[string]string{"a": reason, "b": reason} }
	m.step(t, friday, marks, both("enter"), false)
	out := m.step(t, friday.Add(time.Hour), marks, both("FAST_BREAK"), false)
	if len(out.Fills) != 2 || out.Risk.ETFGuard != PDTGuard || len(out.Risk.Emergencies) != 2 {
		t.Fatal(out)
	}
	out.Risk.Emergencies[0] = "1990-01-01"
	m.step(t, friday.Add(2*time.Hour), marks, both("reset"), false)
	out = m.step(t, friday.AddDate(0, 0, 6), marks, both("enter"), false)
	if len(out.Fills) != 0 || out.Risk.ETFGuard != PDTGuard {
		t.Fatal(out)
	}
	// Restore exclusively from complete, bound synthetic evidence.
	c := lifecycle.Small500()
	sim := lifecycle.Simulation{Committed: m.history, Latest: map[string]lifecycle.Receipt{}, Symbols: map[string]string{"a": "SPY/ETF", "b": "QQQ/ETF"}}
	for _, r := range m.history {
		sim.Latest[r.ID] = r
	}
	sim.Snapshot = lifecycle.Snapshot{Schema: "gelt.lifecycle.snapshot.v1", Mode: "replay", Policy: "lifecycle.policy.v2", Generated: friday.AddDate(0, 0, 6), Locked: true, Stages: map[string]string{"a": "paper_allocated", "b": "paper_allocated"}, Capital: &c}
	sim.Snapshot.Allocations, sim.Snapshot.Cash, _ = lifecycle.Concentrated(c, sim.Latest)
	raw, _ := json.Marshal(capitalTape{Calendar, m.frames})
	plan, err := execute(sim, raw)
	if err != nil || plan.MockPaper.Risk.ETFGuard != PDTGuard || len(plan.MockPaper.Fills) != 0 {
		t.Fatal(plan, err)
	}
	m.frames[1].Fills = map[string]PaperFill{}
	raw, _ = json.Marshal(capitalTape{Calendar, m.frames})
	if bad, err := execute(sim, raw); err == nil || bad.MockPaper != nil {
		t.Fatal("accepted missing exit evidence")
	}
	out = m.step(t, friday.AddDate(0, 0, 7), marks, nil, false)
	if len(out.Fills) != 2 || out.Risk.ETFGuard != "" {
		t.Fatal(out)
	}
}

func TestSmall500RoutineOvernight(t *testing.T) {
	var m model500
	marks := map[string]PaperMark{"a": {"SPY/ETF", money.Int(450)}}
	m.step(t, friday, marks, map[string]string{"a": "enter"}, false)
	out := m.step(t, friday.Add(time.Hour), marks, map[string]string{"a": "ALPHA_DECAY"}, false)
	if !out.Sleeves["a"].Flatten || len(out.Fills) != 0 {
		t.Fatal(out)
	}
	out = m.step(t, friday.AddDate(0, 0, 1), marks, nil, false)
	if len(out.Fills) != 0 {
		t.Fatal(out)
	}
	out = m.step(t, friday.AddDate(0, 0, 3), marks, nil, false)
	if len(out.Fills) != 1 || len(out.Risk.Emergencies) != 0 || out.Risk.Cash != money.Int(500) {
		t.Fatal(out)
	}
}

func TestSmall500Dust(t *testing.T) {
	c := lifecycle.Small500()
	for symbol, min := range map[string]int64{"BTC/USD": 150, "SPY/ETF": 100} {
		for _, delta := range []string{"-0.000000001", "0"} {
			p := paperTarget{profile: &c, mark: PaperMark{symbol, money.Int(1)}, paperSleeve: paperSleeve{Symbol: symbol}}
			if err := p.buyBlock(money.MustParse("0.45"), money.Int(min).Add(money.MustParse(delta))); err != nil || (p.Pending != nil) != (delta == "0") {
				t.Fatal(symbol, delta, p.Pending, err)
			}
		}
	}
}

func TestSmall500AtomicBlocksAndFees(t *testing.T) {
	c := lifecycle.Small500()
	s, marks := paperBar(0)
	s.Generated = friday
	s.Capital = &c
	for j := range s.Recent {
		s.Recent[j].At = friday
	}
	var book PaperBook
	// One extra decimal place must reject the entire grant before lookup.
	a := money.MustParse("0.45000000000000000001")
	s.Allocations["a"], s.Allocations["b"] = a, money.MustParse("0.9").Sub(a)
	if _, err := book.Advance(s, marks, func(PaperIntent) PaperFill { t.Fatal("released invalid grant"); return PaperFill{} }); err == nil || book.seq != 0 {
		t.Fatal(err)
	}
	s.Allocations["a"], s.Allocations["b"] = money.MustParse("0.45"), money.MustParse("0.45")
	floor := money.MustParse(OwnerBTCFloor)
	net := money.MustParse("0.0004975")
	reads := 0
	out, err := book.Advance(s, marks, func(i PaperIntent) PaperFill {
		reads++
		if i.Qty != money.MustParse("0.0005") {
			t.Fatal(i)
		}
		f := paperEvidence(i, floor.Add(net))
		if reads == 2 {
			high := money.MustParse("450000.000000000001")
			f.Price = &high
			both := floor.Add(net).Add(net)
			f.Available = &both
		}
		return f
	})
	if err != nil || out.Inventory["BTC"] != floor.Add(net) || out.Risk.Cash != money.Int(275) || out.Risk.Reserved != money.Int(225) || out.Sleeves["b"].Pending == nil {
		t.Fatal(out, err)
	}
}

func TestSmall500NoMicroTrimOrOvernightBreakerDelay(t *testing.T) {
	var m model500
	marks := map[string]PaperMark{"a": {"SPY/ETF", money.Int(450)}}
	m.step(t, friday, marks, map[string]string{"a": "enter"}, false)
	marks["a"] = PaperMark{"SPY/ETF", money.MustParse("425.00000001")}
	out := m.step(t, friday.Add(time.Hour), marks, nil, false)
	if len(out.Fills) != 0 || out.Sleeves["a"].Units != money.Int(1) {
		t.Fatal(out)
	}
	marks["a"] = PaperMark{"SPY/ETF", money.Int(375)}
	out = m.step(t, friday.Add(2*time.Hour), marks, nil, false)
	if !out.Risk.Halted || out.Risk.Cash != money.Int(425) || len(out.Risk.Emergencies) != 1 || !out.Sleeves["a"].Units.IsZero() {
		t.Fatal(out)
	}
}

func TestSmall500SingleToDoubleBlock(t *testing.T) {
	var m model500
	marks := map[string]PaperMark{"a": {"BTC/USD", money.Int(450)}, "b": {"ETH/USD", money.Int(225)}}
	m.step(t, friday, marks, map[string]string{"a": "enter"}, false)
	out := m.step(t, friday.Add(time.Hour), marks, map[string]string{"b": "enter"}, false)
	if out.Risk.Cash != money.Int(500) || len(out.Fills) != 1 || out.Inventory["BTC"].String() != OwnerBTCFloor {
		t.Fatal(out)
	}
	out = m.step(t, friday.Add(2*time.Hour), marks, nil, false)
	if out.Risk.Cash != money.Int(50) || len(out.Fills) != 2 || out.Sleeves["a"].Units != money.MustParse("0.5") || out.Sleeves["b"].Units != money.Int(1) {
		t.Fatal(out)
	}
}

func TestSmall500EmergencyPreservesSibling(t *testing.T) {
	var m model500
	marks := map[string]PaperMark{"a": {"BTC/USD", money.Int(225)}, "b": {"BTC/USD", money.Int(225)}}
	before := m.step(t, friday, marks, map[string]string{"a": "enter", "b": "enter"}, false)
	after := m.step(t, friday.Add(time.Hour), marks, map[string]string{"a": "FAST_BREAK"}, false)
	if len(after.Fills) != 1 || after.Inventory["BTC"] != money.MustParse("1.000207247") || before.Sleeves["b"] != after.Sleeves["b"] || !after.Sleeves["a"].Units.IsZero() {
		t.Fatal(after)
	}
}
