package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"gelt/internal/execsim"
)

const spreadFixtureJSON = `{
  "schema":"gelt.synthetic.options_spread.v1","synthetic":true,
  "tier3_locked":true,"shadow_only":true,"options_live_unlock_usd":"2500.00",
  "long_occ":"SPY250221C00100000","short_occ":"SPY250221C00105000",
  "contracts":2,"close_dte":2,
  "commission_per_contract_usd":"0.65","regulatory_per_contract_usd":"0.0275",
  "frames":[
    {"utc_date":"2025-02-07","long_bid":"1.95","long_ask":"2.05","short_bid":"1","short_ask":"1.1"},
    {"utc_date":"2025-02-19","long_bid":"2.4","long_ask":"2.6","short_bid":"1.1","short_ask":"1.2"}
  ]
}`

func TestOptionsSpreadCLI(t *testing.T) {
	dir := makerTempDir(t)
	path := filepath.Join(dir, "spread.json")
	writeMakerSample(t, path, spreadFixtureJSON)
	output := func(args ...string) string {
		t.Helper()
		var out, diag bytes.Buffer
		if err := run(append([]string{"options-spread-sim"}, args...), nil, &out, &diag); err != nil || diag.Len() != 0 {
			t.Fatal(err, diag.String())
		}
		return out.String()
	}
	data := output("--fixture", path)
	var r execsim.OptionsSpreadReport
	if data != output("--format", "json", "--fixture", path) || json.Unmarshal([]byte(data), &r) != nil ||
		r.Schema != "gelt.execsim.options_spread.v1" || !r.Synthetic || !r.Tier3Locked || !r.ShadowOnly ||
		r.OptionsLiveUnlockUSD != "2500.00" || r.Route != "ROUTE_SHADOW_ONLY" || r.Status != "NOT_QUALIFIED" ||
		r.Entry.TotalUSD != "210" || r.Exit.TotalUSD != "240" || r.Tiers[2].NetPnL != "13.74" {
		t.Fatal(data)
	}
	md := output("--fixture", path, "--format", "md")
	if md != output("--format", "md", "--fixture", path) {
		t.Fatal("unstable Markdown")
	}
	for _, want := range []string{"tier3_locked: true", "shadow_only: true", "options_live_unlock_usd: 2500.00", "ROUTE_SHADOW_ONLY",
		"long ask $2.05 − short bid $1", "long bid $2.4 − short ask $1.2", "| 3x | 15.6 | 0.66 | 16.26 | 226.26 | 773.74 | 13.74 |"} {
		if !strings.Contains(md, want) {
			t.Fatal(md)
		}
	}
	if files, err := os.ReadDir(dir); err != nil || len(files) != 1 {
		t.Fatal(files, err)
	}
}

func TestOptionsSpreadCLIRefusals(t *testing.T) {
	dir := makerTempDir(t)
	path := filepath.Join(dir, "private-marker.json")
	reject := func(path string) {
		t.Helper()
		for _, format := range []string{"json", "md"} {
			var out, diag bytes.Buffer
			err := run([]string{"options-spread-sim", "--fixture", path, "--format", format}, nil, &out, &diag)
			if err == nil || out.Len() != 0 || diag.Len() != 0 || strings.Contains(err.Error(), "private-marker") {
				t.Fatal(err, out.String(), diag.String())
			}
		}
	}
	for _, pair := range [][2]string{
		{`"synthetic":true`, `"synthetic":false`},
		{`"tier3_locked":true`, `"tier3_locked":false,"tier3_locked":true`},
		{`"shadow_only":true`, `"shadow_only":false`},
		{`"shadow_only":true,`, ""},
		{`"2500.00"`, `"2499.99"`},
		{`"contracts":2`, `"contracts":2,"live_allocation_usd":"500.00"`},
		{`"contracts":2`, `"contracts":2,"short_contracts":3`},
		{`"contracts":2`, `"contracts":1.5`},
		{`"short_occ":"SPY250221C00105000",`, ""},
		{`"close_dte":2`, `"close_dte":1`},
		{`"0.65"`, `0.65`},
		{`"long_bid":"1.95"`, `"long_bid":"0","long_bid":"1.95"`},
		{`"short_bid":"1"`, `"SHORT_BID":"1"`},
		{`"long_ask":"2.6"`, `"long_ask":null`},
		{`"short_ask":"1.2"`, `"short_ask":"1.2","live":true`},
	} {
		bad := strings.Replace(spreadFixtureJSON, pair[0], pair[1], 1)
		if bad == spreadFixtureJSON || !json.Valid([]byte(bad)) {
			t.Fatal(pair)
		}
		writeMakerSample(t, path, bad)
		reject(path)
	}
	writeMakerSample(t, path, spreadFixtureJSON+"{}")
	reject(path)
	writeMakerSample(t, path, spreadFixtureJSON)
	link := filepath.Join(dir, "link.json")
	if err := os.Symlink(path, link); err != nil {
		t.Fatal(err)
	}
	reject(link)
	reject("https://example.invalid/private-marker.json")
}
