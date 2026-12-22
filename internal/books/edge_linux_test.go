package books

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"gelt/internal/brk150/inventory"
	"gelt/pkg/rules"
)

func edgeCheck(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func edgePlan(t *testing.T) Plan {
	t.Helper()
	raw, err := os.ReadFile("../../pkg/rules/testdata/btc.json")
	edgeCheck(t, err)
	compiled := new(rules.Registry).Compile(raw)
	if compiled.Status != rules.Accepted {
		t.Fatal(compiled.Status)
	}
	start := time.Date(2026, 1, 5, 0, 0, 0, 0, time.UTC)
	end := start.Add(4 * time.Hour)
	proof := Evidence{Strategy: compiled.Config.StrategyID, ConfigSHA256: compiled.Digest, ReceiptID: "fixture", Status: "PASS", Synthetic: true}
	a := Approval{Strategy: proof.Strategy, ConfigSHA256: compiled.Digest, Proof: proof, Packet: raw, Initial: Ticket, Paper: true}
	p := Policy{Version: "fixture", ConfigSHA256: compiled.Digest, ReceiptID: proof.ReceiptID, Start: start, End: end, MaxAge: time.Hour, Capital: Ticket, Reserve: Ticket, MinTrips: 1}
	return Plan{Cap: Ticket, Approvals: []Approval{a}, Policies: map[string]Policy{a.Strategy: p}, Windows: []Window{{Run: "sample", Start: start, End: end}}}
}

func edgeJournal(t *testing.T) Journal {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "books")
	edgeCheck(t, os.Mkdir(dir, 0700))
	return Journal{Dir: dir, Account: "synthetic"}
}

func edgeBytes(t *testing.T, j Journal) []byte {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join(j.Dir, file))
	edgeCheck(t, err)
	return raw
}

func TestEdgeBookInitialization(t *testing.T) {
	for _, tc := range []struct {
		name string
		edit func(*Plan)
	}{
		{"empty", func(p *Plan) { p.Approvals = nil; p.Policies = nil }},
		{"zero", func(p *Plan) { p.Approvals[0].Initial = 0; p.Policies = nil }},
		{"below_ticket", func(p *Plan) { p.Approvals[0].Initial = Ticket - 1; p.Policies = nil }},
		{"fractional_reserve", func(p *Plan) {
			k := p.Approvals[0].Strategy
			p.Cap = 2 * Ticket
			p.Approvals[0].Initial = p.Cap
			policy := p.Policies[k]
			policy.Capital = p.Cap
			policy.Reserve = Ticket + 1
			p.Policies[k] = policy
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			j, p := edgeJournal(t), edgePlan(t)
			tc.edit(&p)
			if err := j.Init(p); !errors.Is(err, ErrHold) {
				t.Fatal(err)
			}
			if _, err := j.Read(); !errors.Is(err, ErrHold) {
				t.Fatal("invalid plan published", err)
			}
		})
	}
}

func TestEdgeBookReplay(t *testing.T) {
	run := func() []byte {
		j, p := edgeJournal(t), edgePlan(t)
		edgeCheck(t, j.Init(p))
		a := p.Approvals[0]
		w := p.Windows[0]
		initial := Balance{Initial: Ticket, Cash: Ticket}
		s, err := j.Read()
		edgeCheck(t, err)
		b := s.Books[a.Strategy]
		if b.Virtual != initial || b.Paper != initial || s.reserved() != 0 || s.Committed != 0 || b.Allocation.Stage != Candidate {
			t.Fatal(b)
		}
		x := Evaluation{Strategy: a.Strategy, ConfigSHA256: a.ConfigSHA256, Source: "backtest", At: w.Start,
			Position: inventory.Position{Account: j.Account, Total: inventory.Floor, Available: inventory.Floor, OpenOrdersChecked: true}}
		for i, to := range []string{Gated, Shadow} {
			x.Generation = i
			tr, reason, err := j.Evaluate(x)
			if err != nil || reason != "" || tr.To != to || tr.Generation != i+1 {
				t.Fatal(tr, reason, err)
			}
		}
		// Both virtual fills use the same gross value. No allocation request
		// is made at either tick, so there must never be an order.
		var bars []rules.Bar
		for i := -24; i <= 1; i++ {
			end := w.Start.Add(time.Duration(i) * time.Hour)
			bar := rules.Bar{End: end, KnownAt: end, Close: 100}
			if i == 0 {
				bar.Close = 103
			}
			bars = append(bars, bar)
		}
		for i, side := range []string{"buy", "sell"} {
			slot := w.Start.Add(time.Duration(i) * time.Hour)
			sample := Sample{At: slot.Add(time.Second), Feed: Feed{Pair: Pair, Bars: bars[i : i+25]}}
			grant, err := j.Tick(sample)
			edgeCheck(t, err)
			if grant.ClientID != "" {
				t.Fatal("unexpected grant")
			}
			v := VirtualFill{Strategy: a.Strategy, Run: w.Run, Slot: slot, Side: side, Execution: Execution{ID: side, At: sample.At, Qty: 100_000_000, USD: Ticket}}
			before := edgeBytes(t, j)
			if err = j.Simulate(v); !errors.Is(err, ErrHold) || !bytes.Equal(before, edgeBytes(t, j)) {
				t.Fatal("same-instant execution", err)
			}
			v.At = v.At.Add(time.Nanosecond)
			edgeCheck(t, j.Simulate(v))
			saved := edgeBytes(t, j)
			reopened := Journal{Dir: j.Dir, Account: j.Account}
			edgeCheck(t, reopened.Simulate(v))
			s, err = reopened.Read()
			edgeCheck(t, err)
			b = s.Books[a.Strategy]
			want := initial
			if i == 0 {
				want = Balance{Initial: Ticket, Qty: v.Qty, Basis: Ticket}
			}
			if !bytes.Equal(saved, edgeBytes(t, j)) || len(s.Virtual) != i+1 || len(s.Decisions) != i+1 || len(s.Settled) != i || b.Virtual != want || b.Paper != initial || len(s.Orders) != 0 {
				t.Fatal(s)
			}

		}
		exit := s.Settled[0]
		if exit.Source != Virtual || exit.Basis != Ticket || exit.Proceeds != Ticket || exit.Net != 0 || exit.Realized != 0 || exit.TotalFees != 0 || exit.BTCFees != 0 {
			t.Fatal(exit)
		}
		// Exactly MaxAge is eligible. The next nanosecond is stale.
		x.At = w.Start.Add(2 * time.Hour)
		x.Source, x.Generation = Virtual, 2
		tr, reason, err := j.Evaluate(x)
		if err != nil || reason != "" || tr.To != Allocated || tr.Reserved != Ticket || tr.Generation != 3 {
			t.Fatal(tr, reason, err)
		}
		again, _, err := j.Evaluate(x)
		if err != nil || !reflect.DeepEqual(tr, again) {
			t.Fatal(again, err)
		}
		s, err = j.Read()
		edgeCheck(t, err)
		if len(s.Transitions) != 3 || s.Committed != 0 || s.reserved() != s.Cap {
			t.Fatal(s)
		}
		alloc := s.Books[a.Strategy].Allocation
		deadline := alloc.QualifiedAt.Add(alloc.Policy.MaxAge)
		if !alloc.admit(deadline, "buy") || alloc.admit(deadline.Add(time.Nanosecond), "buy") || alloc.active(w.End) {
			t.Fatal("allocation age or end boundary")
		}
		if _, err := j.Lifecycle(x.At.Add(-time.Nanosecond)); !errors.Is(err, ErrHold) {
			t.Fatal("accepted a backward clock", err)
		}
		for _, tc := range []struct {
			at    time.Time
			fresh string
		}{{x.At, "historical"}, {x.At.Add(time.Nanosecond), "stale"}} {
			view, err := j.Lifecycle(tc.at)
			if err != nil || len(view.Rows) != 1 {
				t.Fatal(view, err)
			}
			row := view.Rows[0]
			if row.Stage != Allocated || row.Freshness != tc.fresh || row.Virtual == nil || *row.Virtual != (Realized{}) || row.Paper != nil || row.Hosted != nil {
				t.Fatal(row)
			}
		}
		return edgeBytes(t, j)
	}
	if !bytes.Equal(run(), run()) {
		t.Fatal("independent snapshots differ")
	}
}

func TestEdgeBookSnapshotRejection(t *testing.T) {
	for _, tc := range []struct {
		name   string
		damage func([]byte) []byte
	}{
		{"truncated_header", func(raw []byte) []byte { return raw[:31] }},
		{"truncated_json", func(raw []byte) []byte { return raw[:len(raw)-1] }},
		{"malformed_json", func(raw []byte) []byte { raw[32] = '!'; return raw }},
		{"checksum", func(raw []byte) []byte { raw[0] ^= 1; return raw }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			j := edgeJournal(t)
			edgeCheck(t, j.Init(edgePlan(t)))
			bad := tc.damage(edgeBytes(t, j))
			edgeCheck(t, os.WriteFile(filepath.Join(j.Dir, file), bad, 0600))
			if _, err := j.Read(); !errors.Is(err, ErrHold) {
				t.Fatal(err)
			}
			if err := j.Stop(); !errors.Is(err, ErrHold) || !bytes.Equal(bad, edgeBytes(t, j)) {
				t.Fatal("invalid snapshot overwritten", err)
			}
		})
	}
}

func TestEdgeBookPartialSettlement(t *testing.T) {
	// One microdollar remains after dividing the basis into three parts.
	b := Balance{Initial: Ticket, Cash: Ticket}
	b, ok := apply(b, "buy", Execution{Qty: 4, USD: Ticket - 1}, 1, 1)
	if !ok || b != (Balance{Initial: Ticket, Basis: Ticket, Qty: 3, Fees: 1, BTCFees: 1}) {
		t.Fatal(b)
	}
	for i, proceeds := range []int64{3333333, 3333333, 3333334} {
		b, ok = apply(b, "sell", Execution{Qty: 1, USD: proceeds}, 0, 0)
		if !ok || b.Qty != int64(2-i) || b.Realized != 0 || b.Fees != 1 || b.BTCFees != 1 || b.Cash+b.Basis != Ticket {
			t.Fatal(i, b)
		}
	}
	if b.Basis != 0 || b.Cash != Ticket {
		t.Fatal(b)
	}
}
