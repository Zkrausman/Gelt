package barbellpaper

import (
	"regexp"
	"time"

	"gelt/internal/money"
)

type washFixture struct {
	Schema string      `json:"schema"`
	Locked bool        `json:"tier3_locked"`
	Groups [][]string  `json:"equivalence_groups,omitzero"`
	Trades []washTrade `json:"trades"`
}

type washTrade struct {
	At     time.Time `json:"at"`
	Symbol string    `json:"symbol"`
	Side   string    `json:"side"`
	Qty    string    `json:"qty"`
	Price  string    `json:"price_usd"`
}

// WashSaleAudit describes hypothetical risk in supplied trades only. The
// fixture makes all equivalence assumptions. No tax treatment is inferred.
type WashSaleAudit struct {
	Schema          string          `json:"schema"`
	Locked          bool            `json:"tier3_locked"`
	Model           string          `json:"model"`
	Risk            bool            `json:"risk_detected"`
	DisallowedLoss  string          `json:"disallowed_loss_usd"`
	BasisAdjustment string          `json:"basis_adjustment_usd"`
	Matches         []WashSaleMatch `json:"matches"`
}

// WashSaleMatch uses one-based trade numbers, including the original FIFO buy.
type WashSaleMatch struct {
	SourceBuy      int    `json:"source_buy"`
	Sale           int    `json:"sale"`
	ReplacementBuy int    `json:"replacement_buy"`
	Qty            string `json:"qty"`
	DisallowedLoss string `json:"disallowed_loss_usd"`
}

// Adjusted slices precede the still-eligible remainder of the same buy.
// Both the symbol inventory and the replacement queue refer to this lot.
type washLot struct {
	buy      int
	day      time.Time
	adjusted []washSlice
	free     washSlice
}

type washSlice struct {
	qty, basis money.Decimal
}

type washLoss struct {
	buy, sale int
	day       time.Time
	qty, unit money.Decimal
}

// Each equivalence class has one chronological queue per side. A match
// exhausts at least one head, even when quantities are fractional.
type washWindow struct {
	buys   []*washLot
	losses []washLoss
}

type washBook struct {
	inventory map[string][]*washLot
	windows   map[string]*washWindow
	matches   []WashSaleMatch
	total     money.Decimal
}

var washSymbol = regexp.MustCompile(`^[A-Z][A-Z0-9]{0,11}(/USD)?$`)

func (b *washBook) configure(groups [][]string) error {
	for _, group := range groups {
		if len(group) < 2 {
			return errInput
		}
		window := new(washWindow)
		for _, symbol := range group {
			if !washSymbol.MatchString(symbol) || b.windows[symbol] != nil {
				return errInput
			}
			b.windows[symbol] = window
		}
	}
	return nil
}

func washTake(a, b *money.Decimal) money.Decimal {
	qty := *a
	if b.Cmp(qty) < 0 {
		qty = *b
	}
	*a, *b = a.Sub(qty), b.Sub(qty)
	return qty
}

// Deplete the entire sale before considering prior purchases. Units sold
// in this trade cannot also replace another slice of the same sale.
func (b *washBook) sell(w *washWindow, symbol string, sale int, day time.Time, qty, price money.Decimal) error {
	lots := b.inventory[symbol]
	for !qty.IsZero() {
		if len(lots) == 0 {
			return errInput
		}
		lot := lots[0]
		part := &lot.free
		if len(lot.adjusted) > 0 {
			part = &lot.adjusted[0]
		}
		sold := washTake(&qty, &part.qty)
		if loss := part.basis.Sub(price); loss.Sign() > 0 {
			w.losses = append(w.losses, washLoss{lot.buy, sale, day, sold, loss})
		}
		if part.qty.IsZero() && len(lot.adjusted) > 0 {
			lot.adjusted = lot.adjusted[1:]
		}
		if len(lot.adjusted) == 0 && lot.free.qty.IsZero() {
			lots = lots[1:]
		}
	}
	b.inventory[symbol] = lots
	return nil
}

func (b *washBook) match(w *washWindow, day time.Time) error {
	cutoff := day.AddDate(0, 0, -30)
	for len(w.buys) > 0 && len(w.losses) > 0 {
		lot, loss := w.buys[0], &w.losses[0]
		if lot.day.Before(cutoff) || lot.free.qty.IsZero() {
			w.buys = w.buys[1:]
			continue
		}
		if loss.day.Before(cutoff) || loss.qty.IsZero() {
			w.losses = w.losses[1:]
			continue
		}
		// Repeated resales can propagate many fragments across trades.
		if len(b.matches) >= 16384 {
			return errInput
		}
		qty := washTake(&lot.free.qty, &loss.qty)
		amount := qty.Mul(loss.unit)
		lot.adjusted = append(lot.adjusted, washSlice{qty, lot.free.basis.Add(loss.unit)})
		b.total = b.total.Add(amount)
		b.matches = append(b.matches, WashSaleMatch{loss.buy, loss.sale, lot.buy, qty.String(), settlementUSD(amount)})
	}
	return nil
}

func (b *washBook) apply(t washTrade, row int) error {
	qty, qtyOK := settlementAmount(t.Qty)
	price, priceOK := settlementAmount(t.Price)
	if !qtyOK || !priceOK || !washSymbol.MatchString(t.Symbol) {
		return errInput
	}
	w := b.windows[t.Symbol]
	if w == nil {
		w = new(washWindow)
		b.windows[t.Symbol] = w
	}
	day := t.At.Truncate(24 * time.Hour) // timestamps are UTC
	switch t.Side {
	case "buy":
		lot := &washLot{buy: row, day: day, free: washSlice{qty, price}}
		b.inventory[t.Symbol] = append(b.inventory[t.Symbol], lot)
		w.buys = append(w.buys, lot)
	case "sell":
		if err := b.sell(w, t.Symbol, row, day, qty, price); err != nil {
			return err
		}
	default:
		return errInput
	}
	return b.match(w, day)
}

// AuditWashSales replays a synthetic, long-only FIFO book from flat. A
// replacement can absorb one loss per unit. Its adjusted basis carries
// forward when that unit is later sold.
func AuditWashSales(raw []byte) (WashSaleAudit, error) {
	var f washFixture
	if len(raw) > 4<<20 || !canonical(raw, &f) || !f.Locked ||
		f.Schema != "gelt.synthetic.wash_sale.v1" || len(f.Trades) == 0 || len(f.Trades) > 4096 {
		return WashSaleAudit{}, errInput
	}
	b := washBook{
		inventory: make(map[string][]*washLot),
		windows:   make(map[string]*washWindow),
		matches:   []WashSaleMatch{},
	}
	if err := b.configure(f.Groups); err != nil {
		return WashSaleAudit{}, err
	}
	var previous time.Time
	for i, trade := range f.Trades {
		if trade.At.Location() != time.UTC || !trade.At.After(previous) {
			return WashSaleAudit{}, errInput
		}
		if err := b.apply(trade, i+1); err != nil {
			return WashSaleAudit{}, err
		}
		previous = trade.At
	}
	return WashSaleAudit{
		Schema: "gelt.synthetic.wash_sale_audit.v1", Locked: true,
		Model: "hypothetical_fifo", Risk: len(b.matches) > 0,
		DisallowedLoss: settlementUSD(b.total), BasisAdjustment: settlementUSD(b.total),
		Matches: b.matches,
	}, nil
}
