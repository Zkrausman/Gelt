package main

import (
	"database/sql"
	"math"
	"path/filepath"
	"testing"
	"time"
)

func prepared(t *testing.T, path string) (*sql.DB, event) {
	t.Helper()
	db := store(t, path, true)
	r, err := freeze(db, sample("100.01"))
	if err != nil {
		t.Fatal(err)
	}
	return db, proposal(r)
}
func apply(t *testing.T, db *sql.DB, e event) book {
	t.Helper()
	b, err := simulate(db, e)
	if err != nil {
		t.Fatal(e.Kind, err)
	}
	return b
}
func reject(t *testing.T, db *sql.DB, e event) {
	t.Helper()
	if _, err := simulate(db, e); err == nil {
		t.Fatal("accepted", e.Kind)
	}
}
func current(t *testing.T, db *sql.DB) book {
	t.Helper()
	b, err := inspect(db)
	if err != nil {
		t.Fatal(err)
	}
	return b
}
func sent(t *testing.T) (*sql.DB, book) {
	t.Helper()
	db, e := prepared(t, ":memory:")
	return db, apply(t, db, dispatch(e, apply(t, db, e).Version))
}
func TestLifecycle(t *testing.T) {
	out, err := run([]string{"lifecycle"})
	if err != nil {
		t.Fatal(err)
	}
	r := out.(result)
	b := r.Ledger
	if len(r.Steps) != 8 || !b.Synthetic || b.FakeDispatches != 1 || !b.Terminal || !b.Stopped || b.Pending != 0 || b.Filled != 6 || b.Released != 4 || b.ModelSpentMicroUSD != 250001 || b.ModelHeldMicroUSD != 0 {
		t.Fatal(b)
	}
	for i, p := range r.Steps {
		if p.Filled+p.Pending+p.Released != 10 || (i < 6 && p.Released != 0) || (i < 7 && p.ModelHeldMicroUSD != 1_000_000) || p.Stopped != (i >= 3) {
			t.Fatal(i, p)
		}
	}
	if r.Steps[4].Pending != 6 || r.Steps[5].Pending != 4 || r.Steps[6].Released != 4 {
		t.Fatal(r.Steps)
	}
}
func TestNoAdmission(t *testing.T) {
	for _, mutate := range []func(*evidence){
		func(in *evidence) { in.ETHObserved = false },
		func(in *evidence) { in.Signal.Pages[0].Rows[0].Final = false },
		func(in *evidence) { in.Signal.Pages[0].Rows[0].Close = "100" },
	} {
		db := store(t, ":memory:", true)
		in := sample("100.01")
		mutate(&in)
		r, err := freeze(db, in)
		if err != nil {
			t.Fatal(err)
		}
		reject(t, db, proposal(r))
		if b := current(t, db); b.Order.ClientID != "" || b.FakeDispatches != 0 || b.ModelHeldMicroUSD != 0 {
			t.Fatal(b)
		}
	}
}
func TestGTC(t *testing.T) {
	for _, status := range []string{"expired", "filled", "canceled"} {
		db, b := sent(t)
		first := execution{"A", 4}
		b = apply(t, db, event{Kind: "report", Report: brokerReport(b, "partially_filled", 1, first)})
		apply(t, db, event{Kind: "stop"})
		apply(t, db, event{Kind: "report", Report: brokerReport(b, "pending_cancel", 2, first)})
		last := execution{"B", 2}
		if status == "filled" {
			last.Quantity = 6
		}
		s := brokerReport(b, status, 3, last, first)
		for _, change := range []func(*snapshot){
			func(s *snapshot) { s.Authoritative = false }, func(s *snapshot) { s.PositionComplete = false },
			func(s *snapshot) { s.FillsComplete = false }, func(s *snapshot) { s.OrdersComplete = false },
			func(s *snapshot) { s.Position++ }, func(s *snapshot) { s.Filled++ },
			func(s *snapshot) { s.PayloadHash = "wrong" }, func(s *snapshot) { s.Order.Quantity++ },
			func(s *snapshot) { s.Order.Account = "other" }, func(s *snapshot) { s.BrokerID = "other" },
			func(s *snapshot) { s.Order.ClientID = "other" }, func(s *snapshot) { s.Sequence = 1 },
			func(s *snapshot) { s.Executions = []execution{{"C", s.Filled}} },
			func(s *snapshot) { s.Executions = append(s.Executions, execution{"A", 3}) },
			func(s *snapshot) { s.Status = "not_found" },
		} {
			bad := s
			change(&bad)
			reject(t, db, event{Kind: "report", Report: bad})
		}
		if got := current(t, db); got.Pending != 6 || got.Released != 0 || got.Filled != 4 {
			t.Fatal(got)
		}
		s.Executions = append(s.Executions, first)
		apply(t, db, event{Kind: "report", Report: s})
		s.Executions = []execution{first, last}
		got := apply(t, db, event{Kind: "report", Report: s})
		if !got.Terminal || got.Released != 10-s.Filled || got.Pending != 0 || got.Filled != s.Filled || got.ModelHeldMicroUSD != 1_000_000 {
			t.Fatal(got)
		}
		reject(t, db, event{Kind: "report", Report: brokerReport(b, "canceled", 4, first)})
	}
	db, b := sent(t)
	got := apply(t, db, event{Kind: "report", Report: brokerReport(b, "rejected", 1)})
	if got.Released != 10 || got.ModelHeldMicroUSD != 1_000_000 {
		t.Fatal(got)
	}
}

func TestBudget(t *testing.T) {
	for _, delta := range []int64{-1, 0, 1} {
		for _, gross := range []bool{false, true} {
			db, e := prepared(t, ":memory:")
			e.MaximumNano = 999_999_999
			e.Scope.Prior = localLimit - 1_000_000 + delta
			if gross {
				e.Scope.Prior = localLimit - 1_000_000
				e.Scope.Outside = grossLimit - localLimit + delta
			}
			if delta > 0 {
				reject(t, db, e)
				continue
			}
			b := apply(t, db, e)
			if b.ModelHeldMicroUSD != 1_000_000 {
				t.Fatal(b)
			}
		}
	}
	db, e := prepared(t, ":memory:")
	for _, change := range []func(*event){
		func(e *event) { e.Scope.OutsideKnown = false }, func(e *event) { e.Scope.Complete = false }, func(e *event) { e.Scope.Exclusive = false },
		func(e *event) { e.Scope.LagCovered = false }, func(e *event) { e.Scope.Scope = "other" },
		func(e *event) { e.Scope.Month = "2029-12" }, func(e *event) { e.Scope.Outside = -1 },
		func(e *event) { e.Scope.OtherPending = 1 }, func(e *event) { e.Scope.Outside = math.MaxInt64 },
		func(e *event) { e.Scope.Prior = localLimit }, func(e *event) { e.Scope.AsOf = e.At.UTC.Add(1) },
		func(e *event) { e.MaximumNano = 0 }, func(e *event) { e.MaximumNano = math.MaxInt64 },
		func(e *event) { e.Order.Origin = "https://invalid"; e.PayloadHash = e.Order.hash() },
	} {
		bad := e
		change(&bad)
		reject(t, db, bad)
	}
	if b := current(t, db); b.Version != 0 {
		t.Fatal(b)
	}
	b := apply(t, db, e)
	bad := dispatch(e, b.Version)
	bad.MaximumNano++
	reject(t, db, bad)
	bad = dispatch(e, b.Version)
	bad.Scope.Complete = false
	reject(t, db, bad)
	bad = dispatch(e, b.Version)
	bad.Order.Quantity++
	bad.PayloadHash = bad.Order.hash()
	reject(t, db, bad)
	if current(t, db).FakeDispatches != 0 {
		t.Fatal("changed payload sent")
	}
}

func TestModelLiability(t *testing.T) {
	path := filepath.Join(t.TempDir(), "ledger")
	db, e := prepared(t, path)
	b := apply(t, db, dispatch(e, apply(t, db, e).Version))
	for _, alter := range []func(*usage){
		func(u *usage) { u.CostKnown = false; u.NanoUSD = 0 }, func(u *usage) { u.Final = false }, func(u *usage) { u.Trusted = false }, func(u *usage) { u.ClientID = "other" },
		func(u *usage) { u.PayloadHash = "wrong" }, func(u *usage) { u.RequestID = "" }, func(u *usage) { u.Month = "2030-02" },
		func(u *usage) { u.NanoUSD = -1 },
	} {
		ev := usageReport(b, 1)
		alter(&ev.Usage)
		reject(t, db, ev)
	}
	for _, d := range []time.Duration{32 * day, -day} {
		x := e
		x.At.UTC = x.At.UTC.Add(d)
		x.At.Boot += d
		reject(t, db, x)
	}
	cold := store(t, path, false)
	got := current(t, cold)
	if !got.ClockFault || !got.Expired || got.ModelHeldMicroUSD != 1_000_000 || got.Pending != 10 {
		t.Fatal(got)
	}
	ev := usageReport(b, 1_000_000_001)
	apply(t, cold, ev)
	apply(t, db, ev)
	reject(t, db, usageReport(b, 1))
	got = current(t, cold)
	if !got.Overrun || got.ModelSpentMicroUSD != 1_000_001 || got.Pending != 10 || got.ModelHeldMicroUSD != 0 {
		t.Fatal(got)
	}
}

func TestFence(t *testing.T) {
	for _, kind := range []string{"stop", "recover", "expiry", "rollback"} {
		path := filepath.Join(t.TempDir(), "ledger")
		db, e := prepared(t, path)
		b := apply(t, db, e)
		other := store(t, path, false)
		send := dispatch(e, b.Version)
		reject(t, other, send)
		switch kind {
		case "expiry", "rollback":
			late := send
			d := 90 * time.Second
			if kind == "rollback" {
				d = -1
			}
			late.At.UTC = late.At.UTC.Add(d)
			late.At.Boot += d
			reject(t, db, late)
		default:
			apply(t, other, event{Kind: kind})
		}
		reject(t, db, send)
		got := current(t, other)
		reject(t, db, dispatch(e, got.Version))
		if got.FakeDispatches != 0 || got.Pending != 10 || got.ModelHeldMicroUSD != 1_000_000 {
			t.Fatal(got)
		}
	}
}

func TestAmbiguousAcceptance(t *testing.T) {
	db, b := sent(t)
	if _, err := recoverOrder(db); err == nil {
		t.Fatal("unknown order")
	}
	// An unreliable receipt cannot account for a single unit or dollar.
	for _, status := range []string{"timeout", "not_found", "cancel_requested"} {
		reject(t, db, event{Kind: "report", Report: brokerReport(b, status, 1)})
	}
	ack := brokerReport(b, "accepted", 1)
	wrong := ack
	wrong.Order.Quantity++
	wrong.PayloadHash = wrong.Order.hash()
	if err := fakeAccept(db, wrong); err == nil {
		t.Fatal("same ID different payload")
	}
	if err := fakeAccept(db, ack); err != nil {
		t.Fatal(err)
	}
	if _, err := recoverOrder(db); err != nil {
		t.Fatal(err)
	}
	reject(t, db, event{Kind: "report", Report: brokerReport(b, "rejected", 2)})
	reject(t, db, event{Kind: "report", Report: brokerReport(b, "filled", 2, execution{"x", 4})})
	if got := current(t, db); got.FakeDispatches != 1 || got.Pending != 10 || got.Released != 0 || got.ModelHeldMicroUSD != 1_000_000 {
		t.Fatal(got)
	}
}

func TestLostAckTerminalFloor(t *testing.T) {
	db, b := sent(t)
	first := execution{"first", 4}
	if err := fakeAccept(db, brokerReport(b, "partially_filled", 1, first)); err != nil {
		t.Fatal(err)
	}
	// No recovery import yet. The durable broker row already knows four units.
	for _, s := range []snapshot{
		brokerReport(b, "canceled", 2),
		brokerReport(b, "expired", 2, execution{"other", 4}),
		brokerReport(b, "canceled", 2, execution{"first", 3}),
		brokerReport(b, "canceled", 2, execution{"first", 4}, execution{"other", 2}),
	} {
		if _, err := transition(db, event{Kind: "report", Report: s}); err == nil {
			t.Fatal("imported non-authoritative report")
		}
		if s.Filled <= 4 && publish(db, "", s, false) == nil {
			t.Fatal("lost original executions")
		}
	}
	if got := current(t, db); got.Pending != 10 || got.Released != 0 {
		t.Fatal(got)
	}
	got, err := recoverOrder(db)
	if err != nil || got.Filled != 4 || got.Pending != 6 {
		t.Fatal(err, got)
	}
}
