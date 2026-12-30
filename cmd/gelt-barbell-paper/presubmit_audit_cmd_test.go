package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const presubmitJSON = `{"schema":"gelt.synthetic.presubmit.v1","tier3_locked":true,"breaker_latched":false,"at":"2025-07-02T21:00:00Z","free_cash":"500.00","positions":[{"symbol":"BTC/USD","qty":"0.000207247","available":"0.000207247","price":"100000.000000000"}],"book":` + exactBook + `,"orders":[{"symbol":"ETH/USD","side":"buy","qty":"2.000000000"}]}`

func TestPresubmitCLI(t *testing.T) {
	dir := quoteDir(t)
	var out bytes.Buffer
	for _, tc := range []struct{ from, to, verdict string }{
		{"", "", "APPROVE_DRY_RUN"},
		{"true", "false", "TIER3_UNLOCKED_REFUSED"},
		{"99.9", "99.899999999", "WIDE_SPREAD_DEFERRED"},
		{"20:59:59Z", "20:59:58Z", "STALE_QUOTE"},
		{"2.000000000", "2.300000000", "RESERVE_CASH_BREACH"},
		{"2.000000000", "0.099900100", "STRANDED_CRYPTO_DUST"},
	} {
		path := fixture(t, dir, "batch.json", strings.Replace(presubmitJSON, tc.from, tc.to, 1))
		want := `{"schema":"gelt.synthetic.presubmit_audit.v1","verdict":"` + tc.verdict + `","breaker_latched":false,"priority_exits":[],"tier3_locked":true}` + "\n"
		for _, flag := range []string{"--audit-presubmit", "-audit-presubmit"} {
			err := quoteRun(t, &out, flag, path)
			if (err == nil) != (tc.verdict == "APPROVE_DRY_RUN") || out.String() != want {
				t.Fatal(err, out.String(), want)
			}
		}
	}
	if files, err := os.ReadDir(dir); err != nil || len(files) != 1 {
		t.Fatal(files, err)
	}
}

func TestPresubmitIsolated(t *testing.T) {
	dir := quoteDir(t)
	good := fixture(t, dir, "good.json", presubmitJSON)
	link := filepath.Join(dir, "link.json")
	if err := os.Symlink(good, link); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	const flag = "--audit-presubmit"
	for _, args := range [][]string{
		{flag}, {flag, good, "--fetch-snapshot"}, {flag, good, "--dry-run=false"},
		{"--fetch-snapshot", flag, good}, {flag, link}, {flag, good, flag, good},
		{flag, fixture(t, dir, "extra.json", presubmitJSON+"{}")},
		{flag, fixture(t, dir, "missing.json", strings.Replace(presubmitJSON, `"breaker_latched":false,`, "", 1))},
		{flag, fixture(t, dir, "duplicate.json", strings.Replace(presubmitJSON, `"tier3_locked":`, `"tier3_locked":false,"tier3_locked":`, 1))},
		{flag, fixture(t, dir, "priority.json", strings.Replace(presubmitJSON, `"side":`, `"priority_flatten":true,"side":`, 1))},
	} {
		if err := quoteRun(t, &out, args...); err == nil || out.Len() != 0 {
			t.Fatal(args, err, out.String())
		}
	}
}
