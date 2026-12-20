//go:build gelt_btc_paper

package main

import (
	"bytes"
	"context"
	"encoding/json"
	"math/big"
	"net/http"
	"net/url"
	"regexp"
	"time"

	"gelt/internal/brk150"
)

const (
	marketCommand = "--brk150-paper"
	ownerBTC      = "0.000207247"
	marketRoute   = origin + "/v2/orders"
)

// Supplied only by the supervisor. Approval covers a distinct market run,
// never a legacy limit plan. Each run spans at most one UTC decision.
type marketRun struct {
	Account, Release, Route string
	Start                   instant
	End                     time.Time
}

// A production binding must opt in explicitly. Never accept a caller
// configured HTTP client, proxy, redirect policy or retry transport.
type fixedMarketPaper struct{}

func (fixedMarketPaper) RoundTrip(req *http.Request) (*http.Response, error) {
	return fixedTransport().RoundTrip(req)
}

type marketBinding struct {
	run      marketRun
	client   string
	observed func([]byte)
	// Acquire sole account mutation authority until release, including
	// across transport and outcome persistence. Refuse if another writer
	// can act or an earlier intent is unresolved. Stop remains independent.
	inventory func(context.Context, marketRun) (inventoryLease, error)
}

type inventoryLease struct {
	// Reconcile a fresh snapshot under the same reservation on each call.
	snapshot func(context.Context) (managed, available string, err error)
	release  func()
	reserve  func(string, []byte) error
}

func encoded(v any) []byte { b, _ := json.Marshal(v); return b }

type marketReceipt struct {
	Decision string
	Phase    string
	Hold     bool
}

type marketIntent struct {
	Approval, Signal, Decision string
	End                        time.Time
	KnownAt                    instant
	Route                      string
	Payload                    json.RawMessage
}

var marketQty = regexp.MustCompile(`^(0|[1-9][0-9]{0,15})(\.[0-9]{1,9})?$`)

func marketPayload(decision, managed, available, client string) ([]byte, error) {
	qty, free := num(managed), num(available)
	if !marketQty.MatchString(managed) || qty == nil || free == nil || new(big.Rat).Add(qty, num(ownerBTC)).Cmp(free) > 0 {
		return nil, errHold
	}
	w := struct {
		Symbol   string `json:"symbol"`
		Side     string `json:"side"`
		Type     string `json:"type"`
		TIF      string `json:"time_in_force"`
		Client   string `json:"client_order_id"`
		Notional string `json:"notional,omitempty"`
		Qty      string `json:"qty,omitempty"`
	}{Symbol: "BTC/USD", Type: "market", TIF: "ioc", Client: client}
	switch decision {
	case "LONG":
		if qty.Sign() != 0 {
			return nil, nil
		}
		w.Side, w.Notional = "buy", "10.00"
	case "CASH":
		if qty.Sign() == 0 {
			return nil, nil
		}
		w.Side, w.Qty = "sell", managed
	default:
		return nil, errHold
	}
	return json.Marshal(w)
}

func (op *paperOperator) marketStep(ctx context.Context, s store) (marketReceipt, error) {
	held := marketReceipt{Phase: "halt", Hold: true}
	if op.market == nil {
		return held, errHold
	}
	run := op.market.run
	auth := encoded(run)
	if !validID(run.Account) || len(run.Release) != 64 || run.Release != op.release || run.Route != marketRoute ||
		run.Start.Boot <= 0 || run.Start.Epoch == "" || run.Start.UTC.IsZero() || !run.End.After(run.Start.UTC) || run.End.After(run.Start.UTC.Add(24*time.Hour)) ||
		len(auth) == 0 || digest(auth) != op.approval || !bytes.Equal(s.read("market-run"), auth) || !s.absent("plan") || !s.absent("conflict") {
		return held, errHold
	}
	api := op.api
	switch api.rt.(type) {
	case replayTransport:
	case fixedMarketPaper:
		if !validAuth(api.key) || !validAuth(api.secret) || binaryHash() != run.Release {
			return held, errHold
		}
	default:
		return held, errHold
	}
	// Recovery still verifies the account, but needs no fresh signal,
	// inventory, trading permission, or remaining run time.
	client := "brk-" + op.approval[:40]
	if op.market.client != "" {
		client = op.market.client
	}
	if !s.absent("intent") {
		raw := s.read("intent")
		var i marketIntent
		if json.Unmarshal(raw, &i) != nil || i.Approval != op.approval || i.Route != marketRoute || !bytes.Equal(encoded(i), raw) ||
			string(s.read("market-signal")) != i.Signal || string(s.read("breakout")) != digest(raw) || selectFields(i.Payload, "client_order_id").str("client_order_id") != client {
			return held, errHold
		}
		if _, err := api.checkedAccount(ctx, run.Account, false); err != nil {
			return held, errHold
		}
		held.Decision = i.Decision
		held.Phase = "lookup"
		body, err := api.request(ctx, http.MethodGet, "orders:by_client_order_id", url.Values{"client_order_id": {client}}, nil)
		if err != nil {
			return held, errHold
		}
		if err := bindMarket(s, i.Payload, body); err != nil {
			return held, err
		}
		if op.market.observed != nil {
			op.market.observed(body)
		}
		return held, nil
	}
	if !s.absent("stop") || !s.absent("market-signal") || !s.absent("breakout") || !s.absent("no-order") || !s.absent("post-outcome") || !noExecution(s) || op.daily == nil || op.market.inventory == nil {
		return held, errHold
	}
	if remainingWindow(run.Start, run.End, op.now()) <= 0 {
		_ = s.stop()
		return held, errHold
	}
	d, readErr := op.daily(ctx)
	if remainingWindow(run.Start, run.End, op.now()) <= 0 || !s.absent("stop") {
		_ = s.stop()
		return held, errHold
	}
	g, gateErr := d.gate(run.Start, store{}, "", "")
	now := g.signalClock(run.Start, run.End, op.now)
	decision := brk150.Decision(brk150.Maximum(g.priorCloses), g.close)
	// A collector gap is a normal no-order observation. No broker or
	// journal failure is converted to a market-data gap.
	qualified := readErr == nil && gateErr == nil && decision != "NO_DECISION" && now != nil && !now().UTC.IsZero()
	if !qualified {
		return marketReceipt{Decision: "NO_DECISION", Phase: "no_order"}, nil
	}
	signal := encoded([]any{d.seed, d.signal, d.seedAt, d.knownAt})
	held.Decision = decision
	// Claim this decision before reading inventory or checking the account.
	// Failed preflight or process death cannot re-arm a revised signal.
	signalID := digest(signal)
	if len(signal) == 0 || s.locked(func() error {
		if !s.absent("stop") || !s.absent("intent") || !s.absent("conflict") || remainingWindow(run.Start, run.End, now()) <= 0 {
			return errHold
		}
		return s.once("market-signal", []byte(signalID))
	}) != nil {
		return held, errHold
	}
	lease, err := op.market.inventory(ctx, run)
	if err != nil || lease.release == nil {
		return held, errHold
	}
	defer lease.release()
	if lease.snapshot == nil {
		return held, errHold
	}
	managed, available, err := lease.snapshot(ctx)
	if err != nil {
		return held, errHold
	}
	payload, err := marketPayload(decision, managed, available, client)
	if err != nil {
		return held, errHold
	}
	intent := encoded(marketIntent{op.approval, signalID, decision, g.signalEnd, g.knownAt, marketRoute, payload})
	if len(intent) == 0 {
		return held, errHold
	}
	if len(payload) > 0 {
		if !api.noOpen(ctx, "", "", store{}) {
			return held, errHold
		}
		if _, err := api.checkedAccount(ctx, run.Account, true); err != nil {
			return held, errHold
		}
		// A previously open IOC can finish during preflight. Re-read
		// available and managed BTC before committing, never resize an exit.
		net, free, e := lease.snapshot(ctx)
		if e != nil {
			return held, errHold
		}
		refreshed, e := marketPayload(decision, net, free, client)
		if e != nil || !bytes.Equal(payload, refreshed) {
			return held, errHold
		}
	}
	// The grant and Stop share the same independently opened directory lock.
	// Never hold it across network I/O. A crash burns the decision slot.
	check := func() error {
		at := now()
		if at.UTC.IsZero() {
			return errHold
		}
		if remainingWindow(run.Start, run.End, at) <= 0 {
			_ = s.once("stop", []byte("stop"))
			return errHold
		}
		if ctx.Err() != nil || string(s.read("market-signal")) != signalID || !s.absent("stop") || !s.absent("conflict") || !bytes.Equal(s.read("market-run"), auth) {
			return errHold
		}
		return nil
	}
	if s.locked(func() error {
		if check() != nil || !s.absent("intent") || s.once("breakout", []byte(digest(intent))) != nil {
			return errHold
		}
		if len(payload) == 0 {
			return s.once("no-order", intent)
		}
		return s.once("intent", intent)
	}) != nil {
		return held, errHold
	}
	if len(payload) == 0 {
		return marketReceipt{Decision: decision, Phase: "no_order"}, nil
	}
	if lease.reserve != nil {
		if lease.reserve(decision, payload) != nil {
			return held, errHold
		}
	} else if _, replay := api.rt.(replayTransport); !replay {
		return held, errHold
	}
	diagnostic := marketOutcome{Phase: "before_post"}
	api.rt = marketTransport{api: api, out: &diagnostic, grant: func() error {
		return s.locked(func() error {
			if !bytes.Equal(s.read("intent"), intent) || string(s.read("breakout")) != digest(intent) || !s.absent("post-outcome") {
				return errHold
			}
			return check()
		})
	}}
	body, err := api.request(ctx, http.MethodPost, "orders", nil, payload)
	if err == nil {
		err = bindMarket(s, payload, body)
		if err == nil {
			diagnostic.Phase = "bound"
		}
	}
	if s.once("post-outcome", encoded(diagnostic)) != nil {
		return held, errOutcomeUnavailable
	}
	held.Phase = diagnostic.Phase
	return held, err
}
