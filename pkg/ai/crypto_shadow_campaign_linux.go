//go:build legacy_parked

package ai

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"syscall"
	"time"

	"gelt/pkg/shadow"

	"golang.org/x/sys/unix"
)

const (
	campaignTimeLayout = "2006-01-02T15:04:05.000000000Z"
	campaignHeaderSize = sha256.Size + len(campaignTimeLayout)
	campaignPermitSize = campaignHeaderSize + sha256.Size
	campaignReady      = "campaign.ready"
	campaignUsed       = "campaign.used"
	campaignHalt       = "campaign.halt"
	stopDirectory      = "/run/gelt-crypto-shadow-stop"
)

// The only writer is the already confined observer identity. A partial write
// is a permanent refusal, never a reason to overwrite or retry.
func createCampaignFile(root, name string, data []byte) error {
	dir, err := os.OpenRoot(filepath.Clean(root))
	if err != nil {
		return errCryptoControl
	}
	defer func() { _ = dir.Close() }()
	f, err := dir.OpenFile(name, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return errCryptoControl
	}
	_, err = f.Write(data)
	if errors.Join(err, f.Sync(), f.Close()) != nil || !syncCampaignDir(dir) {
		return errCryptoControl
	}
	return nil
}

func syncCampaignDir(dir *os.Root) bool {
	f, err := dir.Open(".")
	return err == nil && errors.Join(f.Sync(), f.Close()) == nil
}

// Pin the original empty locks as well as the approved record. A new
// private file at the same name is not the journal we prepared.
func (a observerApproval) campaignSeal(root string) ([]byte, error) {
	return bindCampaign(root, a.digest(), a.From, a.Account, a.equity())
}

// Retain the approval commitment, never the account or a credential.
// Before claim the original baseline and the two locks can be verified
// even if the separate approval or budget database has been withdrawn.
func bindCampaign(root string, auth []byte, from time.Time, account string, equity float64) ([]byte, error) {
	if len(auth) != sha256.Size || from.IsZero() || !shadowPrivateDirectory(root) {
		return nil, errCryptoControl
	}
	header := from.UTC().AppendFormat(bytes.Clone(auth), campaignTimeLayout)
	binding := fmt.Appendf(bytes.Clone(header), "/%s/%g", account, equity)
	for _, name := range []string{shadowLock, shadowControl + ".lock"} {
		info, err := os.Lstat(filepath.Join(root, name))
		if err != nil || info.Mode() != 0600 || info.Size() != 0 {
			return nil, errCryptoControl
		}
		st := info.Sys().(*syscall.Stat_t)
		if int(st.Uid) != os.Geteuid() || st.Nlink != 1 {
			return nil, errCryptoControl
		}
		binding = fmt.Appendf(binding, "/%d/%d/%d/%d", st.Dev, st.Ino, st.Ctim.Sec, st.Ctim.Nsec)
	}
	sum := sha256.Sum256(binding)
	return append(header, sum[:]...), nil
}

// Check *before* opening a cooperative journal lock. The shared store
// can create an absent lock during bootstrap. Observation never may.
func (c cryptoShadowCommand) checkJournal(a observerApproval) bool {
	if _, err := shadowFileID(filepath.Join(c.root, shadowControl)); err != nil {
		return false
	}
	if _, err := a.campaignSeal(c.root); err != nil {
		return false
	}
	return c.checkWatch != nil && c.checkWatch(a)
}

func campaignFile(root string, a observerApproval, halting bool) (*os.File, error) {
	seal, err := a.campaignSeal(root)
	if err != nil {
		return nil, errCryptoControl
	}
	if !halting {
		if _, err := os.Lstat(filepath.Join(root, campaignHalt)); !os.IsNotExist(err) {
			return nil, errCryptoControl
		}
	}
	path := filepath.Join(root, campaignUsed)
	if _, err := shadowFileID(path); err != nil {
		return nil, errCryptoControl
	}
	f, err := os.OpenFile(filepath.Clean(path), os.O_RDONLY|unix.O_NOFOLLOW|unix.O_NONBLOCK, 0)
	if err != nil {
		return nil, errCryptoControl
	}
	digest, err := io.ReadAll(io.LimitReader(f, int64(len(seal)+1)))
	if err != nil || !bytes.Equal(digest, seal) {
		_ = f.Close()
		return nil, errCryptoControl
	}
	return f, nil
}

// Only --prepare issues a permit. Consume it even on a rejected start.
// Hold the exclusive lease until the first stop, lost heartbeat or exit.
func (c cryptoShadowCommand) claimCampaign(at time.Time) (*os.File, observerApproval, error) {
	root := c.root
	// Trust only the directory before the irreversible rename. A bad
	// ancillary lock must be terminal too, even if later restored.
	if !shadowPrivateDirectory(root) {
		return nil, observerApproval{}, errCryptoControl
	}
	dir, err := os.OpenFile(filepath.Clean(root), os.O_RDONLY|unix.O_DIRECTORY|unix.O_NOFOLLOW, 0)
	if err != nil {
		return nil, observerApproval{}, errCryptoControl
	}
	defer func() { _ = dir.Close() }()
	fd := int(dir.Fd())
	if unix.Renameat2(fd, campaignReady, fd, campaignUsed, unix.RENAME_NOREPLACE) != nil || dir.Sync() != nil {
		return nil, observerApproval{}, errCryptoControl
	}
	a, err := c.approval(at)
	if err != nil {
		return nil, observerApproval{}, err
	}
	f, err := campaignFile(root, a, false)
	if err != nil {
		return nil, observerApproval{}, err
	}
	if unix.Flock(int(f.Fd()), unix.LOCK_EX|unix.LOCK_NB) != nil {
		_ = f.Close()
		return nil, observerApproval{}, errCryptoControl
	}
	return f, a, nil
}

func campaignActive(root string, a observerApproval) bool {
	f, err := campaignFile(root, a, false)
	if err != nil {
		return false
	}
	defer func() { _ = f.Close() }()
	// Shared probes never block each other. Only a live exclusive writer
	// may cause EWOULDBLOCK, including in a fresh observer process.
	return errors.Is(unix.Flock(int(f.Fd()), unix.LOCK_SH|unix.LOCK_NB), unix.EWOULDBLOCK)
}

func liveCampaign(a observerApproval) bool {
	stop, unsafe := ownerRequest()
	return !stop && !unsafe && campaignActive(shadowStateRoot, a)
}

// The owner can only request a stop. Never open a marker or accept a path,
// unit name, command or argument from it. Any ambiguity vetoes the latch.
func ownerRequest() (stop, unsafe bool) {
	if !observerTrustedParents(stopDirectory) {
		return true, true
	}
	dir, err := os.OpenFile(stopDirectory, os.O_RDONLY|unix.O_DIRECTORY|unix.O_NOFOLLOW, 0)
	if err != nil {
		return true, true
	}
	defer func() { _ = dir.Close() }()
	info, err := dir.Stat()
	if err != nil || info.Mode() != os.ModeDir|0755 {
		return true, true
	}
	owner := info.Sys().(*syscall.Stat_t).Uid
	if owner == 0 || int(owner) == os.Geteuid() {
		return true, true
	}
	names, err := dir.Readdirnames(2)
	if errors.Is(err, io.EOF) && len(names) == 0 {
		return false, false
	}
	if err != nil || len(names) != 1 || names[0] != "STOP" {
		return true, true
	}
	marker, err := os.Lstat(stopDirectory + "/STOP")
	return true, err != nil || marker.Mode() != os.ModeDir|0700 || marker.Sys().(*syscall.Stat_t).Uid != owner
}

func notifyManager(ready bool) error {
	payload := "WATCHDOG=1"
	if ready {
		payload = "READY=1\nWATCHDOG=1"
	}
	fd, err := unix.Socket(unix.AF_UNIX, unix.SOCK_DGRAM|unix.SOCK_CLOEXEC|unix.SOCK_NONBLOCK, 0)
	if err != nil {
		return errCryptoControl
	}
	defer func() { _ = unix.Close(fd) }()
	return unix.Sendto(fd, []byte(payload), 0, &unix.SockaddrUnix{Name: "/run/systemd/notify"})
}

// Only an intact, unclaimed permit can authorize the standalone switch.
// Loss of the used file is never evidence that the watch did not run.
func (c cryptoShadowCommand) manualHalt(r cryptoRunner) error {
	if !shadowPrivateRoot(c.root) || c.request == nil {
		return errCryptoControl
	}
	ready := filepath.Join(c.root, campaignReady)
	unclaimed := func() bool {
		_, usedErr := os.Lstat(filepath.Join(c.root, campaignUsed))
		_, readyErr := shadowFileID(ready)
		_, veto := c.request()
		return os.IsNotExist(usedErr) && readyErr == nil && !veto
	}
	if !unclaimed() {
		return errCryptoControl
	}
	return c.haltOnce(r, func() error {
		check := func() bool {
			if !shadowPrivateDirectory(c.root) {
				return false
			}
			if _, err := shadowFileID(filepath.Join(c.root, shadowControl)); err != nil {
				return false
			}
			control, err := r.paper.LoadCryptoReplayControl()
			if err != nil || !control.Initialized || control.OperatorKillSwitchLatched == nil ||
				*control.OperatorKillSwitchLatched || control.UpdatedAt.After(c.now()) ||
				control.SessionDate != control.UpdatedAt.Format(time.DateOnly) ||
				control.HighWaterEquityUSD != control.DayStartEquityUSD {
				return false
			}
			permit, err := shadowPrivateInput(ready, int64(campaignPermitSize))
			if err != nil || len(permit) != campaignPermitSize {
				return false
			}
			// The original control must belong to this window. Expiry
			// cannot disable an otherwise valid pre-claim emergency stop.
			from, err := time.Parse(campaignTimeLayout, string(permit[sha256.Size:campaignHeaderSize]))
			if err != nil || control.UpdatedAt.Before(from) || !control.UpdatedAt.Before(from.Add(24*time.Hour)) {
				return false
			}
			want, err := bindCampaign(c.root, permit[:sha256.Size], from, control.AccountID, control.DayStartEquityUSD)
			return err == nil && bytes.Equal(permit, want) && unclaimed()
		}
		if !check() {
			return errCryptoControl
		}
		return r.paper.WithPaperRunnerLock(func() error {
			if !check() {
				return errCryptoControl
			}
			return r.paper.LatchPaperRunnerLockout(r.now().UTC(), "operator_kill_switch")
		})
	})
}

// Commit the attempt BEFORE acquiring the paper lock. Timeout, process
// loss and even a subsequent manual kill cannot cause a second dispatch.
func (c cryptoShadowCommand) haltOnce(r cryptoRunner, latch func() error) error {
	if !shadowPrivateRoot(c.root) || createCampaignFile(c.root, campaignHalt, []byte("attempted\n")) != nil {
		return errCryptoControl
	}
	if err := latch(); err != nil {
		return err
	}
	control, err := r.paper.LoadCryptoReplayControl()
	if err != nil || !control.LockoutLatched || control.OperatorKillSwitchLatched == nil || !*control.OperatorKillSwitchLatched {
		return errCryptoControl
	}
	return nil
}

// Refuse a revoked record between ticks. Full executable and unit checks
// still run before readiness, each read, publication and the guarded latch.
func (c cryptoShadowCommand) stillApproved(a observerApproval) bool {
	raw, err := shadowPrivateInput(c.approvalPath, 8192)
	sum := sha256.Sum256(bytes.TrimSuffix(raw, []byte("\n")))
	return err == nil && bytes.Equal(sum[:], a.digest())
}

// Require the original explicit operator bit and approved baseline. A
// valid existing breaker or reconciliation halt can coexist with a stop.
func (a observerApproval) campaignControl(control shadow.PaperRunnerControlState, now time.Time) bool {
	return control.Initialized && control.AccountID == a.Account &&
		control.OperatorKillSwitchLatched != nil && !*control.OperatorKillSwitchLatched &&
		a.inWindow(control.UpdatedAt) && !control.UpdatedAt.After(now) &&
		control.SessionDate == control.UpdatedAt.Format(time.DateOnly) &&
		control.HighWaterEquityUSD == a.equity() && control.DayStartEquityUSD == a.equity()
}

// A stop-only veto may arrive during a lock wait. Revalidate custody and
// the original account under the paper lock. Never synthesize a missing
// control or invoke another executable to perform the monitored stop.
func (c cryptoShadowCommand) haltCampaign(r cryptoRunner, a observerApproval, request func() (bool, bool)) error {
	return c.haltOnce(r, func() error {
		check := func() bool {
			f, err := campaignFile(c.root, a, true)
			return err == nil && f.Close() == nil
		}
		if !check() {
			return errCryptoControl
		}
		return r.paper.WithPaperRunnerLock(func() error {
			if !check() {
				return errCryptoControl
			}
			if _, err := shadowFileID(filepath.Join(c.root, shadowControl)); err != nil {
				return errCryptoControl
			}
			control, err := r.paper.LoadCryptoReplayControl()
			if err != nil || !a.campaignControl(control, c.now()) {
				return errCryptoControl
			}
			// At expiry this check validates custody only. It cannot
			// authorize a GET, preparation or another run.
			current, err := c.approval(a.From)
			if err != nil || current != a {
				return errShadowApproval
			}
			if _, veto := request(); veto {
				return errCryptoControl
			}
			return r.paper.LatchPaperRunnerLockout(r.now().UTC(), "operator_kill_switch")
		})
	})
}

// No child, shell, manager start/stop permission or new executable at halt.
// Both units are BindsTo + After this process. PID 1 independently tears
// them down on any exit, including a stalled latch killed by its watchdog.
func (c cryptoShadowCommand) watchCampaign(ctx context.Context, r cryptoRunner,
	request func() (bool, bool), notify func(bool) error) error {
	started := c.now()
	lease, a, err := c.claimCampaign(started)
	if err != nil {
		return err
	}
	defer func() { _ = lease.Close() }()
	if stop, unsafe := request(); stop || unsafe {
		return errCryptoControl
	}
	err = r.paper.WithPaperRunnerLock(func() error {
		if _, err := shadowFileID(filepath.Join(c.root, shadowControl)); err != nil {
			return errCryptoControl
		}
		control, err := r.readyControl()
		if err != nil || !a.campaignControl(control, c.now()) {
			return errCryptoControl
		}
		return c.withObserverLedger(ctx, a, func(tx *sql.Tx) error {
			var clear bool
			if tx.QueryRowContext(ctx, "SELECT account_pending=0 FROM crypto_stage2 WHERE singleton=1").Scan(&clear) != nil || !clear {
				return errCryptoControl
			}
			return nil
		})
	})
	if err != nil {
		return err
	}
	lifetime := a.Until.Sub(started)
	previous := started
	first := true
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	for {
		stop, unsafe := request()
		now := c.now()
		if unsafe || now.UTC().Before(previous.UTC()) || !campaignActive(c.root, a) || !c.stillApproved(a) {
			return errCryptoControl
		}
		if stop || !a.inWindow(now) || now.Sub(started) >= lifetime {
			if first || lease.Close() != nil {
				return errCryptoControl
			}
			return c.haltCampaign(r, a, request)
		}
		if notify(first) != nil {
			return errCryptoControl
		}
		first = false
		previous = now
		<-ticker.C
	}
}
