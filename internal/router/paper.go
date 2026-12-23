package router

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"maps"
	"slices"
	"time"

	"gelt/internal/lifecycle"
	"gelt/internal/money"
)

// PaperIntent describes a synthetic lookup only. No order transport exists.
type PaperIntent struct {
	ClientID string        `json:"client_order_id"`
	Symbol   string        `json:"symbol"`
	Side     string        `json:"side"`
	Qty      money.Decimal `json:"qty"`
}

// PaperFill joins a terminal order with explicit synthetic fee and total
// available inventory evidence. A bare order response cannot settle a hold.
type PaperFill struct {
	PaperIntent
	Status    string         `json:"status"`
	Filled    *money.Decimal `json:"filled_qty"`
	Price     *money.Decimal `json:"filled_avg_price"`
	Fee       *money.Decimal `json:"fee"`
	FeeAsset  string         `json:"fee_asset"`
	Account   string         `json:"account"`
	Available *money.Decimal `json:"available_after"`
}

type PaperMark struct {
	Symbol string
	Price  money.Decimal
}

type paperSleeve struct {
	Reserved  *money.Decimal `json:"reserved_usd,omitempty"`
	Opened    string         `json:"opened_session,omitempty"`
	ExitDay   string         `json:"exit_session,omitempty"`
	Emergency bool           `json:"emergency,omitempty"`
	Stage     string         `json:"stage,omitempty"`

	Digest, Symbol           string
	Weight, Units, CashDelta money.Decimal
	Pending                  *PaperIntent
	Flatten                  bool
	Halt                     bool
}

// PaperClose is an audit projection. Only terminal evidence is consumed
// on restore. All balances and pending identities are derived again.
type PaperClose struct {
	Risk      *CapitalRisk `json:"capital_risk,omitempty"`
	Sleeves   map[string]paperSleeve
	Inventory units
	Fills     map[string]PaperFill
}

type PaperBook struct {
	risk    *CapitalRisk
	at      time.Time
	sleeves map[string]paperSleeve
	seq     int
}

type paperTarget struct {
	profile *lifecycle.CapitalProfile
	paperSleeve
	receipt lifecycle.Receipt
	mark    PaperMark
}

var _ ExecutionTarget = (*paperTarget)(nil)
var errPaper = errors.New("invalid synthetic paper decision")

func (p *paperTarget) intent(side string, qty money.Decimal) *PaperIntent {
	data := fmt.Appendf(nil, "%q/%q/%q/%s", p.receipt.ID, p.receipt.Digest, p.receipt.Key, side)
	if p.profile != nil {
		data = fmt.Appendf(data, "/small500/%d", p.receipt.Seq)
	}
	key := sha256.Sum256(data)
	return &PaperIntent{fmt.Sprintf("mock-%x", key[:20]), p.Symbol, side, qty}
}

func (p *paperTarget) ApplyAllocation(id string, weight money.Decimal) error {
	if id != p.receipt.ID || !p.mark.Price.Valid() || p.mark.Price.Sign() <= 0 || !weight.Valid() || weight.Sign() <= 0 || weight.Cmp(money.Int(1)) > 0 ||
		p.Flatten || p.Pending != nil || !p.Units.IsZero() {
		return errPaper
	}
	return p.buyBlock(weight, p.profile.ReferenceEquity().Mul(weight))
}

func (p *paperTarget) buyBlock(weight, amount money.Decimal) error {
	exact := amount.Quo(p.mark.Price)
	qty, err := money.Parse(exact.Fixed(9))
	if err != nil {
		return errPaper
	}
	if qty.Cmp(exact) > 0 {
		qty = qty.Sub(money.MustParse("0.000000001"))
	}
	notional := qty.Mul(p.mark.Price)
	if notional.Cmp(p.block().VenueMin) < 0 || notional.Cmp(p.block().EntryMin) < 0 {
		// Dust cannot grant entry or delay a sibling exit.
		p.Halt = true
		return nil
	}
	if p.profile != nil {
		p.Reserved = &amount
	}
	p.Weight, p.Pending, p.Halt = weight, p.intent("buy", qty), true
	return nil
}

func (p *paperTarget) FlattenSleeveToZero(id string) error {
	if id != p.receipt.ID {
		return errPaper
	}
	p.Halt, p.Weight, p.Flatten = true, money.Int(0), true
	if p.Pending == nil {
		if p.Units.IsZero() {
			p.Flatten = false
		} else if p.Units.Mul(p.mark.Price).Cmp(p.block().VenueMin) >= 0 {
			p.Pending = p.intent("sell", p.Units)
		}
	}
	return nil
}

func (p *paperTarget) settle(f PaperFill, inventory units) bool {
	if f.PaperIntent != *p.Pending || f.Account != "synthetic-paper" ||
		f.Filled == nil || f.Fee == nil || f.Available == nil || !f.Filled.Valid() || !f.Fee.Valid() || !f.Available.Valid() ||
		f.Filled.Sign() < 0 || f.Filled.Cmp(f.Qty) > 0 || f.Fee.Sign() < 0 ||
		(f.Status != "filled" && f.Status != "canceled" && f.Status != "expired" && f.Status != "rejected") ||
		(f.Status == "filled") != (*f.Filled == f.Qty) || f.Status == "rejected" && !f.Filled.IsZero() {
		return false
	}
	symbol := baseAsset(p.Symbol)
	var cost money.Decimal
	if !f.Filled.IsZero() {
		if f.Price == nil || !f.Price.Valid() || f.Price.Sign() <= 0 {
			return false
		}
		cost = f.Filled.Mul(*f.Price)
	} else if !f.Fee.IsZero() || f.Price != nil {
		return false
	}
	delta, cash := f.Filled.Sub(*f.Fee), money.Int(0).Sub(cost)
	if f.Side == "sell" {
		if f.FeeAsset != "USD" || f.Fee.Cmp(cost) > 0 {
			return false
		}
		delta, cash = money.Int(0).Sub(*f.Filled), cost.Sub(*f.Fee)
	} else if p.etf() {
		if f.FeeAsset != "USD" {
			return false
		}
		delta, cash = *f.Filled, cash.Sub(*f.Fee)
	} else if f.FeeAsset != symbol || !f.Filled.IsZero() && delta.Sign() <= 0 {
		return false
	}
	if p.profile != nil && f.Side == "buy" && (p.Reserved == nil || cash.Abs().Cmp(*p.Reserved) > 0) {
		return false
	}
	after, qty, balance := inventory[symbol].Add(delta), p.Units.Add(delta), p.CashDelta.Add(cash)
	if !after.Valid() || after != *f.Available || !qty.Valid() || qty.Sign() < 0 || !balance.Valid() ||
		symbol == "BTC" && after.Cmp(money.MustParse(OwnerBTCFloor)) < 0 {
		return false
	}
	inventory[symbol], p.Units, p.CashDelta, p.Pending = after, qty, balance, nil
	p.Reserved = nil
	p.Halt = p.Flatten || qty.IsZero()
	if qty.IsZero() {
		p.Flatten, p.Weight = false, money.Int(0)
	}
	return true
}

// Advance accepts one complete new lifecycle close. Stage the whole batch
// privately. Never release a pending intent on a stage change or read failure.
func (b *PaperBook) Advance(s lifecycle.Snapshot, marks map[string]PaperMark, lookup func(PaperIntent) PaperFill) (PaperClose, error) {
	if !s.Locked {
		return PaperClose{}, lifecycle.ErrTier3
	}
	for _, stage := range s.Stages {
		if stage == "live_allocated" {
			return PaperClose{}, lifecycle.ErrTier3
		}
	}
	for _, r := range s.Recent {
		if r.To == "live_allocated" || r.From == "live_allocated" {
			return PaperClose{}, lifecycle.ErrTier3
		}
	}
	n := len(s.Stages)
	if s.Schema != "gelt.lifecycle.snapshot.v1" || s.Mode != "replay" || s.Policy != "lifecycle.policy.v2" || n == 0 || len(s.Recent) < n || len(marks) != n || lookup == nil {
		return PaperClose{}, errPaper
	}
	if b.seq > 0 && (s.Capital != nil) != (b.risk != nil) {
		return PaperClose{}, errPaper
	}
	if s.Capital != nil && (*s.Capital != lifecycle.Small500() || s.Generated.IsZero() || s.Generated.Before(b.at)) {
		return PaperClose{}, errPaper
	}
	if s.Capital != nil {
		profile := *s.Capital
		s.Capital = &profile
	}
	out := PaperClose{Sleeves: map[string]paperSleeve{}, Inventory: units{"BTC": money.MustParse(OwnerBTCFloor)}, Fills: map[string]PaperFill{}}
	for id, prior := range b.sleeves {
		if _, ok := s.Stages[id]; !ok {
			return PaperClose{}, errPaper
		}
		sym := baseAsset(prior.Symbol)
		out.Inventory[sym] = out.Inventory[sym].Add(prior.Units)
	}
	total := s.Cash
	if !total.Valid() || total.Sign() < 0 {
		return PaperClose{}, errPaper
	}
	for id, w := range s.Allocations {
		if s.Stages[id] != "paper_allocated" || !w.Valid() || w.Sign() < 0 {
			return PaperClose{}, errPaper
		}
		total = total.Add(w)
	}
	if total != money.Int(1) {
		return PaperClose{}, errPaper
	}
	targets := map[string]*paperTarget{}
	for i, r := range s.Recent[len(s.Recent)-n:] {
		m := marks[r.ID]
		prior, exists := b.sleeves[r.ID]
		if r.ID == "" || r.Digest == "" || r.Key == "" || r.Seq != b.seq+i+1 || r.Mode != s.Mode || r.Policy != s.Policy || !r.At.Equal(s.Generated) ||
			r.To != s.Stages[r.ID] || targets[r.ID] != nil || !validMark(m.Symbol, s.Capital) ||
			!m.Price.Valid() || m.Price.Sign() <= 0 || exists && (prior.Digest != r.Digest || prior.Symbol != m.Symbol) {
			return PaperClose{}, errPaper
		}
		if !exists {
			prior = paperSleeve{Digest: r.Digest, Symbol: m.Symbol, Halt: true}
		}
		targets[r.ID] = &paperTarget{s.Capital, prior, r, m}
	}
	ids := slices.Sorted(maps.Keys(targets))
	if s.Capital != nil {
		if err := b.smallClose(s, ids, targets, &out, lookup); err != nil {
			return PaperClose{}, err
		}
	} else if err := legacyClose(s, ids, targets, &out, lookup); err != nil {
		return PaperClose{}, err
	}
	for id, p := range targets {
		out.Sleeves[id] = p.paperSleeve
	}
	b.at = s.Generated
	if out.Risk != nil {
		risk := *out.Risk
		risk.Emergencies = slices.Clone(risk.Emergencies)
		b.risk = &risk
	}
	b.sleeves, b.seq = maps.Clone(out.Sleeves), b.seq+n
	// Returned audit data must never alias the next close's outstanding intent.
	for id, sleeve := range b.sleeves {
		if sleeve.Pending != nil {
			pending := *sleeve.Pending
			sleeve.Pending = &pending
			if sleeve.Reserved != nil {
				amount := *sleeve.Reserved
				sleeve.Reserved = &amount
			}
			b.sleeves[id] = sleeve
		}
	}
	return out, nil
}

func legacyClose(s lifecycle.Snapshot, ids []string, targets map[string]*paperTarget, out *PaperClose, lookup func(PaperIntent) PaperFill) error {
	for _, id := range ids {
		p := targets[id]
		// A prior exit obligation overrides even a fresh re-entry decision.
		if p.Flatten || p.receipt.To != "paper_allocated" && (p.Pending != nil || !p.Units.IsZero()) {
			if err := p.FlattenSleeveToZero(id); err != nil {
				return err
			}
		} else if err := dispatch(p, p.receipt, s.Allocations[id]); err != nil {
			return err
		}
	}
	// A sibling may have settled first. Recheck the same observations
	// against each newly reconciled balance, without repeating any reads.
	// Each sleeve can settle at most one prior intent and one new exit.
	evidence := map[string]PaperFill{}
	for progress := true; progress; {
		progress = false
		for _, id := range ids {
			p := targets[id]
			if p.Pending == nil {
				continue
			}
			key := p.Pending.ClientID
			f, ok := evidence[key]
			if !ok {
				f = lookup(*p.Pending)
				evidence[key] = f
			}
			if !p.settle(f, out.Inventory) {
				continue
			}
			out.Fills[key] = f
			progress = true
			// Size an exit only after the prior intent is terminal. A partial
			// sale created on this bar must wait for a fresh receipt to retry.
			if p.Flatten && key != p.intent("sell", p.Units).ClientID {
				if err := p.FlattenSleeveToZero(id); err != nil {
					return err
				}
			}
		}
	}
	return nil
}
