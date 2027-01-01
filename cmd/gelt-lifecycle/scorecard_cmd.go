package main

import (
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"

	"gelt/internal/metrics"
	"golang.org/x/sys/unix"
)

var errScorecardUsage = errors.New("expected standalone -scorecard with a local synthetic JSON fixture")

func scorecardFlag(arg string) bool {
	name, _, _ := strings.Cut(arg, "=")
	return name == "-scorecard" || name == "--scorecard"
}

func runScorecard(args []string, out io.Writer) error {
	_, path, inline := strings.Cut(args[0], "=")
	if !inline && len(args) == 2 {
		path = args[1]
	} else if !inline || len(args) != 1 {
		return errScorecardUsage
	}
	abs, err := filepath.Abs(path)
	if err != nil || strings.HasPrefix(path, "-") || strings.Contains(path, "://") || filepath.Ext(path) != ".json" ||
		strings.Contains(strings.ToLower(path), "sealed-holdout-") || strings.Contains(strings.ToLower(abs), "sealed-holdout-") {
		return errScorecardUsage
	}
	// Reject traversal before using the cleaned path, and pin all path
	// components without following links, including directory aliases.
	for part := range strings.SplitSeq(path, "/") {
		if part == ".." {
			return errScorecardUsage
		}
	}
	fd, err := unix.Openat2(unix.AT_FDCWD, abs, &unix.OpenHow{
		Flags:   unix.O_RDONLY | unix.O_CLOEXEC | unix.O_NONBLOCK | unix.O_NOCTTY,
		Resolve: unix.RESOLVE_NO_SYMLINKS,
	})
	if err != nil {
		return errScorecardUsage
	}
	f := os.NewFile(uintptr(fd), "synthetic scorecard")
	defer func() { _ = f.Close() }()
	var info unix.Stat_t
	if unix.Fstat(fd, &info) != nil || info.Mode&unix.S_IFMT != unix.S_IFREG || info.Nlink != 1 ||
		info.Size < 1 || info.Size > metrics.ScorecardLimit {
		return errScorecardUsage
	}
	raw, err := io.ReadAll(io.LimitReader(f, info.Size+1))
	if err != nil || int64(len(raw)) != info.Size {
		return errScorecardUsage
	}
	report, err := metrics.ComputeScorecard(raw)
	if err != nil {
		return err
	}
	return json.NewEncoder(out).Encode(report)
}
