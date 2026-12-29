package main

import (
	"context"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"

	"gelt/internal/barbellpaper"
	"golang.org/x/sys/unix"
)

// Open only the local selector. Reject symlinks in every component and
// never use the snapshot producer, its transport or the approval files.
func verifyRecoveryMatrix(ctx context.Context, args []string, out io.Writer) error {
	if len(args) != 2 || args[0] != "-verify-recovery-matrix" && args[0] != "--verify-recovery-matrix" {
		return errArgs
	}
	path := args[1]
	if filepath.Clean(path) != path || strings.HasPrefix(path, "-") || strings.HasPrefix(filepath.Base(path), ".") || filepath.Ext(path) != ".json" {
		return errArgs
	}
	for part := range strings.SplitSeq(strings.ToLower(path), "/") {
		if part == ".." || part == ".git" || part == "gelt-datalake" || strings.Contains(part, "holdout") {
			return errArgs
		}
	}
	fd, err := unix.Openat2(unix.AT_FDCWD, path, &unix.OpenHow{
		Flags:   unix.O_RDONLY | unix.O_CLOEXEC | unix.O_NOFOLLOW | unix.O_NONBLOCK,
		Resolve: unix.RESOLVE_NO_SYMLINKS,
	})
	if err != nil {
		return errArgs
	}
	f := os.NewFile(uintptr(fd), "synthetic-selector")
	defer func() { _ = f.Close() }()
	var info unix.Stat_t
	if unix.Fstat(fd, &info) != nil || info.Mode&unix.S_IFMT != unix.S_IFREG || info.Nlink != 1 || info.Size < 1 || info.Size > 4096 {
		return errArgs
	}
	raw, err := io.ReadAll(io.LimitReader(f, info.Size+1))
	if err != nil || int64(len(raw)) != info.Size {
		return errArgs
	}
	report, err := barbellpaper.VerifyRecoveryMatrix(ctx, raw)
	if err != nil {
		return err
	}
	return json.NewEncoder(out).Encode(report)
}
