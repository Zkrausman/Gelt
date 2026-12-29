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

	"gelt/internal/money"
)

func digestOutput818(t *testing.T, root string, now time.Time, format string, flags ...string) []byte {
	t.Helper()
	var out bytes.Buffer
	args := []string{"-op", "daily-digest", "-shadow-root", root, "-format", format}
	if err := dailyDigest(append(args, flags...), &out, now); err != nil {
		t.Fatal(err)
	}
	return out.Bytes()
}

func refuseDigest818(t *testing.T, root string, now time.Time) {
	t.Helper()
	for _, format := range []string{"json", "md"} {
		var out bytes.Buffer
		args := []string{"-op", "daily-digest", "-shadow-root", root, "-format", format}
		if err := dailyDigest(args, &out, now); err != errOperator || out.Len() != 0 {
			t.Fatalf("expected silent refusal for %s, got %v and %d bytes", format, err, out.Len())
		}
	}
}

// Generate all four books on the same synthetic inputs using the production
// writers. Exercise the two scheduled directories and the explicit v1 flag.
func books818(t *testing.T) (string, time.Time, string) {
	t.Helper()
	root := collectorScratch(t)
	input, now, _ := cappedInputs(t)
	dir, life := filepath.Join(root, "barbell-forward"), filepath.Join(root, "barbell-lifecycle")
	for _, path := range []string{dir, life} {
		if err := os.Mkdir(path, 0700); err != nil {
			t.Fatal(err)
		}
	}
	for _, strategy := range []string{"lowvol", cappedCoreSelector} {
		flags := append(slices.Clone(input), "-strategy", strategy)
		args := append([]string{"-op", barbellForwardOp, "-out", dir}, flags...)
		for _, call := range [][]string{args, append(args, "-invvol")} {
			if err := simulateBarbellForward(call, io.Discard, now); err != nil {
				t.Fatal(err)
			}
		}
		name := "barbell.lifecycle.json"
		if strategy == cappedCoreSelector {
			name = cappedLifecycleName
		}
		args = append([]string{"-op", barbellLifecycleOp, "-receipts", dir, "-out", filepath.Join(life, name)}, flags...)
		if err := evalBarbellLifecycle(args, io.Discard, now); err != nil {
			t.Fatal(err)
		}
	}
	return root, now, filepath.Join(life, "barbell.lifecycle.json")
}

func ledger818(t *testing.T, root, state string) []byte {
	t.Helper()
	input, dest := privateReplayDir(t), filepath.Join(root, "options-audit")
	if err := os.Mkdir(dest, 0700); err != nil {
		t.Fatal(err)
	}
	writeReplayDay(t, input, 15, "00:00:00")
	switch state {
	case "closed":
		for _, day := range []int{7, 10, 11, 12, 13, 14, 18, 19} {
			writeReplayDay(t, input, 21-day, "00:00:00")
		}
	case "open":
		writeReplayDay(t, input, 14, "00:00:00")
	case "hold":
		raw := forwardJSON(t, chainRecord{"2025-02-07", "indicative", []chainQuote{}})
		digestFixture(t, input, fmt.Sprintf("%x.json", sha256.Sum256(raw)), raw)
	default:
		t.Fatal(state)
	}
	var out bytes.Buffer
	err := optionsForwardLedger(forwardLedgerArgs(input, filepath.Join(dest, forwardLedgerName)), &out)
	if (err != nil) != (state == "hold") || out.Len() == 0 {
		t.Fatal(state, err)
	}
	return out.Bytes()
}

func TestDailyDigestCompanions(t *testing.T) {
	root, now, life := books818(t)
	ledger818(t, root, "closed")
	flags := []string{"-barbell-lifecycle-file", life}
	raw := digestOutput818(t, root, now, "json", flags...)
	md := digestOutput818(t, root, now, "md", flags...)
	if !bytes.Equal(raw, digestOutput818(t, root, now, "json", flags...)) ||
		!bytes.Equal(md, digestOutput818(t, root, now, "md", flags...)) {
		t.Fatal("non-deterministic digest")
	}
	var d morningDigest
	if err := json.Unmarshal(raw, &d); err != nil || d.Companions == nil || !d.Tier3Locked || d.Route != "ROUTE_SHADOW_ONLY" {
		t.Fatal(err, string(raw))
	}
	c := d.Companions
	for i, mode := range []string{"fixed", "invvol"} {
		for _, row := range []companionBook{c.V1[i], c.Capped[i]} {
			if row.CompanionMark == nil || row.Status != "NOT_QUALIFIED" || row.Mode != mode || row.Lifecycle == "absent" ||
				row.Lifecycle == "UNAVAILABLE" || !row.AsOf.Equal(now.Truncate(24*time.Hour)) {
				t.Fatal(row)
			}
		}
		if c.V1[i].Equity != d.Barbell[i].Equity || c.V1[i].Lifecycle != d.Lifecycle.Books[i].Action ||
			c.Capped[i].State != "active" || c.Capped[i].CryptoHeld != []string{"BTC/USD", ""}[i] || c.Capped[i].Lifecycle != "OBSERVE" {
			t.Fatal(string(raw))
		}
	}
	l := c.Ledger
	if l.LedgerTotals == nil || l.Status != "NOT_QUALIFIED" || l.Reconciliation != "RECONCILED" ||
		l.Open != 0 || l.Closed != 1 || l.Flattened != 1 || l.Drag != money.MustParse("58.7") ||
		l.Realized != money.Int(40) || l.Unrealized == nil || !l.Unrealized.IsZero() || l.LiveAllocated != "0.00" || l.Unlock != "2500.00" {
		t.Fatal(string(raw))
	}
	for _, prompt := range []string{"| v1 volcap-lowvol | fixed |", "| v1 volcap-lowvol | invvol |",
		"| lowvol-capped-core | fixed |", "| lowvol-capped-core | invvol |", "BTC/USD | OBSERVE |",
		"open 0 · closed 1 · 1 flattened at DTE 2", "natural spread drag $58.70 (2372.68 bps)", "realized $40.00 · unrealized $0.00", "live locked at $2,500.00"} {
		if !bytes.Contains(md, []byte(prompt)) {
			t.Fatalf("missing %q in %s", prompt, md)
		}
	}
	for _, private := range []string{root, "receipt_sha256", "input_sha256", "SPY250221", "snapshot_sha256"} {
		if bytes.Contains(raw, []byte(private)) || bytes.Contains(md, []byte(private)) {
			t.Fatal("private receipt detail in digest")
		}
	}
}

func TestDailyDigestCompanionsAbsent(t *testing.T) {
	root, flags, now := receiptFixtures763(t, true)
	legacy, err := readDigest(root, "", now)
	if err != nil {
		t.Fatal(err)
	}
	legacy.loadReceipts(map[string]string{flags[0][1:]: flags[1], flags[2][1:]: flags[3], flags[4][1:]: flags[5]}, now)
	raw := digestOutput818(t, root, now, "json", flags...)
	md := digestOutput818(t, root, now, "md", flags...)
	if bytes.Contains(raw, []byte(`"companions"`)) || !bytes.Equal(raw, append(forwardJSON(t, legacy), '\n')) ||
		string(md) != legacy.markdown() || bytes.Contains(md, []byte("Forward comparison")) {
		t.Fatal("absent files changed the existing digest")
	}
}

func TestDailyDigestCompanionsPartial(t *testing.T) {
	root, now, _ := books818(t)
	dir := filepath.Join(root, "barbell-forward")
	fixed := selectForwardBook(cappedCoreSelector, false).name
	if err := os.Remove(filepath.Join(dir, fixed)); err != nil {
		t.Fatal(err)
	}
	c := digest763(t, root, now).Companions
	if c == nil || c.Capped[0].Status != "absent" || c.Capped[0].CompanionMark != nil || c.Capped[0].Lifecycle != "absent" ||
		c.Capped[1].Lifecycle != "OBSERVE" || c.Ledger.Status != "absent" || c.Ledger.LedgerTotals != nil {
		t.Fatal(c)
	}
	inverse := selectForwardBook(cappedCoreSelector, true).name
	if err := os.Rename(filepath.Join(dir, inverse), filepath.Join(root, inverse)); err != nil {
		t.Fatal(err)
	}
	if c := digest763(t, root, now).Companions; c == nil || c.Lifecycle != "unbound" || c.Capped[1].Status != "absent" {
		t.Fatal("mixed direct and scheduled publications")
	}
	if err := os.Rename(dir, dir+".saved"); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(root, "barbell-lifecycle", cappedLifecycleName)); err != nil {
		t.Fatal(err)
	}
	c = digest763(t, root, now).Companions
	if c == nil || c.Capped[1].Status != "NOT_QUALIFIED" || c.Capped[1].Lifecycle != "absent" || c.Lifecycle != "absent" {
		t.Fatal(c)
	}
}

func TestDailyDigestCompanionsLedger(t *testing.T) {
	now := time.Date(2025, 2, 8, 0, 0, 0, 0, time.UTC)
	for _, state := range []string{"hold", "open"} {
		root := collectorScratch(t)
		ledger818(t, root, state)
		c := digest763(t, root, now).Companions
		if c == nil || c.Capped[0].Status != "absent" || c.Ledger.LedgerTotals == nil || c.Ledger.Open != 1 || c.Ledger.Closed != 0 {
			t.Fatal(c)
		}
		md := string(digestOutput818(t, root, now, "md"))
		if state == "hold" {
			if c.Ledger.Unrealized != nil || c.Ledger.Holds != 1 || !strings.Contains(md, "UNRESOLVED_HOLD") || !strings.Contains(md, "unrealized UNAVAILABLE") {
				t.Fatal(md)
			}
		} else if c.Ledger.Unrealized == nil || *c.Ledger.Unrealized != money.MustParse("42.6") || !strings.Contains(md, "unrealized $42.60") {
			t.Fatal(md)
		}
	}
}

func TestDailyDigestCompanionsRefuseTampering(t *testing.T) {
	root, now, v1 := books818(t)
	ledger818(t, root, "closed")
	fixed := filepath.Join(root, "barbell-forward", selectForwardBook(cappedCoreSelector, false).name)
	inverse := filepath.Join(root, "barbell-forward", selectForwardBook(cappedCoreSelector, true).name)
	life := filepath.Join(root, "barbell-lifecycle", cappedLifecycleName)
	ledger := filepath.Join(root, "options-audit", forwardLedgerName)
	read := func(path string) []byte {
		t.Helper()
		data, err := os.ReadFile(filepath.Clean(path))
		if err != nil {
			t.Fatal(err)
		}
		return data
	}
	for _, path := range []string{fixed, inverse, life, ledger} {
		t.Run(filepath.Base(path), func(t *testing.T) {
			raw := read(path)
			dir, name := filepath.Dir(path), filepath.Base(path)
			for _, invalid := range [][]byte{
				[]byte("{"), []byte("{}\n"), bytes.Repeat([]byte("x"), forwardLimit+1),
				bytes.Replace(raw, []byte(`"tier3_locked":true`), []byte(`"tier3_locked":false`), 1),
				bytes.Replace(raw, []byte("ROUTE_SHADOW_ONLY"), []byte("other"), 1),
				bytes.Replace(raw, []byte("NOT_QUALIFIED"), []byte("QUALIFIED"), 1),
				append([]byte(`{"tier3_locked":false,`), raw[1:]...),
			} {
				if bytes.Equal(invalid, raw) {
					t.Fatal("fixture mutation missed")
				}
				digestFixture(t, dir, name, invalid)
				refuseDigest818(t, root, now)
			}
			digestFixture(t, dir, name, raw)
			if err := os.Rename(path, path+".saved"); err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink(path+".saved", path); err != nil {
				t.Fatal(err)
			}
			refuseDigest818(t, root, now)
			if err := os.Rename(path+".saved", path); err != nil {
				t.Fatal(err)
			}
		})
	}
	for _, change := range []struct{ path, from, to string }{
		{fixed, "gelt.barbell.forward.v1", "gelt.barbell.forward.v2"},
		{inverse, "lowvol-capped-core-invvol", "volcap-lowvol-invvol"},
		{life, "gelt.barbell.lifecycle.v1", "gelt.barbell.lifecycle.v2"},
		{life, `"verified":true`, `"verified":false`},
		{ledger, `"live_allocated":"0.00"`, `"live_allocated":"0.01"`},
		{ledger, `"options_live_unlock_usd":"2500.00"`, `"options_live_unlock_usd":"2500"`},
		{ledger, `"closed_count":1`, `"closed_count":0`},
		{ledger, `"realized_usd":40`, `"realized_usd":41`},
		{ledger, `"crossing_drag_usd":58.7`, `"crossing_drag_usd":0`},
		{ledger, `"unrealized_usd":0`, `"unrealized_usd":null`},
		{ledger, `"sessions":`, `"unknown":`},
	} {
		raw := read(change.path)
		altered := bytes.Replace(raw, []byte(change.from), []byte(change.to), 1)
		if bytes.Equal(raw, altered) {
			t.Fatal("missing", change.from)
		}
		dir, name := filepath.Dir(change.path), filepath.Base(change.path)
		digestFixture(t, dir, name, altered)
		refuseDigest818(t, root, now)
		digestFixture(t, dir, name, raw)
	}
	digestFixture(t, filepath.Dir(life), cappedLifecycleName, read(v1))
	refuseDigest818(t, root, now)
}

func TestDailyDigestCompanionsUnsafePaths(t *testing.T) {
	now := time.Date(2025, 2, 8, 0, 0, 0, 0, time.UTC)
	for _, name := range []string{"barbell-forward", "barbell-lifecycle", "options-audit"} {
		root := collectorScratch(t)
		if err := os.Symlink(collectorScratch(t), filepath.Join(root, name)); err != nil {
			t.Fatal(err)
		}
		refuseDigest818(t, root, now)
	}
	root := collectorScratch(t)
	ledger818(t, root, "open")
	path := filepath.Join(root, "options-audit", forwardLedgerName)
	refuseDigest818(t, root, now.AddDate(0, 0, -2))
	if err := os.Link(path, path+".alias"); err != nil {
		t.Fatal(err)
	}
	refuseDigest818(t, root, now)
}

func TestDailyDigestER20Additive(t *testing.T) {
	root, now, life := books818(t)
	dir := filepath.Join(root, "barbell-forward")
	input, _, _ := cappedInputs(t)
	flags := []string{"-barbell-lifecycle-file", life}
	before := digestOutput818(t, root, now, "json", flags...)
	mdBefore := digestOutput818(t, root, now, "md", flags...)
	var receipts [2]barbellReceipt
	for i := range receipts {
		raw := publishER20(t, dir, input, now, i == 1)
		if err := json.Unmarshal(raw, &receipts[i]); err != nil {
			t.Fatal(err)
		}
	}
	raw := digestOutput818(t, root, now, "json", flags...)
	md := digestOutput818(t, root, now, "md", flags...)
	var d morningDigest
	if err := json.Unmarshal(raw, &d); err != nil || d.Companions == nil || d.Companions.ER20 == nil || !d.Tier3Locked || d.Route != "ROUTE_SHADOW_ONLY" {
		t.Fatal(string(raw), err)
	}
	for i, row := range d.Companions.ER20 {
		r := receipts[i]
		want := CompanionMark{r.AsOf, r.State, r.Equity, r.MaxDDPct, r.BreakerTrips, r.ETFHeld, r.CryptoHeld}
		if row.CompanionMark == nil || *row.CompanionMark != want || row.Mode != r.Mode || row.Status != "NOT_QUALIFIED" ||
			row.Lifecycle != "absent" || d.Companions.Capped[i].Lifecycle != "OBSERVE" {
			t.Fatal(row, r)
		}
		if !bytes.Contains(md, []byte("| er20-capped-core | "+r.Mode+" | "+r.AsOf.Format(time.DateOnly)+" | active | $"+r.Equity.String()+" |")) {
			t.Fatal(string(md))
		}
	}
	// Removing just the two new projections must recover the prior bytes.
	field := append([]byte(`,"er20-capped-core":`), forwardJSON(t, d.Companions.ER20)...)
	if !bytes.Equal(bytes.Replace(raw, field, nil, 1), before) {
		t.Fatal("changed legacy JSON")
	}
	var filtered bytes.Buffer
	for line := range bytes.Lines(md) {
		if !bytes.HasPrefix(line, []byte("| er20-capped-core |")) {
			filtered.Write(line)
		}
	}
	if !bytes.Equal(filtered.Bytes(), mdBefore) {
		t.Fatal("changed legacy Markdown")
	}
}

func TestDailyDigestER20Partial(t *testing.T) {
	root := collectorScratch(t)
	input, now, _ := cappedInputs(t)
	publishER20(t, root, input, now, true)
	c := digest763(t, root, now).Companions
	if c == nil || c.ER20 == nil || c.ER20[0].Status != "absent" || c.ER20[0].CompanionMark != nil ||
		c.ER20[1].Status != "NOT_QUALIFIED" || c.Capped[1].CompanionMark != nil || c.V1[1].CompanionMark != nil {
		t.Fatal(c)
	}
	dir := filepath.Join(root, "barbell-forward")
	if err := os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	if digest763(t, root, now).Companions != nil {
		t.Fatal("mixed scheduled and direct receipts")
	}
	publishER20(t, dir, input, now, false)
	c = digest763(t, root, now).Companions
	if c == nil || c.ER20 == nil || c.ER20[0].CompanionMark == nil || c.ER20[1].Status != "absent" {
		t.Fatal(c)
	}
}

func TestDailyDigestER20RefusesTampering(t *testing.T) {
	root := collectorScratch(t)
	input, now, _ := cappedInputs(t)
	raw := publishER20(t, root, input, now, true)
	name := selectForwardBook(er20Selector, true).name
	refuseDigest818(t, root, now.Truncate(24*time.Hour).Add(-time.Second))
	for _, change := range [][2]string{
		{`"tier3_locked":true`, `"tier3_locked":false`},
		{"ROUTE_SHADOW_ONLY", "other"}, {"NOT_QUALIFIED", "QUALIFIED"},
		{"0.000207247", "0.000207246"}, {`,"hard_stop_usd":"425.00"`, ""},
		{"er20-capped-core", "lowvol-capped-core"}, {`"mode":"invvol"`, `"mode":"fixed"`},
		{`"etf_cap":"225.00"`, `"etf_cap":"300.00"`}, {`"reserve_cash":"50.00"`, `"reserve_cash":"49.99"`},
		{`"breaker_trips":0`, `"breaker_trips":1`}, {`"schema":`, `"owner_btc_floor":"0","schema":`},
	} {
		bad := bytes.Replace(raw, []byte(change[0]), []byte(change[1]), 1)
		if bytes.Equal(bad, raw) {
			t.Fatal("fixture mutation missed", change)
		}
		digestFixture(t, root, name, bad)
		refuseDigest818(t, root, now)
	}
	// A correctly encoded fixed receipt cannot stand in for inverse.
	fixed := publishER20(t, root, input, now, false)
	digestFixture(t, root, name, fixed)
	refuseDigest818(t, root, now)
	if err := os.Remove(filepath.Join(root, name)); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(selectForwardBook(er20Selector, false).name, filepath.Join(root, name)); err != nil {
		t.Fatal(err)
	}
	refuseDigest818(t, root, now)
}
