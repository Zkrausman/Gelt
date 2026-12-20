package main

import (
	"os"
	"path/filepath"
	"reflect"
	"sync"
	"testing"
	"time"

	"gelt/internal/books"
)

func qualify(t *testing.T, j books.Journal) books.Evaluation {
	t.Helper()
	e, err := shadowRun(j, allocationPlan(packet(t)))
	check(t, err)
	return e
}

func TestAllocationRecovery(t *testing.T) {
	j := journal(t)
	e := qualify(t, j)
	// A torn, unpublished replacement must not affect recovery.
	check(t, os.WriteFile(filepath.Join(j.Dir, "synthetic-books.json.new-crash"), []byte("partial"), 0600))
	var wg sync.WaitGroup
	for range 6 {
		wg.Go(func() {
			r, _, err := j.Evaluate(e)
			if err != nil || r.To != books.Allocated || r.Generation != 3 {
				t.Error(r, err)
			}
		})
	}
	wg.Wait()
	j = books.Journal{Dir: j.Dir, Account: j.Account}
	s := read(t, j)
	a := s.Books[momentum].Allocation
	if len(s.Transitions) != 3 || a.Reserved != 2*books.Ticket || s.Committed != 0 || a.Shadow.Net != 198000 || a.Shadow.Trips != 1 || a.Shadow.Estimate.ExpectedValue <= 0 {
		t.Fatal(a)
	}
	x := allocationSample(4, 0)
	i := grant(t, j, x)
	j = books.Journal{Dir: j.Dir, Account: j.Account}
	_, err := j.Tick(x)
	held(t, err)
	r, _, err := j.Evaluate(e)
	check(t, err)
	if !reflect.DeepEqual(r, s.Transitions[2]) {
		t.Fatal("replay changed receipt")
	}
	e.At = x.At
	e.Source = books.SyntheticPaper
	e.Generation++
	_, reason, err := j.Evaluate(e)
	held(t, err)
	if reason != "unresolved order" {
		t.Fatal(reason)
	}
	check(t, j.Stop())
	key, err := j.Lookup()
	check(t, err)
	if key != i.ClientID {
		t.Fatal(key)
	}
	sc := settlement(i, 166667, books.Ticket, 166667, 0)
	check(t, j.Reconcile(sc))
	s = read(t, j)
	if len(s.Orders) != 1 || s.Committed != books.Ticket || s.Books[momentum].Allocation.Reserved != books.Ticket || !s.Stopped {
		t.Fatal("lost reservation")
	}
	_, err = j.Tick(allocationSample(5, 166667))
	held(t, err)
}

func TestAllocationHolds(t *testing.T) {
	for _, why := range []string{"undersampled", "stale evidence", "after-cost return", "drift", "unsupported stage or source", "inactive", "account mismatch", "unmatched version", "generation mismatch", "stale clock"} {
		t.Run(why, func(t *testing.T) {
			j := journal(t)
			plan := allocationPlan(packet(t))
			p := plan.Policies[momentum]
			switch why {
			case "undersampled":
				p.MinTrips = 2
			case "after-cost return":
				p.MinReturnBP = 40
			case "drift":
				p.MaxDriftBP = 10
			}
			plan.Policies[momentum] = p
			e, err := shadowRun(j, plan)
			check(t, err)
			switch why {
			case "stale evidence":
				e.At = e.At.Add(p.MaxAge + time.Second)
			case "inactive":
				e.At = p.End
			case "account mismatch":
				e.Position.Available--
			case "unsupported stage or source":
				e.Source = "hosted-paper"
			case "unmatched version":
				e.ConfigSHA256 = books.FixedDigest
			case "generation mismatch":
				e.Generation--
			case "stale clock":
				e.At = e.At.Add(-time.Second)
			}
			_, reason, err := j.Evaluate(e)
			held(t, err)
			s := read(t, j)
			if reason != why || len(s.Transitions) != 2 || s.Books[momentum].Allocation.Reserved != 0 || s.Conflict != (why == "account mismatch") {
				t.Fatal(reason, s.Conflict)
			}
			if i, _ := j.Tick(allocationSample(4, 0)); i.ClientID != "" {
				t.Fatal("shadow bypass")
			}
		})
	}
}

func TestAllocationPolicy(t *testing.T) {
	for _, change := range []func(*books.Policy){
		func(p *books.Policy) { p.Version = "" },
		func(p *books.Policy) { p.ConfigSHA256 = books.FixedDigest },
		func(p *books.Policy) { p.ReceiptID = "foreign" },
		func(p *books.Policy) { p.MinTrips = 0 },
		func(p *books.Policy) { p.Capital++ },
		func(p *books.Policy) { p.Reserve += books.Ticket },
		func(p *books.Policy) { p.End = p.Start },
		func(p *books.Policy) { p.MaxAge = 0 },
		func(p *books.Policy) { p.MaxSlippageBP = -1 },
	} {
		plan := allocationPlan(packet(t))
		p := plan.Policies[momentum]
		change(&p)
		plan.Policies[momentum] = p
		held(t, journal(t).Init(plan))
	}
}

func TestAllocationRoundTrip(t *testing.T) {
	j := journal(t)
	e := qualify(t, j)
	_, _, err := j.Evaluate(e)
	check(t, err)
	e.Generation++
	for _, source := range []string{"tier-3", "hosted-paper", books.Virtual, books.SyntheticPaper} {
		e.Source = source
		_, _, err = j.Evaluate(e)
		held(t, err)
	}
	buy := grant(t, j, allocationSample(4, 0))
	check(t, j.Reconcile(settlement(buy, 166667, books.Ticket, 166667, 0)))
	partial := settlement(grant(t, j, allocationSample(5, 166667)), 66667, 3600000, 100000, 1000)
	check(t, j.Reconcile(partial))
	check(t, j.Reconcile(partial))
	b := read(t, j).Books[momentum]
	if b.Allocation.Paper.Trips != 0 || b.Paper.Fees != 1000 || b.Paper.Realized != 3600000-1000-books.Ticket*66667/166667 || b.Allocation.Paper.Net != b.Paper.Realized {
		t.Fatal(b)
	}
	final := settlement(grant(t, j, allocationSample(6, 100000)), 100000, 5000000, 0, 2000)
	check(t, j.Reconcile(final))
	j = books.Journal{Dir: j.Dir, Account: j.Account}
	check(t, j.Reconcile(final))
	check(t, j.Reconcile(partial))
	held(t, j.Pause(momentum, false))
	if i, _ := j.Tick(allocationSample(7, 0)); i.ClientID != "" {
		t.Fatal("demotion bypass")
	}
	s := read(t, j)
	b = s.Books[momentum]
	m := b.Allocation.Paper
	if len(s.Orders) != 3 || len(s.Transitions) != 4 || s.Transitions[3].Breach != "drawdown" || b.Allocation.Stage != books.Paused || m.Trips != 1 || m.TripNet[0] != -1403000 || b.Paper.Fees != 3000 || b.Paper.Realized != m.TripNet[0] || b.Paper.Qty != 0 {
		t.Fatal(b)
	}
}

func TestSlippagePausesOpenLot(t *testing.T) {
	j := journal(t)
	e := qualify(t, j)
	_, _, err := j.Evaluate(e)
	check(t, err)
	i := grant(t, j, allocationSample(4, 0))
	check(t, j.Reconcile(settlement(i, 150000, books.Ticket, 150000, 0)))
	s := read(t, j)
	if s.Transitions[3].Breach != "slippage" || s.Books[momentum].Paper.Qty != 150000 || len(s.Orders) != 1 {
		t.Fatal(s.Transitions)
	}
	if i, _ := j.Tick(allocationSample(5, 150000)); i.ClientID != "" {
		t.Fatal("automatic sale")
	}
}

func twoBooks(t *testing.T, j books.Journal, capUSD int64) []books.Evaluation {
	t.Helper()
	plan := allocationPlan(packet(t))
	plan.Cap = capUSD
	fixed := approval(books.Fixed, books.FixedDigest, nil, 50_000_000)
	plan.Approvals = append(plan.Approvals, fixed)
	p := plan.Policies[momentum]
	p.ConfigSHA256, p.ReceiptID = fixed.ConfigSHA256, fixed.Proof.ReceiptID
	plan.Policies[books.Fixed] = p
	check(t, j.Init(plan))
	var requests []books.Evaluation
	for _, a := range plan.Approvals {
		e := books.Evaluation{Strategy: a.Strategy, ConfigSHA256: a.ConfigSHA256, At: start, Position: position(0), Source: "backtest"}
		for e.Generation < 2 {
			_, _, err := j.Evaluate(e)
			check(t, err)
			e.Generation++
		}
		e.Source = books.Virtual
		requests = append(requests, e)
	}
	for _, day := range []int{0, 2} {
		x := allocationSample(day, 0)
		x.Allocate = ""
		_, err := j.Tick(x)
		check(t, err)
		for i, e := range requests {
			v := books.VirtualFill{Strategy: e.Strategy, Run: plan.Windows[day].Run, Slot: x.At.Truncate(time.Hour), Side: "buy",
				Execution: books.Execution{ID: e.Strategy + plan.Windows[day].Run, At: x.At.Add(time.Second), Qty: 200000, USD: books.Ticket}}
			if day == 2 {
				v.Side = "sell"
				v.USD = 10200000
			}
			check(t, j.Simulate(v))
			requests[i].At = v.At
		}
	}
	return requests
}

func TestAccountEnvelope(t *testing.T) {
	j := journal(t)
	requests := twoBooks(t, j, 2*books.Ticket)
	var wg sync.WaitGroup
	for _, e := range requests {
		wg.Go(func() {
			_, reason, err := j.Evaluate(e)
			if err != nil && reason != "account cap" {
				t.Error(reason, err)
			}
		})
	}
	wg.Wait()
	s := read(t, j)
	if len(s.Transitions) != 5 || s.Books[momentum].Allocation.Reserved+s.Books[books.Fixed].Allocation.Reserved != s.Cap {
		t.Fatal("competing reservations")
	}
}

func TestAllocationStoppedOrExpired(t *testing.T) {
	for _, stop := range []bool{true, false} {
		j := journal(t)
		e := qualify(t, j)
		if stop {
			check(t, j.Stop())
		} else {
			_, _, err := j.Evaluate(e)
			check(t, err)
			// Shadow evidence is over 72 hours old, even inside the window.
			i, err := j.Tick(allocationSample(7, 0))
			held(t, err)
			if i.ClientID != "" {
				t.Fatal("stale admission")
			}
			e.At = start.AddDate(0, 0, 8)
		}
		_, _, err := j.Evaluate(e)
		held(t, err)
		if len(read(t, j).Orders) != 0 {
			t.Fatal("unexpected order")
		}
	}
}

func TestUnsettledShadowCannotReuseOldTrip(t *testing.T) {
	j := journal(t)
	e := qualify(t, j)
	x := allocationSample(4, 0)
	x.Allocate = ""
	_, err := j.Tick(x)
	check(t, err)
	e.At = x.At
	_, reason, err := j.Evaluate(e)
	held(t, err)
	if reason != "incomplete evidence" {
		t.Fatal(reason)
	}
}
