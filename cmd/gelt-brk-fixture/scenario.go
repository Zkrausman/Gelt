package main

import (
	"os"
	"path/filepath"
)

func proposal(r receipt) event {
	q := original(r)
	return event{Kind: "reserve", At: r.DecisionClock, Order: q, PayloadHash: q.hash(), MaximumNano: 1_000_000_000,
		Scope: coverage{Scope: account, Month: r.Session.Format("2006-01"), AsOf: r.Cutoff, Complete: true, OutsideKnown: true, LagCovered: true, Exclusive: true}}
}
func dispatch(reservation event, fence int64) event {
	reservation.Kind = "dispatch"
	reservation.Fence = fence
	return reservation
}

func brokerReport(b book, status string, seq int64, fills ...execution) snapshot {
	s := snapshot{Order: b.Order, PayloadHash: b.PayloadHash, BrokerID: "fixture-order", Status: status, Sequence: seq,
		Authoritative: true, OrdersComplete: true, FillsComplete: true, PositionComplete: true, Executions: fills}
	for _, f := range fills {
		s.Filled += f.Quantity
	}
	s.Position = s.Filled
	return s
}
func usageReport(b book, nano int64) event {
	return event{Kind: "usage", Usage: usage{ClientID: b.Order.ClientID, PayloadHash: b.PayloadHash, RequestID: "usage/" + b.Order.ClientID,
		Month: b.Coverage.Month, Trusted: true, Final: true, CostKnown: true, NanoUSD: nano}}
}

type checkpoint struct {
	Status                                       string
	Filled, Pending, Released, ModelHeldMicroUSD int64
	Stopped                                      bool
}
type result struct {
	Evidence receipt
	Steps    []checkpoint
	Ledger   book
}

func exercise(in evidence) (result, error) {
	dir, err := os.MkdirTemp("/tmp", "gelt-synthetic-brk-")
	if err != nil {
		return result{}, errRefused
	}
	defer func() { _ = os.RemoveAll(dir) }()
	path := filepath.Join(dir, "simulation.sqlite")
	db, err := openStore(path, true)
	if err != nil {
		return result{}, errRefused
	}
	defer func() { _ = db.Close() }()
	r, err := freeze(db, in)
	if err != nil {
		return result{}, errRefused
	}
	out := result{Evidence: r}
	save := func(b book) {
		out.Steps = append(out.Steps, checkpoint{b.Status, b.Filled, b.Pending, b.Released, b.ModelHeldMicroUSD, b.Stopped})
		out.Ledger = b
	}
	e := proposal(r)
	b, err := transition(db, e)
	if err != nil {
		return result{}, err
	}
	save(b)
	b, err = transition(db, dispatch(e, b.Version))
	if err != nil {
		return result{}, err
	}
	save(b)
	first, late := execution{"execution-a", 4}, execution{"execution-b", 2}
	if err = fakeAccept(db, brokerReport(b, "partially_filled", 1, first)); err != nil {
		return result{}, err
	}
	if err = db.Close(); err != nil {
		return result{}, errRefused
	}
	cold, err := openStore(path, false)
	if err != nil {
		return result{}, errRefused
	}
	defer func() { _ = cold.Close() }()
	b, err = recoverOrder(cold)
	if err != nil {
		return result{}, err
	}
	save(b)
	for _, step := range []event{
		{Kind: "stop"},
		{Kind: "report", Report: brokerReport(b, "cancel_ack", 2, first)},
		{Kind: "report", Report: brokerReport(b, "pending_cancel", 3, late, first)},
		{Kind: "report", Report: brokerReport(b, "canceled", 4, first, late)},
		usageReport(b, 250_000_001),
	} {
		b, err = transition(cold, step)
		if err != nil {
			return result{}, err
		}
		save(b)
	}
	return out, nil
}
