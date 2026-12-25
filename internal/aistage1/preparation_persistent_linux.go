//go:build legacy_parked && (linux && gelt_stage1_persistent_prepare)

package aistage1

import (
	"context"
	"encoding/hex"
	"io"
	"os"
	"path/filepath"

	"golang.org/x/sys/unix"
)

const preparationOnly = true

func preparePersistent(ctx context.Context, pin persistentParent, syncFile func(*os.File) error) (Result, error) {
	if reviewedApproval() != (approval{}) || !pin.complete() {
		return Result{Status: "disabled"}, ErrDisabled
	}
	denied := Result{Status: "denied"}
	if ctx == nil || ctx.Err() != nil || os.Geteuid() != pin.uid || pin.path == "/" ||
		pin.fsType == unix.TMPFS_MAGIC || pin.fsType == unix.RAMFS_MAGIC ||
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

func (pin persistentParent) matches(root *os.Root, prepared bool) bool {
	dir, err := pin.directory(root)
	if err != nil {
		return false
	}
	defer func() { _ = dir.Close() }()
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
