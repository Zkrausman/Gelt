//go:build legacy_parked

package ai

import (
	"bufio"
	"bytes"
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"gelt/pkg/broker"
	"gelt/pkg/shadow"
)

func TestCryptoShadowLedger(t *testing.T) {
	for _, local := range []int64{3_135, 89_999_999, 90_000_000, 100_000_000} {
		t.Run(fmt.Sprint(local), func(t *testing.T) {
			f := newShadowFixture(t, t.TempDir())
			f.approvalRecord.Prior = local
			f.save(t)
			if local >= 90_000_000 {
				f.command(t, "--prepare", 1, "approval_unavailable", 0)
				return
			}
			f.command(t, "--prepare", 0, "prepared", 0)
			f.command(t, "--paper-observe", 0, "observed", 3)
			f.count(t, 1)
		})
	}
	for _, scenario := range []string{"unknown", "pause", "lost admission", "inconsistent", "floor mismatch", "unquantified", "overrun", "held mid-read", "pause mid-read"} {
		t.Run(scenario, func(t *testing.T) {
			marker := newRestartFixture(t)
			f := newShadowFixture(t, marker.dir)
			f.command(t, "--prepare", 0, "prepared", 0)
			s := f.ledger(t)
			change := func() {
				ctx := t.Context()
				var err error
				switch scenario {
				case "pause", "pause mid-read":
					_, err = s.db.Exec("UPDATE ai_budget_admission_state SET paused=1")
				case "lost admission":
					_, err = s.db.Exec("DELETE FROM ai_budget_admission_state")
				case "inconsistent":
					_, err = s.db.Exec("UPDATE ai_monthly_budget SET spent_microusd=1")
				case "floor mismatch":
					_, err = s.db.Exec("UPDATE crypto_stage2 SET settled_floor=1")
				default:
					defer contaminateObserver(t, s)()
					if err := s.reserveAIUsage(ctx, "mock", 2, restartAt); err != nil {
						t.Fatal(err)
					}
					switch scenario {
					case "unknown":
						err = s.markAIUsageUnknown(ctx, "mock")
					case "overrun":
						err = s.recordKnownAIUsageOverrun(ctx, "mock", 2, 3)
					case "unquantified":
						err = s.recordUnquantifiedAIUsage(ctx, "mock", 2, aiUnquantifiedReasonCost)
					}
				}
				if err != nil {
					t.Fatal(err)
				}
			}
			if strings.HasSuffix(scenario, "mid-read") {
				f.feed.afterBTC = change
				f.command(t, "--paper-observe", 1, "budget_unavailable", 2)
			} else {
				change()
			}
			f.command(t, "--paper-observe", 1, "budget_unavailable", 0)
			startShadowChild(t, marker, "blocked").finish()
			f.count(t, 0)
		})
	}
}

func TestCryptoShadowNeverSettlesOnDuplicate(t *testing.T) {
	f := newShadowFixture(t, t.TempDir())
	f.command(t, "--prepare", 0, "prepared", 0)
	f.command(t, "--paper-observe", 0, "observed", 3)
	s := f.ledger(t)
	ctx := t.Context()
	at := restartAt.Add(time.Second)
	restore := contaminateObserver(t, s)
	p, err := s.reserveAIDispatch(ctx, "interrupted", 20, at, graderSnapshot(at))
	restore()
	if err != nil {
		t.Fatal(err)
	}
	if err := s.consumeAIDispatch(ctx, p, func() time.Time { return at }); err != nil {
		t.Fatal(err)
	}
	f.command(t, "--paper-observe", 1, "budget_unavailable", 0)
	receipt := aiUsageReceipt{ReservationID: p.id, SnapshotVersion: p.snapshot, Model: p.model, Effort: p.effort, EstimatedMicroUSD: 7}
	if err := s.recordAIReceipt(ctx, receipt, 7, at, &p); err != nil {
		t.Fatal(err)
	}
	f.command(t, "--paper-observe", 1, "budget_unavailable", 0)
	f.command(t, "--paper-observe", 1, "budget_unavailable", 0)
	var spent, held, settled int
	if err := s.db.QueryRow(`SELECT spent_microusd,reserved_microusd,
		 (SELECT count(*) FROM ai_budget_dispatches WHERE phase='settled') FROM ai_monthly_budget`).Scan(&spent, &held, &settled); err != nil || spent != 0 || held != 20 || settled != 0 {
		t.Fatal("observer settled a consumed receipt", err)
	}
	loseShadowSettlements(t, s)
	f.command(t, "--paper-observe", 1, "budget_unavailable", 0)
	f.count(t, 1)
}

func TestCryptoShadowStateRefusals(t *testing.T) {
	for _, scenario := range []string{
		"missing ledger", "lost history", "lost settlement guard", "changed settlement guard",
		"lost reservation guard", "changed reservation guard", "untrusted trigger",
		"policy changed", "revoked mid-read", "symlink", "replacement", "unknown latch", "stale month",
	} {
		t.Run(scenario, func(t *testing.T) {
			f := newShadowFixture(t, t.TempDir())
			f.command(t, "--prepare", 0, "prepared", 0)
			path := filepath.Join(f.root, shadowDB)
			root, err := os.OpenRoot(filepath.Clean(f.root))
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = root.Close() })
			reads := 0
			switch scenario {
			case "missing ledger":
				err = os.Remove(path)
			case "lost history":
				f.command(t, "--paper-observe", 0, "observed", 3)
				f.clock(f.at.Add(cryptoStep))
				_, err = f.ledger(t).db.Exec("DELETE FROM crypto_observations")
			case "lost reservation guard", "changed reservation guard":
				s := f.ledger(t)
				_, err = s.db.Exec("DROP TRIGGER shadow_reservation")
				if err == nil && scenario == "changed reservation guard" {
					_, err = s.db.Exec(`CREATE TRIGGER shadow_reservation AFTER INSERT ON ai_budget_reservations
						BEGIN SELECT 1; END`)
				}
			case "lost settlement guard", "changed settlement guard":
				s := f.ledger(t)
				_, err = s.db.Exec("DROP TRIGGER shadow_settlement")
				if err == nil && scenario == "changed settlement guard" {
					_, err = s.db.Exec(`CREATE TRIGGER shadow_settlement AFTER UPDATE ON ai_monthly_budget
						BEGIN SELECT 1; END`)
				}
			case "untrusted trigger":
				_, err = f.ledger(t).db.Exec(`CREATE TRIGGER interrupt BEFORE INSERT ON crypto_observations
					BEGIN SELECT RAISE(ABORT,'synthetic failure'); END`)
			case "policy changed":
				f.approvalRecord.Prior++
				f.save(t)
			case "revoked mid-read":
				f.feed.afterBTC = func() {
					if err := os.Remove(f.approvalPath); err != nil {
						t.Fatal(err)
					}
				}
				reads = 2
			case "symlink", "replacement":
				copyPath := path + ".copy"
				if err := os.Rename(path, copyPath); err != nil {
					t.Fatal(err)
				}
				if scenario == "symlink" {
					err = os.Symlink(copyPath, path)
				} else {
					b, readErr := root.ReadFile(shadowDB + ".copy")
					if readErr != nil {
						t.Fatal(readErr)
					}
					err = root.WriteFile(shadowDB, b, 0600)
				}
			case "unknown latch":
				b, readErr := root.ReadFile(shadowControl)
				if readErr != nil {
					t.Fatal(readErr)
				}
				err = root.WriteFile(shadowControl, bytes.Replace(b, []byte(`"lockout_latched": false`), []byte(`"lockout_latched": null`), 1), 0600)
			case "stale month":
				_, err = f.ledger(t).db.Exec("UPDATE ai_monthly_budget SET month='2026-11'")
			}
			if err != nil {
				t.Fatal(err)
			}
			f.command(t, "--paper-observe", 1, "blocked", reads)
			f.command(t, "--prepare", 1, "blocked", 0)
			if reads > 0 {
				f.count(t, 0)
			}
			if scenario == "missing ledger" {
				if _, err := os.Lstat(path); !os.IsNotExist(err) {
					t.Fatal("restart created a replacement")
				}
			}
		})
	}
}

// Kill the winner at its first stdout write. The parent must be able to
// recover a single committed pair with no second read after reopening.
type crashOnPublish struct{}

func (crashOnPublish) Write(b []byte) (int, error) {
	if bytes.Contains(b, []byte(`"msg":"observed"`)) {
		os.Exit(42)
	}
	return len(b), nil
}

func TestCryptoShadowChild(t *testing.T) {
	action := os.Getenv(restartChildEnv)
	if action == "" {
		return
	}
	dir := os.Getenv(knownOverrunChildDir)
	if _, err := validateKnownOverrunChildFixture(dir, os.Getenv(knownOverrunChildIdentity)); err != nil {
		t.Fatal(err)
	}
	f := syntheticShadow(dir, restartAt.Add(30*time.Second))
	barrier := func() {
		fmt.Println("ready")
		if _, err := io.Copy(io.Discard, os.Stdin); err != nil {
			t.Fatal(err)
		}
	}
	switch action {
	case "race", "stop", "crash":
		f.feed.afterBTC = barrier
		if action == "crash" {
			f.feed.afterBTC = func() { barrier(); os.Exit(42) }
		}
		if action == "stop" {
			f.command(t, "--paper-observe", 1, "state_unavailable_or_halted", 2)
			return
		}
		if rc := f.execute([]string{"--paper-observe"}, crashOnPublish{}); rc != 0 {
			t.Fatalf("race exit %d", rc)
		}
	case "contradiction":
		f.account = func(_ context.Context, _ string, guard broker.CryptoShadowGuard) (broker.PaperAccountSnapshot, error) {
			if _, err := guard.DecodeAccount([]byte(`{"account_blocked":true}`)); err != broker.ErrPaperAccountNotFlat {
				t.Fatal("accepted blocked account")
			}
			// Simulate death after decoding, before returning to the latch writer.
			barrier()
			os.Exit(42)
			return broker.PaperAccountSnapshot{}, broker.ErrPaperAccountNotFlat
		}
		f.command(t, "--paper-observe", 1, "blocked", 0)
	case "duplicate":
		barrier()
		f.command(t, "--paper-observe", 0, "already_recorded", 0)
	case "blocked":
		barrier()
		f.command(t, "--paper-observe", 1, "budget_unavailable", 0)
	case "halted":
		barrier()
		f.command(t, "--paper-observe", 1, "state_unavailable_or_halted", 0)
	default:
		t.Fatal("unknown synthetic child action")
	}
}

type shadowChild struct {
	release func()
	wait    func() bool
}

func (c shadowChild) finish() bool {
	c.release()
	return c.wait()
}

func startShadowChild(t *testing.T, marker restartFixture, action string) shadowChild {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	t.Cleanup(cancel)
	cmd := exec.CommandContext(ctx, "/proc/self/exe", "-test.run=^TestCryptoShadowChild$")
	cmd.Env = []string{restartChildEnv + "=" + action, knownOverrunChildDir + "=" + marker.dir, knownOverrunChildIdentity + "=" + marker.identity,
		"TMPDIR=" + os.TempDir(), "GOMAXPROCS=1", "GORACE=atexit_sleep_ms=0"}
	in, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	out, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if cmd.ProcessState == nil {
			cancel()
			_ = cmd.Wait()
		}
	})
	reader := bufio.NewReader(out)
	if line, err := reader.ReadString('\n'); err != nil || line != "ready\n" {
		t.Fatalf("child %s before barrier: %s %v", action, line, err)
	}
	release := func() {
		if err := in.Close(); err != nil {
			t.Fatal(err)
		}
	}
	wait := func() bool {
		tail, readErr := io.ReadAll(reader)
		exitErr := cmd.Wait()
		if readErr == nil && ctx.Err() == nil && cmd.ProcessState.ExitCode() == 42 && (action == "crash" || action == "race" || action == "contradiction") {
			return true
		}
		if readErr != nil || exitErr != nil || strings.TrimSpace(string(tail)) != "PASS" {
			t.Fatalf("child %s: %v %v %s %s", action, readErr, exitErr, tail, stderr.String())
		}
		return false
	}
	return shadowChild{release: release, wait: wait}
}

func TestCryptoShadowProcessRecovery(t *testing.T) {
	marker := newRestartFixture(t)
	f := newShadowFixture(t, marker.dir)
	f.command(t, "--prepare", 0, "prepared", 0)
	if !startShadowChild(t, marker, "crash").finish() {
		t.Fatal("expected interrupted collection")
	}
	f.count(t, 0)
	a, b := startShadowChild(t, marker, "race"), startShadowChild(t, marker, "race")
	a.release()
	b.release()
	if a.wait() == b.wait() {
		t.Fatal("expected a single winner")
	}
	startShadowChild(t, marker, "duplicate").finish()
	f.count(t, 1)

	marker = newRestartFixture(t)
	f = newShadowFixture(t, marker.dir)
	f.command(t, "--prepare", 0, "prepared", 0)
	child := startShadowChild(t, marker, "stop")
	f.command(t, "--kill-switch", 0, "halt_latched", 0)
	child.finish()
	startShadowChild(t, marker, "halted").finish()
	f.count(t, 0)
}

func TestCryptoShadowInterruptedContradiction(t *testing.T) {
	marker := newRestartFixture(t)
	f := newShadowFixture(t, marker.dir)
	f.command(t, "--prepare", 0, "prepared", 0)
	child := startShadowChild(t, marker, "contradiction")
	f.command(t, "--paper-observe", 1, "state_unavailable_or_halted", 0)
	if !child.finish() {
		t.Fatal("expected interrupted contradiction")
	}
	startShadowChild(t, marker, "halted").finish()
	f.command(t, "--kill-switch", 0, "halt_latched", 0)
	f.count(t, 0)
}

func TestCryptoShadowLostLiability(t *testing.T) {
	f := newShadowFixture(t, t.TempDir())
	f.command(t, "--prepare", 0, "prepared", 0)
	s := f.ledger(t)
	f.command(t, "--paper-observe", 0, "observed", 3)
	restore := contaminateObserver(t, s)
	seedSettledAIBudgetAmount(t, s, "synthetic", 55, restartAt)
	restore()
	f.command(t, "--paper-observe", 1, "budget_unavailable", 0)
	loseShadowSettlements(t, s)
	f.command(t, "--paper-observe", 1, "budget_unavailable", 0)
	f.clock(f.at.Add(cryptoStep))
	f.command(t, "--paper-observe", 1, "budget_unavailable", 0)
	f.count(t, 1)
}

func TestCryptoShadowWithinSlotReversal(t *testing.T) {
	f := newShadowFixture(t, t.TempDir())
	f.command(t, "--prepare", 0, "prepared", 0)
	path := filepath.Join(f.root, shadowControl)
	before, err := shadowFileID(path)
	if err != nil {
		t.Fatal(err)
	}
	samples := 0
	f.now = func() time.Time {
		if id, err := shadowFileID(path); err == nil && id != before {
			samples++
			if samples == 1 {
				return f.at.Add(10 * time.Second)
			}
			return f.at.Add(5 * time.Second)
		}
		return f.at
	}
	f.command(t, "--paper-observe", 1, "blocked", 3)
	if samples < 2 {
		t.Fatal("reversal never exercised")
	}
	f.count(t, 0)
}

func TestCryptoShadowTransientAccountGap(t *testing.T) {
	f := newShadowFixture(t, t.TempDir())
	f.command(t, "--prepare", 0, "prepared", 0)
	f.feed.fail = "account"
	f.command(t, "--paper-observe", 1, "observation_unavailable", 1)
	f.clock(f.at.Add(cryptoStep))
	f.feed.fail = ""
	f.command(t, "--paper-observe", 0, "observed", 3)
	f.count(t, 1)
}

func loseShadowSettlements(t *testing.T, s *BudgetStore) {
	t.Helper()
	if _, err := s.db.Exec(`DELETE FROM ai_usage_receipts; DELETE FROM ai_budget_dispatches;
		DELETE FROM ai_budget_reservations; UPDATE ai_monthly_budget SET spent_microusd=0`); err != nil {
		t.Fatal(err)
	}
}

func TestCryptoShadowSettlementLostDuringCollection(t *testing.T) {
	f := newShadowFixture(t, t.TempDir())
	f.command(t, "--prepare", 0, "prepared", 0)
	s := f.ledger(t)
	f.feed.afterBTC = func() {
		restore := contaminateObserver(t, s)
		seedSettledAIBudgetAmount(t, s, "first", 55, restartAt)
		restore()
		loseShadowSettlements(t, s)
	}
	f.command(t, "--paper-observe", 1, "budget_unavailable", 2)
	f.command(t, "--paper-observe", 1, "budget_unavailable", 0)
	f.count(t, 0)
}

func TestCryptoShadowGuardBeforeReportedStart(t *testing.T) {
	f := newShadowFixture(t, t.TempDir())
	f.command(t, "--prepare", 0, "prepared", 0)
	at := f.at
	f.bars = func(g broker.CryptoShadowGuard) cryptoBarReader {
		return func(ctx context.Context, pair string, n int) (broker.CryptoWindow, error) {
			if pair == "BTC/USD" {
				f.at = at.Add(time.Second)
				if err := g.Check(); err != nil {
					t.Fatal(err)
				}
				f.clock(at.Add(3 * time.Second))
				f.feed.btc.Started = at.Add(2 * time.Second)
			}
			return f.feed.ReadCryptoBars(ctx, pair, n)
		}
	}
	f.command(t, "--paper-observe", 1, "observation_unavailable", 2)
	f.count(t, 0)
}

func TestCryptoShadowTransportClockReversal(t *testing.T) {
	f := newShadowFixture(t, t.TempDir())
	f.command(t, "--prepare", 0, "prepared", 0)
	f.bars = func(g broker.CryptoShadowGuard) cryptoBarReader {
		return func(ctx context.Context, pair string, n int) (broker.CryptoWindow, error) {
			f.at = f.at.Add(2 * time.Second)
			_ = g.Now() // bar start
			f.at = f.at.Add(-time.Second)
			if err := g.Check(); err != nil {
				return broker.CryptoWindow{}, err
			}
			return f.feed.ReadCryptoBars(ctx, pair, n)
		}
	}
	f.command(t, "--paper-observe", 1, "observation_unavailable", 1)
	f.count(t, 0)
}

func TestCryptoShadowLostUnresolvedHold(t *testing.T) {
	marker := newRestartFixture(t)
	f := newShadowFixture(t, marker.dir)
	f.command(t, "--prepare", 0, "prepared", 0)
	f.command(t, "--paper-observe", 0, "observed", 3)
	s := f.ledger(t)
	restore := contaminateObserver(t, s)
	if err := s.reserveAIUsage(t.Context(), "missing", 7, restartAt); err != nil {
		t.Fatal(err)
	}
	restore()
	if err := s.markAIUsageUnknown(t.Context(), "missing"); err != nil {
		t.Fatal(err)
	}
	f.command(t, "--paper-observe", 1, "budget_unavailable", 0)
	if _, err := s.db.Exec(`DELETE FROM ai_budget_dispatches; DELETE FROM ai_budget_reservations;
		UPDATE ai_monthly_budget SET reserved_microusd=0`); err != nil {
		t.Fatal(err)
	}
	startShadowChild(t, marker, "blocked").finish()
	f.clock(f.at.Add(cryptoStep))
	f.command(t, "--paper-observe", 1, "budget_unavailable", 0)
	f.count(t, 1)
}

func TestCryptoShadowDuplicateExpiry(t *testing.T) {
	f := newShadowFixture(t, t.TempDir())
	f.command(t, "--prepare", 0, "prepared", 0)
	f.command(t, "--paper-observe", 0, "observed", 3)
	samples := 0
	f.now = func() time.Time {
		samples++
		if samples > 2 { // entry and initial check under the process lock
			return f.approvalRecord.Until
		}
		return f.at
	}
	f.command(t, "--paper-observe", 1, "approval_unavailable", 0)
	f.count(t, 1)
}

func TestCryptoShadowRestartBeforeAdmission(t *testing.T) {
	marker := newRestartFixture(t)
	f := newShadowFixture(t, marker.dir)
	f.clock(restartAt.Add(25 * time.Second))
	f.command(t, "--prepare", 0, "prepared", 0)
	path := filepath.Join(f.root, shadowControl)
	before, err := shadowFileID(path)
	if err != nil {
		t.Fatal(err)
	}
	f.now = func() time.Time {
		if id, err := shadowFileID(path); err == nil && id != before {
			return f.at.Add(10 * time.Second)
		}
		return f.at
	}
	f.command(t, "--paper-observe", 0, "observed", 3)
	startShadowChild(t, marker, "halted").finish()
	f.now = func() time.Time { return f.at.Add(10 * time.Second) }
	f.command(t, "--paper-observe", 0, "already_recorded", 0)
	f.count(t, 1)
}

func TestCryptoShadowIncompleteAccountColdRestart(t *testing.T) {
	const partial = `{"id":"11111111-2222-4333-8444-555555555555","status":"ACTIVE","currency":"EUR","equity":"100.65","cash":"100.65","trading_blocked":false,"account_blocked":false}`
	marker := newRestartFixture(t)
	f := newShadowFixture(t, marker.dir)
	f.command(t, "--prepare", 0, "prepared", 0)
	f.account = func(_ context.Context, _ string, guard broker.CryptoShadowGuard) (broker.PaperAccountSnapshot, error) {
		f.feed.reads = append(f.feed.reads, "account")
		return guard.DecodeAccount([]byte(partial))
	}
	f.command(t, "--paper-observe", 1, "state_unavailable_or_halted", 1)
	var pending int
	if err := f.ledger(t).db.QueryRow("SELECT account_pending FROM crypto_stage2").Scan(&pending); err != nil || pending != 1 {
		t.Fatalf("contradiction lost its pending check: %d, %v", pending, err)
	}
	control, err := shadow.NewStore(filepath.Join(f.root, "paper"), "").LoadCryptoReplayControl()
	if err != nil || !control.LockoutLatched || control.LockoutReason != "reconciliation_unhealthy" {
		t.Fatal("missing reconciliation lockout", err)
	}
	// The fresh process would read a healthy USD account if allowed.
	startShadowChild(t, marker, "halted").finish()
	f.count(t, 0)
}
