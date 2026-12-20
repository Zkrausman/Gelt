//go:build gelt_btc_paper

package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strings"
	"time"

	"gelt/internal/brk150/inventory"
	"golang.org/x/sys/unix"
)

func (w *window) position(ctx context.Context) (inventory.Position, error) {
	a := w.api
	p := inventory.Position{Account: w.run.Account}
	rows, err := a.list(ctx, "positions", nil)
	if err != nil {
		return p, errHold
	}
	found := false
	for _, row := range rows {
		f := selectFields(row, "symbol", "qty", "qty_available", "side")
		if f.str("symbol") == "" {
			return p, errHold
		}
		if !btc(f.str("symbol")) {
			continue
		}
		if found || f.str("side") != "long" {
			return p, errHold
		}
		found = true
		p.Total, err = inventory.Parse(f.str("qty"))
		if err != nil {
			return p, errHold
		}
		p.Available, err = inventory.Parse(f.str("qty_available"))
		if err != nil {
			return p, errHold
		}
	}
	if !found {
		return p, errHold
	}
	p.OpenOrdersChecked = a.noOpen(ctx, "", "", store{})
	return p, nil
}

// The worker owns the permanent campaign lock. Exclude the manual UI and
// the legacy one-shot grant as well, without ever locking out window Stop.
func (w *window) acquire(ctx context.Context, run marketRun) (inventoryLease, error) {
	if _, err := w.api.checkedAccount(ctx, run.Account, true); err != nil {
		return inventoryLease{}, errHold
	}
	var locks []store
	release := func() {
		for _, l := range locks {
			_ = l.dir.Close()
		}
	}
	for _, name := range []string{".gelt-manual-btc", priorSlot} {
		l, err := openPrivateDir(w.home + "/" + name)
		if err != nil {
			release()
			return inventoryLease{}, errHold
		}
		locks = append(locks, l)
		if unix.Flock(int(l.dir.Fd()), unix.LOCK_EX|unix.LOCK_NB) != nil {
			release()
			return inventoryLease{}, errHold
		}
	}
	var before inventory.Position
	var minimum int64
	return inventoryLease{release: release, snapshot: func(ctx context.Context) (string, string, error) {
		raw, err := w.api.request(ctx, http.MethodGet, "assets/BTCUSD", nil, nil)
		f := selectFields(raw, "symbol", "tradable", "min_order_size")
		if err != nil || !btc(f.str("symbol")) || string(f["tradable"]) != "true" {
			return "", "", errHold
		}
		minimum, err = inventory.Parse(f.str("min_order_size"))
		if err != nil || minimum <= 0 {
			return "", "", errHold
		}
		st, err := w.j.Read(minimum)
		if err != nil || st.Conflict || st.Residual {
			return "", "", errHold
		}
		for _, r := range st.Orders {
			if !r.Settled {
				return "", "", errHold
			}
		}
		before, err = w.position(ctx)
		if err != nil || !before.OpenOrdersChecked || before.Total-inventory.Floor != st.Managed || before.Total != before.Available {
			return "", "", errHold
		}
		return inventory.Decimal(st.Managed), inventory.Decimal(before.Available), nil
	}, reserve: func(signal string, payload []byte) error {
		i, err := w.j.Reserve(inventory.Decision{Slot: w.slot, Signal: signal, Minimum: minimum, Before: before, Authorized: true})
		f := selectFields(payload, "client_order_id", "side", "notional", "qty")
		if err != nil || i.ClientID == "" || i.ClientID != f.str("client_order_id") || i.Side != f.str("side") || i.Notional != f.str("notional") || i.Qty != f.str("qty") {
			return errHold
		}
		return nil
	}}, nil
}

// A full page cannot prove coverage. Leave the hold in place on incomplete
// scans. Ignore unrelated instruments, never an unrelated BTC movement.
func (w *window) activities(ctx context.Context, e *inventory.Evidence) error {
	q := url.Values{"after": {w.run.Start.UTC.Format(time.RFC3339Nano)}, "direction": {"asc"}, "page_size": {"100"}}
	rows, err := w.api.list(ctx, "account/activities", q)
	if err != nil || len(rows) >= 100 {
		return errHold
	}
	seen := map[string]string{}
	var unattributed int64
	for _, row := range rows {
		f := selectFields(row, "symbol", "order_id", "activity_type", "id", "qty", "side")
		sym := f.str("symbol")
		if sym == "" {
			// Cash deposits and withdrawals have no instrument. Never
			// infer a cash movement from an absent symbol alone.
			switch f.str("activity_type") {
			case "CSD", "CSW":
				continue
			}
			return errHold
		}
		if !btc(sym) && sym != "BTC" {
			continue
		}
		id, oid := f.str("id"), f.str("order_id")
		qty, parseErr := inventory.Parse(strings.TrimPrefix(f.str("qty"), "-"))
		if id == "" || parseErr != nil || qty == 0 || (oid != "" && oid != e.OrderID) {
			w.s.conflict(digest(row))
			return errHold
		}
		switch f.str("activity_type") {
		case "FILL":
			if oid != e.OrderID || strings.HasPrefix(f.str("qty"), "-") || f.str("side") != e.Intent.Side {
				w.s.conflict(digest(row))
				return errHold
			}
			e.Fills = append(e.Fills, inventory.Fill{ID: id, Account: w.run.Account, OrderID: oid, Symbol: "BTC/USD", Side: e.Intent.Side, Qty: qty})
		case "CFEE":
			if !strings.HasPrefix(f.str("qty"), "-") || e.Intent.Side != "buy" || e.Fee != nil {
				return errHold
			}
			if oid == "" {
				if unattributed != 0 || qty != e.Executed/400+(e.Executed%400+200)/400 {
					return errHold
				}
				unattributed = qty
			} else {
				if unattributed != 0 {
					return errHold
				}
				e.Fee = &inventory.Fee{ID: id, Account: w.run.Account, OrderID: oid, Qty: qty}
			}
		default:
			return errHold
		}
		name := activityName(id)
		seen[name] = digest(encoded([]any{oid, f.str("activity_type"), qty, f.str("side")}))
		if !w.s.remember(name, seen[name]) {
			return errHold
		}
	}
	if !w.s.consistent(seen) {
		return errHold
	}
	return nil
}

type cancelTransport struct {
	marketTransport
	target string
}

func (t cancelTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	if r.Method != http.MethodDelete || r.URL.String() != t.target || r.Context().Err() != nil || t.grant() != nil {
		return nil, errHold
	}
	return t.record(r)
}

func (w *window) cancelOrder(ctx context.Context, id string) error {
	if !validID(id) || w.s.absent("stop") || !w.s.absent("conflict") {
		return errHold
	}
	a := w.api
	out := marketOutcome{Phase: "before_cancel"}
	a.rt = cancelTransport{marketTransport{api: a, out: &out, grant: func() error {
		return w.s.once("cancel", []byte(id))
	}}, marketRoute + "/" + id}
	_, err := a.request(ctx, http.MethodDelete, "orders/"+id, nil, nil)
	if out.Phase == "before_cancel" {
		return errHold
	}
	if err == nil {
		out.Phase = "cancel_acknowledged"
	}
	if w.s.once("cancel-outcome", encoded(out)) != nil {
		return errOutcomeUnavailable
	}
	return err
}

// marketStep verifies the original client ID, immutable payload and monotonic
// broker observations before forwarding a lookup here. POST alone never settles.
func (w *window) reconcile(ctx context.Context, cancelID string) (string, error) {
	var raw []byte
	op := w.operator()
	op.market.observed = func(b []byte) { raw = b }
	if w.s.absent("intent") {
		return "unknown", errHold
	}
	if _, err := op.marketStep(ctx, w.s); err != nil || raw == nil {
		return "unknown", errHold
	}
	f := selectFields(raw, "id", "status", "side", "filled_qty", "qty", "notional", "client_order_id")
	id, status := f.str("id"), f.str("status")
	q, err := inventory.Parse(f.str("filled_qty"))
	if err != nil {
		return status, errHold
	}
	var i marketIntent
	if json.Unmarshal(w.s.read("intent"), &i) != nil {
		return status, errHold
	}
	payload := selectFields(i.Payload, "qty", "notional")
	intent := inventory.Intent{Account: w.run.Account, Slot: w.slot, ClientID: f.str("client_order_id"), Symbol: "BTC/USD", Type: "market", TimeInForce: "ioc", Side: f.str("side"), Qty: payload.str("qty"), Notional: payload.str("notional")}
	e := inventory.Evidence{Intent: intent, OrderID: id, Status: status, Executed: q}
	if !(order{Status: status}).terminal() {
		_ = w.j.Reconcile(e)
		if cancelID != "" && cancelID == id {
			return status, w.cancelOrder(ctx, id)
		}
		return status, errHold
	}
	if w.activities(ctx, &e) != nil {
		return status, errHold
	}
	e.After, err = w.position(ctx)
	if err != nil || !e.After.OpenOrdersChecked || !w.s.absent("conflict") {
		return status, errHold
	}
	e.ActivityReconciled = true
	return status, w.j.Reconcile(e)
}
