package main

import (
	"encoding/json"
	"errors"
	"io"
	"os"
	"strings"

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
	if !tier3Args(args[:1]) || inline && len(args) != 1 || !inline && len(args) > 2 {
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
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() || info.Size() <= 0 || info.Size() > risk.Tier3FixtureLimit {
		return nil
	}
	f, err := os.Open(path) // #nosec G304 -- explicit, bounded local synthetic fixture.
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
