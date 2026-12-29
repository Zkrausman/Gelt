// Package router executes lifecycle decisions only on synthetic sleeve ledgers.
package router

import (
	"encoding/json"
	"errors"
	"maps"
	"regexp"
	"slices"
	"time"

	"gelt/internal/lifecycle"
	"gelt/internal/money"
)

const (
	OwnerBTCFloor = "0.000207247"
	ShadowOnly    = "ROUTE_SHADOW_ONLY"
	Paper         = "ROUTE_PAPER"
)

// ExecutionTarget owns entry permission and inventory together. A flatten
// must halt entries and clear only the named sleeve as one operation.
type ExecutionTarget interface {
	ApplyAllocation(id string, weight money.Decimal) error
	FlattenSleeveToZero(id string) error
}

type units map[string]money.Decimal

type position struct {
	Options    json.RawMessage `json:"options,omitempty"`
	Digest     string          `json:"rule_digest"`
	Units      units           `json:"units"`
	ZeroBefore string          `json:"zero_before,omitempty"`
}

type portfolio struct {
	Inventory units               `json:"inventory"`
	Sleeves   map[string]position `json:"sleeves"`
}

type Sleeve struct {
	CleanBars  int            `json:"healthy_shadow_bars,omitempty"`
	Options    *OptionPreview `json:"options,omitempty"`
	Action     string         `json:"action"`
	Route      string         `json:"route"`
	Halt       bool           `json:"halt_new_entries"`
	Weight     money.Decimal  `json:"weight"`
	Positions  units          `json:"positions"`
	Flattened  units          `json:"flattened,omitempty"`
	ReceiptKey string         `json:"receipt_key,omitempty"`
	Reason     string         `json:"reason_code,omitempty"`
	ZeroBefore string         `json:"zero_before,omitempty"`
}

type Plan struct {
	CloseDigest string            `json:"close_sha256,omitempty"`
	MockPaper   *PaperClose       `json:"mock_paper,omitempty"`
	Schema      string            `json:"schema"`
	Locked      bool              `json:"tier3_locked"`
	Floor       money.Decimal     `json:"owner_btc_floor"`
	Inventory   units             `json:"inventory"`
	Sleeves     map[string]Sleeve `json:"sleeves"`
}

type ledger struct{ Plan }

var asset = regexp.MustCompile("^[A-Z][A-Z0-9]{0,15}$")

func valid(u units) bool {
	if u == nil {
		return false
	}
	for symbol, v := range u {
		if !asset.MatchString(symbol) || !v.Valid() || v.Sign() < 0 {
			return false
		}
	}
	return true
}

// Check all sleeve claims against the same inventory, excluding the owner's
// BTC before any simulated operation. No residual balance belongs to a sleeve.
func newLedger(raw []byte, sim lifecycle.Simulation) (*ledger, error) {
	var p portfolio
	if err := lifecycle.DecodeSimulationInput(raw, &p); err != nil {
		return nil, err
	}
	floor := money.MustParse(OwnerBTCFloor)
	if !valid(p.Inventory) || p.Inventory["BTC"].Cmp(floor) < 0 || len(p.Sleeves) != len(sim.Snapshot.Stages) {
		return nil, errors.New("invalid inventory or missing sleeve")
	}
	free := maps.Clone(p.Inventory)
	free["BTC"] = free["BTC"].Sub(floor)
	if !free["BTC"].Valid() {
		return nil, errors.New("unreserved BTC out of range")
	}
	l := &ledger{Plan{Schema: "gelt.simulated.routes.v1", Locked: true, Floor: floor, Inventory: p.Inventory, Sleeves: map[string]Sleeve{}}}
	for _, id := range slices.Sorted(maps.Keys(p.Sleeves)) {
		pos := p.Sleeves[id]
		r, ok := sim.Latest[id]
		if !ok || id == "" || pos.Digest == "" || pos.Digest != r.Digest || !valid(pos.Units) {
			return nil, errors.New("unbound sleeve positions")
		}
		for symbol, qty := range pos.Units {
			free[symbol] = free[symbol].Sub(qty)
			if !free[symbol].Valid() || free[symbol].Sign() < 0 {
				return nil, errors.New("sleeve exceeds unreserved inventory")
			}
		}
		s := Sleeve{Action: "HOLD", Route: ShadowOnly, Halt: true, Positions: pos.Units, ZeroBefore: pos.ZeroBefore}
		if pos.Options != nil {
			preview, err := previewOptions(sim.Snapshot, r, pos)
			if err != nil {
				return nil, err
			}
			s.Options = preview
		}
		l.Sleeves[id] = s
	}
	return l, nil
}

func (l *ledger) ApplyAllocation(id string, weight money.Decimal) error {
	s, ok := l.Sleeves[id]
	if !ok || !weight.Valid() || weight.Sign() <= 0 || weight.Cmp(money.Int(1)) > 0 {
		return errors.New("invalid simulated allocation")
	}
	s.Action, s.Route, s.Halt, s.Weight = "PROMOTE", Paper, false, weight
	l.Sleeves[id] = s
	return nil
}

func (l *ledger) FlattenSleeveToZero(id string) error {
	s, ok := l.Sleeves[id]
	if !ok {
		return errors.New("unknown sleeve")
	}
	after := maps.Clone(l.Inventory)
	for symbol, qty := range s.Positions {
		after[symbol] = after[symbol].Sub(qty)
	}
	if !valid(after) || after["BTC"].Cmp(l.Floor) < 0 {
		return errors.New("flatten would consume reserved inventory")
	}
	s.Action, s.Route, s.Halt, s.Weight = "DEMOTE", ShadowOnly, true, money.Int(0)
	s.Flattened, s.Positions = s.Positions, units{}
	l.Inventory, l.Sleeves[id] = after, s
	return nil
}

func (s Sleeve) funded() bool {
	for _, n := range s.Positions {
		if n.Sign() > 0 {
			return true
		}
	}
	return false
}

func dispatch(target ExecutionTarget, r lifecycle.Receipt, weight money.Decimal) error {
	switch {
	case r.To == "live_allocated":
		return lifecycle.ErrTier3
	case r.From == "shadow_active" && r.To == "paper_allocated" && r.Reason == "POLICY_PASSED":
		if weight.IsZero() {
			return nil
		}
		return target.ApplyAllocation(r.ID, weight)
	case r.To == "demoted" && (r.From == "paper_allocated" || r.From == "live_allocated" || r.From == "demoted"):
		return target.FlattenSleeveToZero(r.ID)
	case r.From == "live_allocated":
		return lifecycle.ErrTier3
	}
	return nil
}

// Simulate owns a private ledger for the entire batch. No partially applied
// plan escapes on failure. Historical promotions are never replayed on HOLD.
func Simulate(dir string, policy, fleet, evidence []byte, at time.Time, positions []byte) (Plan, error) {
	return SimulateWithHistory(nil, dir, policy, fleet, evidence, at, positions)
}

// SimulateWithHistory shares verified receipt decoding with the following
// commit. Each preview still evaluates the pre-commit state on a fresh ledger.
func SimulateWithHistory(history *lifecycle.ReplayHistory, dir string, policy, fleet, evidence []byte, at time.Time, positions []byte) (Plan, error) {
	sim, err := history.Preview(dir, policy, fleet, evidence, at)
	if err != nil {
		return Plan{}, err
	}
	var gates map[string]lifecycle.CappedCoreGate
	for _, id := range slices.Sorted(maps.Keys(sim.Latest)) {
		if !cappedCore(id) {
			continue
		}
		if gates == nil {
			gates = make(map[string]lifecycle.CappedCoreGate)
		}
		gate, err := sim.CappedCoreReentry(id, policy, fleet, evidence)
		if err != nil {
			return Plan{}, err
		}
		gates[id] = gate
	}
	if gates == nil {
		return execute(sim, positions)
	}
	return executeGated(sim, positions, gates)
}

// Stage changes record decisions, never execution. Keep the last demotion
// across cooldown, pauses and re-entry, even outside Snapshot.Recent.
type recovery struct {
	demotion lifecycle.Receipt
	reentry  string
}

func recoveries(committed []lifecycle.Receipt) map[string]recovery {
	out := map[string]recovery{}
	for _, r := range committed {
		switch {
		case r.To == "demoted" && r.From != "demoted":
			out[r.ID] = recovery{demotion: r}
		case r.From == "shadow_active" && r.To == "paper_allocated":
			if prior, ok := out[r.ID]; ok {
				prior.reentry = r.Key
				out[r.ID] = prior
			}
		}
	}
	return out
}

func execute(sim lifecycle.Simulation, positions []byte) (Plan, error) {
	return executeGated(sim, positions, nil)
}

func executeGated(sim lifecycle.Simulation, positions []byte, gates map[string]lifecycle.CappedCoreGate) (Plan, error) {
	snap := sim.Snapshot
	if !snap.Locked {
		return Plan{}, lifecycle.ErrTier3
	}
	if snap.Schema != "gelt.lifecycle.snapshot.v1" || snap.Mode != "replay" || snap.Policy != "lifecycle.policy.v2" || len(snap.Stages) == 0 || len(snap.Stages) != len(sim.Latest) {
		return Plan{}, errors.New("invalid simulated snapshot")
	}
	if snap.Capital != nil {
		for id := range snap.Stages {
			if cappedCore(id) {
				return Plan{}, errors.New("capped core requires a multi-asset inventory")
			}
		}
		return capitalPlan(sim, positions)
	}
	l, err := newLedger(positions, sim)
	if err != nil {
		return Plan{}, err
	}
	history := recoveries(sim.Committed)
	for _, id := range slices.Sorted(maps.Keys(snap.Stages)) {
		r := sim.Latest[id]
		if r.To == "live_allocated" || snap.Stages[id] == "live_allocated" {
			return Plan{}, lifecycle.ErrTier3
		}
		if r.ID != id || r.Mode != snap.Mode || r.Policy != snap.Policy || r.To != snap.Stages[id] || r.Seq <= 0 || r.Key == "" {
			return Plan{}, errors.New("unbound lifecycle decision")
		}
		if cappedCore(id) {
			gate, ok := gates[id]
			if !ok {
				return Plan{}, errors.New("missing capped-core reentry gate")
			}
			if err := l.routeCappedCore(r, gate); err != nil {
				return Plan{}, err
			}
			continue
		}
		s := l.Sleeves[id]
		prior, hadDemotion := history[id]
		// Only a ledger that observed zero before this already committed
		// paper spell can attribute funded positions to the new allocation.
		if r.To != "paper_allocated" || s.ZeroBefore != prior.reentry {
			s.ZeroBefore = ""
		}
		l.Sleeves[id] = s
		fresh := r.Seq > len(sim.Committed)
		newDemotion := fresh && r.To == "demoted" && r.From != "demoted"
		funded := s.funded()
		if hadDemotion && funded && s.ZeroBefore == "" && !newDemotion {
			r = prior.demotion
		} else if !fresh || r.From == "demoted" && r.To == "demoted" && !funded {
			continue
		}
		s.ReceiptKey, s.Reason = r.Key, r.Reason
		l.Sleeves[id] = s
		if err := dispatch(l, r, snap.Allocations[id]); err != nil {
			return Plan{}, err
		}
		if s = l.Sleeves[id]; hadDemotion && !funded && s.Action == "PROMOTE" {
			s.ZeroBefore = r.Key
			l.Sleeves[id] = s
		}
	}
	return l.Plan, nil
}
