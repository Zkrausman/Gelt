package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const tafFlag = "--audit-taf-rounding"

const tafExitJSON = `{
  "schema":"gelt.synthetic.taf_rounding.v1",
  "tier3_locked":true,"reserve_cash":"50.00","breaker_usd":"425.00",
  "owner_btc_floor":"0.000207247","symbol":"GLD","side":"sell",
  "fills":[
    {"fill_id":"f1","shares":"1.125","price_usd":"100.00"},
    {"fill_id":"f2","shares":"1.125","price_usd":"100.00"}
  ],
  "fee_provenance":{
    "trade_date":"2024-06-12","rate_usd_per_share":"0.0002",
    "grouping":"per_trade","rounding":"ceil_cent",
    "assignments":[
      {"fill_id":"f1","trade_id":"t1"},
      {"fill_id":"f2","trade_id":"t2"}
    ]
  }
}`

const tafReportStart = `{"schema":"gelt.synthetic.taf_rounding_audit.v1","tier3_locked":true,"reserve_cash":"50.00","breaker_usd":"425.00","owner_btc_floor":"0.000207247",`

func TestTAFRoundingCLI(t *testing.T) {
	dir := quoteDir(t)
	var out bytes.Buffer
	for _, tc := range []struct{ mode, fee string }{
		{"per_trade", "0.02"}, {"eod_aggregate", "0.01"},
	} {
		path := fixture(t, dir, "exit.json", strings.Replace(tafExitJSON, "per_trade", tc.mode, 1))
		want := tafReportStart + `"verdict":"VERIFIED_SYNTHETIC","comparison":{"symbol":"GLD","trade_date":"2024-06-12",` +
			`"fill_count":2,"trade_count":2,"shares":"2.25","exit_usd":"225.00","rate_usd_per_share":"0.0002",` +
			`"grouping":"` + tc.mode + `","rounding":"ceil_cent","unrounded_usd":"0.00045","per_trade_usd":"0.02",` +
			`"eod_aggregate_usd":"0.01","delta_usd":"0.01","delta_bps":"0.4444","selected_fee_usd":"` + tc.fee + `"}}` + "\n"
		for _, flag := range []string{tafFlag, "-audit-taf-rounding"} {
			if err := quoteRun(t, &out, flag, path); err != nil || out.String() != want {
				t.Fatal(err, out.String())
			}
		}
	}
	if files, err := os.ReadDir(dir); err != nil || len(files) != 1 {
		t.Fatal(files, err)
	}
}

func TestTAFRoundingCLIHold(t *testing.T) {
	const want = tafReportStart + `"verdict":"HOLD_MISSING_FEE_PROVENANCE"}` + "\n"
	dir := quoteDir(t)
	var out bytes.Buffer
	for _, tc := range []struct{ from, to string }{
		{`"grouping":"per_trade",`, ""},
		{`"rounding":"ceil_cent",`, ""},
		{`"rounding":`, `"rounding":"nearest","rounding":`},
		{`"trade_id":"t1"`, `"trade_id":""`},
		{"per_trade", "per_fill"},
	} {
		path := fixture(t, dir, "incomplete.json", strings.Replace(tafExitJSON, tc.from, tc.to, 1))
		err := quoteRun(t, &out, tafFlag, path)
		if err == nil || err.Error() != "HOLD_MISSING_FEE_PROVENANCE" || out.String() != want {
			t.Fatal(tc, err, out.String())
		}
	}
}

func TestTAFRoundingCLIIsolation(t *testing.T) {
	dir := quoteDir(t)
	path := fixture(t, dir, "exit.json", tafExitJSON)
	link := filepath.Join(dir, "link.json")
	if err := os.Symlink(path, link); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	for _, args := range [][]string{
		{tafFlag}, {tafFlag, path, path}, {tafFlag, path, "--fetch-snapshot"},
		{"--fetch-snapshot", tafFlag, path}, {tafFlag, path, "--dry-run=false"},
		{tafFlag, path, "--mock-journal", dir}, {tafFlag, path, "--audit-dividend-settlement"},
		{tafFlag, link}, {tafFlag, fixture(t, dir, "wrong.jsonl", tafExitJSON)},
		{tafFlag, fixture(t, dir, "unlocked.json", strings.Replace(tafExitJSON, "true", "false", 1))},
		{tafFlag, fixture(t, dir, "malformed.json", tafExitJSON+"{}")},
	} {
		if err := quoteRun(t, &out, args...); err == nil || out.Len() != 0 || strings.Contains(err.Error(), dir) {
			t.Fatal(args, err, out.String())
		}
	}
}
