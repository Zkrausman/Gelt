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
	"time"

	"gelt/internal/barbell500"
)

// Reconstruct the pinned, entirely invented weekend fixture from Batch 39.
func weeklyFixture(spot bool) barbell500.Tape {
	tape := manifestFixture(spot)
	for symbol, series := range tape.Bars {
		for i, ts := range tape.Sessions {
			o, c := "100", "100"
			switch time.Unix(ts, 0).UTC().Format(time.DateOnly) + " " + symbol {
			case "2023-04-28 GLD", "2023-04-30 BTC/USD":
				c = "110"
			case "2023-05-05 GLD", "2023-05-05 BTC/USD":
				o, c = "70", "120"
			case "2023-05-06 BTC/USD":
				o, c = "150", "150"
			case "2023-05-07 BTC/USD":
				o, c = "160", "160"
			case "2023-05-08 GLD":
				o = "140"
			}
			series[i] = []string{o, c}
		}
	}
	return tape
}

func TestWeeklyCLI(t *testing.T) {
	t.Parallel()
	dir, err := os.MkdirTemp("/tmp", "gelt-trainval-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	args := []string{weeklyFlag, "-etf-tape", "", "-coinbase-crypto-tape", "", "-alpaca-crypto-tape", ""}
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
	// The pinned weekend crash exits immediately, one day before the
	// original Batch 39 control. Reject the discrepancy without a report.
	if _, err := barbell500.WeeklyCadenceScreen(args[2], args[4], args[6]); !errors.Is(err, barbell500.ErrWeeklyParity) {
		t.Fatal("expected exact parity refusal", err)
	}
	runManifest(t, 2, args...)
	for _, bad := range [][]string{args[:5], append(slices.Clone(args), "-day", "tue"), append(slices.Clone(args[:5]), "-etf-tape", args[6]),
		{"bad", weeklyFlag, "bad", "bad"}, {"--weekly-cadence-screen=true"}, append(slices.Clone(args[:6]), args[4])} {
		if !weeklyRequested(bad) || weeklyCadence(bad) != 2 {
			t.Fatal("accepted malformed request", bad)
		}
	}
	for _, i := range []int{2, 4, 6} {
		tape := weeklyFixture(i != 2)
		last := len(tape.Sessions) - 1
		for _, ts := range []int64{1757548800, 1757635200} {
			tape.Sessions[last] = ts
			writeFixture(t, args[i], tape)
			if _, err := barbell500.WeeklyCadenceScreen(args[2], args[4], args[6]); err == nil || errors.Is(err, barbell500.ErrWeeklyParity) {
				t.Fatal("invalid calendar reached scoring", err)
			}
			runManifest(t, 2, args...)
		}
		writeFixture(t, args[i], weeklyFixture(i != 2))
	}
}
