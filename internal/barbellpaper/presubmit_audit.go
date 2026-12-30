package barbellpaper

import (
	"errors"
	"slices"
	"time"

	"gelt/internal/money"
)

// PresubmitVerdict is diagnostic only. It never authorizes a submission.
type PresubmitVerdict string

const (
	ApproveDryRun        PresubmitVerdict = "APPROVE_DRY_RUN"
	StrandedCryptoDust   PresubmitVerdict = "STRANDED_CRYPTO_DUST"
	OwnerBTCFloorBreach  PresubmitVerdict = "OWNER_BTC_FLOOR_BREACH"
	ReserveCashBreach    PresubmitVerdict = "RESERVE_CASH_BREACH"
	BreakerLatched       PresubmitVerdict = "BREAKER_LATCHED"
	StaleQuote           PresubmitVerdict = "STALE_QUOTE"
	WideSpreadDeferred   PresubmitVerdict = "WIDE_SPREAD_DEFERRED"
	Tier3UnlockedRefused PresubmitVerdict = "TIER3_UNLOCKED_REFUSED"
)

type PresubmitAudit struct {
	Schema        string           `json:"schema"`
	Verdict       PresubmitVerdict `json:"verdict"`
	Latched       bool             `json:"breaker_latched"`
	PriorityExits []string         `json:"priority_exits"`
	Locked        bool             `json:"tier3_locked"`
}

type presubmitBatch struct {
	Schema    string           `json:"schema"`
	Locked    bool             `json:"tier3_locked"`
	Latched   bool             `json:"breaker_latched"`
	At        time.Time        `json:"at"`
	Cash      string           `json:"free_cash"`
	Positions []position       `json:"positions"`
	Book      collars          `json:"book"`
	Orders    []presubmitOrder `json:"orders"`
}

type presubmitOrder struct {
	Symbol string `json:"symbol"`
	Side   string `json:"side"`
	Qty    string `json:"qty"`
}

// AuditPresubmit uses only the frozen synthetic book. Recompute equity from
// cash and strategy marks so neither owner inventory nor a proposed sale can
// mask a stop. A prior stop cannot be cleared by this stateless diagnostic.
func AuditPresubmit(raw []byte) (PresubmitAudit, error) {
	var b presubmitBatch
	if len(raw) > 4<<20 || !canonical(raw, &b) || b.Schema != "gelt.synthetic.presubmit.v1" ||
		b.At.IsZero() || b.At.Location() != time.UTC || b.Book.Floors != nil || !b.Book.valid() ||
		b.Orders == nil || len(b.Orders) > 7 {
		return PresubmitAudit{}, errInput
	}
	cash, ok := cashBalance(b.Cash)
	book, err := holdings(b.Positions)
	if !ok || err != nil {
		return PresubmitAudit{}, errInput
	}
	equity := cash
	for _, h := range book {
		equity = equity.Add(h.units.Mul(h.price))
	}
	r := PresubmitAudit{Schema: "gelt.synthetic.presubmit_audit.v1", Locked: true,
		Latched: b.Latched || equity.Cmp(money.Int(425)) <= 0, PriorityExits: []string{}}
	if !b.Locked {
		r.Verdict = Tier3UnlockedRefused
		return r, nil
	}
	// A custody refusal must not hide an independent stop. Derive the
	// required exits from strategy units before inspecting proposed sales.
	if r.Latched {
		for symbol, h := range book {
			if h.units.Sign() > 0 {
				r.PriorityExits = append(r.PriorityExits, symbol)
			}
		}
		slices.Sort(r.PriorityExits)
	}
	var btcAvailable money.Decimal
	for _, row := range b.Positions {
		if row.Symbol == "BTC/USD" {
			btcAvailable, _ = positionAmount(row.Available)
		}
	}
	if btcAvailable.Cmp(owner) < 0 {
		r.Verdict = OwnerBTCFloorBreach
		return r, nil
	}

	// Each symbol has a single net instruction. Determine empty sleeves
	// from the entire batch, never from a caller-supplied priority bit.
	deltas := make(map[string]money.Decimal)
	buying := make(map[bool]bool)
	for _, o := range b.Orders {
		qty, valid := amount(o.Qty, 9)
		_, duplicate := deltas[o.Symbol]
		if duplicate || !valid || qty.IsZero() || !isETF(o.Symbol) && !isCrypto(o.Symbol) {
			return PresubmitAudit{}, errInput
		}
		switch o.Side {
		case "buy":
			buying[isCrypto(o.Symbol)] = true
			deltas[o.Symbol] = qty
		case "sell":
			if qty.Cmp(book[o.Symbol].available) > 0 {
				if o.Symbol != "BTC/USD" {
					return PresubmitAudit{}, errInput
				}
				r.Verdict = OwnerBTCFloorBreach
				return r, nil
			}
			deltas[o.Symbol] = money.Int(0).Sub(qty)
		default:
			return PresubmitAudit{}, errInput
		}
	}

	if r.Latched {
		r.Verdict = BreakerLatched
		return r, nil
	}
	exposure := make(map[bool]money.Decimal)
	var dust bool
	for symbol, h := range book {
		crypto := isCrypto(symbol)
		left := h.units
		// A sale cannot create room for a simultaneous replacement.
		if delta := deltas[symbol]; delta.Sign() < 0 && !buying[crypto] {
			left = left.Add(delta)
		}
		exposure[crypto] = exposure[crypto].Add(left.Mul(h.price))
		if crypto && !h.units.IsZero() {
			remaining := h.units.Add(deltas[symbol])
			q, fresh := b.Book.market(symbol, b.At)
			if stranded(remaining, h.price) || fresh && stranded(remaining, q.Bid) {
				dust = true
			}
		}
	}
	for symbol, h := range book {
		crypto := isCrypto(symbol)
		if h.units.Sign() > 0 && !buying[crypto] && exposure[crypto].IsZero() {
			r.PriorityExits = append(r.PriorityExits, symbol)
		}
	}
	slices.Sort(r.PriorityExits)
	if len(b.Orders) == 0 {
		return PresubmitAudit{}, errInput
	}
	r.Verdict, err = b.checkOrders(book, deltas, exposure, cash, dust, r.PriorityExits)
	if err != nil {
		return PresubmitAudit{}, err
	}
	return r, nil
}

// A fee remainder below the nine-place order grid cannot fund an exit.
func stranded(units, price money.Decimal) bool {
	return units.Sign() > 0 && floor(units, 9).Mul(price).Cmp(money.Int(10)) < 0
}

func (b presubmitBatch) checkOrders(book map[string]holding, deltas map[string]money.Decimal,
	exposure map[bool]money.Decimal, cash money.Decimal, dust bool, exits []string) (PresubmitVerdict, error) {
	// Every non-priority batch needs a fresh book, even its inactive rows.
	if len(exits) != len(b.Orders) {
		pricing := Pricing{StrictQuotes: true}
		err := pricing.checkBook(&b.Book, Plan{At: b.At})
		if errors.Is(err, errInput) {
			return StaleQuote, nil
		}
		if err != nil {
			return "", err
		}
	}
	wide, entryTooSmall := false, false
	for _, o := range b.Orders {
		crypto := isCrypto(o.Symbol)
		if !crypto && !nyseOpen(b.At) {
			return "", errInput
		}
		h, delta := book[o.Symbol], deltas[o.Symbol]
		q, fresh := b.Book.market(o.Symbol, b.At)
		if crypto && delta.Sign() < 0 && (stranded(delta.Abs(), h.price) || fresh && stranded(delta.Abs(), q.Bid)) {
			dust = true
		}
		if slices.Contains(exits, o.Symbol) {
			continue
		}
		if !fresh {
			return StaleQuote, nil
		}
		q, err := q.Snapshot()
		if err != nil {
			return "", errInput
		}
		wide = wide || q.Spread.Cmp(money.Int(20)) > 0
		if delta.Sign() < 0 {
			continue
		}
		// No sale proceeds, including within-sleeve rotations, are available.
		cost := delta.Mul(q.Ask)
		cash = cash.Sub(cost)
		exposure[crypto] = exposure[crypto].Add(cost)
		if h.units.IsZero() && (cost.Cmp(money.Int(100)) < 0 || crypto && cost.Cmp(money.Int(150)) < 0) {
			entryTooSmall = true
		}
		if crypto && (cost.Cmp(money.Int(10)) < 0 || stranded(delta.Add(h.units), q.Bid)) {
			dust = true
		}
	}
	switch {
	case dust:
		return StrandedCryptoDust, nil
	case cash.Cmp(money.Int(50)) < 0 || exposure[true].Cmp(money.Int(225)) > 0 || exposure[false].Cmp(money.Int(225)) > 0:
		return ReserveCashBreach, nil
	case entryTooSmall:
		return "", errInput
	case wide:
		return WideSpreadDeferred, nil
	default:
		return ApproveDryRun, nil
	}
}
