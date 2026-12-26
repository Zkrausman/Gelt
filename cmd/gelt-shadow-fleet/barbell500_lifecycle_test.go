//go:build linux

package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

func lifecyclePair(t *testing.T, crash bool) ([]string, time.Time) {
	t.Helper()
	tape, frames, now := historyInputs736(t)
	if crash {
		b := &frames[90].Bars[0]
		b.O, b.H, b.L, b.C = "10", "10", "10", "10"
	}
	input, receipts := collectorScratch(t), collectorScratch(t)
	etf := digestFixture(t, input, "etf.json", historyETF736(t, tape, 34, 125))
	crypto := digestFixture(t, input, "crypto.json", forwardJSON(t, frames))
	args := []string{"-etf-tape", etf, "-crypto-tape", crypto}
	for _, inv := range []bool{false, true} {
		forward := append([]string{"-op", barbellForwardOp, "-out", receipts}, args...)
		if inv {
			forward = append(forward, "-invvol")
		}
		if err := simulateBarbellForward(forward, io.Discard, now); err != nil {
			t.Fatal(err)
		}
	}
	return append([]string{"--op=" + barbellLifecycleOp, "-receipts", receipts}, args...), now
}

func TestBarbellLifecycleAudit(t *testing.T) {
	for _, crash := range []bool{true, false} {
		args, now := lifecyclePair(t, crash)
		path := filepath.Join(collectorScratch(t), "audit.json")
		var stdout, repeat bytes.Buffer
		if err := evalBarbellLifecycle(append(args, "-out", path), &stdout, now); err != nil {
			t.Fatal(err)
		}
		if err := evalBarbellLifecycle(args, &repeat, now.Add(time.Hour)); err != nil || !bytes.Equal(stdout.Bytes(), repeat.Bytes()) {
			t.Fatal("non-deterministic result", err)
		}
		info, err := os.Lstat(path)
		if err != nil || info.Mode() != 0600 {
			t.Fatal(info, err)
		}
		raw, err := os.ReadFile(filepath.Clean(path))
		if err != nil || !bytes.Equal(stdout.Bytes(), raw) {
			t.Fatal("export mismatch", err)
		}
		var audit barbellAudit
		if json.Unmarshal(raw, &audit) != nil || audit.Schema != "gelt.barbell.lifecycle.v1" || !audit.Tier3Locked ||
			audit.Route != "ROUTE_SHADOW_ONLY" || audit.Qualification != "NOT_QUALIFIED" ||
			audit.AsOf != now.Truncate(24*time.Hour) || len(audit.Books) != 2 {
			t.Fatal(string(raw))
		}
		for i, name := range []string{fixedForwardName, inverseForwardName} {
			book := audit.Books[i]
			receipt, err := os.ReadFile(filepath.Clean(filepath.Join(args[2], name)))
			if err != nil || book.ReceiptSHA != fmt.Sprintf("%x", sha256.Sum256(receipt)) ||
				!book.Verified || book.Mode != []string{"fixed", "invvol"}[i] || !book.Tier3Locked ||
				book.Route != "ROUTE_SHADOW_ONLY" || book.Qualification != "NOT_QUALIFIED" {
				t.Fatal(book, err)
			}
			if crash && (book.State != "DEMOTED" || book.Action != "DEMOTED_TO_SHADOW" ||
				len(book.Transitions) == 0 || book.Transitions[len(book.Transitions)-1].Reason != "HARD_BREAKER") {
				t.Fatal("missed hard trip", book)
			}
			if !crash && (book.State != "SHADOW" || book.Action != "OBSERVE") {
				t.Fatal(book)
			}
		}
		stdout.Reset()
		if err := evalBarbellLifecycle(append(args, "-out", path), &stdout, now); err == nil || stdout.Len() != 0 {
			t.Fatal("replaced prior audit")
		}
		if after, err := os.ReadFile(filepath.Clean(path)); err != nil || !bytes.Equal(after, raw) {
			t.Fatal(err)
		}
	}
}

func TestBarbellLifecycleRefusal(t *testing.T) {
	args, now := lifecyclePair(t, false)
	dir := collectorScratch(t)
	export := filepath.Join(dir, "result.json")
	reject := func(a []string, at time.Time) {
		t.Helper()
		var out bytes.Buffer
		if err := evalBarbellLifecycle(slices.Concat(a, []string{"-out", export}), &out, at); err == nil || out.Len() != 0 {
			t.Fatal("accepted invalid evidence or flags", a, at)
		}
		if files, err := os.ReadDir(dir); err != nil || len(files) != 0 {
			t.Fatal("unexpected output", files, err)
		}
	}
	if err := evalBarbellLifecycle(args, io.Discard, now); err != nil {
		t.Fatal("invalid positive control", err)
	}
	reject(args, now.AddDate(0, 0, 1))
	reject(args, now.AddDate(0, 0, -1))
	reject(args[:len(args)-2], now)
	for _, extra := range [][]string{{"-paper"}, {"-op", "collect-bars"}, {"-receipts", args[2]}, {"-out", export}, {"--"}, {"-as-of", "2025-07-05"}, {"-verified"}, {"extra"}} {
		reject(append(args, extra...), now)
	}
	for _, extra := range [][]string{{"-mode=live-forward"}, {"-op=collect-bars"}, {"-watch-file=bad"}, {"-paper"}} {
		if out := runOperatorCLI(t, 1, append(args, extra...)...); len(out) != 0 {
			t.Fatal(string(out))
		}
	}
	for _, path := range []string{"relative.json", filepath.Join(dir, ".hidden.json"), args[4]} {
		if err := evalBarbellLifecycle(append(args, "-out", path), io.Discard, now); err == nil {
			t.Fatal(path)
		}
	}
	link := filepath.Join(dir, "alias.json")
	if err := os.Symlink(args[4], link); err != nil {
		t.Fatal(err)
	}
	if err := evalBarbellLifecycle(append(args, "-out", link), io.Discard, now); err == nil {
		t.Fatal("followed symlink")
	}
	if err := os.Remove(link); err != nil {
		t.Fatal(err)
	}

	path := filepath.Join(args[2], inverseForwardName)
	raw, err := os.ReadFile(filepath.Clean(path))
	if err != nil {
		t.Fatal(err)
	}
	var r barbellReceipt
	if json.Unmarshal(raw, &r) != nil || r.DrawdownEpisodes == "" || r.DrawdownEpisodes == "[]" {
		t.Fatal("missing control episodes")
	}
	for name, mutate := range map[string]func(*barbellReceipt){
		"missing episodes": func(r *barbellReceipt) { r.DrawdownEpisodes = "" },
		"unlocked":         func(r *barbellReceipt) { r.Tier3Locked = false },
		"route":            func(r *barbellReceipt) { r.Route = "ROUTE_PAPER" },
		"unbound":          func(r *barbellReceipt) { r.CryptoSHA = strings.Repeat("0", 64) },
		"forged breaker":   func(r *barbellReceipt) { r.State = "breaker_halted"; r.BreakerTrips = 1 },
	} {
		t.Run(name, func(t *testing.T) {
			modified := r
			mutate(&modified)
			digestFixture(t, args[2], inverseForwardName, forwardJSON(t, modified))
			reject(args, now)
		})
	}
	digestFixture(t, args[2], inverseForwardName, raw)
	// Whitespace preserves ETF semantics but changes its pinned bytes.
	etfRaw, err := os.ReadFile(filepath.Clean(args[4]))
	if err != nil {
		t.Fatal(err)
	}
	digestFixture(t, filepath.Dir(args[4]), "etf.json", append(etfRaw, '\n'))
	reject(args, now)
	digestFixture(t, filepath.Dir(args[4]), "etf.json", etfRaw)
	if err := evalBarbellLifecycle(args, io.Discard, now); err != nil {
		t.Fatal("control failed", err)
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	reject(args, now)
}
