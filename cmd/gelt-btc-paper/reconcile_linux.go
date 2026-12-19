//go:build gelt_btc_paper

package main

import (
	"context"
	"math/big"
	"net/url"
	"time"
)

type ledger struct {
	qty, paid, fee big.Rat
	seen           map[string]string
}

func (l *ledger) add(s store, raw []byte, m plan, o order) bool {
	f := selectFields(raw, "id", "activity_type", "symbol", "order_id", "side", "qty", "price", "net_amount")
	id := f.str("id")
	if id == "" || len(id) > 256 || !btc(f.str("symbol")) {
		return false
	}
	var economics string
	var price *big.Rat
	name := activityName(id)
	q := num(f.str("qty"))
	if q == nil {
		return false
	}
	switch f.str("activity_type") {
	case "FILL":
		price = num(f.str("price"))
		if f.str("order_id") != o.ID || f.str("side") != "buy" || price == nil || price.Sign() <= 0 || price.Cmp(num(m.Price)) > 0 || q.Sign() <= 0 {
			return false
		}
		economics = "fill:" + o.ID + ":" + q.RatString() + ":" + price.RatString()
	case "CFEE":
		// BTC fees can post later, without an order ID. Require exclusive
		// activity and reconcile the exact credited asset against the position.
		if q.Sign() >= 0 || !same(f.str("net_amount"), new(big.Rat)) || f.str("order_id") != "" && f.str("order_id") != o.ID {
			return false
		}
		economics = "fee:" + q.RatString()
	default:
		return false
	}
	if !s.remember(name, economics) {
		return false
	}
	if l.seen[name] != "" {
		return true
	}
	l.seen[name] = economics
	if price != nil {
		l.qty.Add(&l.qty, q)
		l.paid.Add(&l.paid, new(big.Rat).Mul(q, price))
	} else {
		l.fee.Sub(&l.fee, q)
	}
	return true
}

func (a paperAPI) activities(ctx context.Context, s store, m plan, o order) (ledger, error) {
	l := ledger{seen: map[string]string{}}
	q := url.Values{"after": {m.Start.UTC.Format(time.RFC3339Nano)}, "direction": {"asc"}, "page_size": {"100"}}
	cursors := map[string]bool{}
	for range 8 {
		rows, err := a.list(ctx, "account/activities", q)
		if err != nil {
			return ledger{}, errHold
		}
		// Keep all received evidence even if an earlier row vetoes this page.
		invalid := len(rows) > 100
		for _, raw := range rows {
			if !l.add(s, raw, m, o) {
				// The account is exclusive. A conflicting execution or fee
				// cannot become trustworthy by disappearing from a later scan.
				s.conflict(o.ID)
				invalid = true
				continue
			}
			if l.qty.Cmp(num(o.Filled)) > 0 {
				s.conflict(l.qty.RatString())
				return ledger{}, errHold
			}
		}
		if invalid {
			return ledger{}, errHold
		}
		if len(rows) < 100 {
			return l, nil
		}
		id := selectFields(rows[len(rows)-1], "id").str("id")
		if cursors[id] {
			return ledger{}, errHold
		}
		cursors[id] = true
		q.Set("page_token", id)
	}
	return ledger{}, errHold
}

type settlement struct {
	ResidualBTC, FeeBTC, ClosingCashUSD string
	UniqueActivities                    int
}

func (a paperAPI) residual(ctx context.Context, s store, m plan, o order) (*settlement, error) {
	if !a.noOpen(ctx, m.client(), o.ID, s) {
		return nil, errHold
	}
	l, err := a.activities(ctx, s, m, o)
	if err != nil || !same(o.Filled, &l.qty) || l.qty.Sign() > 0 && l.fee.Sign() == 0 ||
		new(big.Rat).Mul(&l.fee, num(m.Price)).Cmp(num(m.MaxFeeUSD)) > 0 {
		return nil, errHold
	}
	net := new(big.Rat).Sub(&l.qty, &l.fee)
	if net.Sign() < 0 || l.qty.Sign() > 0 && net.Sign() == 0 {
		return nil, errHold
	}
	rows, err := a.list(ctx, "positions", nil)
	if err != nil || len(rows) > 1 || (net.Sign() == 0) != (len(rows) == 0) {
		return nil, errHold
	}
	if len(rows) == 1 {
		f := selectFields(rows[0], "asset_class", "symbol", "side", "qty")
		if f.str("asset_class") != "crypto" || !btc(f.str("symbol")) || f.str("side") != "long" || !same(f.str("qty"), net) {
			return nil, errHold
		}
	}
	cash, err := a.account(ctx, m, false)
	if err != nil || !same(cash, new(big.Rat).Sub(num(m.Cash), &l.paid)) {
		return nil, errHold
	}
	last, err := a.lookup(ctx, s, m)
	if err != nil || s.bind(last) != nil || last.ID != o.ID || last.Status != o.Status || !same(last.Filled, &l.qty) || !a.noOpen(ctx, m.client(), o.ID, s) || !s.consistent(l.seen) {
		return nil, errHold
	}
	return &settlement{net.FloatString(18), l.fee.FloatString(18), cash, len(l.seen)}, nil
}
