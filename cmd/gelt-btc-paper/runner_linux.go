//go:build gelt_btc_paper

package main

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"time"
)

type runner struct {
	api     paperAPI
	state   store
	release string
	now     func() instant
}

type receipt struct {
	*settlement
	Status                                  string
	Approval, ClientID, BrokerID, FilledBTC string `json:",omitempty"`
	Hold                                    bool
}

func (r runner) prepare(ctx context.Context, m plan) (receipt, error) {
	if m.Release != r.release || m.remaining(r.now()) <= 0 || r.api.preflight(ctx, m) != nil {
		return receipt{}, errHold
	}
	err := r.state.locked(func() error {
		if !r.state.absent("stop") || !r.state.absent("intent") || m.remaining(r.now()) <= 0 {
			return errHold
		}
		return r.state.once("plan", m.bytes())
	})
	if err != nil {
		return receipt{}, errHold
	}
	return receipt{Status: "prepared", Approval: m.approval(), ClientID: m.client()}, nil
}

// Serialize the final grant with Stop, never the transport itself.
type admission struct {
	outcome *postOutcome
	gate    *breakoutGate
	r       runner
	m       plan
}

func (a admission) RoundTrip(req *http.Request) (*http.Response, error) {
	s := a.r.state
	grant := func() error {
		return s.locked(func() error {
			if !s.absent("stop") || !bytes.Equal(s.read("intent"), a.m.intent()) || req.Context().Err() != nil || a.m.remaining(a.r.now()) <= 0 {
				return errHold
			}
			return nil
		})
	}
	var err error
	if a.gate == nil {
		err = grant()
	} else {
		err = a.gate.predecessor(a.m, grant)
	}
	if err != nil {
		return nil, errBeforePost
	}
	a.outcome.Phase = "no_response"
	res, err := a.r.api.rt.RoundTrip(req)
	if res != nil && res.StatusCode >= 100 && res.StatusCode <= 599 {
		a.outcome.HTTPStatus = res.StatusCode
		a.outcome.Phase = "response_invalid"
	}
	return res, err
}

// Commit the only intent before attempting the POST. Lost acknowledgement,
// process death and timeout all require original-ID reconciliation.
func (r runner) submit(ctx context.Context, m plan) (receipt, error) {
	return r.submitChecked(ctx, m, nil)
}

func (r runner) submitChecked(ctx context.Context, m plan, gate *breakoutGate) (result receipt, resultErr error) {
	s := r.state
	if !s.absent("intent") || !s.absent("stop") {
		return receipt{}, errHold
	}
	if m.remaining(r.now()) <= 0 || r.api.preflight(ctx, m) != nil {
		_ = s.stop()
		return receipt{}, errHold
	}
	// Only the writer of the immutable intent can record this attempt.
	// A competing caller or restart must never create or replace its outcome.
	owned := false
	outcome := postOutcome{Phase: "before_post"}
	defer func() {
		if owned && !outcome.persist(s, resultErr) {
			result, resultErr = receipt{}, errOutcomeUnavailable
		}
	}()
	var remaining time.Duration
	err := s.locked(func() error {
		if string(s.read("rollback")) != m.approval() || !s.absent("stop") || !bytes.Equal(s.read("plan"), m.bytes()) || ctx.Err() != nil || m.remaining(r.now()) <= 0 {
			return errHold
		}
		if s.once("intent", m.intent()) != nil {
			return errHold
		}
		owned = true
		remaining = m.remaining(r.now())
		if remaining <= 0 {
			return errHold
		}
		return nil
	})
	if err != nil {
		if s.absent("intent") {
			_ = s.stop()
		}
		return receipt{}, errHold
	}
	ctx, cancel := context.WithTimeout(ctx, remaining)
	defer cancel()
	api := r.api
	api.rt = admission{r: r, m: m, gate: gate, outcome: &outcome}
	raw, err := api.request(ctx, http.MethodPost, "orders", nil, m.payload())
	if err != nil {
		return receipt{}, err
	}
	o, err := m.decode(s, raw)
	if err != nil || s.bind(o) != nil {
		// Decode first so the durable conflict checks always run.
		if !json.Valid(raw) {
			return receipt{}, errInvalidResponse
		}
		return receipt{}, errInvalidBinding
	}
	outcome.Phase = "response_bound"
	return receipt{Status: "submitted", ClientID: m.client(), BrokerID: o.ID, FilledBTC: o.Filled, Hold: true}, nil
}

// A fresh owner invocation stops admission first. Rollback remains
// available after the order window. No lookup result can authorize POST.
func (r runner) rollback(ctx context.Context, m plan, target string) (receipt, error) {
	s := r.state
	if s.stop() != nil || !bytes.Equal(s.read("intent"), m.intent()) {
		return receipt{}, errHold
	}
	if _, err := r.api.account(ctx, m, false); err != nil {
		return receipt{}, errHold
	}
	o, err := r.api.lookup(ctx, s, m)
	if err != nil || s.bind(o) != nil {
		return receipt{}, errHold
	}
	out := receipt{Status: "unresolved", ClientID: m.client(), BrokerID: o.ID, FilledBTC: o.Filled, Hold: true}
	if target != "" {
		if !validID(target) || target != o.ID {
			return receipt{}, errHold
		}
		switch o.Status {
		case "new", "accepted", "pending_new", "partially_filled":
		default:
			return receipt{}, errHold
		}
		if s.locked(func() error { return s.once("cancel", []byte(target)) }) != nil {
			return receipt{}, errHold
		}
		if _, err = r.api.request(ctx, http.MethodDelete, "orders/"+target, nil, nil); err != nil {
			return receipt{}, errHold
		}
		out.Status = "cancel_acknowledged"
		return out, nil
	}
	if !o.terminal() || (o.Status == "filled") != same(o.Filled, num(m.Qty)) || o.Status == "rejected" && num(o.Filled).Sign() != 0 {
		return out, nil
	}
	net, err := r.api.residual(ctx, s, m, o)
	if err == nil {
		out.Status = o.Status
		out.settlement = net
		out.Hold = false
	} else {
		out.Status = "reconciliation_pending"
	}
	return out, nil
}
