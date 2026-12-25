//go:build legacy_parked

package ai

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"gelt/pkg/broker"
	"gelt/pkg/shadow"
)

type shadowFixture struct {
	cryptoShadowCommand
	approvalRecord observerApproval
	feed           *fakeCrypto
	at             time.Time
}

func syntheticShadow(dir string, at time.Time) *shadowFixture {
	a := observerApproval{
		Version: "gelt-crypto-observer/v1", Authority: "FLEET-467/supervised-read-only", Revision: strings.Repeat("a", 40), Mode: "paper", PaperBase: cryptoBase,
		Account: "11111111-2222-4333-8444-555555555555", Equity: "100.65", From: restartAt.Add(-time.Hour),
		Until: restartAt.Add(23 * time.Hour), Month: "2026-12", Evidence: strings.Repeat("b", 64),
		FeedApproved: true, Exclusive: true, Supervised: true, Clear: true,
		Binary: strings.Repeat("d", 64), Service: observerServiceSHA, Timer: observerTimerSHA,
		Prior: 1_000_000, External: "unknown",
	}
	f := &shadowFixture{approvalRecord: a, feed: &fakeCrypto{account: broker.PaperAccountSnapshot{
		ID: a.Account, Equity: a.Equity, Status: "ACTIVE", Currency: "USD",
	}}}
	f.cryptoShadowCommand = cryptoShadowCommand{
		root: filepath.Join(dir, "shadow"), approvalPath: filepath.Join(dir, "approval.json"), revision: a.Revision,
		checkWatch:   func(observerApproval) bool { return true },
		request:      func() (bool, bool) { return false, false },
		checkRelease: func(digest string) bool { return digest == a.Binary }, now: func() time.Time { return f.at },
		account: func(ctx context.Context, base string, guard broker.CryptoShadowGuard) (broker.PaperAccountSnapshot, error) {
			if base != cryptoBase {
				return broker.PaperAccountSnapshot{}, errors.New("unexpected origin")
			}
			return f.feed.ReadAccount(ctx)
		}, bars: func(broker.CryptoShadowGuard) cryptoBarReader { return f.feed.ReadCryptoBars },
	}
	f.clock(at)
	return f
}

func (f *shadowFixture) clock(at time.Time) {
	f.at = at
	slot := at.Truncate(cryptoStep)
	f.feed.btc = cryptoBarAt("BTC/USD", slot, "62000.1234")
	f.feed.eth = cryptoBarAt("ETH/USD", slot, "2800.0004")
	for _, w := range []*broker.CryptoWindow{&f.feed.btc, &f.feed.eth} {
		w.Started, w.Receipts[0], w.AsOf = at, at, at
	}
}

func newShadowFixture(t *testing.T, dir string) *shadowFixture {
	t.Helper()
	f := syntheticShadow(dir, restartAt.Add(30*time.Second))
	if err := os.Mkdir(f.root, 0700); err != nil {
		t.Fatal(err)
	}
	f.save(t)
	return f
}

func (f *shadowFixture) save(t *testing.T) {
	t.Helper()
	data, err := json.Marshal(f.approvalRecord)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(f.approvalPath, data, 0600); err != nil {
		t.Fatal(err)
	}
}

func (f *shadowFixture) command(t *testing.T, arg string, code int, what string, reads int) {
	t.Helper()
	var output bytes.Buffer
	f.feed.reads = nil
	rc := f.execute([]string{arg}, &output)
	log := output.String()
	if rc != code || !json.Valid(output.Bytes()) || !strings.Contains(log, `"`+what+`"`) || len(f.feed.reads) != reads ||
		strings.Contains(log, f.approvalRecord.Account) || strings.Contains(log, "private fixture") || strings.Contains(log, f.root) ||
		strings.Contains(log, "62000.1234") || (code != 0 && strings.Contains(log, "slot_end_utc")) {
		t.Fatalf("%s exited %d on %v, output %s", arg, rc, f.feed.reads, log)
	}
}

func (f *shadowFixture) ledger(t *testing.T) *BudgetStore {
	t.Helper()
	s, err := f.openLedger(t.Context(), f.approvalRecord)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := s.Close(); err != nil {
			t.Error(err)
		}
	})
	return s
}

func (f *shadowFixture) count(t *testing.T, want int) {
	t.Helper()
	var n, cursor int
	var maxSlot, last int64
	if err := f.ledger(t).db.QueryRow(`SELECT observations,last_slot,(SELECT count(*) FROM crypto_observations),
		(SELECT coalesce(max(slot_end),0) FROM crypto_observations) FROM crypto_stage2`).Scan(&cursor, &last, &n, &maxSlot); err != nil || n != want || cursor != n || maxSlot != last {
		t.Fatalf("cursor %d, rows %d, last %d, max %d, err %v", cursor, n, last, maxSlot, err)
	}
}

func TestCryptoShadowCommand(t *testing.T) {
	for _, args := range [][]string{nil, {"--live"}, {"--paper-observe", "--prepare"}, {"--clear-kill-switch"}, {"--paper-observe", "--base=https://example.invalid"}} {
		var b bytes.Buffer
		if CryptoShadowMain(args, &b) != 2 || strings.Contains(b.String(), "example.invalid") {
			t.Fatal("unexpected CLI admission")
		}
	}
	f := newShadowFixture(t, t.TempDir())
	f.command(t, "--paper-observe", 1, "blocked", 0)
	f.command(t, "--prepare", 0, "prepared", 0)
	f.command(t, "--prepare", 1, "blocked", 0)
	f.command(t, "--paper-observe", 0, "observed", 3)
	if fmt.Sprint(f.feed.reads) != "[account BTC/USD ETH/USD]" {
		t.Fatal(f.feed.reads)
	}
	f.command(t, "--paper-observe", 0, "already_recorded", 0)
	var raw string
	var receipt shadowReceipt
	if err := f.ledger(t).db.QueryRow("SELECT receipt FROM crypto_observations WHERE slot_end=?", restartAt.Unix()).Scan(&raw); err != nil ||
		json.Unmarshal([]byte(raw), &receipt) != nil || receipt.BTC != "62000.1234" || receipt.ETH != "2800.0004" ||
		!receipt.Admitted.Equal(f.at) || !receipt.SlotEnd.Equal(restartAt) || receipt.Revision != f.revision {
		t.Fatal("incomplete receipt", err)
	}
	f.clock(f.at.Add(cryptoStep))
	f.command(t, "--paper-observe", 0, "observed", 3)
	f.clock(f.at.Add(22 * time.Hour))
	f.command(t, "--paper-observe", 0, "observed", 3)
	f.count(t, 3)
	f.clock(f.approvalRecord.Until)
	f.command(t, "--paper-observe", 1, "approval_unavailable", 0)
	f.command(t, "--prepare", 1, "blocked", 0)
	f.count(t, 3)
}

func TestCryptoShadowApproval(t *testing.T) {
	for _, tc := range []struct {
		name   string
		mutate func(*observerApproval)
	}{
		{"approval", func(a *observerApproval) { a.Authority = "" }},
		{"mode", func(a *observerApproval) { a.Mode = "live" }},
		{"origin", func(a *observerApproval) { a.PaperBase = "https://api.alpaca.markets" }},
		{"ambiguity", func(a *observerApproval) { a.PaperBase += "/v2?" }},
		{"source", func(a *observerApproval) { a.Revision = strings.Repeat("c", 40) }},
		{"scope", func(a *observerApproval) { a.Account = "unknown" }},
		{"equity", func(a *observerApproval) { a.Equity = "0.00" }},
		{"future", func(a *observerApproval) { a.From = restartAt.Add(time.Minute) }},
		{"expired", func(a *observerApproval) { a.Until = restartAt }},
		{"month", func(a *observerApproval) { a.Month = "2027-01" }},
		{"cross month", func(a *observerApproval) { a.Until = a.Until.Add(time.Second) }},
		{"unknown evidence", func(a *observerApproval) { a.Evidence = "" }},
		{"fee", func(a *observerApproval) { a.FeedApproved = false }},
		{"other writers", func(a *observerApproval) { a.Exclusive = false }},
		{"version", func(a *observerApproval) { a.Version = "gelt-crypto-observer/v2" }},
		{"supervisor", func(a *observerApproval) { a.Supervised = false }},
		{"wrong build", func(a *observerApproval) { a.Binary = strings.Repeat("e", 64) }},
		{"missing build", func(a *observerApproval) { a.Binary = "" }},
		{"service", func(a *observerApproval) { a.Service = strings.Repeat("e", 64) }},
		{"timer", func(a *observerApproval) { a.Timer = strings.Repeat("d", 64) }},
		{"long", func(a *observerApproval) { a.Until = a.Until.Add(time.Nanosecond) }},
		{"short", func(a *observerApproval) { a.Until = a.Until.Add(-time.Nanosecond) }},
		{"missing settlement", func(a *observerApproval) { a.Prior = 3134 }},
		{"external", func(a *observerApproval) { a.External = "zero" }},
		{"paid", func(a *observerApproval) { a.Incremental = 1 }},
		{"negative increment", func(a *observerApproval) { a.Incremental = -1 }},
		{"overrun", func(a *observerApproval) { a.Clear = false }},
		{"local cutoff", func(a *observerApproval) { a.Prior = 90_000_000 }},
		{"negative", func(a *observerApproval) { a.Prior = -1 }},
		{"overflow", func(a *observerApproval) { a.Prior = math.MaxInt64 }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newShadowFixture(t, t.TempDir())
			tc.mutate(&f.approvalRecord)
			f.save(t)
			f.command(t, "--prepare", 1, "approval_unavailable", 0)
			if _, err := os.Lstat(filepath.Join(f.root, shadowDB)); !os.IsNotExist(err) {
				t.Fatal("unexpected database")
			}
		})
	}
	f := newShadowFixture(t, t.TempDir())
	root, err := os.OpenRoot(filepath.Dir(f.approvalPath))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = root.Close() })
	b, err := root.ReadFile("approval.json")
	if err != nil {
		t.Fatal(err)
	}
	for _, invalid := range []string{
		strings.TrimSuffix(string(b), "}") + `,"aggregate_limit_microusd":100000000}`,
		strings.TrimSuffix(string(b), "}") + `,"liabilities_complete":true,"enforcement_lag_covered":true,"outside_microusd":0}`,
		strings.Replace(string(b), `"external_exposure"`, `"External_exposure"`, 1),
		strings.Replace(string(b), `"mode":"paper"`, `"mode":"live","mode":"paper"`, 1),
		strings.Replace(string(b), `"incremental_spend_microusd":0,`, "", 1),
		strings.Replace(string(b), `"incremental_spend_microusd":0`, `"incremental_spend_microusd":null`, 1),
	} {
		if invalid == string(b) {
			t.Fatal("invalid case did not mutate input")
		}
		if err := root.WriteFile("approval.json", []byte(invalid), 0600); err != nil {
			t.Fatal(err)
		}
		f.command(t, "--prepare", 1, "approval_unavailable", 0)
	}
}

func TestCryptoShadowObservationDenials(t *testing.T) {
	for _, tc := range []struct {
		name   string
		mutate func(*shadowFixture)
		reads  int
	}{
		{"account mismatch", func(f *shadowFixture) { f.feed.account.ID = "mismatch" }, 1},
		{"equity change", func(f *shadowFixture) { f.feed.account.Equity = "100.64" }, 1},
		{"account unavailable", func(f *shadowFixture) { f.feed.fail = "account" }, 1},
		{"missing ETH", func(f *shadowFixture) { f.feed.fail = "ETH/USD" }, 3},
		{"stale BTC", func(f *shadowFixture) { f.feed.btc.Bars[0].Start = restartAt.Add(-2 * cryptoStep) }, 2},
		{"mismatch", func(f *shadowFixture) { f.feed.eth.Bars[0].Start = restartAt }, 3},
		{"late start", func(f *shadowFixture) { f.clock(restartAt.Add(shadowMaxAge + time.Nanosecond)) }, 0},
		{"crossing slot", func(f *shadowFixture) { f.feed.afterBTC = func() { f.at = f.at.Add(cryptoStep) } }, 2},
		{"clock reversal", func(f *shadowFixture) { f.feed.afterBTC = func() { f.at = f.at.Add(-time.Second) } }, 2},
		{"stop in flight", func(f *shadowFixture) {
			f.feed.afterBTC = func() {
				var out bytes.Buffer
				if f.execute([]string{"--kill-switch"}, &out) != 0 {
					t.Error("latch failed")
				}
			}
		}, 2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newShadowFixture(t, t.TempDir())
			f.command(t, "--prepare", 0, "prepared", 0)
			tc.mutate(f)
			f.command(t, "--paper-observe", 1, "blocked", tc.reads)
			f.count(t, 0)
		})
	}
}

func TestCryptoShadowPersistentStop(t *testing.T) {
	f := newShadowFixture(t, t.TempDir())
	f.command(t, "--prepare", 0, "prepared", 0)
	if err := os.Remove(f.approvalPath); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(f.root, shadowDB)); err != nil {
		t.Fatal(err)
	}
	f.command(t, "--kill-switch", 0, "halt_latched", 0)
	f.save(t)
	f.command(t, "--paper-observe", 1, "state_unavailable_or_halted", 0)
	f.command(t, "--prepare", 1, "blocked", 0)
	control, err := shadow.NewStore(filepath.Join(f.root, "paper"), "").LoadCryptoReplayControl()
	if err != nil || !control.LockoutLatched || control.OperatorKillSwitchLatched == nil || !*control.OperatorKillSwitchLatched {
		t.Fatal("halt lost", err)
	}
	if _, err := os.Stat(filepath.Join(f.root, shadowDB)); !os.IsNotExist(err) {
		t.Fatal("missing ledger recreated")
	}
}

func TestCryptoShadowPersistentNonFlat(t *testing.T) {
	f := newShadowFixture(t, t.TempDir())
	f.command(t, "--prepare", 0, "prepared", 0)
	account := f.account
	f.account = func(ctx context.Context, base string, guard broker.CryptoShadowGuard) (broker.PaperAccountSnapshot, error) {
		_, _ = account(ctx, base, guard)
		return broker.PaperAccountSnapshot{}, broker.ErrPaperAccountNotFlat
	}
	f.command(t, "--paper-observe", 1, "state_unavailable_or_halted", 1)
	f.account = account
	f.clock(f.at.Add(cryptoStep))
	f.command(t, "--paper-observe", 1, "state_unavailable_or_halted", 0)
	f.command(t, "--kill-switch", 0, "halt_latched", 0)
	f.count(t, 0)
}

func TestCryptoShadowExpiryBeforeETH(t *testing.T) {
	f := newShadowFixture(t, t.TempDir())
	f.approvalRecord.Until = f.at.Add(time.Second)
	f.approvalRecord.From = f.approvalRecord.Until.Add(-24 * time.Hour)
	f.save(t)
	f.command(t, "--prepare", 0, "prepared", 0)
	f.feed.afterBTC = func() { f.at = f.approvalRecord.Until }
	f.command(t, "--paper-observe", 1, "blocked", 2)
	f.count(t, 0)
}

func TestCryptoShadowLostReceipt(t *testing.T) {
	f := newShadowFixture(t, t.TempDir())
	f.command(t, "--prepare", 0, "prepared", 0)
	f.command(t, "--paper-observe", 0, "observed", 3)
	if _, err := f.ledger(t).db.Exec("UPDATE crypto_observations SET receipt='{}'"); err != nil {
		t.Fatal(err)
	}
	f.command(t, "--paper-observe", 1, "state_unavailable_or_halted", 0)
	f.clock(f.at.Add(cryptoStep))
	f.command(t, "--paper-observe", 1, "state_unavailable_or_halted", 0)
	f.count(t, 1)
}

func TestCryptoShadowCredentialACL(t *testing.T) {
	// Linux v2 ACL: owner and uid 1000 read, group and other none.
	acl := []byte{
		2, 0, 0, 0,
		1, 0, 4, 0, 255, 255, 255, 255,
		2, 0, 4, 0, 232, 3, 0, 0,
		4, 0, 0, 0, 255, 255, 255, 255,
		16, 0, 4, 0, 255, 255, 255, 255,
		32, 0, 0, 0, 255, 255, 255, 255,
	}
	if !shadowCredentialACL(acl, 1000) || shadowCredentialACL(acl, 999) || shadowCredentialACL(acl[:36], 1000) || shadowCredentialACL(append(acl, 0), 1000) {
		t.Fatal("credential access control failed")
	}
	for i := range acl {
		acl[i] ^= 4
		if shadowCredentialACL(acl, 1000) {
			t.Fatalf("altered ACL byte %d accepted", i)
		}
		acl[i] ^= 4
	}
}

func TestCryptoShadowContradictionColdRestart(t *testing.T) {
	for _, scenario := range []string{"identity", "currency"} {
		t.Run(scenario, func(t *testing.T) {
			marker := newRestartFixture(t)
			f := newShadowFixture(t, marker.dir)
			f.command(t, "--prepare", 0, "prepared", 0)
			if scenario == "identity" {
				f.feed.account.ID = "22222222-2222-4333-8444-555555555555"
			} else {
				f.feed.account.Currency = "EUR"
			}
			f.command(t, "--paper-observe", 1, "state_unavailable_or_halted", 1)
			startShadowChild(t, marker, "halted").finish()
			f.count(t, 0)
		})
	}
}

func TestCryptoShadowApprovalDeadline(t *testing.T) {
	f := newShadowFixture(t, t.TempDir())
	f.approvalRecord.Until = f.at.Add(5 * time.Second)
	f.approvalRecord.From = f.approvalRecord.Until.Add(-24 * time.Hour)
	f.save(t)
	f.command(t, "--prepare", 0, "prepared", 0)
	account := f.account
	f.account = func(ctx context.Context, base string, guard broker.CryptoShadowGuard) (broker.PaperAccountSnapshot, error) {
		if deadline, ok := ctx.Deadline(); !ok || time.Until(deadline) > 5*time.Second {
			t.Fatal("account read can outlive approval")
		}
		snapshot, err := account(ctx, base, guard)
		f.at = f.approvalRecord.Until
		if guard.Check() == nil {
			t.Fatal("stale read guard")
		}
		return snapshot, err
	}
	f.command(t, "--paper-observe", 1, "approval_unavailable", 1)
	f.count(t, 0)
}

func TestCryptoShadowPrepareApprovalChange(t *testing.T) {
	for _, scenario := range []string{"expired", "changed", "revoked"} {
		t.Run(scenario, func(t *testing.T) {
			f := newShadowFixture(t, t.TempDir())
			normalClock, initial := f.now, f.approvalRecord
			db := filepath.Join(f.root, shadowDB)
			f.now = func() time.Time {
				if _, err := os.Stat(db); err == nil {
					switch scenario {
					case "expired":
						return initial.Until
					case "changed":
						f.approvalRecord.Prior++
						f.save(t)
					case "revoked":
						if err := os.Remove(f.approvalPath); err != nil && !os.IsNotExist(err) {
							t.Fatal(err)
						}
					}
				}
				return f.at
			}
			f.command(t, "--prepare", 1, "approval_unavailable", 0)
			if _, err := os.Stat(db); err != nil {
				t.Fatal("partial state was lost")
			}
			if _, err := os.Stat(filepath.Join(f.root, shadowControl)); !os.IsNotExist(err) {
				t.Fatal("ready despite lost approval")
			}
			f.now, f.approvalRecord = normalClock, initial
			f.save(t)
			f.command(t, "--prepare", 1, "blocked", 0)
			f.command(t, "--paper-observe", 1, "blocked", 0)
		})
	}
}
