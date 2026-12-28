package barbellpaper

import (
	"context"
	"encoding/json"
	"net/http"
	"os"
	"regexp"
	"slices"

	"gelt/internal/money"
)

var (
	clientID = regexp.MustCompile("^bb-[a-f0-9]{40}$")
	brokerID = regexp.MustCompile("^[a-f0-9]{8}-[a-f0-9]{4}-[a-f0-9]{4}-[a-f0-9]{4}-[a-f0-9]{12}$")
)

// A short acknowledgement never suffices for settlement. The normalized
// GET response includes cumulative fills, even when an order was canceled.
type observation struct {
	acknowledgement
	Broker string `json:"id"`
	Qty    string `json:"filled_qty"`
	Price  string `json:"filled_avg_price"`
	Fee    string `json:"fee_bps"`
	Closed bool   `json:"closed,omitempty"`
}

func (a observation) terminal() bool {
	switch a.Status {
	case "filled", "expired", "canceled", "rejected":
		return true
	case "partially_filled":
		return a.Closed
	}
	return false
}

func decimal(text string) (money.Decimal, bool) {
	if _, err := money.ParseWireDecimal(text); err != nil {
		return money.Decimal{}, false
	}
	d, err := money.Parse(text)
	return d, err == nil && d.Sign() >= 0
}

func (a observation) valid(o Order) bool {
	if a.ID != o.ID || a.Side != o.Side || a.Symbol != o.Symbol || !brokerID.MatchString(a.Broker) ||
		a.Broker == "00000000-0000-0000-0000-000000000000" || a.Closed && !a.terminal() {
		return false
	}
	qty, q := decimal(a.Qty)
	price, p := decimal(a.Price)
	fee, b := decimal(a.Fee)
	if !q || !p || !b || fee.Cmp(money.Int(10000)) >= 0 || !isCrypto(o.Symbol) && !fee.IsZero() {
		return false
	}
	switch a.Status {
	case "accepted", "new", "pending_new", "accepted_for_bidding", "rejected":
		if !qty.IsZero() {
			return false
		}
	case "filled", "partially_filled":
		if qty.IsZero() {
			return false
		}
	case "canceled", "expired", "pending_cancel", "pending_replace":
	default:
		return false
	}
	if qty.IsZero() {
		return price.IsZero() && fee.IsZero()
	}
	if price.IsZero() {
		return false
	}
	var full bool
	if o.LimitPrice != nil {
		limit, _ := decimal(o.LimitPrice.String())
		if o.Side == "buy" && price.Cmp(limit) > 0 || o.Side == "sell" && price.Cmp(limit) < 0 {
			return false
		}
	}
	if o.Side == "buy" && o.LimitPrice == nil {
		limit, _ := decimal(o.Notional.String())
		remaining := limit.Sub(qty.Mul(price))
		if remaining.Sign() < 0 {
			return false
		}
		full = remaining.Cmp(price.Mul(money.MustParse("0.000000001"))) < 0
	} else {
		limit, _ := decimal(o.Qty.String())
		if qty.Cmp(limit) > 0 {
			return false
		}
		full = qty == limit
	}
	return (a.Status != "filled" || full) && (a.Status != "partially_filled" || !full)
}

func (c *cycle) observe(ctx context.Context, root *os.Root, send exchange, t *tracked) error {
	res, err := lookup(ctx, send, t.Order.ID)
	var a observation
	if err != nil || res.Code != http.StatusOK || !canonical(res.Body, &a) || !a.valid(t.Order) {
		return errHold
	}
	qty, _ := decimal(a.Qty)
	if t.AckFill == "filled" && a.Status != "filled" || t.AckFill == "partially_filled" && qty.IsZero() {
		return errHold
	}
	if prev := t.Last; prev != nil {
		old, _ := decimal(prev.Qty)
		if t.Order.LimitPrice != nil && !incrementWithinLimit(t.Order, *prev, a) {
			return errHold
		}
		if prev.Broker != a.Broker || qty.Cmp(old) < 0 || prev.terminal() && a != *prev {
			return errHold
		}
	}
	t.Last = &a
	return c.save(root)
}

func (c *cycle) confirm(ctx context.Context, root *os.Root, send exchange, breaker, emptyExit bool, current forward) error {
	seen := map[string]bool{}
	var unresolved bool
	for j := range c.Orders {
		t := &c.Orders[j]
		if err := c.observe(ctx, root, send, t); err != nil {
			return err
		}
		if seen[t.Last.Broker] {
			return errHold
		}
		seen[t.Last.Broker] = true
		// A terminal lookup still needs the account proof in settle, even
		// if the buy expired or closed partially during cancellation.
		if t.Last.terminal() {
			continue
		}
		// Resting limit sells must clear before a priority market exit.
		// A buy can be unfilled with no liquidation intent. Outside the
		// breaker only its own sleeve's empty target revokes that buy.
		cancel := (breaker || emptyExit) && t.Order.LimitPrice != nil
		if t.Order.Side == "buy" {
			empty := current.ETFHeld == ""
			if isCrypto(t.Order.Symbol) {
				empty = current.CryptoHeld == ""
			}
			cancel = breaker || empty && t.Order.LimitPrice != nil
		}
		if !cancel || t.Last.Status == "pending_cancel" {
			unresolved = true
			continue
		}
		// A crash can precede DELETE. Retry only after the fresh lookup.
		if !t.CancelRequested {
			t.CancelRequested = true
			if err := c.save(root); err != nil {
				return err
			}
		}
		res, err := send(ctx, http.MethodDelete, t.Last.Broker, nil)
		if err != nil || res.Code != http.StatusNoContent || string(res.Body) != "null" {
			return errHold
		}
		if err = c.observe(ctx, root, send, t); err != nil || !t.Last.terminal() {
			return errHold
		}
	}
	if unresolved {
		return errHold
	}
	return nil
}

func inventory(s snapshot) map[string]money.Decimal {
	units := map[string]money.Decimal{}
	for _, p := range s.Positions {
		units[p.Symbol], _ = decimal(p.Qty)
	}
	return units
}

// Account for simultaneous ETF and crypto orders against one opening cash
// balance. Buy fees are netted in base units and sell fees in USD.
func (c cycle) checkBalances(after snapshot) ([]fill, error) {
	cash, _ := cashBalance(c.Before.Cash)
	units := inventory(c.Before)
	var fills []fill
	for _, t := range c.Orders {
		a := t.Last
		qty, _ := decimal(a.Qty)
		if qty.IsZero() {
			continue
		}
		price, _ := decimal(a.Price)
		bps, _ := decimal(a.Fee)
		net := money.Int(1).Sub(bps.Quo(money.Int(10000)))
		value := qty.Mul(price)
		if a.Side == "buy" {
			units[a.Symbol] = units[a.Symbol].Add(qty.Mul(net))
			cash = cash.Sub(value)
		} else {
			units[a.Symbol] = units[a.Symbol].Sub(qty)
			cash = cash.Add(value.Mul(net))
			if a.Symbol == "BTC/USD" && units[a.Symbol].Cmp(owner) < 0 {
				return nil, errHold
			}
		}
		fills = append(fills, fill{a.ID, c.Receipt.Strategy, a.Symbol, c.Receipt.AsOf, a.Side, price.String(), bps.String()})
	}
	actual, _ := cashBalance(after.Cash)
	if cash != actual || len(after.PendingBuys) != 0 {
		return nil, errHold
	}
	for _, p := range after.Positions {
		qty, _ := decimal(p.Qty)
		available, _ := decimal(p.Available)
		if units[p.Symbol] != qty || available != qty {
			return nil, errHold
		}
		delete(units, p.Symbol)
	}
	for _, q := range units {
		if !q.IsZero() {
			return nil, errHold
		}
	}
	return fills, nil
}

func restorePending(root *os.Root, s snapshot) (cycle, error) {
	source := s.PendingSource
	c := cycle{Receipt: source.Receipt, Before: source.Before, Pricing: s.PendingPricing}
	c.Receipt.Episodes = nil
	p, err := planWith(c.Receipt, c.Before, false, c.Pricing)
	if err != nil || p.Breaker || len(s.PendingBuys) == 0 || len(c.Before.PendingBuys) != 0 || c.Before.PendingSource != nil || !s.At.After(c.Before.At) {
		return cycle{}, errHold
	}
	for _, i := range p.Intents {
		if i.Order != nil && i.Order.Side == "buy" && slices.Contains(s.PendingBuys, i.Symbol) {
			c.Orders = append(c.Orders, tracked{Order: *i.Order})
		}
	}
	if len(c.Orders) != len(s.PendingBuys) {
		return cycle{}, errHold
	}
	for _, t := range c.Orders {
		raw, err := json.Marshal(t.Order)
		if err != nil || reserve(root, t.Order, raw) != nil {
			return cycle{}, errHold
		}
	}
	return c, c.save(root)
}

func (c cycle) settle(ctx context.Context, root *os.Root, send exchange, trigger, after snapshot, breaker *bool, explicitPost, emptyExit bool, current forward) error {
	var err error
	if !c.Confirmed.IsZero() {
		*breaker = *breaker || c.Flatten
		if after.At.Before(c.Confirmed) {
			return errHold
		}
		if after.At.Equal(c.Confirmed) {
			if _, err = c.checkBalances(after); err != nil || len(trigger.PendingBuys) > 0 {
				return errHold
			}
			return c.release(root)
		}
		if err = c.release(root); err != nil {
			return err
		}
		c = cycle{}
	}
	if len(c.Orders) == 0 && trigger.PendingSource != nil && *breaker {
		c, err = restorePending(root, trigger)
		if err != nil {
			return err
		}
	}
	if len(c.Orders) == 0 {
		if len(trigger.PendingBuys) > 0 || len(after.PendingBuys) > 0 || explicitPost {
			return errHold
		}
		return nil
	}
	if !after.At.After(c.Before.At) || trigger.At.Before(c.Before.At) {
		return errHold
	}
	for j, symbol := range trigger.PendingBuys {
		if slices.Contains(trigger.PendingBuys[:j], symbol) || !slices.ContainsFunc(c.Orders, func(t tracked) bool { return t.Order.Side == "buy" && t.Order.Symbol == symbol }) {
			return errHold
		}
	}
	// A restart or recovery in equity during the cancellation must not
	// turn the in-flight breaker exit back into an entry.
	if *breaker && !c.Flatten {
		c.Flatten = true
		if err = c.save(root); err != nil {
			return err
		}
	}
	*breaker = c.Flatten
	if err = c.confirm(ctx, root, send, c.Flatten, emptyExit, current); err != nil {
		return err
	}
	fills, err := c.checkBalances(after)
	if err != nil || appendFills(root, fills) != nil {
		return errHold
	}
	c.Confirmed = after.At
	if c.Flatten {
		// A confirmed buy cancellation is not a confirmed flatten. Carry
		// the exit across bars until the reconciled positions are flat.
		book, err := holdings(after.Positions)
		if err != nil {
			return errHold
		}
		c.Flatten = false
		for _, h := range book {
			c.Flatten = c.Flatten || !h.units.IsZero()
		}
	}
	if err = c.save(root); err != nil {
		return err
	}
	return c.release(root)
}

// An empty plan alone is not settlement. Re-read the durable confirmation
// after claim release, including on restart between confirmation and unlink.
// A previous cycle from before the breach cannot discharge a newer latch.
func (l breakerLatch) clearIfReconciled(root *os.Root, after snapshot) error {
	c, err := loadCycle(root)
	if err != nil {
		return errHold
	}
	if c.Confirmed.IsZero() || c.Confirmed.Before(l.At) || c.Flatten || after.PendingSource != nil {
		return nil
	}
	if _, err := c.checkBalances(after); err != nil {
		return errHold
	}
	book, err := holdings(after.Positions)
	if err != nil {
		return errHold
	}
	for _, h := range book {
		if !h.units.IsZero() {
			return nil
		}
	}
	return l.clear(root)
}
