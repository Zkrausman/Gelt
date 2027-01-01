package main

import (
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"

	"gelt/pkg/risk"
	"golang.org/x/sys/unix"
)

var errBreakerUsage = errors.New("expected standalone -breaker-stress with a local synthetic JSON fixture")

func breakerStressFlag(arg string) bool {
	name, _, _ := strings.Cut(arg, "=")
	return name == "-breaker-stress" || name == "--breaker-stress"
}

func runBreakerStress(args []string, out io.Writer) error {
	_, path, inline := strings.Cut(args[0], "=")
	if !inline && len(args) == 2 {
		path = args[1]
	} else if !inline || len(args) != 1 {
		return errBreakerUsage
	}
	abs, err := filepath.Abs(path)
	if err != nil || strings.HasPrefix(path, "-") || strings.Contains(path, "://") || filepath.Ext(path) != ".json" ||
		strings.Contains(strings.ToLower(path), "sealed-holdout") || strings.Contains(strings.ToLower(abs), "sealed-holdout") {
		return errBreakerUsage
	}
	for part := range strings.SplitSeq(path, "/") {
		if part == ".." {
			return errBreakerUsage
		}
	}
	// Resolve the whole path without aliases. Never wait for a FIFO writer.
	fd, err := unix.Openat2(unix.AT_FDCWD, abs, &unix.OpenHow{
		Flags:   unix.O_RDONLY | unix.O_CLOEXEC | unix.O_NONBLOCK | unix.O_NOCTTY,
		Resolve: unix.RESOLVE_NO_SYMLINKS,
	})
	if err != nil {
		return errBreakerUsage
	}
	f := os.NewFile(uintptr(fd), "synthetic breaker stress")
	defer func() { _ = f.Close() }()
	var info unix.Stat_t
	if unix.Fstat(fd, &info) != nil || info.Mode&unix.S_IFMT != unix.S_IFREG || info.Nlink != 1 ||
		info.Size < 1 || info.Size > risk.BreakerStressLimit {
		return errBreakerUsage
	}
	raw, err := io.ReadAll(io.LimitReader(f, info.Size+1))
	if err != nil || int64(len(raw)) != info.Size {
		return errBreakerUsage
	}
	report, err := risk.EvaluateBreakerStress(raw)
	if err != nil {
		return err
	}
	return json.NewEncoder(out).Encode(report)
}
