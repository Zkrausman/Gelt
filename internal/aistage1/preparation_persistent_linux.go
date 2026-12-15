//go:build linux && gelt_stage1_persistent_prepare

package aistage1

import (
	"context"
	"encoding/hex"
	"io"
	"os"
	"path/filepath"
	"syscall"

	"golang.org/x/sys/unix"
)

const preparationOnly = true

// Prepare has no approved persistent destination. A future reviewed build
// must pin one existing private parent, its owner and filesystem identity.
// Even a mixed-tag build cannot fall through to the disposable mount.
func Prepare(ctx context.Context) (Result, error) {
	return preparePersistent(ctx, persistentParent{uid: -1}, (*os.File).Sync)
}

type persistentParent struct {
	path          string
	uid           int
	device, inode uint64
	fsType        int64
}

func preparePersistent(ctx context.Context, pin persistentParent, syncFile func(*os.File) error) (Result, error) {
	if reviewedApproval() != (approval{}) || pin.path == "" || pin.uid < 0 ||
		pin.device == 0 || pin.inode == 0 || pin.fsType == 0 {
		return Result{Status: "disabled"}, ErrDisabled
	}
	denied := Result{Status: "denied"}
	if ctx == nil || ctx.Err() != nil || os.Geteuid() != pin.uid || pin.path == "/" ||
		!filepath.IsAbs(pin.path) || filepath.Clean(pin.path) != pin.path {
		return denied, errDenied
	}
	root, err := privateRoot(pin.path)
	if err != nil {
		return denied, errDenied
	}
	defer func() { _ = root.Close() }()
	if !pin.matches(root, false) {
		return denied, errDenied
	}
	id, err := prepareIn(ctx, root, syncFile)
	if err != nil || !pin.matches(root, true) || ctx.Err() != nil {
		return denied, errDenied
	}
	return Result{Status: "prepared", LedgerID: hex.EncodeToString(id[:])}, nil
}

// Check both the canonical name SQLite uses and the open root used for
// exclusive creation. A filesystem type alone cannot identify a mount.
func (pin persistentParent) matches(root *os.Root, prepared bool) bool {
	path, err := filepath.EvalSymlinks(pin.path)
	if err != nil || path != pin.path {
		return false
	}
	named, err := os.Lstat(pin.path)
	if err != nil || named.Mode() != os.ModeDir|0700 {
		return false
	}
	parent, ok := named.Sys().(*syscall.Stat_t)
	if !ok || int(parent.Uid) != pin.uid || parent.Dev != pin.device || parent.Ino != pin.inode {
		return false
	}
	dir, err := root.Open(".")
	if err != nil {
		return false
	}
	defer func() { _ = dir.Close() }()
	opened, err := dir.Stat()
	if err != nil {
		return false
	}
	var fs unix.Statfs_t
	if !os.SameFile(opened, named) || unix.Fstatfs(int(dir.Fd()), &fs) != nil ||
		int64(fs.Type) != pin.fsType || pin.fsType == unix.TMPFS_MAGIC || pin.fsType == unix.RAMFS_MAGIC ||
		fs.Flags&unix.ST_RDONLY != 0 {
		return false
	}
	names, err := dir.Readdirnames(2)
	if !prepared {
		return err == io.EOF && len(names) == 0
	}
	if err != nil || len(names) != 1 || names[0] != "stage1" {
		return false
	}
	child, err := root.Open("stage1")
	if err != nil {
		return false
	}
	defer func() { _ = child.Close() }()
	names, err = child.Readdirnames(2)
	return err == nil && len(names) == 1 && names[0] == filepath.Base(ledgerFile)
}
