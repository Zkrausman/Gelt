//go:build linux

package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"gelt/internal/money"
	"gelt/internal/options"
)

func replayFlags(dir string) []string {
	return []string{"-op", optionsReplayOp, "-dir", dir, "-root", "SPY", "-spot", "101", "-cash", "250", "-fee", "0.65", "-close-dte", "2"}
}

func writeReplayDay(t *testing.T, dir string, dte int, clock string) string {
	t.Helper()
	day := time.Date(2025, 2, 21-dte, 0, 0, 0, 0, time.UTC).Format(time.DateOnly)
	stamp := day + "T" + clock + "Z"
	long := chainQuote{"SPY250221C00100000", "4", "4.5", stamp}
	switch dte {
	case 15:
		long.Bid, long.Ask = "3", "3.474"
	case 8:
		long.Bid, long.Ask = "3.5", "4"
	case 1:
		long.Bid, long.Ask = "1.1", "1.2"
	}
	record := chainRecord{day, "indicative", []chainQuote{
		long, {"SPY250221C00105000", "1", "1.1", stamp},
	}}
	raw, err := json.Marshal(record)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, fmt.Sprintf("%x.json", sha256.Sum256(raw)))
	if err := os.WriteFile(path, raw, 0600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestOptionsReplayCLI(t *testing.T) {
	dir := collectorScratch(t)
	for dte := 1; dte <= 15; dte++ {
		writeReplayDay(t, dir, dte, "00:00:00")
	}
	args := replayFlags(dir)
	raw := runOperatorCLI(t, 0, args...)
	var receipt struct {
		Feed string `json:"feed"`
		options.SnapshotReplay
	}
	if err := json.Unmarshal(raw, &receipt); err != nil || receipt.Feed != "indicative" || !receipt.Tier3Locked ||
		receipt.Route != "ROUTE_SHADOW_ONLY" || receipt.OptionsLiveUnlockUSD != "2500.00" || receipt.CloseDTE != 2 || len(receipt.Marks) != 15 {
		t.Fatal(string(raw), err)
	}
	for i, mark := range receipt.Marks {
		if mark.At != time.Date(2025, 2, 6+i, 0, 0, 0, 0, time.UTC) || (i < 13) != (mark.Book.Remaining == 1) {
			t.Fatal(mark)
		}
	}
	m := receipt.Marks
	if m[0].Book.Debit != money.MustParse("247.4") || m[7].Book.Unrealized != money.MustParse("-7.4") ||
		m[13].Book.Remaining != 0 || m[13].Book.Fees != money.MustParse("2.6") || m[13].Book.Realized != money.Int(40) ||
		m[13].Book != m[14].Book {
		t.Fatal(receipt)
	}
	want, err := json.Marshal(receipt)
	if err != nil || !bytes.Equal(raw, append(want, '\n')) || !bytes.Equal(raw, runOperatorCLI(t, 0, append(args[2:], "--op="+optionsReplayOp)...)) {
		t.Fatal("noncanonical receipt", err)
	}
	if files, err := os.ReadDir(dir); err != nil || len(files) != 15 {
		t.Fatal("changed inventory", err)
	}
}

func refuseOptionsReplay(t *testing.T, args ...string) {
	t.Helper()
	var out bytes.Buffer
	if err := replayOptionsSnapshots(args, &out); err == nil || out.Len() != 0 {
		t.Fatalf("accepted %v: %s", args, out.String())
	}
}

func TestOptionsReplayArguments(t *testing.T) {
	dir := collectorScratch(t)
	writeReplayDay(t, dir, 15, "00:00:00")
	writeReplayDay(t, dir, 14, "00:00:00")
	for key, bad := range map[string][]string{
		"-root": {"spy", "XYZ"}, "-spot": {"NaN", "0"}, "-cash": {"1/2", "0", "249.99999999999999"},
		"-fee": {"-1", "no", "0.6500000000000001"}, "-close-dte": {"1", "45", "2.0"},
	} {
		for _, value := range bad {
			args := replayFlags(dir)
			for i, arg := range args {
				if arg == key {
					args[i+1] = value
				}
			}
			refuseOptionsReplay(t, args...)
		}
	}
	for _, extra := range [][]string{{"-op", "collect-options"}, {"-env-file", "unused"}, {"-mode", "live-forward"}, {"-watch-file", "unused"}, {"-fee", "0"}} {
		if raw := runOperatorCLI(t, 1, append(replayFlags(dir), extra...)...); len(raw) != 0 {
			t.Fatal(string(raw))
		}
	}
}

func TestOptionsReplayDirectoryOrder(t *testing.T) {
	dir := collectorScratch(t)
	// Both valid consecutive captures have midnight quotes. The later
	// date sorts first by digest, regardless of filesystem enumeration.
	write := func(day, ask string) string {
		t.Helper()
		stamp := day + "T00:00:00Z"
		raw, err := json.Marshal(chainRecord{day, "indicative", []chainQuote{
			{"SPY250221C00100000", "3", ask, stamp}, {"SPY250221C00105000", "1", "1.1", stamp},
		}})
		if err != nil {
			t.Fatal(err)
		}
		path := filepath.Join(dir, fmt.Sprintf("%x.json", sha256.Sum256(raw)))
		if err := os.WriteFile(path, raw, 0600); err != nil {
			t.Fatal(err)
		}
		return filepath.Base(path)
	}
	later := write("2025-02-07", "3.1")
	earlier := write("2025-02-06", "3.1")
	if earlier <= later {
		t.Fatal("fixture must reverse filename order")
	}
	var r options.SnapshotReplay
	if err := json.Unmarshal(runOperatorCLI(t, 0, replayFlags(dir)...), &r); err != nil || len(r.Marks) != 2 ||
		r.Marks[0].Name != earlier || r.Marks[1].Name != later {
		t.Fatal(r, err)
	}
	records, err := loadOptionsSnapshots(dir)
	if err != nil || len(records) != 2 {
		t.Fatal(err)
	}
	records[0], records[1] = records[1], records[0]
	if consecutiveSnapshots(records) {
		t.Fatal("accepted reversed replay sequence")
	}
	write("2025-02-07", "3.2")
	if raw := runOperatorCLI(t, 1, replayFlags(dir)...); len(raw) != 0 {
		t.Fatal("accepted duplicate date")
	}
}

func TestOptionsReplayDates(t *testing.T) {
	for _, tc := range []struct {
		name  string
		dte   int
		clock string
	}{
		{"gap", 13, "00:00:00"},
		{"future", 14, "00:00:00.000000001"}, {"daytime", 14, "15:00:00"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := collectorScratch(t)
			writeReplayDay(t, dir, 15, "00:00:00")
			writeReplayDay(t, dir, tc.dte, tc.clock)
			if raw := runOperatorCLI(t, 1, replayFlags(dir)...); len(raw) != 0 {
				t.Fatal(string(raw))
			}
		})
	}
}

func TestOptionsReplayPrivateInventory(t *testing.T) {
	dir := collectorScratch(t)
	refuseOptionsReplay(t, replayFlags(dir)...)
	writeReplayDay(t, dir, 15, "00:00:00")
	refuseOptionsReplay(t, replayFlags(dir)...)
	second := writeReplayDay(t, dir, 14, "00:00:00")
	if err := replayOptionsSnapshots(replayFlags(dir), &bytes.Buffer{}); err != nil {
		t.Fatal(err)
	}
	alias := filepath.Join(collectorScratch(t), "alias")
	if err := os.Symlink(dir, alias); err != nil {
		t.Fatal(err)
	}
	refuseOptionsReplay(t, replayFlags(alias)...)
	for _, path := range []string{dir, second} {
		info, err := os.Stat(path)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.Chmod(path, info.Mode()|0040); err != nil {
			t.Fatal(err)
		}
		refuseOptionsReplay(t, replayFlags(dir)...)
		if err := os.Chmod(path, info.Mode()); err != nil {
			t.Fatal(err)
		}
	}
	target := filepath.Join(collectorScratch(t), "target")
	if err := os.Rename(second, target); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, second); err != nil {
		t.Fatal(err)
	}
	refuseOptionsReplay(t, replayFlags(dir)...)

	parent := collectorScratch(t)
	child := filepath.Join(parent, "captures")
	if err := os.Mkdir(child, 0700); err != nil {
		t.Fatal(err)
	}
	writeReplayDay(t, child, 15, "00:00:00")
	writeReplayDay(t, child, 14, "00:00:00")
	if err := os.WriteFile(filepath.Join(parent, ".git"), []byte("gitdir: elsewhere"), 0600); err != nil {
		t.Fatal(err)
	}
	refuseOptionsReplay(t, replayFlags(child)...)

	many := collectorScratch(t)
	for i := 0; i < 257; i++ {
		if err := os.WriteFile(filepath.Join(many, fmt.Sprintf("%064x.json", i)), []byte("{}"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	refuseOptionsReplay(t, replayFlags(many)...)
	for _, name := range []string{"bad.json", strings.Repeat("f", 64) + ".json"} {
		bad := collectorScratch(t)
		writeReplayDay(t, bad, 15, "00:00:00")
		valid := writeReplayDay(t, bad, 14, "00:00:00")
		if err := os.Rename(valid, filepath.Join(bad, name)); err != nil {
			t.Fatal(err)
		}
		refuseOptionsReplay(t, replayFlags(bad)...)
	}
	bad := collectorScratch(t)
	writeReplayDay(t, bad, 15, "00:00:00")
	raw := []byte("{")
	if err := os.WriteFile(filepath.Join(bad, fmt.Sprintf("%x.json", sha256.Sum256(raw))), raw, 0600); err != nil {
		t.Fatal(err)
	}
	refuseOptionsReplay(t, replayFlags(bad)...)
}
