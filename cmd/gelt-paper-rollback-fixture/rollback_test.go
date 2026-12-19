package main

import (
	"database/sql"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
)

func openTest(t *testing.T, path string, init bool) *sql.DB {
	t.Helper()
	db, err := journal(path, init)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	return db
}

func TestFixture(t *testing.T) {
	for _, args := range [][]string{nil, {"--run"}, {"--synthetic", "extra"}} {
		if _, err := run(args); err == nil {
			t.Fatal("unapproved entry")
		}
	}
	r, err := run([]string{"--synthetic"})
	if err != nil || !r.Synthetic || r.HostedProof != "NOT PROVED" ||
		r.After204 != (balance{40, 60, 0, 15996, 4, 40, false}) ||
		r.LateFill != (balance{50, 50, 0, 14995, 5, 50, false}) ||
		r.Final != (balance{50, 0, 50, 14995, 5, 50, true}) {
		t.Fatal(r, err)
	}
}

func TestOwnerPacket(t *testing.T) {
	r, err := run([]string{"--synthetic"})
	if err != nil {
		t.Fatal(err)
	}
	raw, err := json.Marshal(r.OwnerEvidence)
	if err != nil {
		t.Fatal(err)
	}
	var packet rollbackPacket
	if json.Unmarshal(raw, &packet) != nil {
		t.Fatal("decode owner evidence")
	}
	if got, err := packet.check(); err != nil || got != r.Final {
		t.Fatal("independent residual")
	}
	packet.CancelTarget = "other"
	if got, err := packet.check(); err == nil || got.Released != 0 {
		t.Fatal("unrelated order")
	}
	packet.CancelTarget = packet.FinalSnapshot.BrokerID
	packet.FinalSnapshot.Open[1].IDs = nil
	if got, err := packet.check(); err == nil || got.Released != 0 {
		t.Fatal("missing open-order list")
	}
}

func TestPreflight(t *testing.T) {
	for name, mutate := range map[string]func(*manifest, *baseline){
		"origin":      func(m *manifest, b *baseline) { m.Origin = "https://example.invalid" },
		"account":     func(m *manifest, b *baseline) { b.Account = "different" },
		"release":     func(m *manifest, b *baseline) { b.Release = "other" },
		"mandate":     func(m *manifest, b *baseline) { b.ApprovalDigest = "" },
		"rollback":    func(m *manifest, b *baseline) { b.RollbackReady = false },
		"fee":         func(m *manifest, b *baseline) { m.Cap = m.Limit },
		"unknown":     func(m *manifest, b *baseline) { b.Complete = false },
		"order":       func(m *manifest, b *baseline) { b.NoOpenOrders = false },
		"position":    func(m *manifest, b *baseline) { b.Flat = false },
		"writer":      func(m *manifest, b *baseline) { b.Exclusive = false },
		"cash":        func(m *manifest, b *baseline) { b.Cash-- },
		"clock":       func(m *manifest, b *baseline) { b.ClockOK = false },
		"supervision": func(m *manifest, b *baseline) { b.Supervised = false },
		"session":     func(m *manifest, b *baseline) { m.Session = "other" },
		"end":         func(m *manifest, b *baseline) { m.End = m.End.Add(time.Second) },
	} {
		t.Run(name, func(t *testing.T) {
			m := approved()
			b := ready(m, m.Start)
			mutate(&m, &b)
			if m.allows(b, m.Start) {
				t.Fatal("preflight")
			}
		})
	}
}

func TestDurableVeto(t *testing.T) {
	for _, fault := range []string{"stop", "expired", "clock", "supervision", "account", "stale", "recovery"} {
		t.Run(fault, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "db")
			db := openTest(t, path, true)
			other := openTest(t, path, false)
			m := approved()
			at := m.Start.Add(time.Second)
			b := ready(m, at)
			if reserve(db, m, b, at) != nil || dispatch(other, m, b, at) == nil {
				t.Fatal("stolen grant")
			}
			switch fault {
			case "stop":
				if stop(other) != nil {
					t.Fatal("stop")
				}
			case "expired":
				at = m.End
				b.At = at
			case "clock":
				b.ClockOK = false
			case "supervision":
				b.Supervised = false
			case "account":
				b.Account = "different"
			case "stale":
				at = m.Start
				b.At = at
			case "recovery":
				if _, err := recoverOrder(other, m); err == nil {
					t.Fatal("recovered unsubmitted intent")
				}
			}
			if dispatch(db, m, b, at) == nil || dispatch(db, m, ready(m, m.Start.Add(time.Second)), m.Start.Add(time.Second)) == nil {
				t.Fatal("revived")
			}
			var stopped, sends int
			if other.QueryRow("SELECT stopped,(SELECT count(*) FROM dispatch) FROM gate").Scan(&stopped, &sends) != nil || stopped != 1 || sends != 0 {
				t.Fatal("durability")
			}
		})
	}
}

func TestRollbackEvidence(t *testing.T) {
	m := approved()
	a := fill{"a", "fixture-id", 40, 10000, 4}
	for name, mutate := range map[string]func(*proof){
		"cash":         func(p *proof) { p.Cash++ },
		"account":      func(p *proof) { p.Order.Account = "other"; p.Payload = hash(p.Order) },
		"payload":      func(p *proof) { p.Payload = "wrong" },
		"authority":    func(p *proof) { p.Authoritative = false },
		"position":     func(p *proof) { p.Position++ },
		"positions":    func(p *proof) { p.PositionsComplete = false },
		"fees":         func(p *proof) { p.FeesComplete = false },
		"fee-total":    func(p *proof) { p.Fees++ },
		"fee-cap":      func(p *proof) { p.Executions[0].Fee = 51; p.Fees = 51; p.Cash -= 47 },
		"fills":        func(p *proof) { p.ExecutionsComplete = false },
		"missing":      func(p *proof) { p.Executions = nil },
		"conflict":     func(p *proof) { p.Executions = append(p.Executions, fill{"a", "fixture-id", 10, 10000, 1}) },
		"wrong-fill":   func(p *proof) { p.Executions[0].BrokerID = "different" },
		"open":         func(p *proof) { p.Open[1].IDs = []string{p.BrokerID} },
		"other":        func(p *proof) { p.Open[1].IDs = []string{"unrelated"} },
		"partial":      func(p *proof) { p.Open = p.Open[:1] },
		"cycle":        func(p *proof) { p.Open[1].Next = "next" },
		"scope":        func(p *proof) { p.Open[0].AllAssets = false },
		"snapshot":     func(p *proof) { p.Open[1].Snapshot = "stale" },
		"page-account": func(p *proof) { p.Open[0].Account = "other" },
		"unrelated":    func(p *proof) { p.NoOtherActivity = false },
		"unknown":      func(p *proof) { p.Status = "unknown" },
		"quantity":     func(p *proof) { p.Cumulative++ },
	} {
		t.Run(name, func(t *testing.T) {
			p := snapshot(1, "canceled", a)
			mutate(&p)
			if b, err := reconcile(m, p); err == nil || b.Pending != 100 || b.Released != 0 || b.Terminal {
				t.Fatal(b)
			}
		})
	}
	for _, status := range []string{"rejected", "expired", "canceled"} {
		b, err := reconcile(m, snapshot(2, status))
		if err != nil || !b.Terminal || b.Released != 100 || b.Position != 0 {
			t.Fatal(status)
		}
	}
	b, err := reconcile(m, snapshot(3, "filled", fill{"full", "fixture-id", 100, 10000, 50}))
	if err != nil || !b.Terminal || b.Released != 0 || b.Position != 100 || b.Cash != 9950 {
		t.Fatal(b)
	}
}

func TestLostAckAndLateFill(t *testing.T) {
	m := approved()
	base := ready(m, m.Start)
	path := filepath.Join(t.TempDir(), "db")
	db := openTest(t, path, true)
	if reserve(db, m, base, m.Start) != nil || dispatch(db, m, base, m.Start) != nil {
		t.Fatal("admission")
	}
	if b, err := recoverOrder(db, m); err == nil || b.Pending != 100 {
		t.Fatal("not found")
	}
	a := fill{"a", "fixture-id", 40, 10000, 4}
	p := snapshot(1, "partially_filled", a)
	if publishFake(db, p) != nil || db.Close() != nil {
		t.Fatal("fake")
	}
	db = openTest(t, path, false)
	if publishFake(db, snapshot(2, "canceled")) == nil {
		t.Fatal("lost fills")
	}
	if stop(db) != nil || dispatch(db, m, base, m.Start) == nil || reserve(db, m, base, m.Start) == nil {
		t.Fatal("stop")
	}
	if b, err := recoverOrder(db, m); err != nil || b.Pending != 60 || b.Terminal {
		t.Fatal("GTC after Stop")
	}
	if cancelFake(db, m, "other") == nil || cancelFake(db, m, "fixture-id") != nil || cancelFake(db, m, "fixture-id") == nil {
		t.Fatal("cancel target")
	}
	late := fill{"b", "fixture-id", 10, 10000, 1}
	final := snapshot(3, "canceled", a, late)
	for _, update := range []proof{snapshot(2, "pending_cancel", late, a, a), final, final, p} {
		if publishFake(db, update) != nil {
			t.Fatal("publish")
		}
		b, err := recoverOrder(db, m)
		if err != nil || b.Position != 50 || b.Terminal != (update.Sequence != 2) {
			t.Fatal("replay", b)
		}
	}
	if publishFake(db, snapshot(4, "new")) == nil {
		t.Fatal("revived")
	}
	if _, err := db.Exec("UPDATE broker SET digest='damaged'"); err != nil {
		t.Fatal(err)
	}
	if b, err := recoverOrder(db, m); err == nil || b.Released != 0 {
		t.Fatal("trusted local terminal")
	}
}

func TestCrash(t *testing.T) {
	m := approved()
	base := ready(m, m.Start)
	if point := os.Getenv("GELT_ROLLBACK_FIXTURE_CHILD"); point != "" {
		cwd, err := os.Getwd()
		if err != nil {
			t.Fatal(err)
		}
		db := openTest(t, filepath.Join(cwd, "child.db"), true)
		if point == "before" {
			tx, e := db.Begin()
			if e != nil || stage(tx, m, base, m.Start) != nil {
				t.Fatal("stage")
			}
			os.Exit(71)
		}
		if reserve(db, m, base, m.Start) != nil {
			t.Fatal("reserve")
		}
		if point == "reserved" {
			os.Exit(71)
		}
		if dispatch(db, m, base, m.Start) != nil {
			t.Fatal("dispatch")
		}
		if point == "sent" {
			os.Exit(71)
		}
		if publishFake(db, snapshot(1, "new")) != nil {
			t.Fatal("accept")
		}
		os.Exit(71)
	}
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	for _, point := range []string{"before", "reserved", "sent", "accepted"} {
		t.Run(point, func(t *testing.T) {
			dir := t.TempDir()
			cmd := exec.CommandContext(t.Context(), exe, "-test.run=^TestCrash$")
			cmd.Dir = dir
			cmd.Env = []string{"GELT_ROLLBACK_FIXTURE_CHILD=" + point}
			var exit *exec.ExitError
			if out, err := cmd.CombinedOutput(); !errors.As(err, &exit) || exit.ExitCode() != 71 {
				t.Fatal(err, string(out))
			}
			db := openTest(t, filepath.Join(dir, "child.db"), false)
			if dispatch(db, m, base, m.Start) == nil {
				t.Fatal("cold dispatch")
			}
			b, e := recoverOrder(db, m)
			if (e == nil) != (point == "accepted") || b.Pending != 100 {
				t.Fatal("recovery")
			}
			var intents, sends, orders int
			if db.QueryRow("SELECT (SELECT count(*) FROM intent),(SELECT count(*) FROM dispatch),(SELECT count(*) FROM broker)").Scan(&intents, &sends, &orders) != nil ||
				(intents == 1) != (point != "before") || (sends == 1) != (point == "sent" || point == "accepted") || (orders == 1) != (point == "accepted") {
				t.Fatal("counts")
			}
		})
	}
}

func TestCrossProcessStop(t *testing.T) {
	m := approved()
	b := ready(m, m.Start)
	if os.Getenv("GELT_SYNTHETIC_FENCE") == "worker" {
		dir, err := os.Getwd()
		if err != nil {
			t.Fatal(err)
		}
		other := openTest(t, filepath.Join(dir, "state.db"), false)
		if dispatch(other, m, b, m.Start) == nil || stop(other) != nil {
			t.Fatal("worker fence")
		}
		return
	}
	path := filepath.Join(t.TempDir(), "state.db")
	db := openTest(t, path, true)
	if reserve(db, m, b, m.Start) != nil {
		t.Fatal("reserve")
	}
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	// #nosec G204 -- only the current test executable and a fixed test selector.
	cmd := exec.CommandContext(t.Context(), exe, "-test.run=^TestCrossProcessStop$")
	cmd.Dir = filepath.Dir(path)
	cmd.Env = []string{"GELT_SYNTHETIC_FENCE=worker"}
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatal(err, string(out))
	}
	if dispatch(db, m, b, m.Start) == nil {
		t.Fatal("stale worker")
	}
	cold := openTest(t, path, false)
	var stopped, count int
	if cold.QueryRow("SELECT stopped,(SELECT count(*) FROM dispatch) FROM gate").Scan(&stopped, &count) != nil || stopped != 1 || count != 0 {
		t.Fatal("cold fence")
	}
}

func TestIncompleteRollback(t *testing.T) {
	m := approved()
	db := openTest(t, filepath.Join(t.TempDir(), "state.db"), true)
	b := ready(m, m.Start)
	if reserve(db, m, b, m.Start) != nil || dispatch(db, m, b, m.Start) != nil {
		t.Fatal("admission")
	}
	f := fill{"one", "fixture-id", 40, 10000, 4}
	if publishFake(db, snapshot(1, "partially_filled", f)) != nil || cancelFake(db, m, f.BrokerID) != nil {
		t.Fatal("cancel")
	}
	var status int
	if db.QueryRow("SELECT status FROM canceled WHERE target=?", f.BrokerID).Scan(&status) != nil || status != 204 {
		t.Fatal("ack")
	}
	bad := snapshot(2, "canceled", f)
	bad.Open = bad.Open[:1]
	if publishFake(db, bad) == nil {
		t.Fatal("accepted partial rollback")
	}
	got, err := recoverOrder(db, m)
	if err != nil || got.Pending != 60 || got.Position != 40 || got.Released != 0 || got.Terminal {
		t.Fatal("released", got)
	}
}
