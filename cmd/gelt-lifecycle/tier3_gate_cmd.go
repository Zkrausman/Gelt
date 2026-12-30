package main

import (
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"syscall"

	"gelt/pkg/risk"
)

var errTier3Usage = errors.New("expected standalone --audit-tier3-readiness with a local synthetic JSON file")

func tier3Args(args []string) bool {
	for _, arg := range args {
		name, _, _ := strings.Cut(arg, "=")
		if name == "-audit-tier3-readiness" || name == "--audit-tier3-readiness" {
			return true
		}
	}
	return false
}

func auditTier3(args []string, out io.Writer) error {
	_, path, inline := strings.Cut(args[0], "=")
	if inline && len(args) != 1 || !inline && len(args) > 2 {
		return errTier3Usage
	}
	if !inline && len(args) == 2 {
		path = args[1]
	}
	if strings.HasPrefix(path, "-") {
		return errTier3Usage
	}
	return json.NewEncoder(out).Encode(risk.EvaluateTier3Readiness(tier3Fixture(path)))
}

// Missing, unsafe or unreadable evidence takes the same HOLD path as
// malformed JSON. Never print file names, read errors or input values.
func tier3Fixture(path string) []byte {
	dir, name := filepath.Split(path)
	if dir == "" {
		dir = "."
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil
	}
	defer func() { _ = root.Close() }()
	info, err := root.Lstat(name)
	if err != nil || !info.Mode().IsRegular() || info.Size() <= 0 || info.Size() > risk.Tier3FixtureLimit {
		return nil
	}
	return readTier3Fixture(root, name, info)
}

func readTier3Fixture(root *os.Root, name string, info os.FileInfo) []byte {
	// A FIFO or symlink may replace the file after Lstat. Never wait for
	// a writer or follow a replacement before checking the descriptor.
	const flags = os.O_RDONLY | syscall.O_NOFOLLOW | syscall.O_NONBLOCK
	f, err := root.OpenFile(name, flags, 0)
	if err != nil {
		return nil
	}
	actual, err := f.Stat()
	if err != nil || !actual.Mode().IsRegular() || !os.SameFile(info, actual) {
		_ = f.Close()
		return nil
	}
	raw, err := io.ReadAll(io.LimitReader(f, risk.Tier3FixtureLimit+1))
	if closeErr := f.Close(); err != nil || closeErr != nil || int64(len(raw)) != info.Size() {
		return nil
	}
	return raw
}
