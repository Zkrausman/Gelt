//go:build linux && gelt_stage1_persistent_prepare

package aistage1

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"syscall"
	"testing"

	"golang.org/x/sys/unix"
)

// Only tests derive pins from a disposable directory. The released command
// cannot discover a parent, UID or filesystem from its environment.
func temporaryParent(t *testing.T) persistentParent {
	t.Helper()
	dir, err := os.MkdirTemp(t.TempDir(), "private-")
	if err != nil {
		t.Fatal(err)
	}
	st, err := privateEntry(dir, true)
	var fs unix.Statfs_t
	if err != nil || unix.Statfs(dir, &fs) != nil {
		t.Fatal("cannot identify disposable parent")
	}
	return persistentParent{path: dir, uid: os.Geteuid(), device: st.Dev, inode: st.Ino, fsType: int64(fs.Type)}
}

func requireRefused(t *testing.T, pin persistentParent) {
	t.Helper()
	result, err := preparePersistent(t.Context(), pin, (*os.File).Sync)
	if err != errDenied || result != (Result{Status: "denied"}) {
		t.Fatal("expected refusal without identity or dispatch")
	}
}

func requirePreserved(t *testing.T, pin persistentParent) {
	t.Helper()
	root, err := os.OpenRoot(pin.path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = root.Close() }()
	child, subErr := root.Lstat("stage1")
	file, statErr := root.Lstat(ledgerFile)
	before, readErr := root.ReadFile(ledgerFile)
	if subErr != nil || statErr != nil || readErr != nil {
		t.Fatal("missing bootstrap state")
	}
	requireRefused(t, pin)
	sub, subErr := root.Lstat("stage1")
	current, statErr := root.Lstat(ledgerFile)
	after, readErr := root.ReadFile(ledgerFile)
	if subErr != nil || statErr != nil || readErr != nil || !os.SameFile(child, sub) ||
		!os.SameFile(file, current) || !bytes.Equal(before, after) {
		t.Fatal("repeat changed existing state")
	}
}

func TestStage1PersistentBuildDisabled(t *testing.T) {
	if !preparationOnly {
		t.Fatal("persistent preparation build must exclude dispatch")
	}
	for _, operation := range []func(context.Context) (Result, error){Prepare, Run} {
		if result, err := operation(t.Context()); err != ErrDisabled || result != (Result{Status: "disabled"}) {
			t.Fatal("unapproved command enabled")
		}
	}
}

func TestStage1PersistentParent(t *testing.T) {
	for _, tc := range []string{"wrong UID", "wrong device", "wrong inode", "wrong filesystem", "noncanonical", "permissions", "nonempty", "cancelled"} {
		t.Run(tc, func(t *testing.T) {
			pin := temporaryParent(t)
			dir := pin.path
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			switch tc {
			case "wrong UID":
				pin.uid++
			case "wrong device":
				pin.device++
			case "wrong inode":
				pin.inode++
			case "wrong filesystem":
				pin.fsType++
			case "noncanonical":
				pin.path += "/."
			case "permissions":
				if err := os.Chmod(dir, 0600); err != nil {
					t.Fatal(err)
				}
			case "nonempty":
				if err := os.Mkdir(filepath.Join(dir, "existing"), 0700); err != nil {
					t.Fatal(err)
				}
			case "cancelled":
				cancel()
			}
			result, err := preparePersistent(ctx, pin, (*os.File).Sync)
			if err != errDenied || result != (Result{Status: "denied"}) {
				t.Fatal("issued receipt for invalid parent or cancellation")
			}
			entries, err := os.ReadDir(dir)
			if err != nil || (tc != "nonempty" && len(entries) != 0) ||
				(tc == "nonempty" && (len(entries) != 1 || entries[0].Name() != "existing")) {
				t.Fatal("created state before validating target")
			}
		})
	}
}

func TestStage1PersistentDurability(t *testing.T) {
	pin := temporaryParent(t)
	if pin.fsType == unix.TMPFS_MAGIC || pin.fsType == unix.RAMFS_MAGIC {
		t.Run("volatile refused", func(t *testing.T) {
			requireRefused(t, pin)
			if _, err := os.Lstat(filepath.Join(pin.path, "stage1")); !os.IsNotExist(err) {
				t.Fatal("wrote to volatile filesystem")
			}
		})
		return
	}
	want := []string{ledgerFile, "stage1", "."}
	calls := 0
	result, err := preparePersistent(t.Context(), pin, func(f *os.File) error {
		if calls >= len(want) {
			t.Fatal("unexpected sync")
		}
		named, nameErr := os.Lstat(filepath.Join(pin.path, want[calls]))
		opened, openErr := f.Stat()
		if nameErr != nil || openErr != nil || !os.SameFile(named, opened) ||
			(calls == 0 && (opened.Mode() != 0600 || opened.Size() == 0)) ||
			(calls > 0 && opened.Mode() != os.ModeDir|0700) {
			t.Fatal("wrong entry or order at sync")
		}
		calls++
		return f.Sync()
	})
	if err != nil || calls != len(want) {
		t.Fatal("missing successful sync or receipt")
	}
	// Reconstruct the receipt through a separate read-only connection.
	uri := url.URL{Scheme: "file", Path: filepath.Join(pin.path, ledgerFile), RawQuery: "mode=ro"}
	db, err := sql.Open("sqlite", uri.String())
	if err != nil {
		t.Fatal(err)
	}
	db.SetMaxOpenConns(1)
	var nonce string
	err = db.QueryRowContext(t.Context(), `SELECT ledger_nonce FROM stage1_control
		WHERE singleton=1 AND scope IS NULL AND generation=0 AND operator_paused=0 AND liability_paused=0
		AND NOT EXISTS (SELECT 1 FROM stage1_reservations) AND NOT EXISTS (SELECT 1 FROM stage1_receipts)`).Scan(&nonce)
	if db.Close() != nil || err != nil || nonce == "" {
		t.Fatal("cannot independently read committed nonce")
	}
	child, subErr := privateEntry(filepath.Join(pin.path, "stage1"), true)
	file, statErr := privateEntry(filepath.Join(pin.path, ledgerFile), false)
	if subErr != nil || statErr != nil || child.Dev != pin.device || file.Dev != pin.device {
		t.Fatal("wrong filesystem or entry")
	}
	digest := sha256.Sum256(fmt.Appendf(nil, "%s|%d:%d|%d:%d|%s", pin.path, child.Dev, child.Ino, file.Dev, file.Ino, nonce))
	if result != (Result{Status: "prepared", LedgerID: fmt.Sprintf("%x", digest)}) {
		t.Fatal("receipt does not bind the fresh ledger")
	}
	requirePreserved(t, pin)
}

func TestStage1PersistentInterrupted(t *testing.T) {
	for i, name := range []string{"database", "child", "parent"} {
		for _, action := range []string{"error", "cancel"} {
			t.Run(action+" at "+name, func(t *testing.T) {
				pin := temporaryParent(t)
				ctx, cancel := context.WithCancel(t.Context())
				defer cancel()
				calls := 0
				result, err := preparePersistent(ctx, pin, func(f *os.File) error {
					calls++
					if calls == i+1 {
						if action == "error" {
							return syscall.EIO
						}
						cancel()
					}
					return f.Sync()
				})
				if err != errDenied || result != (Result{Status: "denied"}) || calls != i+1 {
					t.Fatal("certified or continued after failed sync or cancellation")
				}
				requirePreserved(t, pin)
			})
		}
	}
}

func TestStage1PersistentPartial(t *testing.T) {
	for _, contents := range []string{"", "partial"} {
		pin := temporaryParent(t)
		if err := os.Mkdir(filepath.Join(pin.path, "stage1"), 0700); err != nil {
			t.Fatal(err)
		}
		requireRefused(t, pin)
		file, err := os.OpenFile(filepath.Join(pin.path, ledgerFile), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
		if err != nil {
			t.Fatal(err)
		}
		_, err = file.WriteString(contents)
		if file.Close() != nil || err != nil {
			t.Fatal("cannot set up interrupted bootstrap")
		}
		requirePreserved(t, pin)
	}
}

func TestStage1PersistentExclusive(t *testing.T) {
	pin := temporaryParent(t)
	type outcome struct {
		result Result
		err    error
	}
	start := make(chan struct{})
	done := make(chan outcome, 2)
	for range 2 {
		go func() {
			<-start
			result, err := preparePersistent(t.Context(), pin, (*os.File).Sync)
			done <- outcome{result, err}
		}()
	}
	close(start)
	a, b := <-done, <-done
	if a.err != nil {
		a, b = b, a
	}
	if a.err != nil || a.result.Status != "prepared" || len(a.result.LedgerID) != 64 ||
		b.err != errDenied || b.result != (Result{Status: "denied"}) {
		t.Fatal("competing callers did not yield exactly one receipt")
	}
	requirePreserved(t, pin)
}

func TestStage1PersistentRechecksContents(t *testing.T) {
	for _, dir := range []string{".", "stage1"} {
		pin := temporaryParent(t)
		calls := 0
		result, err := preparePersistent(t.Context(), pin, func(f *os.File) error {
			if err := f.Sync(); err != nil {
				return err
			}
			calls++
			if calls == 3 {
				if err := os.Mkdir(filepath.Join(pin.path, dir, "unexpected"), 0700); err != nil {
					t.Fatal(err)
				}
			}
			return nil
		})
		if err != errDenied || calls != 3 || result != (Result{Status: "denied"}) {
			t.Fatal("certified unexpected directory contents")
		}
		requirePreserved(t, pin)
	}
}
