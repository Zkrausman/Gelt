package router

import (
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"math/rand/v2"
	"strconv"
	"strings"
	"time"

	"gelt/internal/lifecycle"
	"gelt/internal/money"
)

// SequenceReport describes synthetic evidence only. Money stays exact until
// the final fixed-scale display. A failure never returns a passing report.
type SequenceReport struct {
	Schema        string `json:"schema"`
	Seed          uint64 `json:"seed"`
	Count         int    `json:"count"`
	CoreBars      int    `json:"core_bars"`
	CapitalBars   int    `json:"capital_bars"`
	Flattened     int    `json:"flatten_to_zero"`
	Recoveries    int    `json:"recoveries"`
	Stale         int    `json:"stale_bars"`
	Rotations     int    `json:"rotations"`
	Breakers      int    `json:"breaker_trips"`
	MaxFunded     int    `json:"max_funded_sleeves"`
	Reserve       string `json:"reserve_usd"`
	Floor         string `json:"owner_btc_floor"`
	OptionsUnlock string `json:"options_live_unlock_usd"`
	LiveAllocated string `json:"live_allocated"`
	Locked        bool   `json:"tier3_locked"`
	Route         string `json:"route"`
	Qualification string `json:"qualification"`
	Violations    int    `json:"violations"`
}

const (
	MaxAuditSequences = 10000
	corePolicy        = `{"schema":"lifecycle.policy.v2","min_oos_days":90,"min_closed_trades":12,
	"min_net_expectancy_bps_2x":"100","max_drawdown_bps":"2500","max_pairwise_corr":"0.6",
	"max_feed_age_seconds":86400,"max_slippage_drift_bps":"10","allocator_mode":"equal_weight",
	"max_strategy_weight":"0.45","min_cash_reserve":"0.10","tier3_locked":true,"cooldown_bars":2}`
)

type sequenceAudit struct {
	report       SequenceReport
	profile      lifecycle.CapitalProfile
	floor        money.Decimal
	observations map[byte]lifecycle.Receipt
	gates        map[string]gateStep
	books        map[rotation][]PaperClose
	transitions  map[capitalInput]capitalStep
	live         money.Decimal
}

var sequenceReasons = map[byte]string{'c': "CUSUM", 'f': "FAST_BREAK", 'd': "DRAWDOWN_BREACH", 's': "SLIPPAGE_DRIFT"}

// AuditSequences runs consecutive, independently replayable PCG streams.
// Share only identical inputs within this invocation. No random state,
// mutable ledger or cache survives the call.
func AuditSequences(seed uint64, count int) (SequenceReport, error) {
	if count < 1 || count > MaxAuditSequences || seed > ^uint64(0)-uint64(count-1) {
		return SequenceReport{}, errors.New("invalid sequence range")
	}
	p := lifecycle.Small500()
	floor := money.MustParse(OwnerBTCFloor)
	if p.Equity != money.Int(500) || p.MaxFunded != 2 || p.Halt != money.Int(425) ||
		p.OptionsUnlock != money.Int(2500) || p.ReserveUSD() != money.Int(50) ||
		p.OptionsLock(money.MustParse("2499.999999999999")) != "OPTIONS_BELOW_UNLOCK" ||
		p.OptionsLock(p.OptionsUnlock) != lifecycle.ErrTier3.Error() || floor.String() != "0.000207247" {
		return SequenceReport{}, errors.New("unexpected small500 safety envelope")
	}
	a := sequenceAudit{profile: p, floor: floor, gates: make(map[string]gateStep),
		observations: make(map[byte]lifecycle.Receipt), books: make(map[rotation][]PaperClose),
		report: SequenceReport{Schema: "gelt.synthetic.sequence.v1", Seed: seed, Count: count,
			Reserve: p.ReserveUSD().Fixed(2), Floor: floor.String(), OptionsUnlock: p.OptionsUnlock.Fixed(2),
			Locked: true, Route: ShadowOnly, Qualification: "NOT_QUALIFIED"}}
	for i := range count {
		current := seed + uint64(i)
		if err := a.run(current); err != nil {
			return SequenceReport{}, fmt.Errorf("sequence seed %d: %w", current, err)
		}
	}
	a.report.LiveAllocated = a.live.Fixed(2)
	return a.report, nil
}

func (a *sequenceAudit) run(seed uint64) error {
	rng := rand.New(rand.NewPCG(seed, 849)) // #nosec G404 -- deterministic synthetic observations only
	shock := func() string { return string("cfds"[rng.IntN(4)]) }
	first := shock()
	// Interrupt a nearly earned recovery. A later trip must independently
	// revoke eligibility, even if the second detector is the same.
	tape := "h" + first + "hxhh" + shock() + []string{"hh", "hxhh", "xhh"}[rng.IntN(3)]
	qty := money.Int(1 + rng.Int64N(9000000)).Quo(money.Int(1000000000))
	if err := a.core(tape, qty); err != nil {
		return err
	}
	order := rng.Perm(3)
	return a.capital(rotation{out: order[0], waiting: order[1], shock: first[0], below: rng.IntN(2) == 0})
}

// Obtain detector observations from native lifecycle measurements. The
// windows are independent probes, not a fabricated append-only decay log.
func previewObservation(event byte) (lifecycle.Receipt, error) {
	at := time.Date(2024, 2, 1, 0, 0, 0, 0, time.UTC)
	digest := strings.Repeat("a", 64)
	days, change, dd, slip, freshness := 5, "0", "0", "5", "current"
	switch event {
	case 'c':
		days, change = 10, "-0.0175"
	case 'f':
		change = "0.037"
	case 'd':
		dd = "0.25000000000000000001"
	case 's':
		slip = "15.00000000000000000001"
	case 'x':
		freshness = "gap"
	case 'h':
	default:
		return lifecycle.Receipt{}, errors.New("unknown synthetic observation")
	}
	type row = map[string]any
	fleet, err := json.Marshal(row{"Schema": "gelt.synthetic.replay.v1", "Source": row{"Mode": "replay", "SHA256": digest},
		"Fleet": []row{{"strategy_id": cappedLead, "mode": "replay", "Config": digest, "bar_ts": at,
			"trade_from": at.AddDate(0, 0, -30), "Bars": 31, "Freshness": freshness, "Initial": "500",
			"Peak": "500", "Equity": "500", "Drawdown": dd, "Legs": []row{{"Symbol": "BTC/USD"}}}}})
	if err != nil {
		return lifecycle.Receipt{}, err
	}
	var forward []row
	for i := range days {
		forward = append(forward, row{"bar_ts": at.AddDate(0, 0, i+1-days), "return": change, "slippage_bps": "5"})
	}
	evidence, err := json.Marshal([]row{{"strategy_id": cappedLead, "mode": "replay", "rule_digest": digest,
		"bar_ts": at, "shadow_forward_days": 14, "shadow_trades": 15, "oos_days": 90, "closed_trades": 12,
		"net_expectancy_bps_2x": "120", "max_pairwise_corr": "0.19", "realized_slippage_bps": slip, "modeled_slippage_bps": "5",
		"decay": row{"backtest_days": 160, "backtest_end": at.AddDate(0, 0, -days), "backtest_mean": "0",
			"backtest_sigma": "0.01", "forward": forward}}})
	if err != nil {
		return lifecycle.Receipt{}, err
	}
	sim, err := lifecycle.Preview("", []byte(corePolicy), fleet, evidence, at)
	if err != nil {
		return lifecycle.Receipt{}, err
	}
	r := sim.Latest[cappedLead]
	want := sequenceReasons[event]
	switch event {
	case 'h':
		want = "POLICY_PASSED"
	case 'x':
		want = "PROMOTION_FROZEN_STALE_FEED"
	case 'c':
		want = "ALPHA_DECAY"
	}
	if !sim.Snapshot.Locked || r.ID != cappedLead || r.Reason != want || r.To == "live_allocated" ||
		sim.Snapshot.Stages[cappedLead] != r.To || (r.To == "paper_allocated") != (event == 'h') {
		return lifecycle.Receipt{}, fmt.Errorf("unexpected lifecycle observation %c: %s", event, r.Reason)
	}
	return r, nil
}

type gateStep struct {
	history []lifecycle.Receipt
	receipt lifecycle.Receipt
	gate    lifecycle.CappedCoreGate
}

// Submit even the first healthy day's generic paper candidate to the
// stricter gate. Never pre-filter candidates by the expected streak.
func (a *sequenceAudit) gate(prefix, finalDrift string) (gateStep, error) {
	if g, ok := a.gates[prefix]; ok && finalDrift == "" {
		return g, nil
	}
	// Earlier receipts were already constructed on this tape. Reuse their
	// immutable metrics, but still run the gate over the entire history.
	last := len(prefix) - 1
	history := a.gates[prefix[:last]].history
	event := prefix[last]
	r, ok := a.observations[event]
	if !ok {
		var err error
		r, err = previewObservation(event)
		if err != nil {
			return gateStep{}, err
		}
		a.observations[event] = r
	}
	r.At, r.Seq, r.Key = r.At.AddDate(0, 0, last), last+1, strconv.Itoa(last+1)
	r.Metrics = maps.Clone(r.Metrics)
	r.Metrics["bar_unix"] = strconv.FormatInt(r.At.Unix(), 10)
	if finalDrift != "" {
		r.Metrics["slippage_drift_bps"] = finalDrift
	}
	sim := lifecycle.Simulation{Snapshot: lifecycle.Snapshot{Locked: true},
		Committed: history, Latest: map[string]lifecycle.Receipt{cappedLead: r}}
	g, err := sim.CappedCoreReentry(cappedLead, []byte(corePolicy), nil, nil)
	step := gateStep{receipt: r, gate: g}
	if err == nil && finalDrift == "" {
		step.history = append(history[:len(history):len(history)], r)
		a.gates[prefix] = step
	}
	return step, err
}

func (a *sequenceAudit) core(tape string, qty money.Decimal) error {
	etf := money.Int(1)
	book := ledger{Plan{Locked: true, Floor: a.floor, Inventory: units{"BTC": a.floor.Add(qty), "TLT": etf},
		Sleeves: map[string]Sleeve{cappedLead: {Positions: units{"BTC": qty, "TLT": etf}}}}}
	streak, exit := 0, ""
	for i := range len(tape) {
		event := tape[i]
		var drift string
		if i == len(tape)-1 && event == 'h' {
			drift = money.Int(10).Sub(qty).String()
		}
		step, err := a.gate(tape[:i+1], drift)
		if err != nil {
			return fmt.Errorf("core bar %d: %w", i, err)
		}
		r, gate := step.receipt, step.gate
		// As in newLedger, each preview starts halted with the previous
		// inventory. Eligibility must never itself restore a position.
		before := book.Sleeves[cappedLead].Positions
		book.Sleeves[cappedLead] = Sleeve{Action: "HOLD", Route: ShadowOnly, Halt: true, Positions: before}
		if err := book.routeCappedCore(r, gate); err != nil {
			return fmt.Errorf("core bar %d: %w", i, err)
		}
		s := book.Sleeves[cappedLead]
		want := "COOLDOWN"
		reason := sequenceReasons[event]
		switch {
		case reason != "":
			want, exit, streak = "FLATTEN_TO_ZERO", r.Key, 0
			if s.Reason != reason || s.ReceiptKey != exit || !maps.Equal(s.Flattened, before) {
				return fmt.Errorf("core bar %d: incomplete %s exit", i, reason)
			}
			a.report.Flattened++
		case event == 'x':
			streak = 0
			a.report.Stale++
		case exit == "":
			want = "PAPER_ELIGIBLE"
		default:
			streak++
			if streak >= 2 {
				want = "PAPER_ELIGIBLE"
				a.report.Recoveries++
			}
		}
		if gate.Trip != (reason != "") || gate.ExitKey != exit || gate.Eligible != (want == "PAPER_ELIGIBLE") ||
			gate.Healthy != streak || s.Action != want || s.Route != ShadowOnly || !s.Halt || !s.Weight.IsZero() ||
			!book.Locked || book.Floor != a.floor {
			return fmt.Errorf("core bar %d: expected %s after %d clean bars, got %s", i, want, streak, s.Action)
		}
		if exit != "" && (len(s.Positions) != 0 || book.Inventory["BTC"] != a.floor || !book.Inventory["TLT"].IsZero()) ||
			exit == "" && (s.Positions["BTC"] != qty || s.Positions["TLT"] != etf || book.Inventory["BTC"] != a.floor.Add(qty) || book.Inventory["TLT"] != etf) {
			return fmt.Errorf("core bar %d: inventory mismatch", i)
		}
		a.report.CoreBars++
	}
	return nil
}

// The single-leg Small500 book cannot carry a capped-core ledger. Use
// the same first shock on a funded BTC block, then challenge the survivor
// and its replacement immediately above, at or below the breaker.
type rotation struct {
	out, waiting int
	shock        byte
	below        bool
}

// The BTC-only book has no ETF sessions, pending fills or emergencies.
// Key shared transitions by the actual prior holdings and latch, and all
// varying inputs to this day's snapshot. Advance stages a new private book.
type capitalInput struct {
	day, waiting, out int
	shock             byte
	halted            bool
	price, inventory  money.Decimal
	sleeves           [3]paperSleeve
}

type capitalStep struct {
	book  PaperBook
	close PaperClose
}

func (a *sequenceAudit) capital(path rotation) error {
	closes, ok := a.books[path]
	if !ok {
		var book PaperBook
		inventory := a.floor
		prices := []money.Decimal{money.Int(90000), money.Int(90000), money.Int(90000),
			money.MustParse("75000.000000000001"), money.Int(75000), money.Int(90000)}
		if path.below {
			prices[4] = money.MustParse("74999.999999999999")
		}
		if a.transitions == nil {
			a.transitions = make(map[capitalInput]capitalStep)
		}
		for day, price := range prices {
			key := capitalInput{day: day, waiting: path.waiting, price: price, inventory: inventory,
				halted:  book.risk != nil && book.risk.Halted,
				sleeves: [3]paperSleeve{book.sleeves["a"], book.sleeves["b"], book.sleeves["c"]}}
			if day > 0 {
				key.out = path.out
			}
			if day == 1 {
				key.shock = path.shock
			}
			if cached, ok := a.transitions[key]; ok {
				book, inventory = cached.book, cached.close.Inventory["BTC"]
				closes = append(closes, cached.close)
				continue
			}
			s, err := a.snapshot(path, day)
			if err != nil {
				return fmt.Errorf("capital bar %d: %w", day, err)
			}
			marks := map[string]PaperMark{}
			for id := range s.Stages {
				marks[id] = PaperMark{"BTC/USD", price}
			}
			close, err := book.Advance(s, marks, func(i PaperIntent) PaperFill {
				after, asset := inventory.Add(i.Qty), "BTC"
				if i.Side == "sell" {
					after, asset = inventory.Sub(i.Qty), "USD"
				}
				if i.Symbol != "BTC/USD" || i.Side != "sell" && i.Side != "buy" || after.Cmp(a.floor) < 0 {
					return PaperFill{}
				}
				inventory = after
				return PaperFill{PaperIntent: i, Status: "filled", Account: "synthetic-paper", Filled: &i.Qty,
					Price: &price, Fee: &money.Decimal{}, FeeAsset: asset, Available: &after}
			})
			if err != nil {
				return fmt.Errorf("capital bar %d: %w", day, err)
			}
			if inventory != close.Inventory["BTC"] {
				return fmt.Errorf("capital bar %d: inventory differs from fills", day)
			}
			if err := a.checkClose(path, day, price, close); err != nil {
				return fmt.Errorf("capital bar %d: %w", day, err)
			}
			if len(close.Risk.Emergencies) != 0 {
				return errors.New("unexpected emergency on BTC book")
			}
			a.transitions[key] = capitalStep{book, close}
			closes = append(closes, close)
		}
		a.books[path] = closes
	}
	for _, close := range closes {
		funded := 0
		for _, sleeve := range close.Sleeves {
			if sleeve.Stage == "live_allocated" {
				a.live = a.live.Add(sleeve.Weight.Mul(a.profile.Equity))
			}
			if !a.live.IsZero() || sleeve.Stage != "paper_allocated" && sleeve.Stage != "demoted" {
				return lifecycle.ErrTier3
			}
			if !sleeve.Units.IsZero() || !sleeve.Weight.IsZero() {
				funded++
			}
		}
		if funded > 2 {
			return errors.New("unauthorized allocation")
		}
		a.report.MaxFunded = max(a.report.MaxFunded, funded)
		a.report.CapitalBars++
	}
	a.report.Rotations++
	a.report.Breakers++
	return nil
}

func (a *sequenceAudit) snapshot(path rotation, day int) (lifecycle.Snapshot, error) {
	s := lifecycle.Snapshot{Schema: "gelt.lifecycle.snapshot.v1", Mode: "replay", Policy: "lifecycle.policy.v2",
		Generated: time.Date(2024, 2, 1+day, 0, 0, 0, 0, time.UTC), Capital: &a.profile, Locked: true, Stages: map[string]string{}}
	latest := map[string]lifecycle.Receipt{}
	for n, id := range []string{"a", "b", "c"} {
		seq := 3*day + n + 1
		r := lifecycle.Receipt{ID: id, Seq: seq, Key: strconv.Itoa(seq), At: s.Generated, Digest: id, Mode: s.Mode,
			Policy: s.Policy, From: "paper_allocated", To: "paper_allocated", Reason: "HOLD",
			Metrics: map[string]string{"net_expectancy_bps_2x": "120"}}
		if n == path.waiting {
			r.Metrics["net_expectancy_bps_2x"] = "119.999999999999999999"
		}
		switch {
		case day == 0:
			r.From, r.Reason = "shadow_active", "POLICY_PASSED"
		case n == path.out && day == 1:
			r.To, r.Reason = "demoted", a.observations[path.shock].Reason
		case n == path.out:
			r.From, r.To = "demoted", "demoted"
		}
		latest[id], s.Stages[id] = r, r.To
		s.Recent = append(s.Recent, r)
	}
	var err error
	s.Allocations, s.Cash, err = lifecycle.Concentrated(a.profile, latest)
	if err != nil {
		return s, err
	}
	if !s.Locked || len(s.Allocations) != 2 || s.Cash.Mul(a.profile.Equity) != money.Int(50) {
		return s, errors.New("invalid concentrated budget")
	}
	for n, r := range s.Recent {
		if r.To == "live_allocated" || s.Stages[r.ID] != r.To {
			return s, lifecycle.ErrTier3
		}
		excluded := n == path.waiting && day == 0 || n == path.out && day > 0
		if excluded && !s.Allocations[r.ID].IsZero() || !excluded && s.Allocations[r.ID].Mul(a.profile.Equity) != money.Int(225) {
			return s, errors.New("incorrect concentrated ranking")
		}
	}
	return s, nil
}

func (a *sequenceAudit) checkClose(path rotation, day int, price money.Decimal, close PaperClose) error {
	// Each $225 block buys exactly 0.0025 BTC. No same-bar reuse,
	// rounding tolerance, fee assumption beyond this fixture or owner P&L.
	block, weight := money.MustParse("0.0025"), money.MustParse("0.45")
	cash, total := money.Int(50), block.Add(block)
	if day == 1 {
		cash, total = money.Int(275), block
	}
	if day >= 4 {
		cash, total = money.Int(425), money.Int(0)
		if path.below {
			cash = money.MustParse("424.999999999999995")
		}
	}
	r := close.Risk
	if r == nil || r.Halted != (day >= 4) || r.OptionsLock != "OPTIONS_BELOW_UNLOCK" ||
		!r.Reserved.IsZero() || r.Cash != cash || r.Cash.Cmp(money.Int(50)) < 0 || r.Equity != cash.Add(total.Mul(price)) ||
		close.Inventory["BTC"] != a.floor.Add(total) || len(close.Sleeves) != 3 || len(close.Fills) != [6]int{2, 1, 1, 0, 2, 0}[day] {
		return errors.New("breaker, cash, options lock or inventory mismatch")
	}
	for n, id := range []string{"a", "b", "c"} {
		s, ok := close.Sleeves[id]
		held := day < 4 && (n != path.out || day == 0) && (n != path.waiting || day >= 2)
		if !ok || s.Pending != nil || s.Reserved != nil || s.Flatten || s.Halt == held ||
			held && (s.Units != block || s.Weight != weight) || !held && (!s.Units.IsZero() || !s.Weight.IsZero()) {
			return fmt.Errorf("unexpected funding or incomplete exit for %s", id)
		}
	}
	return nil
}
