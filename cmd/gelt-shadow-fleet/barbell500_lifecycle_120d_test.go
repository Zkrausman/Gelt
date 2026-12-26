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
	"testing"
	"time"
)

func lifecycle120d(t *testing.T, crash bool) ([]string, time.Time) {
	t.Helper()
	input, now := inputs120d(t, crash)
	dir := collectorScratch(t)
	forward := slices.Concat([]string{"-op", barbellForwardOp, "-out", dir, "-strategy=120d"}, input)
	for _, flags := range [][]string{forward, append(forward, "-invvol")} {
		if err := simulateBarbellForward(flags, io.Discard, now); err != nil {
			t.Fatal(err)
		}
	}
	return slices.Concat([]string{"-op", barbellLifecycleOp, "-receipts", dir}, input), now
}

func TestBarbellLifecycle120d(t *testing.T) {
	for _, crash := range []bool{false, true} {
		args, now := lifecycle120d(t, crash)
		var stdout bytes.Buffer
		if err := evalBarbellLifecycle(append(args, "-strategy", "120d"), &stdout, now); err != nil {
			t.Fatal(err)
		}
		var audit barbellAudit
		if json.Unmarshal(stdout.Bytes(), &audit) != nil || len(audit.Books) != 2 || !audit.Tier3Locked ||
			audit.Route != "ROUTE_SHADOW_ONLY" || audit.Qualification != "NOT_QUALIFIED" {
			t.Fatal(stdout.String())
		}
		want := []string{"DRAWDOWN_DECAY", "PEAK_RECOVERED", "COOLDOWN_COMPLETE"}
		action, state := "OBSERVE", "SHADOW"
		if crash {
			want = append(want, "HARD_BREAKER")
			action, state = "DEMOTED_TO_SHADOW", "DEMOTED"
		}
		for i, name := range []string{"barbell.120d.forward.json", "barbell.120d.invvol.forward.json"} {
			b := audit.Books[i]
			raw, err := os.ReadFile(filepath.Clean(filepath.Join(args[3], name)))
			if err != nil || b.ReceiptSHA != fmt.Sprintf("%x", sha256.Sum256(raw)) || b.Mode != []string{"fixed", "invvol"}[i] ||
				!b.Verified || !b.Tier3Locked || b.Route != audit.Route || b.Qualification != audit.Qualification ||
				b.Action != action || b.State != state || len(b.Transitions) != len(want) {
				t.Fatal(b, err)
			}
			for j, reason := range want {
				if b.Transitions[j].Reason != reason {
					t.Fatal(b.Transitions)
				}
			}
		}
	}
}

func TestBarbellLifecycle120dRefusals(t *testing.T) {
	args, now := lifecycle120d(t, false)
	reject := func(flags ...string) {
		t.Helper()
		var buf bytes.Buffer
		if err := evalBarbellLifecycle(slices.Concat(args, flags), &buf, now); err == nil || buf.Len() != 0 {
			t.Fatal("accepted invalid pair or flags", flags)
		}
	}
	reject()
	reject("-strategy=lowvol")
	reject("-strategy=120d", "-strategy=120d")
	reject("-strategy=other")
	reject("-strategy=")
	const name = "barbell.120d.invvol.forward.json"
	dir := args[3]
	raw, err := os.ReadFile(filepath.Clean(filepath.Join(dir, name)))
	var r barbellReceipt
	if err != nil || json.Unmarshal(raw, &r) != nil {
		t.Fatal(err)
	}
	for _, mutate := range []func(*barbellReceipt){
		func(r *barbellReceipt) { r.Strategy = "barbell500-volcap-lowvol-invvol" },
		func(r *barbellReceipt) { r.Mode = "fixed" },
		func(r *barbellReceipt) { r.Tier3Locked = false },
		func(r *barbellReceipt) { r.CryptoSHA = r.ETFSHA },
		func(r *barbellReceipt) { r.ETFHeld = "SMH" },
		func(r *barbellReceipt) { r.DrawdownEpisodes = "" },
		func(r *barbellReceipt) {
			// Keep every exact value and the worst loss intact. A forged
			// recovery date can only be detected by replaying the marks.
			rows, err := r.episodes()
			if err != nil || len(rows) < 2 {
				t.Fatal(err)
			}
			rows[1].DurationSessions--
			rows[1].RecoveryDate = r.CryptoFirstDate.AddDate(0, 0, 70).Format(time.DateOnly)
			r.DrawdownEpisodes = episodeList(forwardJSON(t, rows))
			if _, err := r.episodes(); err != nil {
				t.Fatal("forged episode must be structurally valid", err)
			}
		},
	} {
		modified := r
		mutate(&modified)
		digestFixture(t, dir, name, forwardJSON(t, modified))
		reject("-strategy=120d")
	}
	digestFixture(t, dir, name, raw)
	if err := evalBarbellLifecycle(append(args, "-strategy=120d"), io.Discard, now); err != nil {
		t.Fatal(err)
	}
	legacy, at := lifecyclePair(t, false)
	var a, b bytes.Buffer
	if evalBarbellLifecycle(legacy, &a, at) != nil || evalBarbellLifecycle(append(legacy, "-strategy=lowvol"), &b, at) != nil ||
		!bytes.Equal(a.Bytes(), b.Bytes()) {
		t.Fatal("changed default lifecycle bytes")
	}
	args, now = legacy, at
	reject("-strategy=120d")
}
