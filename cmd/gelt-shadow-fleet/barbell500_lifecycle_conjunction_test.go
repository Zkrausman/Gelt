//go:build linux

package main

import (
	"bytes"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func TestBarbellLifecycleConjunction(t *testing.T) {
	for _, tc := range []struct{ exit, state, action, reason string }{
		{"110", "SHADOW", "OBSERVE", ""},
		{"100", "DEMOTED", "DEMOTED_TO_SHADOW", "DRAWDOWN_DECAY"},
		{"50", "DEMOTED", "DEMOTED_TO_SHADOW", "HARD_BREAKER"},
	} {
		input, now := conjunctionInputs(t, tc.exit)
		for _, plan := range []string{"120d", "lowvol"} {
			dir := collectorScratch(t)
			flag := "-strategy=" + plan + "-conjunction"
			forward := slices.Concat([]string{"-op", barbellForwardOp, "-out", dir, flag}, input)
			for _, flags := range [][]string{forward, append(forward, "-invvol")} {
				if err := simulateBarbellForward(flags, io.Discard, now); err != nil {
					t.Fatal(err)
				}
			}
			base := slices.Concat([]string{"-op", barbellLifecycleOp, "-receipts", dir}, input)
			var buf bytes.Buffer
			var audit barbellAudit
			if err := evalBarbellLifecycle(append(base, flag), &buf, now); err != nil ||
				json.Unmarshal(buf.Bytes(), &audit) != nil || !audit.Tier3Locked || audit.Route != "ROUTE_SHADOW_ONLY" ||
				audit.Qualification != "NOT_QUALIFIED" || len(audit.Books) != 2 {
				t.Fatal(err, buf.String())
			}
			for i, suffix := range []string{".forward.json", ".invvol.forward.json"} {
				b := audit.Books[i]
				name := "barbell." + plan + ".conjunction" + suffix
				raw, err := os.ReadFile(filepath.Clean(filepath.Join(dir, name)))
				if err != nil || b.ReceiptSHA != qualificationDigest(raw) || !b.Verified || b.Mode != []string{"fixed", "invvol"}[i] ||
					!b.Tier3Locked || b.Route != audit.Route || b.Qualification != audit.Qualification ||
					b.Action != tc.action || b.State != tc.state || tc.reason == "" && len(b.Transitions) != 0 ||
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
				if err := evalBarbellLifecycle(slices.Concat(base, flags), &bad, now); err == nil || bad.Len() != 0 {
					t.Fatal("accepted mismatched evidence", flags)
				}
			}
			reject("-strategy=" + plan + "-signedvar")
			reject(flag, flag)
			name := "barbell." + plan + ".conjunction.invvol.forward.json"
			raw, err := os.ReadFile(filepath.Clean(filepath.Join(dir, name)))
			var r barbellReceipt
			if err != nil || json.Unmarshal(raw, &r) != nil {
				t.Fatal(err)
			}
			for _, change := range []func(*barbellReceipt){
				func(r *barbellReceipt) { r.Strategy = "barbell500-" + plan + "-signedvar-invvol" },
				func(r *barbellReceipt) { r.CryptoHeld = "ETH/USD" },
				func(r *barbellReceipt) { r.DrawdownEpisodes = "" },
			} {
				modified := r
				change(&modified)
				digestFixture(t, dir, name, forwardJSON(t, modified))
				reject(flag)
			}
		}
	}
}
