package main

import (
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"

	"gelt/internal/lifecycle"
	"golang.org/x/sys/unix"
)

var errCarryGuardUsage = errors.New("expected standalone -carry-guard with a local synthetic JSON fixture")

func carryGuardFlag(arg string) bool {
	name, _, _ := strings.Cut(arg, "=")
	return name == "-carry-guard" || name == "--carry-guard"
}

func runCarryGuard(args []string, out io.Writer) error {
	_, path, inline := strings.Cut(args[0], "=")
	if !inline && len(args) == 2 {
		path = args[1]
	} else if !inline || len(args) != 1 {
		return errCarryGuardUsage
	}
	abs, err := filepath.Abs(path)
	if err != nil || strings.HasPrefix(path, "-") || strings.Contains(path, "://") || filepath.Ext(path) != ".json" ||
		strings.Contains(strings.ToLower(path), "sealed-holdout-") || strings.Contains(strings.ToLower(abs), "sealed-holdout-") {
		return errCarryGuardUsage
	}
	// Reject symlinks in every component, including aliases of sealed parents.
	fd, err := unix.Openat2(unix.AT_FDCWD, abs, &unix.OpenHow{
		Flags:   unix.O_RDONLY | unix.O_CLOEXEC | unix.O_NONBLOCK | unix.O_NOCTTY,
		Resolve: unix.RESOLVE_NO_SYMLINKS,
	})
	if err != nil {
		return errCarryGuardUsage
	}
	f := os.NewFile(uintptr(fd), "synthetic carry guard")
	defer func() { _ = f.Close() }()
	var info unix.Stat_t
	if unix.Fstat(fd, &info) != nil || info.Mode&unix.S_IFMT != unix.S_IFREG || info.Nlink != 1 || info.Size < 1 || info.Size > 256<<10 {
		return errCarryGuardUsage
	}
	raw, err := io.ReadAll(io.LimitReader(f, info.Size+1))
	if err != nil || int64(len(raw)) != info.Size {
		return errCarryGuardUsage
	}
	report, err := lifecycle.EvaluateCarryGuard(raw)
	if err != nil {
		return err
	}
	return json.NewEncoder(out).Encode(report)
}
