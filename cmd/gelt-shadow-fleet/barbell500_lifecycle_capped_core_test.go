//go:build linux

package main

import (
	"bytes"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"gelt/internal/money"
)

func TestBarbellLifecycleCappedCore(t *testing.T) {
	for _, tc := range []struct{ exit, state, action, reason string }{
		{"110", "SHADOW", "OBSERVE", ""},
		{"100", "DEMOTED", "DEMOTED_TO_SHADOW", "DRAWDOWN_DECAY"},
		{"50", "DEMOTED", "DEMOTED_TO_SHADOW", "HARD_BREAKER"},
	} {
		input, now := conjunctionInputs(t, tc.exit)
		if tc.exit == "110" {
			input, now, _ = cappedInputs(t)
		}
		dir := collectorScratch(t)
		forward := slices.Concat([]string{"-op", barbellForwardOp, "-out", dir, cappedFlag}, input)
		for _, args := range [][]string{forward, append(forward, "-invvol")} {
			if err := simulateBarbellForward(args, io.Discard, now); err != nil {
				t.Fatal(err)
			}
		}
		base := slices.Concat([]string{"-op", barbellLifecycleOp, "-receipts", dir}, input)
		var buf bytes.Buffer
		var audit barbellAudit
		if err := evalBarbellLifecycle(append(base, cappedFlag), &buf, now); err != nil ||
			json.Unmarshal(buf.Bytes(), &audit) != nil || !audit.Tier3Locked || audit.Route != "ROUTE_SHADOW_ONLY" ||
			audit.Qualification != "NOT_QUALIFIED" || len(audit.Books) != 2 {
			t.Fatal(err, buf.String())
		}
		var fixed barbellReceipt
		for i, name := range []string{"barbell.cappedcore.forward.json", "barbell.cappedcore.invvol.forward.json"} {
			b := audit.Books[i]
			raw, err := os.ReadFile(filepath.Clean(filepath.Join(dir, name)))
			if i == 0 && json.Unmarshal(raw, &fixed) != nil {
				t.Fatal("invalid fixed receipt")
			}
			if err != nil || b.ReceiptSHA != qualificationDigest(raw) || !b.Verified || b.Mode != []string{"fixed", "invvol"}[i] ||
				!b.Tier3Locked || b.Route != audit.Route || b.Qualification != audit.Qualification ||
				b.Action != tc.action || b.State != tc.state || tc.reason == "" && len(b.Transitions) != 0 ||
				tc.reason != "" && (len(b.Transitions) != 1 || b.Transitions[0].Reason != tc.reason) {
				t.Fatal(tc, b, err)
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
		reject()
		reject("-strategy=lowvol-conjunction")
		reject(cappedFlag, cappedFlag)
		name := "barbell.cappedcore.invvol.forward.json"
		raw, err := os.ReadFile(filepath.Clean(filepath.Join(dir, name)))
		var r barbellReceipt
		if err != nil || json.Unmarshal(raw, &r) != nil {
			t.Fatal(err)
		}
		for _, change := range []func(*barbellReceipt){
			func(r *barbellReceipt) { r.Strategy = "barbell500-lowvol-signedvar-volcap-invvol" },
			func(r *barbellReceipt) { r.Mode = "fixed" },
			func(r *barbellReceipt) { r.ETFSHA = strings.Repeat("a", 64) },
			func(r *barbellReceipt) { r.CryptoSHA = strings.Repeat("b", 64) },
			func(r *barbellReceipt) { r.DrawdownEpisodes = fixed.DrawdownEpisodes },
			func(r *barbellReceipt) { r.DrawdownEpisodes = "[]" },
			func(r *barbellReceipt) { r.DrawdownEpisodes = "" },
			func(r *barbellReceipt) { r.CryptoCap = r.ETFCap },
			func(r *barbellReceipt) { r.ETFCap, _ = money.NewWireDecimal(money.Int(300), 2) },
		} {
			modified := r
			change(&modified)
			digestFixture(t, dir, name, forwardJSON(t, modified))
			reject(cappedFlag)
		}
	}
}

func TestBarbellLifecycleCappedCorePreRoll(t *testing.T) {
	input, now, frames := cappedInputs(t)
	etf := forwardFixture(t, 130)
	for _, rows := range etf.Bars {
		for i := range rows {
			rows[i].Open, rows[i].Close = money.Int(100), money.Int(100)
		}
	}
	etf.Bars["GLD"][127].Close = money.Int(110)
	etf.Bars["GLD"][129].Open = money.Int(105)
	input[1] = digestFixture(t, collectorScratch(t), "macro.json", forwardJSON(t, etf))
	input[3] = digestFixture(t, collectorScratch(t), "short.json", forwardJSON(t, frames[len(frames)-6:]))
	dir := collectorScratch(t)
	args := slices.Concat([]string{"-op", barbellForwardOp, "-out", dir, "-json", cappedFlag}, input)
	for _, flags := range [][]string{args, append(args, "-invvol")} {
		var buf bytes.Buffer
		var r barbellReceipt
		if err := simulateBarbellForward(flags, &buf, now); err != nil || json.Unmarshal(buf.Bytes(), &r) != nil ||
			r.State != "active" || r.Equity.String() != "511.01" || r.BarsProcessed != 6 {
			t.Fatal(buf.String(), err)
		}
		if err := simulateBarbellForward(flags, io.Discard, now); err != nil {
			t.Fatal(err)
		}
	}
	lifecycle := slices.Concat([]string{"-op", barbellLifecycleOp, "-receipts", dir, cappedFlag}, input)
	if err := evalBarbellLifecycle(lifecycle, io.Discard, now); err != nil {
		t.Fatal(err)
	}
}
