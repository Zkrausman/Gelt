package main

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"slices"
	"strings"
	"time"

	"gelt/internal/money"
)

type fields map[string]json.RawMessage

// Extra broker fields are opaque. Never accept duplicate or case-folded keys.
func object(raw []byte) fields {
	d := json.NewDecoder(bytes.NewReader(raw))
	if t, err := d.Token(); err != nil || t != json.Delim('{') {
		return nil
	}
	f := fields{}
	for d.More() {
		k, err := d.Token()
		key, ok := k.(string)
		var value json.RawMessage
		if err != nil || !ok || f[key] != nil || d.Decode(&value) != nil {
			return nil
		}
		f[key] = value
	}
	if t, err := d.Token(); err != nil || t != json.Delim('}') {
		return nil
	}
	if _, err := d.Token(); err != io.EOF {
		return nil
	}
	return f
}

func (f fields) str(key string) string {
	var s string
	if json.Unmarshal(f[key], &s) != nil {
		return ""
	}
	return s
}

func (f fields) number(key string, scale int) (money.Decimal, bool) {
	text := f.str(key)
	if _, err := money.ParseWireDecimal(text); err != nil {
		return money.Decimal{}, false
	}
	d, err := money.Parse(text)
	_, fraction, _ := strings.Cut(d.String(), ".")
	return d, err == nil && len(fraction) <= scale && d.Abs().Cmp(money.Int(1_000_000_000_000)) < 0
}

func (f fields) symbol() string {
	s := f.str("symbol")
	switch s {
	case "BTCUSD", "ETHUSD":
		return s[:3] + "/USD"
	case "BTC/USD", "ETH/USD", "GLD", "QQQ", "SMH", "TLT", "XLE":
		return s
	}
	return ""
}

type holding struct {
	Symbol    string `json:"symbol"`
	Qty       string `json:"qty"`
	Available string `json:"available"`
	Price     string `json:"price"`
}

type accountSnapshot struct {
	At        time.Time `json:"at"`
	Equity    string    `json:"equity"`
	Cash      string    `json:"free_cash"`
	Positions []holding `json:"positions"`
	Pending   []string  `json:"pending_buys"`
}

func convert(at time.Time, account, positions, orders []byte) ([]byte, error) {
	a := object(account)
	equity, ok := a.number("equity", 2)
	cash, valid := a.number("cash", 18)
	var rows, open []json.RawMessage
	if !ok || !valid || a["currency"] != nil && a.str("currency") != "USD" ||
		json.Unmarshal(positions, &rows) != nil || rows == nil ||
		json.Unmarshal(orders, &open) != nil || open == nil || len(open) >= 50 {
		return nil, errFetch // A full default page cannot prove the open list is complete.
	}
	s := accountSnapshot{at.UTC().Truncate(time.Second), equity.Fixed(2), "", []holding{}, []string{}}
	seen := map[string]bool{}
	for _, row := range rows {
		f := object(row)
		symbol := f.symbol()
		q, qty := f.number("qty", 9)
		b, free := f.number("qty_available", 9)
		p, priced := f.number("current_price", 9)
		if symbol == "" || seen[symbol] || f.str("side") != "long" || !qty || !free || !priced ||
			b.Sign() < 0 || b.Cmp(q) > 0 || p.Sign() <= 0 {
			return nil, errFetch
		}
		seen[symbol] = true
		// Reconcile alone deducts OwnerBTCFloor from both raw quantities.
		s.Positions = append(s.Positions, holding{symbol, q.Fixed(9), b.Fixed(9), p.Fixed(9)})
	}
	for _, row := range open {
		f := object(row)
		symbol := f.symbol()
		if symbol == "" {
			return nil, errFetch
		}
		switch f.str("side") {
		case "sell":
			continue
		case "buy":
			if !slices.Contains(s.Pending, symbol) {
				s.Pending = append(s.Pending, symbol)
			}
		default:
			return nil, errFetch
		}
		// Never credit projected sales. Reserve the full buy even on a partial fill.
		hold, ok := f.number("notional", 18)
		if ok && f["qty"] != nil && string(f["qty"]) != "null" {
			return nil, errFetch
		}
		if !ok && (f["notional"] == nil || string(f["notional"]) == "null") {
			q, qty := f.number("qty", 9)
			p, price := f.number("limit_price", 9)
			hold, ok = q.Mul(p), qty && price && q.Sign() > 0
		}
		if !ok || hold.Sign() <= 0 {
			return nil, errFetch
		}
		cash = cash.Sub(hold)
	}
	if cash.Abs().Cmp(money.Int(1_000_000_000_000)) >= 0 {
		return nil, errFetch
	}
	_, fraction, _ := strings.Cut(cash.String(), ".")
	s.Cash = cash.Fixed(max(2, len(fraction)))
	slices.Sort(s.Pending)
	return json.Marshal(s)
}

func fetchSnapshot(ctx context.Context, path string, rt http.RoundTripper, now func() time.Time) error {
	dir, err := stateDirectory(path)
	if err != nil {
		return errFetch
	}
	defer func() { _ = dir.Close() }()
	info, err := dir.Stat()
	if err != nil {
		return errFetch
	}
	at := now()
	initial, err := authorize(dir, at)
	if err != nil {
		return errFetch
	}
	check := func() (credentials, error) {
		current, err := stateDirectory(path)
		if err != nil {
			return credentials{}, errFetch
		}
		defer func() { _ = current.Close() }()
		stat, err := current.Stat()
		names, listErr := current.Readdirnames(5)
		if err != nil || !os.SameFile(info, stat) || listErr != nil {
			return credentials{}, errFetch
		}
		for _, name := range names {
			switch name {
			case "manifest.json", "OWNER_APPROVED", "paper.env":
			case "snapshot.json":
				if _, err := privateFile(int(current.Fd()), name, maxResponse); err != nil {
					return credentials{}, errFetch
				}
			default:
				return credentials{}, errFetch
			}
		}
		a, err := authorize(current, now())
		if err != nil || a != initial {
			return credentials{}, errFetch
		}
		return a.credentials, nil
	}
	if rt == nil {
		rt = fixedTLS()
	}
	client := fence{rt, check}
	var bodies [3][]byte
	for i, resource := range []string{"account", "positions", openOrders} {
		bodies[i], err = client.get(ctx, resource)
		if err != nil {
			return errFetch
		}
	}
	data, err := convert(at, bodies[0], bodies[1], bodies[2])
	if _, authErr := check(); err != nil || authErr != nil || ctx.Err() != nil {
		return errFetch
	}
	return publish(dir, data)
}
