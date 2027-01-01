package main

import (
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"

	"gelt/pkg/portfolio"
	"golang.org/x/sys/unix"
)

var errAfterTaxUsage = errors.New("expected standalone -after-tax-carry with a local synthetic JSON fixture")

func afterTaxFlag(arg string) bool {
	name, _, _ := strings.Cut(arg, "=")
	return name == "-after-tax-carry" || name == "--after-tax-carry"
}

func runAfterTaxCarry(args []string, out io.Writer) error {
	_, path, inline := strings.Cut(args[0], "=")
	if !inline && len(args) == 2 {
		path = args[1]
	} else if !inline || len(args) != 1 {
		return errAfterTaxUsage
	}
	abs, err := filepath.Abs(path)
	if err != nil || path == "" || strings.HasPrefix(path, "-") || strings.Contains(path, "://") ||
		strings.Contains(strings.ToLower(path), "sealed-holdout-") || strings.Contains(strings.ToLower(abs), "sealed-holdout-") {
		return errAfterTaxUsage
	}
	// Reject aliases in every path component before reading the descriptor.
	fd, err := unix.Openat2(unix.AT_FDCWD, abs, &unix.OpenHow{
		Flags:   unix.O_RDONLY | unix.O_CLOEXEC | unix.O_NONBLOCK | unix.O_NOCTTY,
		Resolve: unix.RESOLVE_NO_SYMLINKS,
	})
	if err != nil {
		return errAfterTaxUsage
	}
	f := os.NewFile(uintptr(fd), "synthetic after-tax carry")
	defer func() { _ = f.Close() }()
	var info unix.Stat_t
	if unix.Fstat(fd, &info) != nil || info.Mode&unix.S_IFMT != unix.S_IFREG || info.Nlink != 1 || info.Size < 1 || info.Size > 256<<10 {
		return errAfterTaxUsage
	}
	raw, err := io.ReadAll(io.LimitReader(f, info.Size+1))
	if err != nil || int64(len(raw)) != info.Size {
		return errAfterTaxUsage
	}
	report, err := portfolio.CompareAfterTaxCarry(raw)
	if err != nil {
		return err
	}
	return json.NewEncoder(out).Encode(report)
}
