package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"sync"
	"testing"
	"time"

	"gelt/internal/books"
	"gelt/internal/brk150/inventory"
)

func check(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}
func held(t *testing.T, err error) {
	t.Helper()
	if !errors.Is(err, books.ErrHold) {
		t.Fatalf("wanted hold, got %v", err)
	}
}
func packet(t *testing.T) []byte {
	t.Helper()
	data, err := os.ReadFile("../../pkg/rules/testdata/btc-native.json")
	check(t, err)
	return data
}
func journal(t *testing.T) books.Journal {
	t.Helper()
	dir := t.TempDir()
	dir = filepath.Join(dir, "account")
	check(t, os.Mkdir(dir, 0700))
	return books.Journal{Dir: dir, Account: "fixture"}
}
func plan(t *testing.T) books.Plan {
	p := books.Plan{Cap: 2 * books.Ticket, Approvals: []books.Approval{approval(books.Fixed, books.FixedDigest, nil, 100_000_000), approval(momentum, pin, packet(t), 50_000_000)}}
	for n, key := range []string{"A", "B", "C", "D"} {
		p.Windows = append(p.Windows, books.Window{Run: key, Start: start.AddDate(0, 0, n), End: start.AddDate(0, 0, n+1)})
	}
	return p
}
func setup(t *testing.T) books.Journal {
	j := journal(t)
	check(t, j.Init(plan(t)))
	return j
}
func read(t *testing.T, j books.Journal) books.State {
	t.Helper()
	s, err := j.Read()
	check(t, err)
	return s
}
func grant(t *testing.T, j books.Journal, x books.Sample) books.Intent {
	t.Helper()
	i, err := j.Tick(x)
	check(t, err)
	if i.ClientID == "" {
		t.Fatal("missing grant")
	}
	return i
}
func scan(i books.Intent, q, after int64, prior ...books.Activity) books.Scan {
	term := books.Terminal{Intent: i, OrderID: "order" + i.Run, Status: "filled", Executed: q, USD: books.Ticket}
	a := books.Activity{Account: i.Account, ClientID: i.ClientID, OrderID: term.OrderID, Pair: i.Symbol, Side: i.Side, Kind: "fill",
		Execution: books.Execution{ID: "fill" + i.Run, At: i.DecisionSlot.Add(2 * time.Minute), Qty: q, USD: books.Ticket}}
	return books.Scan{Complete: true, After: position(after), Terminal: term, Activities: append(prior, a)}
}
func TestFixture(t *testing.T) {
	j := journal(t)
	s, err := run(j, packet(t))
	check(t, err)
	a, b := s.Books[books.Fixed], s.Books[momentum]
	if a.Approval.Name != b.Approval.Name || a.Virtual.Realized != -802000 || b.Virtual.Realized != -822000 || a.Paper.Realized != -777857 || b.Paper.Realized != -915625 || b.Paper.BTCFees != 446 || a.Paper.BTCFees != 472 || s.Committed != 2*books.Ticket || len(s.Settled) != 4 || len(s.Decisions) != 8 {
		t.Fatal("incorrect attribution")
	}
	for _, v := range []*books.Book{a, b} {
		for _, bal := range []books.Balance{v.Virtual, v.Paper} {
			if bal.Cash != bal.Initial+bal.Realized || bal.Qty != 0 || bal.Basis != 0 {
				t.Fatal(bal)
			}
		}
	}
	for n, key := range []string{"execution-day2", "virtual2-0", "virtual2-1", "execution-day3"} {
		x := s.Settled[n]
		if x.EventID != key || x.Initial != s.Books[x.Strategy].Approval.Initial {
			t.Fatal(x)
		}
	}
	check(t, j.Simulate(s.Virtual[0]))
	if !reflect.DeepEqual(s, read(t, j)) {
		t.Fatal("duplicate virtual credit")
	}
}
func TestCanonicalStream(t *testing.T) {
	for _, mode := range []string{"exact", "changed", "unknown", "fee", "overdraw", "floor", "wrong-intent", "reuse-order"} {
		t.Run(mode, func(t *testing.T) {
			j := setup(t)
			a := scan(grant(t, j, sample(0, books.Fixed, 0)), 200000, 200000)
			check(t, j.Reconcile(a))
			j = books.Journal{Dir: j.Dir, Account: j.Account}
			b := scan(grant(t, j, sample(1, momentum, 200000)), 150000, 350000, a.Activities...)
			switch mode {
			case "changed":
				b.Activities[0].USD--
			case "unknown", "fee":
				foreign := a.Activities[0]
				foreign.ID = "unknown"
				if mode == "fee" {
					foreign.Kind = "fee_btc"
					foreign.USD = 0
				}
				b.Activities = append(b.Activities, foreign)
			case "wrong-intent":
				b.Terminal.Intent.Strategy = books.Fixed
			case "reuse-order":
				b.Terminal.OrderID = a.Terminal.OrderID
				b.Activities[1].OrderID = a.Terminal.OrderID
			default:
				b.Activities = append(b.Activities, b.Activities[1])
				check(t, j.Reconcile(b))
				check(t, j.Reconcile(b))
				if read(t, j).Books[books.Fixed].Paper.Qty != 200000 {
					t.Fatal("double credited A")
				}
				i := grant(t, j, sample(2, momentum, 350000))
				if i.Qty != inventory.Decimal(150000) {
					t.Fatal(i)
				}
				b = scan(i, 150000, 200000, b.Activities...)
				if mode == "exact" {
					check(t, j.Reconcile(b))
					check(t, j.Reconcile(b))
					s := read(t, j)
					if len(s.Settled) != 1 || s.Books[momentum].Paper.Qty != 0 || s.Books[books.Fixed].Paper.Qty != 200000 {
						t.Fatal("ownership drift")
					}
					return
				}
				if mode == "overdraw" {
					b.Terminal.Executed++
					b.Activities[len(b.Activities)-1].Qty++
					b.After = position(199999)
				} else {
					b.After = position(-1)
				}
			}
			held(t, j.Reconcile(b))
			s := read(t, j)
			if !s.Conflict || s.Books[books.Fixed].Paper.Qty != 200000 || len(s.Settled) != 0 {
				t.Fatal("conflict did not latch")
			}
			_, err := j.Tick(sample(3, books.Fixed, 200000))
			held(t, err)
		})
	}
}

func TestConcurrentRestartStopExpiry(t *testing.T) {
	for _, stop := range []bool{true, false} {
		j := setup(t)
		x := sample(0, books.Fixed, 0)
		var wg sync.WaitGroup
		grants := make(chan books.Intent, 8)
		for range 8 {
			wg.Go(func() {
				i, err := j.Tick(x)
				if err == nil {
					grants <- i
				} else if !errors.Is(err, books.ErrHold) || i.ClientID != "" {
					t.Error("unsafe duplicate", err)
				}
			})
		}
		wg.Wait()
		close(grants)
		if len(grants) != 1 || len(read(t, j).Decisions) != 2 {
			t.Fatal("duplicate decision")
		}
		i := <-grants
		j = books.Journal{Dir: j.Dir, Account: j.Account}
		_, err := j.Tick(sample(1, momentum, 0))
		held(t, err)
		if stop {
			check(t, j.Stop())
		} else {
			late := sample(4, momentum, 0)
			late.At = start.Add(96 * time.Hour)
			_, err = j.Tick(late)
			held(t, err)
		}
		r := scan(i, 100000, 100000)
		r.Complete = false
		held(t, j.Reconcile(r))
		key, err := j.Lookup()
		check(t, err)
		if key != i.ClientID || read(t, j).Committed != books.Ticket {
			t.Fatal("lost reservation")
		}
		r.Complete = true
		check(t, j.Reconcile(r))
		_, err = j.Tick(sample(2, books.Fixed, 100000))
		held(t, err)
		if len(read(t, j).Orders) != 1 {
			t.Fatal("second submit")
		}
	}
}

func TestPauseGapCapWindow(t *testing.T) {
	j := journal(t)
	p := plan(t)
	p.Cap = books.Ticket
	check(t, j.Init(p))
	x := sample(0, books.Fixed, 0)
	i := grant(t, j, x)
	check(t, j.Reconcile(scan(i, 200000, 200000)))
	y := sample(0, momentum, 200000)
	y.At = y.At.Add(time.Hour)
	for n := range y.Feed.Bars {
		b := &y.Feed.Bars[n]
		b.End = b.End.Add(time.Hour)
		b.KnownAt = b.End
	}
	_, err := j.Tick(y)
	held(t, err)
	_, err = j.Tick(sample(1, momentum, 200000))
	held(t, err)
	if len(read(t, j).Orders) != 1 {
		t.Fatal("window or cap bypass")
	}
	j = setup(t)
	check(t, j.Pause(books.Fixed, true))
	x.Feed.Bars[len(x.Feed.Bars)-1].KnownAt = x.At.Add(time.Second)
	none, err := j.Tick(x)
	check(t, err)
	s := read(t, j)
	if none.ClientID != "" || len(s.Decisions) != 1 || s.Decisions[0].Signal != "GAP" {
		t.Fatal("pause or gap")
	}
	grant(t, j, sample(1, momentum, 0))
}
func TestPinsDurabilityAndPosition(t *testing.T) {
	for n := range 5 {
		p := plan(t)
		switch n {
		case 0:
			p.Approvals[1].Proof.Synthetic = false
		case 1:
			p.Approvals[0].Proof.Status = "FAIL"
		case 2:
			p.Approvals[1].ConfigSHA256 = "x"
			p.Approvals[1].Proof.ConfigSHA256 = "x"
		case 3:
			p.Approvals[1] = p.Approvals[0]
		case 4:
			p.Windows[1].Start = start
		}
		held(t, journal(t).Init(p))
	}
	j := setup(t)
	x := sample(0, books.Fixed, 0)
	x.Before.Available--
	_, err := j.Tick(x)
	held(t, err)
	if !read(t, j).Conflict {
		t.Fatal("position mismatch")
	}
	check(t, os.WriteFile(filepath.Join(j.Dir, "synthetic-books.json"), []byte("broken"), 0600))
	_, err = j.Tick(sample(1, momentum, 0))
	held(t, err)
	held(t, j.Init(plan(t)))
}

func TestMetadataAndPartialExit(t *testing.T) {
	j := setup(t)
	i := grant(t, j, sample(0, books.Fixed, 0))
	a := scan(i, 200000, 200000)
	raw, err := json.Marshal(a)
	check(t, err)
	var extra books.Scan
	check(t, json.Unmarshal(append([]byte(`{"optional":7,`), raw[1:]...), &extra))
	check(t, j.Reconcile(extra))
	// A virtual fill cannot give B a Paper lot.
	y := sample(1, "", 200000)
	_, err = j.Tick(y)
	check(t, err)
	check(t, j.Simulate(books.VirtualFill{Strategy: momentum, Run: "B", Side: "buy", Slot: y.At.Truncate(time.Hour), Execution: books.Execution{ID: "v", At: y.At.Add(time.Second), Qty: 100, USD: books.Ticket}}))
	none, err := j.Tick(sample(2, momentum, 200000))
	check(t, err)
	if none.ClientID != "" {
		t.Fatal("virtual sale leaked")
	}
	exit := scan(grant(t, j, sample(3, books.Fixed, 200000)), 100000, 100000, a.Activities...)
	exit.Terminal.Status = "canceled"
	fee := exit.Activities[1]
	fee.ID = "fee"
	fee.Kind = "fee_usd"
	fee.Qty = 0
	fee.USD = 25000
	exit.Activities = append(exit.Activities, fee)
	check(t, j.Reconcile(exit))
	bal := read(t, j).Books[books.Fixed].Paper
	if bal.Qty != 100000 || bal.Basis != 5000000 || bal.Realized != 4975000 {
		t.Fatal(bal)
	}
}

func TestMissingSnapshotCannotReprovision(t *testing.T) {
	j := setup(t)
	x := sample(0, books.Fixed, 0)
	original := grant(t, j, x)
	key, err := j.Lookup()
	check(t, err)
	if key != original.ClientID {
		t.Fatal("lost original ID")
	}
	check(t, os.Remove(filepath.Join(j.Dir, "synthetic-books.json")))
	reopened := books.Journal{Dir: j.Dir, Account: j.Account}
	initErr := reopened.Init(plan(t))
	retry, tickErr := reopened.Tick(x)
	if initErr == nil || tickErr == nil || retry.ClientID != "" {
		t.Fatalf("missing journal allowed reprovision: init=%v tick=%v repeated=%v", initErr, tickErr, retry.ClientID == original.ClientID)
	}
	held(t, initErr)
	held(t, tickErr)
}

func TestVintageEntryPoint(t *testing.T) {
	path := vintageFile(t)
	// Exercise main through the existing test executable harness, outside
	// the checkout and without passing through the host environment.
	runCLI := func(cmd *exec.Cmd, code int, want string) {
		t.Helper()
		cmd.Dir = filepath.Dir(path)
		cmd.Env = []string{"GELT_TEST_REPLAY=1"}
		var diag bytes.Buffer
		cmd.Stderr = &diag
		out, err := cmd.Output()
		if cmd.ProcessState == nil || cmd.ProcessState.ExitCode() != code || string(out) != want || (diag.Len() == 0) != (code == 0) {
			t.Fatalf("%v stdout=%q stderr=%q", err, out, diag.String())
		}
	}
	runCLI(exec.CommandContext(t.Context(), "/proc/self/exe", "-test.run=^TestManifestEntryPoint$", "--",
		"--verify-vintage-bundle", "normalized.json"), 0, vintageOutput)
	runCLI(exec.CommandContext(t.Context(), "/proc/self/exe", "-test.run=^TestManifestEntryPoint$", "--",
		"--verify-vintage-bundle", "missing.json"), 1, "")
}
