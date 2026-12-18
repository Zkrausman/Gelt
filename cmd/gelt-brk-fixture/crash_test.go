package main

import (
	"database/sql"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

// Abort without defers or Close, including inside the same writing transaction
// used by the fixture command. The parent owns a new temporary working tree.
func TestCrashChild(t *testing.T) {
	point := os.Getenv("BRK_FIXTURE_CRASH")
	if point == "" {
		t.Skip("launched by TestProcessDeath")
	}
	db, e := prepared(t, "child.sqlite")
	abortBefore := func(ev event) {
		tx, err := db.Begin()
		if err != nil {
			t.Fatal(err)
		}
		if _, denied, err := stage(tx, ev); err != nil || denied {
			t.Fatal(err)
		}
		os.Exit(72)
	}
	if point == "before-reserve" {
		abortBefore(e)
	}
	b := apply(t, db, e)
	if point == "reserved" {
		os.Exit(72)
	}
	send := dispatch(e, b.Version)
	if point == "before-dispatch" {
		abortBefore(send)
	}
	b = apply(t, db, send)
	if point == "dispatched" {
		os.Exit(72)
	}
	if err := fakeAccept(db, brokerReport(b, "partially_filled", 1, execution{"a", 4})); err != nil {
		t.Fatal(err)
	}
	if point == "accepted" {
		os.Exit(72)
	}
	if _, err := recoverOrder(db); err != nil {
		t.Fatal(err)
	}
	usage := usageReport(b, 11_001)
	if point == "before-settle" {
		abortBefore(usage)
	}
	apply(t, db, usage)
	if point == "settled" {
		os.Exit(72)
	}
	t.Fatal("unknown boundary")
}

func TestProcessDeath(t *testing.T) {
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	for _, point := range []string{"before-reserve", "reserved", "before-dispatch", "dispatched", "accepted", "before-settle", "settled"} {
		t.Run(point, func(t *testing.T) {
			dir := t.TempDir()
			cmd := exec.CommandContext(t.Context(), exe, "-test.run=^TestCrashChild$")
			cmd.Dir = dir
			cmd.Env = []string{"BRK_FIXTURE_CRASH=" + point}
			out, err := cmd.CombinedOutput()
			var exit *exec.ExitError
			if !errors.As(err, &exit) || exit.ExitCode() != 72 {
				t.Fatal(err, string(out))
			}
			path := filepath.Join(dir, "child.sqlite")
			db := store(t, path, false)
			b := current(t, db)
			if point == "before-reserve" {
				if b.Version != 0 || b.ModelHeldMicroUSD != 0 || b.Pending != 0 {
					t.Fatal(b)
				}
				return
			}
			e := proposal(qualify(sample("100.01")))
			if b.Order != e.Order || b.PayloadHash != e.PayloadHash || len(b.Order.ClientID) > 48 {
				t.Fatal(b)
			}
			reject(t, db, e)
			reject(t, db, dispatch(e, 1))
			if point == "reserved" || point == "before-dispatch" {
				if b.FakeDispatches != 0 || b.ModelHeldMicroUSD != 1_000_000 || b.Pending != 10 {
					t.Fatal(b)
				}
				return
			}
			if b.FakeDispatches != 1 {
				t.Fatal(b)
			}
			if point == "dispatched" {
				if _, err := recoverOrder(db); err == nil {
					t.Fatal("transient not found accepted")
				}
				reject(t, db, dispatch(e, 1))
				got := current(t, db)
				if got.Pending != 10 || got.ModelHeldMicroUSD != 1_000_000 || got.Status != "uncertain" {
					t.Fatal(got)
				}
				if err := fakeAccept(db, brokerReport(b, "partially_filled", 1, execution{"a", 4})); err != nil {
					t.Fatal(err)
				}
			}
			apply(t, db, event{Kind: "stop"})
			other := store(t, path, false)
			start := make(chan struct{})
			results := make(chan error, 2)
			for _, worker := range []*sql.DB{db, other} {
				go func() { <-start; _, err := recoverOrder(worker); results <- err }()
			}
			close(start)
			for range 2 {
				if err := <-results; err != nil {
					t.Fatal(err)
				}
			}
			got := current(t, db)
			if !got.Stopped || got.FakeDispatches != 1 || got.Filled != 4 || got.Pending != 6 || got.Order != e.Order {
				t.Fatal(got)
			}
			if point == "settled" {
				if got.ModelHeldMicroUSD != 0 || got.ModelSpentMicroUSD != 12 {
					t.Fatal(got)
				}
			} else if got.ModelHeldMicroUSD != 1_000_000 || got.ModelSpentMicroUSD != 0 {
				t.Fatal(got)
			}
			var count int
			if err := db.QueryRow("SELECT count(*) FROM fake_orders").Scan(&count); err != nil || count != 1 {
				t.Fatal(err, count)
			}
		})
	}
}

func TestContentionAndDamage(t *testing.T) {
	path := filepath.Join(t.TempDir(), "ledger")
	db, e := prepared(t, path)
	e.Scope.Prior = localLimit - 1
	e.Scope.Outside = grossLimit - localLimit
	e.MaximumNano = 1
	other := store(t, path, false)
	start := make(chan struct{})
	result := make(chan bool, 2)
	for _, worker := range []*sql.DB{db, other} {
		go func() { <-start; _, err := transition(worker, e); result <- err == nil }()
	}
	close(start)
	first, second := <-result, <-result
	if first == second {
		t.Fatal("expected one reservation")
	}
	if b := current(t, db); b.Version != 1 || b.ModelHeldMicroUSD != 1 {
		t.Fatal(b)
	}
	if _, err := db.Exec("UPDATE history SET body=x'00'"); err == nil {
		t.Fatal("mutable history")
	}
	if _, err := db.Exec("DROP TRIGGER keep_history; UPDATE history SET body=x'00'"); err != nil {
		t.Fatal(err)
	}
	if _, err := inspect(other); err == nil {
		t.Fatal("corrupt journal")
	}
	reject(t, db, dispatch(e, 1))
	reject(t, other, e)
}
