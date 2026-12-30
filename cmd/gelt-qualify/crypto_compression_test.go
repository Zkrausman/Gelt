//go:build legacy_batches

package main

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"slices"
	"testing"

	"gelt/internal/barbell500"
)

func TestCompressionCLI(t *testing.T) {
	t.Parallel()
	dir, err := os.MkdirTemp("/tmp", "gelt-trainval-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	args := []string{compressionFlag, "-etf-tape", "", "-coinbase-crypto-tape", "", "-alpaca-crypto-tape", ""}
	for k, name := range []string{"macro", "coinbase", "alpaca"} {
		tape := weeklyFixture(k != 0)
		raw, err := json.Marshal(tape)
		if err != nil {
			t.Fatal(err)
		}
		path := fmt.Sprintf("%s/%s-%x.json", dir, name, sha256.Sum256(raw))
		writeFixture(t, path, tape)
		args[2*k+2] = path
	}
	// The pinned synthetic weekend crash forces earlier liquidation
	// than the frozen replay. Refuse the entire comparison.
	if _, err := barbell500.CryptoCompressionScreen(args[2], args[4], args[6]); !errors.Is(err, barbell500.ErrCompressionParity) {
		t.Fatal("expected parity refusal", err)
	}
	runManifest(t, 2, args...)
	for _, bad := range [][]string{args[:5], append(slices.Clone(args), "-window", "10"),
		append(slices.Clone(args[:5]), "-etf-tape", args[6]), {"bad", compressionFlag, "bad", "bad"},
		{"--crypto-compression-screen=true"}, append(slices.Clone(args[:6]), args[4])} {
		if !compressionRequested(bad) || cryptoCompression(bad) != 2 {
			t.Fatal("malformed request", bad)
		}
	}
	for _, k := range []int{2, 4, 6} {
		tape := weeklyFixture(k != 2)
		tape.Sessions[len(tape.Sessions)-1] = 1757548800
		writeFixture(t, args[k], tape)
		if _, err := barbell500.CryptoCompressionScreen(args[2], args[4], args[6]); err == nil || errors.Is(err, barbell500.ErrCompressionParity) {
			t.Fatal("late calendar reached scoring", k, err)
		}
		runManifest(t, 2, args...)
		writeFixture(t, args[k], weeklyFixture(k != 2))
	}
}
