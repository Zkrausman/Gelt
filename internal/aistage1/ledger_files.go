//go:build legacy_parked

package aistage1

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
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
	parent, err := privateEntry(dir, true)
	if err != nil || parent.Mode&07777 != 0700 {
		return "", errDenied
	}
	sub, err := privateEntry(filepath.Join(dir, "stage1"), true)
	if err != nil || sub.Mode&07777 != 0700 || sub.Dev != parent.Dev {
		return "", errDenied
	}
	file, err := privateEntry(filepath.Join(dir, ledgerFile), false)
	if err != nil || file.Size == 0 || file.Mode&07777 != 0600 || file.Dev != sub.Dev {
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
	if ctx == nil || ctx.Err() != nil {
		return zero, errDenied
	}
	root, err := privateRoot(dir)
	if err != nil {
		return zero, errDenied
	}
	defer func() { _ = root.Close() }()
	return prepareIn(ctx, root, (*os.File).Sync)
}

// Keep the original descriptors through commit. SQLite's FULL transaction
// does not cover the new stage1 entry in its parent directory.
func prepareIn(ctx context.Context, root *os.Root, syncFile func(*os.File) error) (id [32]byte, err error) {
	var zero [32]byte
	var parent, sub, file *os.File
	defer func() {
		for _, f := range []*os.File{file, sub, parent} {
			if f != nil && f.Close() != nil {
				id, err = zero, errDenied
			}
		}
	}()
	parent, err = root.Open(".")
	if err != nil || syncFile == nil {
		return zero, errDenied
	}
	if _, err := root.Lstat(attemptFile); !errors.Is(err, os.ErrNotExist) || ctx.Err() != nil || root.Mkdir("stage1", 0700) != nil {
		return zero, errDenied
	}
	child, err := root.Lstat("stage1")
	if err != nil || child.Mode() != os.ModeDir|0700 || ctx.Err() != nil {
		return zero, errDenied
	}
	sub, err = root.OpenFile("stage1", os.O_RDONLY|syscall.O_DIRECTORY, 0)
	if err != nil {
		return zero, errDenied
	}
	opened, err := sub.Stat()
	if err != nil || !os.SameFile(child, opened) || ctx.Err() != nil {
		return zero, errDenied
	}
	childStat, childOK := child.Sys().(*syscall.Stat_t)
	parentStat, err := privateEntry(root.Name(), true)
	if err != nil || !childOK || childStat.Dev != parentStat.Dev || childStat.Uid != parentStat.Uid {
		return zero, errDenied
	}
	file, err = root.OpenFile(ledgerFile, os.O_CREATE|os.O_EXCL|os.O_RDWR, 0600)
	if err != nil {
		return zero, errDenied
	}
	created, err := file.Stat()
	if err != nil || ctx.Err() != nil {
		return zero, errDenied
	}
	return initializeBootstrap(ctx, root.Name(), child, created, func() bool {
		for _, f := range []*os.File{file, sub, parent} {
			if ctx.Err() != nil || syncFile(f) != nil {
				return false
			}
		}
		return ctx.Err() == nil
	})
}

// SQLite reopens the path. Check the entries created by this invocation
// before opening, again under its write lock, and before issuing a receipt.
func bootstrapIntact(dir string, child, created os.FileInfo, empty bool) bool {
	same := func(original os.FileInfo, current *syscall.Stat_t) bool {
		first, ok := original.Sys().(*syscall.Stat_t)
		return ok && first.Dev == current.Dev && first.Ino == current.Ino
	}
	parent, err := privateEntry(dir, true)
	if err != nil || parent.Mode&07777 != 0700 {
		return false
	}
	sub, err := privateEntry(filepath.Join(dir, "stage1"), true)
	if err != nil || sub.Mode&07777 != 0700 || sub.Dev != parent.Dev || !same(child, sub) {
		return false
	}
	file, err := privateEntry(filepath.Join(dir, ledgerFile), false)
	if err != nil || file.Mode&07777 != 0600 || file.Dev != parent.Dev || !same(created, file) || (file.Size == 0) != empty {
		return false
	}
	_, err = os.Lstat(filepath.Join(dir, attemptFile))
	return errors.Is(err, os.ErrNotExist)
}

func initializeBootstrap(ctx context.Context, dir string, child, created os.FileInfo, syncEntries func() bool) ([32]byte, error) {
	var zero [32]byte
	if !bootstrapIntact(dir, child, created, true) || ctx.Err() != nil {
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
	var vacant bool
	if !bootstrapIntact(dir, child, created, true) ||
		tx.QueryRowContext(ctx, "SELECT NOT EXISTS(SELECT 1 FROM sqlite_schema)").Scan(&vacant) != nil || !vacant {
		return zero, errDenied
	}
	if _, err := tx.ExecContext(ctx, schema); err != nil {
		return zero, errDenied
	}
	nonce := rand.Text()
	if _, err := tx.ExecContext(ctx, `INSERT INTO stage1_control VALUES(1,?,NULL,0,0,0)`, nonce); err != nil || tx.Commit() != nil {
		return zero, errDenied
	}
	if !bootstrapIntact(dir, child, created, false) || !syncEntries() ||
		!bootstrapIntact(dir, child, created, false) || !bootstrapMatches(ctx, db, nonce) {
		return zero, errDenied
	}
	// A cancelled commit may leave a database. Only certify the exact pair
	// created by this call, with no intervening attempt or replacement.
	id, err := ledgerIdentity(dir, nonce)
	if err != nil || !bootstrapIntact(dir, child, created, false) || ctx.Err() != nil {
		return zero, errDenied
	}
	return id, nil
}

// Discard the writer's SQLite page cache. The next query must read the
// committed file through a fresh connection in the same single-writer pool.
// mode=rw never recreates missing state. This pool is only for bootstrap.
func bootstrapMatches(ctx context.Context, db *sql.DB, nonce string) bool {
	db.SetMaxIdleConns(0)
	var stored string
	err := db.QueryRowContext(ctx, `SELECT ledger_nonce FROM stage1_control
		WHERE singleton=1 AND scope IS NULL AND generation=0 AND operator_paused=0 AND liability_paused=0
		AND NOT EXISTS (SELECT 1 FROM stage1_reservations)
		AND NOT EXISTS (SELECT 1 FROM stage1_receipts)
		AND (SELECT quick_check FROM pragma_quick_check)='ok'`).Scan(&stored)
	return err == nil && nonce != "" && stored == nonce
}

func openLedger(ctx context.Context, a approval) (*ledger, error) {
	if err := a.verify(smokeRequest()); err != nil {
		return nil, err
	}
	root, err := a.parent.open()
	if err != nil {
		return nil, errDenied
	}
	defer func() { _ = root.Close() }()
	if _, err := ledgerLocation(a.parent.path); err != nil {
		return nil, errDenied
	}
	db, err := connect(a.parent.path)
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
	root, err := l.approval.parent.open()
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
