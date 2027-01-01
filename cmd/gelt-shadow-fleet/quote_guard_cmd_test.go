//go:build linux

package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"gelt/internal/quotes"
)

const quoteFixtureJSON = `{
	"synthetic":true,"tier3_locked":true,"as_of":"2025-02-10T13:00:00Z",
	"max_age_ms":1000,"max_skew_ms":5,"max_spread_bps":"2","reject_locked":true,
	"quotes":[
		{"id":"a","symbol":"ABC","timestamp":"2025-02-10T12:59:59Z","bid_usd":"99.99","ask_usd":"100.01"},
		{"id":"b","symbol":"ABC","timestamp":"2025-02-10T13:00:00.005Z","bid_usd":99.99,"ask_usd":100.01}
	]
}`

func writeQuoteFixture(t *testing.T, path, data string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(data), 0600); err != nil {
		t.Fatal(err)
	}
}

func TestQuoteGuardCLI(t *testing.T) {
	path := filepath.Join(privateReplayDir(t), "quotes.json")
	args := []string{"audit-quotes", "--fixture", path}
	writeQuoteFixture(t, path, quoteFixtureJSON)
	raw := runOperatorCLI(t, 0, args...)
	var report quotes.AuditReport
	if json.Unmarshal(raw, &report) != nil || !report.Synthetic || !report.Tier3Locked || !report.Passed ||
		len(report.Quotes) != 2 || report.Symbols["ABC"] != (quotes.SymbolSummary{Passed: 2}) ||
		report.Quotes[0].MidUSD != "100" || report.Quotes[1].SpreadBPS != "2" ||
		!bytes.Equal(raw, runOperatorCLI(t, 0, "audit-quotes", "-fixture="+path)) {
		t.Fatalf("bad boundary report %s", raw)
	}
	for _, tc := range []struct{ from, to, reason string }{
		{`"99.99"`, `"0"`, "non_positive"},
		{`"99.99"`, `"100.02"`, "crossed"},
		{`"99.99"`, `"100.01"`, "locked"},
		{"12:59:59Z", "12:59:58.999999999Z", "stale"},
		{"13:00:00.005Z", "13:00:00.005000001Z", "future_skew"},
		{`"100.01"`, `"100.01000000000000000001"`, "wide_spread"},
		{"13:00:00.005Z", "12:59:59Z", "non_monotonic"},
		{`"id":"b"`, `"id":"a"`, "duplicate_id"},
	} {
		writeQuoteFixture(t, path, strings.Replace(quoteFixtureJSON, tc.from, tc.to, 1))
		raw := runOperatorCLI(t, 1, args...)
		var r quotes.AuditReport
		if json.Unmarshal(raw, &r) != nil || r.Passed || len(r.Quotes) != 2 ||
			r.Symbols["ABC"] != (quotes.SymbolSummary{Passed: 1, Failed: 1}) ||
			r.Quotes[0].Reason+r.Quotes[1].Reason != tc.reason {
			t.Fatalf("want %s got %s", tc.reason, raw)
		}
	}
	allowed := strings.NewReplacer(`"reject_locked":true`, `"reject_locked":false`, `"99.99"`, `"100.01"`).Replace(quoteFixtureJSON)
	writeQuoteFixture(t, path, allowed)
	raw = runOperatorCLI(t, 0, args...)
	var locked quotes.AuditReport
	if json.Unmarshal(raw, &locked) != nil || !locked.Passed || len(locked.Quotes) != 2 || locked.Quotes[0].SpreadBPS != "0" {
		t.Fatalf("allowed lock failed %s", raw)
	}
}

func TestQuoteGuardStrictFixture(t *testing.T) {
	path := filepath.Join(privateReplayDir(t), "quotes.json")
	for _, tc := range []struct{ from, to string }{
		{`"tier3_locked":true`, `"tier3_locked":false`},
		{`"tier3_locked":true`, `"tier3_locked":false,"tier3_locked":true`},
		{`"tier3_locked":true`, `"TIER3_LOCKED":true`},
		{`"synthetic":true`, `"synthetic":false`},
		{`"reject_locked":true`, `"reject_locked":null`},
		{`"max_age_ms":1000,`, ""},
		{`"max_age_ms":1000`, `"max_age_ms":9223372036854775808`},
		{`"max_skew_ms":5`, `"max_skew_ms":null`},
		{`"max_spread_bps":"2"`, `"max_spread_bps":null`},
		{`"as_of"`, `"clock"`},
		{"13:00:00.005Z", "13:00:00.0050000001Z"},
		{"13:00:00Z", "13:00:00.0000000001Z"},
		{`"bid_usd":"99.99"`, `"bid_usd":"101","bid_usd":"99.99"`},
		{`"id":"a"`, `"id":"a","extra":true`},
		{`"ask_usd":"100.01"`, `"ask_usd":"NaN"`},
		{quoteFixtureJSON, quoteFixtureJSON + "{}"},
	} {
		writeQuoteFixture(t, path, strings.Replace(quoteFixtureJSON, tc.from, tc.to, 1))
		var out bytes.Buffer
		if auditQuotes([]string{"--fixture", path}, &out) == nil || out.Len() != 0 {
			t.Fatalf("accepted replacement %q: %s", tc.to, out.String())
		}
	}
}

func TestQuoteGuardLocalOnly(t *testing.T) {
	dir := privateReplayDir(t)
	path := filepath.Join(dir, "quotes.json")
	writeQuoteFixture(t, path, quoteFixtureJSON)
	blocked := filepath.Join(dir, "sealed-holdout-synthetic.json")
	writeQuoteFixture(t, blocked, quoteFixtureJSON)
	link := filepath.Join(dir, "alias.json")
	if err := os.Symlink(blocked, link); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{
		{}, {"--fixture", blocked}, {"--fixture", link}, {"--fixture", "relative.json"},
		{"--fixture", "https://example.invalid/quotes.json"}, {"--fixture", path, "--fixture", path},
		{"--fixture", path, "--op", "collect-options"}, {"--fixture", path, "--watch-file", path},
		{"--fixture", path, "--paper"}, {"--fixture", path, "extra"},
	} {
		if out := runOperatorCLI(t, 1, append([]string{"audit-quotes"}, args...)...); len(out) != 0 {
			t.Fatalf("unexpected output for %v: %s", args, out)
		}
	}
}
