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
)

func TestBarbellLifecycleSignedVar(t *testing.T) {
	for _, tc := range []struct{ exit, state, action, reason string }{
		{"110", "SHADOW", "OBSERVE", ""},
		{"100", "DEMOTED", "DEMOTED_TO_SHADOW", "DRAWDOWN_DECAY"},
		{"50", "DEMOTED", "DEMOTED_TO_SHADOW", "HARD_BREAKER"},
	} {
		input, now := signedForwardInputs(t, tc.exit)
		for _, plan := range []string{"120d", "lowvol"} {
			dir := collectorScratch(t)
			flag := "-strategy=" + plan + "-signedvar"
			forward := slices.Concat([]string{"-op", barbellForwardOp, "-out", dir, flag}, input)
			for _, flags := range [][]string{forward, append(forward, "-invvol")} {
				if err := simulateBarbellForward(flags, io.Discard, now); err != nil {
					t.Fatal(err)
				}
			}
			args := slices.Concat([]string{"-op", barbellLifecycleOp, "-receipts", dir}, input)
			var out bytes.Buffer
			if err := evalBarbellLifecycle(append(args, flag), &out, now); err != nil {
				t.Fatal(err)
			}
			var audit barbellAudit
			if json.Unmarshal(out.Bytes(), &audit) != nil || len(audit.Books) != 2 || !audit.Tier3Locked ||
				audit.Route != "ROUTE_SHADOW_ONLY" || audit.Qualification != "NOT_QUALIFIED" {
				t.Fatal(out.String())
			}
			for i, suffix := range []string{".forward.json", ".invvol.forward.json"} {
				b := audit.Books[i]
				name := "barbell." + plan + ".signedvar" + suffix
				raw, err := os.ReadFile(filepath.Clean(filepath.Join(dir, name)))
				if err != nil || b.ReceiptSHA != fmt.Sprintf("%x", sha256.Sum256(raw)) || !b.Verified ||
					b.Mode != []string{"fixed", "invvol"}[i] || !b.Tier3Locked || b.Route != audit.Route ||
					b.Qualification != audit.Qualification || b.Action != tc.action || b.State != tc.state ||
					tc.reason == "" && len(b.Transitions) != 0 ||
					tc.reason != "" && (len(b.Transitions) != 1 || b.Transitions[0].Reason != tc.reason) {
					t.Fatal(plan, tc, b, err)
				}
			}
			if tc.exit != "110" {
				continue
			}
			reject := func(flags ...string) {
				t.Helper()
				var bad bytes.Buffer
				if err := evalBarbellLifecycle(slices.Concat(args, flags), &bad, now); err == nil || bad.Len() != 0 {
					t.Fatal("accepted mismatched evidence or strategy", flags)
				}
			}
			reject()
			reject("-strategy=" + plan)
			reject(flag, flag)
			name := "barbell." + plan + ".signedvar.invvol.forward.json"
			raw, err := os.ReadFile(filepath.Clean(filepath.Join(dir, name)))
			var r barbellReceipt
			if err != nil || json.Unmarshal(raw, &r) != nil {
				t.Fatal(err)
			}
			for _, mutate := range []func(*barbellReceipt){
				func(r *barbellReceipt) { r.Strategy = "barbell500-" + plan + "-volcap-invvol" },
				func(r *barbellReceipt) { r.DrawdownEpisodes = "" },
				func(r *barbellReceipt) { r.CryptoHeld = "ETH/USD" },
				func(r *barbellReceipt) {
					rows, err := r.episodes()
					if err != nil || len(rows) != 1 {
						t.Fatal(err)
					}
					// Valid interval and depth, but a different recovery date.
					rows[0].DurationSessions++
					rows[0].RecoveryDate = r.CryptoFirstDate.AddDate(0, 0, 58).Format("2006-01-02")
					r.DrawdownEpisodes = episodeList(forwardJSON(t, rows))
					if _, err := r.episodes(); err != nil {
						t.Fatal(err)
					}
				},
			} {
				modified := r
				mutate(&modified)
				digestFixture(t, dir, name, forwardJSON(t, modified))
				reject(flag)
			}
		}
	}
}
