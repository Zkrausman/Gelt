//go:build legacy_parked && (linux && gelt_stage1_offline_prepare && !gelt_stage1_persistent_prepare)

package aistage1

import (
	"context"
	"encoding/hex"
	"io"
	"os"

	"golang.org/x/sys/unix"
)

const (
	preparationOnly = true
	// Disposable verification only. Never pin this path or its receipt in a
	// dispatch release. The command cannot create or select the mount.
	preparationDirectory = "/run/gelt-fleet-474-offline"
)

// Require a dedicated private Linux tmpfs root. Check ownership and
// contents again before returning the identity.
func disposableMount(prepared bool) (uint64, bool) {
	var parent unix.Stat_t
	var fs unix.Statfs_t
	target, err := privateEntry(preparationDirectory, true)
	if err != nil || unix.Lstat("/run", &parent) != nil || target.Mode&07777 != 0700 ||
		target.Dev == parent.Dev || target.Ino != 1 ||
		unix.Statfs(preparationDirectory, &fs) != nil || fs.Type != unix.TMPFS_MAGIC {
		return 0, false
	}
	dir, err := os.Open(preparationDirectory)
	if err != nil {
		return 0, false
	}
	defer func() { _ = dir.Close() }()
	names, err := dir.Readdirnames(2)
	if prepared {
		return target.Dev, err == nil && len(names) == 1 && names[0] == "stage1"
	}
	return target.Dev, err == io.EOF && len(names) == 0
}

// Prepare is mutually exclusive with any dispatch authority. Interruption
// may strand state. Never repair it or issue an identity on a later call.
func Prepare(ctx context.Context) (Result, error) {
	if reviewedApproval() != (approval{}) {
		return Result{Status: "disabled"}, ErrDisabled
	}
	denied := Result{Status: "denied"}
	if ctx == nil || ctx.Err() != nil {
		return denied, errDenied
	}
	device, ok := disposableMount(false)
	if !ok {
		return denied, errDenied
	}
	id, err := prepare(ctx, preparationDirectory)
	if err != nil {
		return denied, errDenied
	}
	after, ok := disposableMount(true)
	if !ok || device != after || ctx.Err() != nil {
		return denied, errDenied
	}
	return Result{Status: "prepared", LedgerID: hex.EncodeToString(id[:])}, nil
}
