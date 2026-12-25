//go:build legacy_parked

package ai

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"gelt/pkg/broker"
	"gelt/pkg/shadow"
)

func TestCryptoShadowCampaignUnitPins(t *testing.T) {
	units, err := os.OpenRoot("../../deploy")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = units.Close() }()
	for suffix, want := range map[string]string{".service": observerServiceSHA, ".timer": observerTimerSHA, "-watch.service": observerWatchSHA} {
		b, err := units.ReadFile("gelt-crypto-shadow" + suffix)
		if err != nil || fmt.Sprintf("%x", sha256.Sum256(b)) != want || bytes.Contains(b, []byte("[Install]")) {
			t.Fatalf("unreviewed unit %s: %v", suffix, err)
		}
		unit := string(b)
		if suffix == "-watch.service" {
			if strings.Contains(unit, "LoadCredential") || !strings.Contains(unit, "PrivateNetwork=yes\n") ||
				!strings.Contains(unit, "WatchdogSec=12s\n") || !strings.Contains(unit, "Restart=no\n") {
				t.Fatal("lifetime can outlive heartbeat or inherited credentials")
			}
		} else if !strings.Contains(unit, "BindsTo=gelt-crypto-shadow-watch.service\nAfter=gelt-crypto-shadow-watch.service\n") {
			t.Fatalf("missing ordered binding %s", suffix)
		}
	}
}

func TestCryptoShadowCampaignSingleClaim(t *testing.T) {
	f := newShadowFixture(t, t.TempDir())
	f.command(t, "--prepare", 0, "prepared", 0)
	a := f.approvalRecord
	f.checkWatch = func(a observerApproval) bool { return campaignActive(f.root, a) }
	f.command(t, "--paper-observe", 1, "blocked", 0)
	var wg sync.WaitGroup
	leases := make(chan *os.File, 8)
	for range cap(leases) {
		wg.Go(func() {
			lease, _, err := f.claimCampaign(f.now())
			if err == nil {
				leases <- lease
			}
		})
	}
	wg.Wait()
	close(leases)
	if len(leases) != 1 {
		t.Fatalf("%d campaign winners", len(leases))
	}
	lease := <-leases
	f.command(t, "--paper-observe", 0, "observed", 3)
	changed := a
	changed.Evidence = strings.Repeat("e", 64)
	if campaignActive(f.root, changed) {
		t.Fatal("borrowed lease for a different approval")
	}
	if err := lease.Close(); err != nil {
		t.Fatal(err)
	}
	// No terminal receipt or latch exists after abrupt loss. The consumed
	// permit and the absence of its live lock independently fence restart.
	f.command(t, "--paper-observe", 1, "blocked", 0)
	if _, _, err := f.claimCampaign(f.now()); err == nil {
		t.Fatal("cold rearm")
	}
	f.command(t, "--prepare", 1, "blocked", 0)
	f.count(t, 1)
}

func TestCryptoShadowCampaignVetoDuringRead(t *testing.T) {
	f := newShadowFixture(t, t.TempDir())
	f.command(t, "--prepare", 0, "prepared", 0)
	lease, _, err := f.claimCampaign(f.now())
	if err != nil {
		t.Fatal(err)
	}
	f.checkWatch = func(a observerApproval) bool { return campaignActive(f.root, a) }
	f.feed.afterBTC = func() {
		if err := lease.Close(); err != nil {
			t.Fatal(err)
		}
	}
	f.command(t, "--paper-observe", 1, "blocked", 2)
	f.count(t, 0)
}

func TestCryptoShadowCampaignHaltNoReplay(t *testing.T) {
	f := newShadowFixture(t, t.TempDir())
	f.command(t, "--prepare", 0, "prepared", 0)
	root, err := os.OpenRoot(filepath.Clean(f.root))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = root.Close() }()
	original, err := root.ReadFile(shadowControl)
	if err != nil {
		t.Fatal(err)
	}
	if err = root.WriteFile(shadowControl, []byte("bad"), 0600); err != nil {
		t.Fatal(err)
	}
	f.command(t, "--kill-switch", 1, "blocked", 0)
	if err = root.WriteFile(shadowControl, original, 0600); err != nil {
		t.Fatal(err)
	}
	f.command(t, "--kill-switch", 1, "blocked", 0)
	if got, err := root.ReadFile(shadowControl); err != nil || !bytes.Equal(got, original) {
		t.Fatal("failed latch replayed")
	}
	if _, _, err = f.claimCampaign(f.now()); err == nil {
		t.Fatal("unconfirmed halt allowed activation")
	}
}

func TestCryptoShadowCampaignMonitor(t *testing.T) {
	for _, action := range []string{"owner", "expiry", "veto", "watchdog", "revoked", "missing", "late-veto"} {
		t.Run(action, func(t *testing.T) {
			t.Parallel()
			f := newShadowFixture(t, t.TempDir())
			f.command(t, "--prepare", 0, "prepared", 0)
			r := cryptoRunner{paper: shadow.NewStore(filepath.Join(f.root, "paper"), ""), now: f.now}
			ready := false
			request := func() (bool, bool) {
				_, err := os.Stat(filepath.Join(f.root, campaignHalt))
				return ready && action != "expiry", ready && (action == "veto" || action == "late-veto" && err == nil)
			}
			notify := func(first bool) error {
				if !first || ready || !campaignActive(f.root, f.approvalRecord) {
					return errors.New("unexpected heartbeat")
				}
				ready = true
				switch action {
				case "expiry":
					f.at = f.approvalRecord.Until
				case "watchdog":
					return errors.New("lost notify socket")
				case "missing":
					return os.Remove(filepath.Join(f.root, shadowControl))
				case "revoked":
					return os.Remove(f.approvalPath)
				}
				return nil
			}
			err := f.watchCampaign(t.Context(), r, request, notify)
			want := action == "owner" || action == "expiry"
			if !ready || (err == nil) != want || campaignActive(f.root, f.approvalRecord) {
				t.Fatal("campaign terminal status", err)
			}
			if action == "missing" {
				if _, err := os.Lstat(filepath.Join(f.root, shadowControl)); !os.IsNotExist(err) {
					t.Fatal("recreated missing control")
				}
				return
			}
			ctrl, err := r.paper.LoadCryptoReplayControl()
			if err != nil || ctrl.OperatorKillSwitchLatched == nil || *ctrl.OperatorKillSwitchLatched != want || ctrl.LockoutLatched != want {
				t.Fatal("incorrect halt evidence", err)
			}
			if _, _, err := f.claimCampaign(f.now()); err == nil {
				t.Fatal("rearmed after " + action)
			}
			if want {
				f.command(t, "--kill-switch", 1, "blocked", 0)
			}
			f.count(t, 0)
		})
	}
}

func TestCryptoShadowCampaignRefusedStartIsTerminal(t *testing.T) {
	f := newShadowFixture(t, t.TempDir())
	f.command(t, "--prepare", 0, "prepared", 0)
	if err := os.Remove(f.approvalPath); err != nil {
		t.Fatal(err)
	}
	f.command(t, "--campaign-watch", 1, "blocked", 0)
	f.save(t)
	if lease, _, err := f.claimCampaign(f.now()); err == nil {
		_ = lease.Close()
		t.Fatal("campaign rearmed after rejected start")
	}
}

func TestCryptoShadowCampaignBadLockConsumesStart(t *testing.T) {
	f := newShadowFixture(t, t.TempDir())
	f.command(t, "--prepare", 0, "prepared", 0)
	lock := filepath.Join(f.root, shadowLock)
	if err := os.Chmod(lock, 0400); err != nil {
		t.Fatal(err)
	}
	f.command(t, "--campaign-watch", 1, "blocked", 0)
	if err := os.Chmod(lock, 0600); err != nil {
		t.Fatal(err)
	}
	if lease, _, err := f.claimCampaign(f.now()); err == nil {
		_ = lease.Close()
		t.Fatal("restoring an ancillary lock rearmed a rejected campaign")
	}
}

func TestCryptoShadowCampaignControlCustody(t *testing.T) {
	for _, change := range []string{"legacy", "equity", "session", "future", "prior", "breaker", "reconciliation"} {
		t.Run(change, func(t *testing.T) {
			t.Parallel()
			f := newShadowFixture(t, t.TempDir())
			f.command(t, "--prepare", 0, "prepared", 0)
			root, err := os.OpenRoot(filepath.Clean(f.root))
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = root.Close() }()
			r := cryptoRunner{paper: shadow.NewStore(filepath.Join(f.root, "paper"), ""), now: f.now}
			ready := false
			var original []byte
			notify := func(first bool) error {
				if !first || ready {
					return errors.New("duplicate readiness")
				}
				state, err := r.paper.LoadCryptoReplayControl()
				if err != nil {
					return err
				}
				switch change {
				case "legacy":
					state.OperatorKillSwitchLatched = nil
				case "equity":
					state.HighWaterEquityUSD++
				case "session":
					state.SessionDate = state.UpdatedAt.Add(-24 * time.Hour).Format(time.DateOnly)
				case "future":
					state.UpdatedAt = f.at.Add(time.Second)
				case "prior":
					state.UpdatedAt = f.approvalRecord.From.Add(-time.Second)
					state.SessionDate = state.UpdatedAt.Format(time.DateOnly)
				case "breaker":
					state.BreakerTripped, state.LockoutLatched, state.LockoutReason = true, true, "breaker_tripped"
				case "reconciliation":
					state.LockoutLatched, state.LockoutReason = true, "reconciliation_unhealthy"
				}
				original, err = json.MarshalIndent(state, "", "  ")
				if err != nil {
					return err
				}
				if err := root.WriteFile(shadowControl, original, 0600); err != nil {
					return err
				}
				if _, err := r.paper.LoadCryptoReplayControl(); err != nil {
					return err
				}
				ready = true
				return nil
			}
			err = f.watchCampaign(t.Context(), r, func() (bool, bool) { return ready, false }, notify)
			want := change == "breaker" || change == "reconciliation"
			if !ready || (err == nil) != want {
				t.Fatalf("monitored halt result %v", err)
			}
			if want {
				state, err := r.paper.LoadCryptoReplayControl()
				if err != nil || !state.LockoutLatched || state.OperatorKillSwitchLatched == nil || !*state.OperatorKillSwitchLatched ||
					(change == "breaker" && (!state.BreakerTripped || state.LockoutReason != "breaker_tripped")) {
					t.Fatal("existing lockout was lost")
				}
			} else if after, err := root.ReadFile(shadowControl); err != nil || !bytes.Equal(after, original) {
				t.Fatal("untrusted control repaired")
			}
			f.command(t, "--kill-switch", 1, "blocked", 0)
			if _, _, err := f.claimCampaign(f.now()); err == nil {
				t.Fatal("reusable start")
			}
		})
	}
}

func TestCryptoShadowCampaignMissingJournal(t *testing.T) {
	for _, action := range []string{"admit", "account", "contradiction", "BTC", "replace", "control-lock", "publish"} {
		t.Run(action, func(t *testing.T) {
			t.Parallel()
			f := newShadowFixture(t, t.TempDir())
			f.command(t, "--prepare", 0, "prepared", 0)
			lease, _, err := f.claimCampaign(f.now())
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = lease.Close() }()
			f.checkWatch = func(a observerApproval) bool { return campaignActive(f.root, a) }
			root, err := os.OpenRoot(filepath.Clean(f.root))
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = root.Close() }()
			name := shadowLock
			if action == "control-lock" {
				name = shadowControl + ".lock"
			}
			originalLock, err := root.Stat(name)
			if err != nil {
				t.Fatal(err)
			}
			remove := func() {
				if err := root.Rename(name, "original.lock"); err != nil {
					t.Fatal(err)
				}
				if action == "replace" {
					if err := root.WriteFile(name, nil, 0600); err != nil {
						t.Fatal(err)
					}
				}
			}
			reads := 2
			switch action {
			case "admit":
				reads = 0
				remove()
			case "account", "contradiction":
				reads = 1
				original := f.account
				f.account = func(ctx context.Context, base string, guard broker.CryptoShadowGuard) (broker.PaperAccountSnapshot, error) {
					account, err := original(ctx, base, guard)
					remove()
					if action == "contradiction" {
						return broker.PaperAccountSnapshot{}, broker.ErrPaperAccountNotFlat
					}
					return account, err
				}
			case "publish":
				reads = 3
				f.bars = func(broker.CryptoShadowGuard) cryptoBarReader {
					return func(ctx context.Context, pair string, n int) (broker.CryptoWindow, error) {
						v, err := f.feed.ReadCryptoBars(ctx, pair, n)
						if pair == "ETH/USD" {
							remove()
						}
						return v, err
					}
				}
			default:
				f.feed.afterBTC = remove
			}
			f.command(t, "--paper-observe", 1, "blocked", reads)
			if _, err := root.Stat(name); action != "replace" && !os.IsNotExist(err) {
				t.Fatal("observer silently recreated a prepared lock")
			}
			if kept, err := root.Stat("original.lock"); err != nil || !os.SameFile(kept, originalLock) {
				t.Fatal("lost original lock evidence")
			}
			f.count(t, 0)
		})
	}
}

func TestCryptoShadowCampaignNoManualLatchAfterVeto(t *testing.T) {
	f := newShadowFixture(t, t.TempDir())
	f.command(t, "--prepare", 0, "prepared", 0)
	r := cryptoRunner{paper: shadow.NewStore(filepath.Join(f.root, "paper"), ""), now: f.now}
	ready := false
	err := f.watchCampaign(t.Context(), r, func() (bool, bool) { return ready, ready }, func(bool) error { ready = true; return nil })
	if !ready || err == nil {
		t.Fatal("missing stop-only veto")
	}
	f.command(t, "--kill-switch", 1, "blocked", 0)
	if _, err := os.Lstat(filepath.Join(f.root, campaignHalt)); !os.IsNotExist(err) {
		t.Fatal("late manual attempt after stop-only")
	}
	if _, err := r.readyControl(); err != nil {
		t.Fatal("vetoed control changed")
	}
}

func TestCryptoShadowCampaignManualNeedsPositivePermit(t *testing.T) {
	for _, action := range []string{"empty", "lost-used", "lost-ready", "corrupt-ready", "control", "lock", "sidecar", "replaced", "legacy", "wrong-equity", "prior", "after-window", "veto", "veto-under-lock"} {
		t.Run(action, func(t *testing.T) {
			t.Parallel()
			f := newShadowFixture(t, t.TempDir())
			if action != "empty" {
				f.command(t, "--prepare", 0, "prepared", 0)
			}
			root, err := os.OpenRoot(filepath.Clean(f.root))
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = root.Close() }()
			drop := func(name string) {
				if err := root.Remove(name); err != nil {
					t.Fatal(err)
				}
			}
			switch action {
			case "veto", "veto-under-lock":
				checks := 0
				f.request = func() (bool, bool) {
					checks++
					return true, action == "veto" || checks >= 3
				}
			case "lost-used":
				lease, _, err := f.claimCampaign(f.now())
				if err != nil {
					t.Fatal(err)
				}
				if err := lease.Close(); err != nil {
					t.Fatal(err)
				}
				drop(campaignUsed)
			case "lost-ready":
				drop(campaignReady)
			case "corrupt-ready":
				b, err := root.ReadFile(campaignReady)
				if err != nil {
					t.Fatal(err)
				}
				b[0] ^= 1
				if err := root.WriteFile(campaignReady, b, 0600); err != nil {
					t.Fatal(err)
				}
			case "control":
				drop(shadowControl)
			case "lock":
				drop(shadowLock)
			case "sidecar":
				drop(shadowControl + ".lock")
			case "replaced":
				if err := root.Rename(shadowLock, "original.lock"); err != nil {
					t.Fatal(err)
				}
				if err := root.WriteFile(shadowLock, nil, 0600); err != nil {
					t.Fatal(err)
				}
			case "legacy", "wrong-equity", "prior", "after-window":
				state, err := shadow.NewStore(filepath.Join(f.root, "paper"), "").LoadCryptoReplayControl()
				if err != nil {
					t.Fatal(err)
				}
				switch action {
				case "legacy":
					state.OperatorKillSwitchLatched = nil
				case "prior":
					state.UpdatedAt = f.approvalRecord.From.Add(-time.Second)
					state.SessionDate = state.UpdatedAt.Format(time.DateOnly)
				case "after-window":
					f.at = f.approvalRecord.Until.Add(time.Second)
					state.UpdatedAt = f.approvalRecord.Until
					state.SessionDate = state.UpdatedAt.Format(time.DateOnly)
				default:
					state.DayStartEquityUSD++
					state.HighWaterEquityUSD++
				}
				b, err := json.MarshalIndent(state, "", "  ")
				if err != nil {
					t.Fatal(err)
				}
				if err := root.WriteFile(shadowControl, b, 0600); err != nil {
					t.Fatal(err)
				}
			}
			files := []string{shadowControl, shadowLock, shadowControl + ".lock"}
			before := map[string][]byte{}
			for _, name := range files {
				if b, err := root.ReadFile(name); err == nil {
					before[name] = b
				} else if !os.IsNotExist(err) {
					t.Fatal(err)
				}
			}
			f.command(t, "--kill-switch", 1, "blocked", 0)
			for _, name := range files {
				b, err := root.ReadFile(name)
				want, exists := before[name]
				if (exists && (err != nil || !bytes.Equal(want, b))) || (!exists && !os.IsNotExist(err)) {
					t.Fatal("manual halt repaired state", name)
				}
			}
		})
	}
}

func TestCryptoShadowCampaignContradictionCustody(t *testing.T) {
	for _, scenario := range []string{"midnight", "prior", "future"} {
		t.Run(scenario, func(t *testing.T) {
			t.Parallel()
			f := newShadowFixture(t, t.TempDir())
			f.clock(time.Date(2026, 12, 14, 23, 55, 30, 0, time.UTC))
			f.command(t, "--prepare", 0, "prepared", 0)
			a := f.approvalRecord
			f.checkWatch = func(current observerApproval) bool { return campaignActive(f.root, current) }
			lease, _, err := f.claimCampaign(f.now())
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = lease.Close() }()
			f.command(t, "--paper-observe", 0, "observed", 3)
			r := cryptoRunner{paper: shadow.NewStore(filepath.Join(f.root, "paper"), ""), now: f.now}
			root, err := os.OpenRoot(filepath.Clean(f.root))
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = root.Close() }()
			f.clock(f.at.Add(5 * time.Minute))
			var damaged []byte
			account := f.account
			f.account = func(ctx context.Context, base string, guard broker.CryptoShadowGuard) (broker.PaperAccountSnapshot, error) {
				_, _ = account(ctx, base, guard)
				if scenario != "midnight" {
					state, err := r.paper.LoadCryptoReplayControl()
					if err != nil {
						t.Fatal(err)
					}
					state.UpdatedAt = a.From.Add(-time.Second)
					if scenario == "future" {
						state.UpdatedAt = f.at.Add(time.Hour)
					}
					state.SessionDate = state.UpdatedAt.Format(time.DateOnly)
					damaged, err = json.MarshalIndent(state, "", "  ")
					if err != nil {
						t.Fatal(err)
					}
					if err := root.WriteFile(shadowControl, damaged, 0600); err != nil {
						t.Fatal(err)
					}
				}
				return broker.PaperAccountSnapshot{}, broker.ErrPaperAccountNotFlat
			}
			f.command(t, "--paper-observe", 1, "blocked", 1)
			f.count(t, 1)
			var pending int
			if err := f.ledger(t).db.QueryRow("SELECT account_pending FROM crypto_stage2").Scan(&pending); err != nil || pending != 1 {
				t.Fatal("lost pending contradiction")
			}
			if err := lease.Close(); err != nil {
				t.Fatal(err)
			}
			state, err := r.paper.LoadCryptoReplayControl()
			if err != nil {
				t.Fatal(err)
			}
			if scenario == "midnight" && (!state.LockoutLatched || state.LockoutReason != "reconciliation_unhealthy") {
				t.Fatal("missing reconciliation halt")
			}
			err = f.haltCampaign(r, a, func() (bool, bool) { return true, false })
			if scenario == "midnight" {
				if err != nil {
					t.Fatal("valid rollover blocked stop", err)
				}
				state, err = r.paper.LoadCryptoReplayControl()
				if err != nil || !state.LockoutLatched || state.OperatorKillSwitchLatched == nil || !*state.OperatorKillSwitchLatched {
					t.Fatal("missing operator bit")
				}
			} else {
				if err == nil {
					t.Fatal("damaged control earned trusted latch")
				}
				if b, err := root.ReadFile(shadowControl); err != nil || !bytes.Equal(b, damaged) {
					t.Fatal("damaged control was rewritten")
				}
			}
		})
	}
}
