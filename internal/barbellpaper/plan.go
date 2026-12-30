package barbellpaper

import (
	"crypto/sha256"
	"fmt"
	"slices"
	"strings"
	"time"

	"gelt/internal/money"
)

const origin = "https://paper-api.alpaca.markets"

type Plan struct {
	Schema    string            `json:"schema"`
	Origin    string            `json:"origin"`
	Locked    bool              `json:"tier3_locked"`
	Bar       time.Time         `json:"bar_utc"`
	At        time.Time         `json:"at"`
	Breaker   bool              `json:"breaker"`
	Remaining money.WireDecimal `json:"unspent_cash"`
	Intents   []Intent          `json:"intents"`
	Sleeve    *SleeveBalances   `json:"sleeve_budget,omitempty"`
}

type Intent struct {
	Sleeve   string            `json:"sleeve"`
	Symbol   string            `json:"symbol"`
	Target   money.WireDecimal `json:"target_usd"`
	Priority bool              `json:"priority_flatten"`
	Deferred string            `json:"deferred,omitempty"`
	Order    *Order            `json:"order,omitempty"`
}

type Order struct {
	ID         string             `json:"client_order_id"`
	Symbol     string             `json:"symbol"`
	Side       string             `json:"side"`
	Type       string             `json:"type"`
	TIF        string             `json:"time_in_force"`
	Qty        *money.WireDecimal `json:"qty,omitempty"`
	Notional   *money.WireDecimal `json:"notional,omitempty"`
	LimitPrice *money.WireDecimal `json:"limit_price,omitempty"`
}

type holding struct {
	units, available, price money.Decimal
}

// Keep the offline planner independent of the lifecycle and alert adapters.
const OwnerBTCFloor = "0.000207247"

var owner = money.MustParse(OwnerBTCFloor)

// Base-asset fees may leave more precision than a nine-place sell order.
func positionAmount(text string) (money.Decimal, bool) {
	_, fraction, _ := strings.Cut(text, ".")
	return amount(text, max(9, len(fraction)))
}

func holdings(rows []position) (map[string]holding, error) {
	book := map[string]holding{}
	if rows == nil {
		return nil, errInput
	}
	for _, row := range rows {
		q, ok := positionAmount(row.Qty)
		a, free := positionAmount(row.Available)
		price, priced := amount(row.Price, 9)
		_, duplicate := book[row.Symbol]
		if duplicate || !isCrypto(row.Symbol) && !isETF(row.Symbol) ||
			!ok || !free || !priced || price.Sign() <= 0 || a.Cmp(q) > 0 {
			return nil, errInput
		}
		if row.Symbol == "BTC/USD" {
			// Pending debits must also leave the owner's inventory untouched.
			q = positive(q.Sub(owner))
			a = positive(a.Sub(owner))
		}
		book[row.Symbol] = holding{q, a, price}
	}
	return book, nil
}

func positive(d money.Decimal) money.Decimal {
	if d.Sign() < 0 {
		return money.Decimal{}
	}
	return d
}

func smaller(a, b money.Decimal) money.Decimal {
	if a.Cmp(b) < 0 {
		return a
	}
	return b
}

// Truncate positive deltas toward zero, including recurring quotients.
func floor(d money.Decimal, scale int) money.Decimal {
	rounded, _ := money.Parse(d.Fixed(scale))
	if rounded.Cmp(d) > 0 {
		tick, _ := money.Parse("0." + strings.Repeat("0", scale-1) + "1")
		return rounded.Sub(tick)
	}
	return rounded
}

// All wire values here are bounded, finite and already quantized.
func wire(d money.Decimal, scale int) money.WireDecimal {
	w, _ := money.NewWireDecimal(d, scale)
	return w
}

func (p *Plan) intent(symbol string, target money.Decimal, h holding, cash money.Decimal, open bool, buyBlock string, c *collars, rotation bool) money.Decimal {
	crypto := isCrypto(symbol)
	i := Intent{Sleeve: "etf", Symbol: symbol, Target: wire(target, 2), Priority: target.IsZero() && !rotation}
	tif, entry := "day", money.Int(100)
	if crypto {
		i.Sleeve, tif, entry = "crypto", "gtc", money.Int(150)
	}
	delta := target.Sub(h.units.Mul(h.price))
	if delta.IsZero() {
		return cash
	}
	o := Order{Symbol: symbol, Type: "market", TIF: tif}
	switch {
	case !crypto && !open:
		i.Deferred = "NYSE_CLOSED"
	case delta.Sign() < 0:
		qty := floor(delta.Abs().Quo(h.price), 9)
		switch {
		case qty.IsZero():
			i.Deferred = "PRECISION"
		case qty.Cmp(h.available) > 0:
			i.Deferred = "INVENTORY_HELD"
		case crypto && qty.Mul(h.price).Cmp(money.Int(10)) < 0:
			i.Deferred = "CRYPTO_MINIMUM"
		default:
			value := wire(qty, 9)
			o.Side, o.Qty = "sell", &value
		}
	default:
		usd := floor(smaller(delta, positive(cash.Sub(money.Int(50)))), 2)
		switch {
		case buyBlock != "":
			i.Deferred = buyBlock
		case usd.IsZero():
			i.Deferred = "CASH_OR_PRECISION"
		case crypto && usd.Cmp(money.Int(10)) < 0:
			i.Deferred = "CRYPTO_MINIMUM"
		case h.units.IsZero() && usd.Cmp(entry) < 0:
			i.Deferred = "ENTRY_FLOOR"
		default:
			value := wire(usd, 2)
			o.Side, o.Notional = "buy", &value
		}
	}
	if i.Deferred == "" && c != nil {
		i.Deferred = c.apply(&o, p.At, i.Priority || p.Breaker)
	}
	if i.Deferred == "" && p.Sleeve != nil && o.Side == "buy" && h.units.IsZero() && o.LimitPrice != nil {
		// A nine-place quantity rounded down at the ask can turn a
		// threshold-sized notional into a below-floor limit order.
		qty, _ := decimal(o.Qty.String())
		price, _ := decimal(o.LimitPrice.String())
		if qty.Mul(price).Cmp(entry) < 0 {
			i.Deferred = "ENTRY_FLOOR"
		}
	}
	if i.Deferred == "" {
		if o.Side == "buy" {
			if o.Notional != nil {
				usd, _ := decimal(o.Notional.String())
				cash = cash.Sub(usd)
			} else {
				qty, _ := decimal(o.Qty.String())
				price, _ := decimal(o.LimitPrice.String())
				cash = cash.Sub(qty.Mul(price))
			}
		}
		// Keep legacy IDs byte-stable. Limit claims bind the actual order.
		targetHash := sha256.Sum256([]byte(i.Target.String()))
		key := fmt.Sprintf("%s|%s|%s|%s|%x", p.Bar.Format(time.RFC3339), i.Sleeve, symbol, o.Side, targetHash)
		if o.LimitPrice != nil {
			key += "|limit|" + o.TIF + "|" + o.Qty.String() + "|" + o.LimitPrice.String()
		}
		o.ID = fmt.Sprintf("bb-%x", sha256.Sum256([]byte(key)))[:43]
		i.Order = &o
	}
	p.Intents = append(p.Intents, i)
	return cash
}

// Reconcile never credits expected sale proceeds. A rotation requires a
// subsequent snapshot showing the old holding cleared before entering.
func Reconcile(receipt, account []byte) (Plan, error) {
	return Pricing{}.Reconcile(receipt, account)
}

// Reconcile plans against the supplied local pricing fixtures.
func (pricing Pricing) Reconcile(receipt, account []byte) (Plan, error) {
	c, err := pricing.parse()
	if err != nil {
		return Plan{}, err
	}
	var f forward
	var a accountFixture
	if !canonical(receipt, &f) || !canonical(account, &a) {
		return Plan{}, errInput
	}
	p, err := planAccount(f, a.snapshot, false, c, a.Budget)
	if err != nil || pricing.checkBook(c, p) != nil {
		return Plan{}, errInput
	}
	return p, nil
}

func reconcile(f forward, s snapshot, forceBreaker bool) (Plan, error) {
	return planAccount(f, s, forceBreaker, nil, nil)
}

func planWith(f forward, s snapshot, forceBreaker bool, c *collars) (Plan, error) {
	// Stored cycles include only private opening metadata. Public receipts
	// go through planAccount directly and cannot supply this evidence.
	var budget *SleeveBudget
	if len(f.Episodes) != 0 {
		var ledger openingLedger
		if len(f.Episodes) != 1 || !canonical(f.Episodes[0], &ledger) {
			return Plan{}, errInput
		}
		budget = &ledger.Budget
	}
	return planAccount(f, s, forceBreaker, c, budget)
}

func planAccount(f forward, s snapshot, forceBreaker bool, c *collars, budget *SleeveBudget) (Plan, error) {
	if !c.valid() || s.PendingPricing != nil && (s.PendingSource == nil || !s.PendingPricing.valid()) || !f.valid() ||
		s.At.Location() != time.UTC || s.At.Before(f.AsOf) {
		return Plan{}, errInput
	}
	equity, ok := balance(s.Equity)
	cash, free := cashBalance(s.Cash)
	etf, validETF := amount(f.ETF, 2)
	crypto, validCrypto := amount(f.Crypto, 2)
	book, err := holdings(s.Positions)
	total := etf.Add(crypto).Cmp(money.Int(450))
	if err != nil || !ok || !free || !validETF || !validCrypto || total > 0 ||
		f.Strategy != cappedCore && total != 0 || f.Strategy == cappedCore && etf.Cmp(money.Int(225)) > 0 ||
		etf.Cmp(money.Int(150)) < 0 || crypto.Cmp(money.Int(150)) < 0 {
		return Plan{}, errInput
	}
	var sleeve *SleeveBalances
	var unallocated money.Decimal
	if budget != nil {
		sleeve, err = budget.balances(s, book)
		if err != nil {
			return Plan{}, err
		}
		equity, _ = money.Parse(sleeve.VirtualEquity)
		virtual, _ := money.Parse(sleeve.VirtualCash)
		// intent reserves $50 once. Apply the account ceiling to the
		// spendable remainder, retaining any excess virtual cash in the report.
		cash = smaller(virtual, positive(cash).Add(money.Int(50)))
		unallocated = virtual.Sub(cash)
	}
	p := Plan{Sleeve: sleeve, Schema: "gelt.barbell.paper.plan.v1", Origin: origin, Locked: true, Bar: f.AsOf, At: s.At,
		Breaker: forceBreaker || equity.Cmp(money.Int(425)) <= 0 || f.State == "breaker_halted", Intents: []Intent{}}
	if p.Breaker {
		f.ETFHeld, f.CryptoHeld = "", ""
	} else if f.State == "warmup" || s.At.Sub(f.AsOf) >= 24*time.Hour {
		return Plan{}, errInput
	}
	open := nyseOpen(s.At)
	var exits []string
	buyBlock := map[bool]string{}
	for symbol, h := range book {
		if !h.units.IsZero() && symbol != f.ETFHeld && symbol != f.CryptoHeld {
			exits = append(exits, symbol)
			buyBlock[isCrypto(symbol)] = "AWAIT_EXIT"
		}
	}
	for _, symbol := range s.PendingBuys {
		if !isETF(symbol) && !isCrypto(symbol) {
			return Plan{}, errInput
		}
		buyBlock[isCrypto(symbol)] = "PENDING_BUY"
	}
	slices.Sort(exits)
	for _, symbol := range exits {
		replacement := f.ETFHeld
		if isCrypto(symbol) {
			replacement = f.CryptoHeld
		}
		cash = p.intent(symbol, money.Decimal{}, book[symbol], cash, open, "", c, c != nil && replacement != "")
	}
	for _, leg := range []struct {
		symbol string
		cap    money.Decimal
	}{{f.ETFHeld, etf}, {f.CryptoHeld, crypto}} {
		if leg.symbol != "" {
			cash = p.intent(leg.symbol, smaller(leg.cap, money.Int(225)), book[leg.symbol], cash, open, buyBlock[isCrypto(leg.symbol)], c, false)
		}
	}
	cash = cash.Add(unallocated)
	p.Remaining = wire(cash, 2)
	if _, fraction, _ := strings.Cut(cash.String(), "."); len(fraction) > 2 {
		p.Remaining = wire(cash, len(fraction))
	}
	return p, nil
}

// A crypto sale may credit a fractional cent after fees.
func cashBalance(text string) (money.Decimal, bool) {
	_, fraction, _ := strings.Cut(text, ".")
	if len(fraction) <= 2 {
		return balance(text)
	}
	d, err := money.Parse(text)
	return d, err == nil && len(fraction) <= 18 && d.Abs().Cmp(money.Int(1_000_000_000_000)) < 0 && d.Fixed(len(fraction)) == text
}

// Negative account balances must not suppress emergency exits.
func balance(text string) (money.Decimal, bool) {
	unsigned, negative := strings.CutPrefix(text, "-")
	d, ok := amount(unsigned, 2)
	if negative {
		return money.Int(0).Sub(d), ok && d.Sign() > 0
	}
	return d, ok
}
