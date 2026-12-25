//go:build legacy_parked

package ai

import (
	"bytes"
	"errors"
	"os"
	"testing"
	"time"

	"gelt/pkg/shadow"
)

// Use the existing marked, private restart fixture and fixed child binary.
// Signal the parent mid-read so a halt can race real admission deterministically.
func runCryptoRestartChild(t *testing.T, fixture restartFixture, action string, wait func()) {
	t.Helper()
	f := cryptoFixtureFor(fixture)
	if action == "crypto-halted" {
		wait()
	} else {
		f.feed.afterBTC = wait
	}
	switch action {
	case "crypto-observe":
		f.run(t, nil)
	case "crypto-repeat":
		f.run(t, errCryptoRepeat)
	case "crypto-blocked":
		f.run(t, errCryptoBudget)
	case "crypto-halted", "crypto-stop-in-flight":
		f.run(t, errCryptoControl)
	case "race-crypto":
		got, err := f.runner.run(t.Context(), f.in)
		if err == nil && got.SlotEnd.Equal(restartAt) && got.Basis == "synthetic_observation" {
			os.Exit(42) // abrupt winner exit, no close or caller acknowledgement
		}
		if !errors.Is(err, errCryptoRepeat) || got != (cryptoDecision{}) {
			t.Fatalf("competing decision: %+v, %v", got, err)
		}
	default:
		t.Fatal("unknown crypto restart case")
	}
}

func TestCryptoRunnerProcessRecovery(t *testing.T) {
	t.Run("contradictory settlement marker stays held", func(t *testing.T) {
		f := newCryptoFixture(t)
		f.child(t, "stop-recorded", nil)
		if _, err := f.store.db.Exec("UPDATE ai_budget_reservations SET reconciled_at='unknown'"); err != nil {
			t.Fatal(err)
		}
		f.child(t, "crypto-blocked", nil)
		f.checkDispatch(t, "restart-stop-recorded", "consumed", "reserved", 2, 1)
		f.totals(t, 254096, 0, 1, 0)
		f.checkSlot(t, 0, "", "")
		var stamp string
		if err := f.store.db.QueryRow("SELECT reconciled_at FROM ai_budget_reservations").Scan(&stamp); err != nil || stamp != "unknown" {
			t.Fatalf("rewrote contradictory settlement %q: %v", stamp, err)
		}
	})
	t.Run("pending receipt after clock rollback stays held", func(t *testing.T) {
		f := newCryptoFixture(t)
		f.child(t, "stop-recorded", nil)
		f.at = restartAt.Add(-10 * time.Second)
		f.in.accountAt, f.in.coverage.asOf, f.in.maxAge = f.at, f.at, cryptoStep
		f.runner.now = func() time.Time { return f.at }
		f.feed.btc = cryptoBarAt("BTC/USD", restartAt.Add(-cryptoStep), "59000")
		f.feed.eth = cryptoBarAt("ETH/USD", restartAt.Add(-cryptoStep), "2000")
		state, err := f.runner.paper.LoadPaperRunnerControl()
		if err != nil {
			t.Fatal(err)
		}
		state.UpdatedAt = f.at
		if err := f.runner.paper.SavePaperRunnerControl(state); err != nil {
			t.Fatal(err)
		}
		f.run(t, errCryptoBudget)
		f.checkDispatch(t, "restart-stop-recorded", "consumed", "reserved", 2, 1)
		f.totals(t, 254096, 0, 1, 0)
		f.checkSlot(t, 0, "", "")
	})
	t.Run("recorded usage settled once before new decision", func(t *testing.T) {
		f := newCryptoFixture(t)
		f.child(t, "stop-recorded", nil)
		f.checkDispatch(t, "restart-stop-recorded", "consumed", "reserved", 2, 1)
		f.totals(t, 254096, 0, 1, 0)
		f.child(t, "crypto-observe", nil)
		f.checkDispatch(t, "restart-stop-recorded", "settled", "reconciled", 2, 1)
		f.child(t, "crypto-repeat", nil)
		f.totals(t, 0, 2, 1, 0)
		f.checkSlot(t, restartAt.Unix(), "60001.03", "2400.017")
	})
	t.Run("repeat also reconciles but cannot replay", func(t *testing.T) {
		f := newCryptoFixture(t)
		f.run(t, nil)
		f.child(t, "stop-recorded", nil)
		f.child(t, "crypto-repeat", nil)
		f.checkDispatch(t, "restart-stop-recorded", "settled", "reconciled", 2, 1)
		f.totals(t, 0, 2, 1, 0)
	})
	t.Run("receipt mismatch keeps hold", func(t *testing.T) {
		f := newCryptoFixture(t)
		f.child(t, "stop-recorded", nil)
		if _, err := f.store.db.Exec("UPDATE ai_usage_receipts SET input_tokens=input_tokens+1"); err != nil {
			t.Fatal(err)
		}
		f.child(t, "crypto-blocked", nil)
		f.totals(t, 254096, 0, 1, 0)
		f.checkSlot(t, 0, "", "")
	})
	for _, action := range []string{"stop-before", "stop-in-flight", "timeout", "overrun"} {
		t.Run(action, func(t *testing.T) {
			f := newCryptoFixture(t)
			f.child(t, action, nil)
			f.child(t, "crypto-blocked", nil)
			f.checkSlot(t, 0, "", "")
			if action == "overrun" {
				f.totals(t, 0, 254097, 1, 1)
			} else {
				f.totals(t, 254096, 0, 1, 0)
			}
		})
	}
	t.Run("concurrent readers and unacknowledged commit", func(t *testing.T) {
		f := newCryptoFixture(t)
		releaseA, finishA := f.startChild(t, "race-crypto")
		releaseB, finishB := f.startChild(t, "race-crypto")
		releaseA()
		releaseB()
		if finishA() == finishB() {
			t.Fatal("expected exactly one committed winner")
		}
		f.child(t, "crypto-repeat", nil)
		f.checkSlot(t, restartAt.Unix(), "60001.03", "2400.017")
		f.totals(t, 0, 0, 0, 0)
	})
	t.Run("operator stops in flight without budget or inputs", func(t *testing.T) {
		f := newCryptoFixture(t)
		f.child(t, "crypto-stop-in-flight", func() {
			operator := cryptoRunner{paper: f.runner.paper, now: f.runner.now}
			if err := operator.stop(); err != nil {
				t.Fatal(err)
			}
		})
		f.child(t, "crypto-halted", nil)
		f.checkSlot(t, 0, "", "")
		state, err := f.runner.paper.LoadPaperRunnerControl()
		if err != nil || !state.LockoutLatched || state.OperatorKillSwitchLatched == nil || !*state.OperatorKillSwitchLatched {
			t.Fatalf("lost halt: %+v %v", state, err)
		}
	})
}

func TestCryptoRunnerControl(t *testing.T) {
	for _, tc := range []struct {
		name   string
		change func(*shadow.PaperRunnerControlState)
	}{
		{"unknown operator latch", func(s *shadow.PaperRunnerControlState) { s.OperatorKillSwitchLatched = nil }},
		{"pending reconciliation", func(s *shadow.PaperRunnerControlState) {
			s.ReconciliationPending = true
			s.PendingClientOrderID = "synthetic-pending"
		}},
		{"latched risk", func(s *shadow.PaperRunnerControlState) {
			s.LockoutLatched = true
			s.LockoutReason = "risk_state_lockout"
		}},
		{"breaker", func(s *shadow.PaperRunnerControlState) {
			s.BreakerTripped = true
			s.LockoutLatched = true
			s.LockoutReason = "breaker_tripped"
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newCryptoFixture(t)
			state, err := f.runner.paper.LoadPaperRunnerControl()
			if err != nil {
				t.Fatal(err)
			}
			tc.change(&state)
			if err := f.runner.paper.SavePaperRunnerControl(state); err != nil {
				t.Fatal(err)
			}
			f.child(t, "crypto-halted", nil)
			f.checkSlot(t, 0, "", "")
			if err := f.runner.stop(); err != nil {
				t.Fatal(err)
			}
			check, err := f.runner.paper.LoadPaperRunnerControl()
			if err != nil || check.OperatorKillSwitchLatched == nil || !*check.OperatorKillSwitchLatched ||
				check.BreakerTripped != state.BreakerTripped || check.PendingClientOrderID != state.PendingClientOrderID {
				t.Fatalf("operator stop lost independent state: %+v %v", check, err)
			}
		})
	}
}

func TestCryptoRunnerCoverage(t *testing.T) {
	f := newCryptoFixture(t)
	seedSettledAIBudgetAmount(t, f.store, "spent", 89_000_000, f.at)
	f.in.coverage.other = 0
	f.in.coverage.next++
	f.run(t, errCryptoBudget) // one micro over local only
	f.in.coverage.next--
	f.in.coverage.other = 10_000_001
	f.run(t, errCryptoBudget) // one micro over aggregate only
	f.checkSlot(t, 0, "", "")
	f.in.coverage.other--
	f.run(t, nil) // exact fit at both bounds
	f.totals(t, 0, 89_000_000, 1, 0)
	if err := f.store.reserveAIUsage(t.Context(), "other", 1, f.at); err != nil {
		t.Fatal(err)
	}
	f.run(t, errCryptoBudget)
	f.totals(t, 1, 89_000_000, 2, 0)
	jan := time.Date(2027, 1, 1, 0, 0, 1, 0, time.UTC)
	c := f.in.coverage
	c.month = "2027-01"
	c.asOf = jan.Add(-2 * time.Second)
	if c.fits(jan, time.Minute, 0) {
		t.Fatal("previous-month evidence accepted at rollover")
	}
}

func TestCryptoRunnerStorageFailure(t *testing.T) {
	f := newCryptoFixture(t)
	for _, tc := range []struct {
		setup, restore string
		want           error
	}{
		{"INSERT INTO ai_monthly_budget VALUES ('2026-11',1,0)", "DELETE FROM ai_monthly_budget WHERE month='2026-11'", errCryptoBudget},
		{"UPDATE ai_monthly_budget SET spent_microusd=1", "UPDATE ai_monthly_budget SET spent_microusd=0", errCryptoBudget},
		{"DELETE FROM ai_monthly_budget", "INSERT INTO ai_monthly_budget VALUES ('2026-12',0,0)", errCryptoBudget},
		{"CREATE TRIGGER reject_checkpoint BEFORE UPDATE ON offline_crypto_checkpoint BEGIN SELECT RAISE(ABORT,'synthetic failure'); END", "DROP TRIGGER reject_checkpoint", errCryptoControl},
		{"ALTER TABLE offline_crypto_checkpoint RENAME TO missing", "ALTER TABLE missing RENAME TO offline_crypto_checkpoint", errCryptoControl},
	} {
		if _, err := f.store.db.Exec(tc.setup); err != nil {
			t.Fatal(err)
		}
		f.run(t, tc.want)
		if _, err := f.store.db.Exec(tc.restore); err != nil {
			t.Fatal(err)
		}
		f.checkSlot(t, 0, "", "")
	}
	f.run(t, nil)
}

func TestCryptoRunnerUnknownControl(t *testing.T) {
	for _, flag := range []string{"reconciliation_pending", "breaker_tripped", "lockout_latched", "operator_kill_switch_latched"} {
		for _, phase := range []string{"before", "during"} {
			t.Run(flag+"/"+phase, func(t *testing.T) {
				f := newCryptoFixture(t)
				change := func() {
					root, err := os.OpenRoot(f.dir)
					if err != nil {
						t.Fatal(err)
					}
					defer func() { _ = root.Close() }()
					const path = "synthetic.json.paper-runner-control.json"
					data, err := root.ReadFile(path)
					if err != nil {
						t.Fatal(err)
					}
					from := []byte(`"` + flag + `": false`)
					to := []byte(`"` + flag + `": null`)
					if !bytes.Contains(data, from) {
						t.Fatal("missing clear control flag")
					}
					if err := root.WriteFile(path, bytes.Replace(data, from, to, 1), 0600); err != nil {
						t.Fatal(err)
					}
				}
				if phase == "before" {
					change()
				} else {
					f.feed.afterBTC = change
				}
				f.run(t, errCryptoControl)
				if phase == "before" && len(f.feed.reads) != 0 {
					t.Fatal("read despite unknown control")
				}
				f.checkSlot(t, 0, "", "")
			})
		}
	}
}

func TestCryptoRunnerSettledEvidence(t *testing.T) {
	t.Run("blob month cannot hide exhausted budget", func(t *testing.T) {
		f := newCryptoFixture(t)
		seedSettledAIBudgetAmount(t, f.store, "settled", 90_000_000, f.at)
		if _, err := f.store.db.Exec(`UPDATE ai_budget_reservations SET month=CAST(month AS BLOB);
			UPDATE ai_monthly_budget SET spent_microusd=0`); err != nil {
			t.Fatal(err)
		}
		f.run(t, errCryptoBudget)
		f.checkSlot(t, 0, "", "")
	})
	t.Run("future usage", func(t *testing.T) {
		f := newCryptoFixture(t)
		seedSettledAIBudgetAmount(t, f.store, "settled", 42, f.at.Add(time.Second))
		f.run(t, errCryptoBudget)
		f.checkSlot(t, 0, "", "")
	})
	for _, tc := range []struct{ name, damage string }{
		{"missing usage", "DELETE FROM ai_usage_receipts"},
		{"changed usage", "UPDATE ai_usage_receipts SET input_tokens=input_tokens+1"},
		{"prior month creation", "UPDATE ai_budget_reservations SET created_at='2026-11-30T23:59:59Z'"},
		{"fraction beyond nanoseconds", "UPDATE ai_budget_reservations SET created_at='2026-12-14T17:00:10.0000000001Z'"},
		{"malformed settlement", "UPDATE ai_budget_reservations SET reconciled_at='unknown'"},
		{"settled before recorded", "UPDATE ai_budget_reservations SET reconciled_at='2026-12-14T17:00:00Z'"},
		{"missing binding", "UPDATE ai_budget_dispatches SET receipt_hash=NULL"},
		{"changed binding", "UPDATE ai_budget_dispatches SET receipt_hash=zeroblob(32)"},
		{"missing reservation", "DELETE FROM ai_budget_reservations; UPDATE ai_monthly_budget SET spent_microusd=0"},
		{"missing dispatch", "DELETE FROM ai_budget_dispatches"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newCryptoFixture(t)
			seedSettledAIBudgetAmount(t, f.store, "settled", 42, f.at)
			if _, err := f.store.db.Exec(tc.damage); err != nil {
				t.Fatal(err)
			}
			f.run(t, errCryptoBudget)
			f.checkSlot(t, 0, "", "")
		})
	}
}
