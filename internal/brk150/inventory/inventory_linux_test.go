package inventory

import (
	"os"
	"path/filepath"
	"sync"
	"testing"
)

func position(n int64) Position {
	return Position{Account: "paper", Total: Floor + n, Available: Floor + n, OpenOrdersChecked: true, OpenBTCOrders: 0}
}
func openJournal(t *testing.T) Journal {
	t.Helper()
	j := Journal{filepath.Join(t.TempDir(), "journal"), "paper"}
	if err := os.Mkdir(j.Dir, 0700); err != nil {
		t.Fatal(err)
	}
	if err := j.Init(); err != nil {
		t.Fatal(err)
	}
	return j
}
func state(t *testing.T, j Journal) State {
	t.Helper()
	s, err := (Journal{j.Dir, j.Account}).Read(1000)
	if err != nil {
		t.Fatal(err)
	}
	return s
}
func reserve(t *testing.T, j Journal, slot, signal string, n int64) Intent {
	t.Helper()
	i, err := j.Reserve(Decision{slot, signal, 1000, position(n), true})
	if err != nil {
		t.Fatal(err)
	}
	return i
}
func execution(i Intent, id string, n int64) Fill {
	return Fill{id, i.Account, "order-" + i.Slot, i.Symbol, i.Side, n}
}
func entry(t *testing.T, j Journal) Evidence {
	i := reserve(t, j, "day1", "LONG", 0)
	if i.Notional != "10.00" || len(i.ClientID) != 44 {
		t.Fatal(i)
	}
	f := execution(i, "first", 100000)
	return Evidence{Intent: i, OrderID: f.OrderID, Status: "filled", Executed: 207901, ActivityReconciled: true, Fills: []Fill{f, f, execution(i, "second", 107901)}, After: position(207381)}
}
func settle(t *testing.T, j Journal, e Evidence) {
	t.Helper()
	if err := j.Reconcile(e); err != nil {
		t.Fatal(err)
	}
}
func TestPooledRoundTrip(t *testing.T) {
	j := openJournal(t)
	if i := reserve(t, j, "flat", "CASH", 0); i != (Intent{}) {
		t.Fatal(i)
	}
	e := entry(t, j)
	settle(t, j, e)
	settle(t, j, e)
	s := state(t, j)
	r := s.Orders[0]
	if s.Managed != 207381 || r.NetChange != 207381 || r.Deduction != 520 || r.FeeID != "" || len(r.Fills) != 2 {
		t.Fatal(s)
	}
	for _, p := range []Position{
		position(207380), position(207382),
		{Account: "paper", Total: 414628, Available: 414627, OpenOrdersChecked: true, OpenBTCOrders: 0},
		{Account: "paper", Total: 414628, Available: 414628, OpenOrdersChecked: false, OpenBTCOrders: 0},
		{Account: "paper", Total: 414628, Available: 414628, OpenOrdersChecked: true, OpenBTCOrders: 1},
		position(0),
	} {
		if i, err := j.Reserve(Decision{"exit", "CASH", 1000, p, true}); err == nil || i != (Intent{}) {
			t.Fatal(p, i)
		}
	}
	i := reserve(t, j, "exit", "CASH", 207381)
	if i.Qty != "0.000207381" || i.Side != "sell" || i.Notional != "" {
		t.Fatal(i)
	}
	f := execution(i, "exit-fill", 207381)
	x := Evidence{Intent: i, OrderID: f.OrderID, Status: "filled", Executed: f.Qty, ActivityReconciled: true, Fills: []Fill{f}, After: position(0)}
	settle(t, j, x)
	settle(t, j, x)
	e.Fee = &Fee{"late", "paper", e.OrderID, 520}
	settle(t, j, e)
	s = state(t, j)
	if s.Managed != 0 || s.Orders[0].FeeID != "late" || s.Orders[1].NetChange != -207381 || s.Orders[1].After.Total != Floor {
		t.Fatal(s)
	}
}
func TestCancelLatePartialAndDust(t *testing.T) {
	j := openJournal(t)
	settle(t, j, entry(t, j))
	i := reserve(t, j, "exit", "CASH", 207381)
	f := execution(i, "partial", 207380)
	x := Evidence{Intent: i, OrderID: f.OrderID, Status: "pending_cancel", Executed: f.Qty, ActivityReconciled: true, After: position(1)}
	for _, status := range []string{"pending_cancel", "canceled"} {
		x.Status = status
		if j.Reconcile(x) == nil {
			t.Fatal("missing fill")
		}
		if _, err := j.Reserve(Decision{"retry", "CASH", 1000, position(207381), true}); err == nil {
			t.Fatal("retry")
		}
	}
	j = Journal{j.Dir, j.Account}
	x.Fills = []Fill{f}
	settle(t, j, x)
	x.Status = "partially_filled"
	settle(t, j, x)
	if s := state(t, j); !s.Residual || s.Managed != 1 || s.Orders[1].Terminal != "canceled" {
		t.Fatal(s)
	}
	for _, signal := range []string{"LONG", "CASH"} {
		if i := reserve(t, j, "dust", signal, 1); i != (Intent{}) {
			t.Fatal(i)
		}
	}
}
func TestUnknownAndContradictions(t *testing.T) {
	for _, change := range []func(*Evidence){
		func(e *Evidence) { e.OrderID = "changed" },
		func(e *Evidence) { e.Intent.Account = "other" },
		func(e *Evidence) { e.Intent.Notional = "100.00" },
		func(e *Evidence) { e.Fills[0].Qty++ },
		func(e *Evidence) { e.Fills[0].Side = "sell" },
		func(e *Evidence) { e.Executed-- },
		func(e *Evidence) { e.Fee = &Fee{"fee", "paper", e.OrderID, 519} },
	} {
		j := openJournal(t)
		e := entry(t, j)
		if j.Init() == nil {
			t.Fatal("reinit")
		}
		if _, err := j.Reserve(Decision{"other", "LONG", 1, position(0), true}); err == nil {
			t.Fatal("unknown acceptance")
		}
		settle(t, j, e)
		change(&e)
		if j.Reconcile(e) == nil || !state(t, j).Conflict {
			t.Fatal(e)
		}
		if _, err := j.Reserve(Decision{"exit", "CASH", 1, position(207381), true}); err == nil {
			t.Fatal("conflict lost")
		}
	}
}
func TestFeeAndPositionLag(t *testing.T) {
	j := openJournal(t)
	e := entry(t, j)
	for _, n := range []int64{0, 207901, 207382, 207902} {
		e.After = position(n)
		if j.Reconcile(e) == nil || state(t, j).Managed != 0 {
			t.Fatal(n)
		}
	}
	e.Fee = &Fee{"fee", "paper", e.OrderID, 519}
	e.After = position(207382)
	e.ActivityReconciled = false
	if j.Reconcile(e) == nil {
		t.Fatal("incomplete scan")
	}
	e.ActivityReconciled = true
	settle(t, j, e)
	if state(t, j).Managed != 207382 {
		t.Fatal("wrong credit")
	}
}
func TestSingleWriterAndDamage(t *testing.T) {
	j := openJournal(t)
	d := Decision{"slot", "LONG", 1, position(0), false}
	if _, err := j.Reserve(d); err == nil {
		t.Fatal("stopped")
	}
	d.Authorized = true
	results := make(chan Intent, 8)
	var wg sync.WaitGroup
	for range 8 {
		wg.Go(func() { i, _ := j.Reserve(d); results <- i })
	}
	wg.Wait()
	close(results)
	count := 0
	for i := range results {
		if i.ClientID != "" {
			count++
		}
	}
	if count != 1 || len(state(t, j).Orders) != 1 {
		t.Fatal(count)
	}
	if err := os.Truncate(filepath.Join(j.Dir, filename), 40); err != nil {
		t.Fatal(err)
	}
	if _, err := j.Reserve(d); err == nil {
		t.Fatal("corruption")
	}
}
func TestPrecision(t *testing.T) {
	for _, s := range []string{"0.000207247", "0.000000001", "1.234567890"} {
		n, err := Parse(s)
		if err != nil || Decimal(n) != s {
			t.Fatal(s)
		}
	}
	for _, s := range []string{"-1", "1e-4", "0.0000000001", "9223372036.854775808", ""} {
		if _, err := Parse(s); err == nil {
			t.Fatal(s)
		}
	}
}

func TestCanceledCannotEraseObservedExecution(t *testing.T) {
	j := openJournal(t)
	e := entry(t, j)
	e.Fills = nil
	e.Status = "partially_filled"
	if j.Reconcile(e) == nil {
		t.Fatal("nonterminal")
	}
	e.Status = "canceled"
	e.Executed = 0
	e.After = position(0)
	if j.Reconcile(e) == nil || !state(t, j).Conflict {
		t.Fatal("lost partial")
	}
}

func TestUnfilledCancellation(t *testing.T) {
	j := openJournal(t)
	e := entry(t, j)
	e.Fills = nil
	e.Status = "canceled"
	e.Executed = 0
	e.After = position(0)
	settle(t, j, e)
	if s := state(t, j); s.Managed != 0 || !s.Orders[0].Settled {
		t.Fatal(s)
	}
	if _, err := j.Reserve(Decision{"day1", "LONG", 1, position(0), true}); err == nil {
		t.Fatal("reused slot")
	}
}

func TestRestartAfterInterruptedSettlement(t *testing.T) {
	j := openJournal(t)
	e := entry(t, j)
	for _, name := range []string{filename + ".new", filename + ".new-123"} {
		if err := os.WriteFile(filepath.Join(j.Dir, name), []byte("partial"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	restarted := Journal{j.Dir, j.Account}
	if s := state(t, restarted); s.Managed != 0 || s.Orders[0].Settled {
		t.Fatal(s)
	}
	settle(t, restarted, e)
	settle(t, restarted, e)
	if i := reserve(t, restarted, "exit", "CASH", 207381); i.Qty != "0.000207381" {
		t.Fatal(i)
	}
}
