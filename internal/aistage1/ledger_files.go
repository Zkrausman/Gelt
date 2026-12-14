package aistage1

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"syscall"

	_ "modernc.org/sqlite"
)

const (
	ledgerFile  = "stage1/usage.sqlite"
	attemptFile = "stage1.attempted"
)

// Only a separate, offline provisioning release may name this directory.
// No command accepts a caller-selected ledger, identity or reset.
func reviewedPreparationDirectory() string { return "" }

// Prepare creates a new local ledger only in a provisioning release.
func Prepare(ctx context.Context) (Result, error) {
	dir := reviewedPreparationDirectory()
	if dir == "" || reviewedApproval() != (approval{}) {
		return Result{Status: "disabled"}, ErrDisabled
	}
	id, err := prepare(ctx, dir)
	if err != nil {
		return Result{Status: "denied"}, errDenied
	}
	return Result{Status: "prepared", LedgerID: hex.EncodeToString(id[:])}, nil
}

func privateEntry(path string, directory bool) (*syscall.Stat_t, error) {
	info, err := os.Lstat(path)
	if err != nil {
		return nil, errDenied
	}
	stat, ok := info.Sys().(*syscall.Stat_t)
	if !ok || int(stat.Uid) != os.Geteuid() || info.Mode().Perm()&0077 != 0 ||
		(directory && !info.IsDir()) || (!directory && (!info.Mode().IsRegular() || stat.Nlink != 1)) {
		return nil, errDenied
	}
	return stat, nil
}

func privateRoot(dir string) (*os.Root, error) {
	resolved, err := filepath.EvalSymlinks(dir)
	if err != nil || !filepath.IsAbs(dir) || resolved != dir {
		return nil, errDenied
	}
	if _, err := privateEntry(dir, true); err != nil {
		return nil, err
	}
	return os.OpenRoot(dir)
}

// The release pins both a random ledger incarnation and its local Linux
// filesystem identity. A new bootstrap can never satisfy an old approval.
func ledgerLocation(dir string) (string, error) {
	sub, err := privateEntry(filepath.Join(dir, "stage1"), true)
	if err != nil {
		return "", err
	}
	file, err := privateEntry(filepath.Join(dir, ledgerFile), false)
	if err != nil || file.Size == 0 {
		return "", errDenied
	}
	return fmt.Sprintf("%s|%d:%d|%d:%d", dir, sub.Dev, sub.Ino, file.Dev, file.Ino), nil
}

func ledgerIdentity(dir, nonce string) ([32]byte, error) {
	location, err := ledgerLocation(dir)
	if err != nil || nonce == "" {
		return [32]byte{}, errDenied
	}
	return sha256.Sum256([]byte(location + "|" + nonce)), nil
}

func connect(dir string) (*sql.DB, error) {
	// mode=rw never creates a missing database. Each process owns a
	// single connection and serializes writers before reading exposure.
	uri := url.URL{Scheme: "file", Path: filepath.Join(dir, ledgerFile), RawQuery: "mode=rw&_txlock=immediate&_pragma=busy_timeout(5000)&_pragma=foreign_keys(1)&_pragma=synchronous(FULL)"}
	db, err := sql.Open("sqlite", uri.String())
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	return db, nil
}

func prepare(ctx context.Context, dir string) ([32]byte, error) {
	var zero [32]byte
	root, err := privateRoot(dir)
	if err != nil {
		return zero, errDenied
	}
	defer func() { _ = root.Close() }()
	if _, err := root.Lstat(attemptFile); !errors.Is(err, os.ErrNotExist) || root.Mkdir("stage1", 0700) != nil {
		return zero, errDenied
	}
	file, err := root.OpenFile(ledgerFile, os.O_CREATE|os.O_EXCL|os.O_RDWR, 0600)
	if err != nil || file.Close() != nil {
		return zero, errDenied
	}
	db, err := connect(dir)
	if err != nil {
		return zero, errDenied
	}
	defer func() { _ = db.Close() }()
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return zero, errDenied
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.ExecContext(ctx, schema); err != nil {
		return zero, errDenied
	}
	nonce := rand.Text()
	if _, err := tx.ExecContext(ctx, `INSERT INTO stage1_control VALUES(1,?,NULL,0,0,0)`, nonce); err != nil || tx.Commit() != nil {
		return zero, errDenied
	}
	return ledgerIdentity(dir, nonce)
}

func openLedger(ctx context.Context, a approval) (*ledger, error) {
	if err := a.verify(smokeRequest()); err != nil {
		return nil, err
	}
	root, err := privateRoot(a.stateDir)
	if err != nil {
		return nil, errDenied
	}
	defer func() { _ = root.Close() }()
	if _, err := ledgerLocation(a.stateDir); err != nil {
		return nil, errDenied
	}
	db, err := connect(a.stateDir)
	if err != nil {
		return nil, errDenied
	}
	l := &ledger{db: db, approval: a}
	if err := l.validate(ctx); err != nil {
		_ = db.Close()
		return nil, errDenied
	}
	return l, nil
}

// An independent exclusive marker in the parent also fences restoration
// of an earlier database in place. Never delete it, including on rollback.
// A crash after creation can strand a hold but cannot grant another attempt.
func (l *ledger) sealAttempt() error {
	root, err := privateRoot(l.approval.stateDir)
	if err != nil {
		return errDenied
	}
	defer func() { _ = root.Close() }()
	file, err := root.OpenFile(attemptFile, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return errDenied
	}
	syncErr := file.Sync()
	if file.Close() != nil || syncErr != nil {
		return errDenied
	}
	parent, err := root.Open(".")
	if err != nil {
		return errDenied
	}
	defer func() { _ = parent.Close() }()
	return parent.Sync()
}
