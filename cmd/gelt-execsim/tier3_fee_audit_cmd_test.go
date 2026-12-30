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

const feeSample875 = `{
 "schema":"gelt.synthetic.tier3_fee_audit.v1","tier3_locked":true,"synthetic":true,
 "profiles":[
  {"id":"alpaca-crypto-example","asset":"crypto","unit_usd":"100000","lot_step":"0.0001","minimum_usd":"10","spread_bps":"4","maker_bps":"10","taker_bps":"25","contracts_per_unit":0,"contract_fee_usd":"0"},
  {"id":"coinbase-tier-a-example","asset":"crypto","unit_usd":"100000","lot_step":"0.0001","minimum_usd":"10","spread_bps":"4","maker_bps":"5","taker_bps":"30","contracts_per_unit":0,"contract_fee_usd":"0"},
  {"id":"zero-etf-example","asset":"etf","unit_usd":"37","lot_step":"0.03","minimum_usd":"100","spread_bps":"1","maker_bps":"0","taker_bps":"0","contracts_per_unit":0,"contract_fee_usd":"0"},
  {"id":"vertical-example","asset":"defined_risk","unit_usd":"105","lot_step":"1","minimum_usd":"0","spread_bps":"20","maker_bps":"0","taker_bps":"0","contracts_per_unit":2,"contract_fee_usd":"0.65"}
 ]}`

func TestTier3FeeAuditCLI(t *testing.T) {
	path := filepath.Join(makerTempDir(t), "profiles.json")
	writeMakerSample(t, path, feeSample875)
	output := func(args ...string) string {
		t.Helper()
		var out, diag bytes.Buffer
		if err := run(append([]string{"tier3-fee-audit"}, args...), nil, &out, &diag); err != nil || diag.Len() != 0 {
			t.Fatal(err, diag.String())
		}
		return out.String()
	}
	data := output("--profiles", path)
	if data != output("--profiles", path, "--format", "json") || data != output("--format", "json", "--profiles", path) {
		t.Fatal("unstable JSON")
	}
	var r execsim.FeeAudit
	if err := json.Unmarshal([]byte(data), &r); err != nil || r.Schema != "gelt.execsim.tier3_fee_audit.v1" ||
		!r.Locked || !r.Synthetic || r.Route != "ROUTE_SHADOW_ONLY" || r.Status != "NOT_QUALIFIED" || len(r.Comparisons) != 4 {
		t.Fatal(data, err)
	}
	for _, c := range r.Comparisons {
		if len(c.Rows) != 4 {
			t.Fatal(c)
		}
	}
	a, b := r.Comparisons[0].Rows[3], r.Comparisons[1].Rows[3]
	if a.Maker == nil || a.Taker == nil || b.Maker == nil || b.Taker == nil || a.Maker.FeesUSD != "0.44" ||
		a.Taker.FeesUSD != "1.1" || b.Maker.FeesUSD != "0.22" || b.Taker.FeesUSD != "1.32" {
		t.Fatal(a, b)
	}
	for i, status := range []string{"BELOW_MINIMUM", "NO_WHOLE_LOT"} {
		row := r.Comparisons[i+2].Rows[0]
		if row.Status != status || row.Maker != nil || row.Taker != nil {
			t.Fatal(row)
		}
	}
	md := output("--profiles", path, "--format", "md")
	if md != output("--profiles", path, "--format", "md") {
		t.Fatal("unstable markdown")
	}
	for _, want := range []string{"tier3_locked: true", "synthetic: true", "NOT_QUALIFIED", "ROUTE_SHADOW_ONLY", "0.000207247 BTC", "$425.00", "$50.00",
		"| 225 | 0.0022 | 220 | 5 | maker | 0.44 | 0.088 | 0.528 | 24.024024024024 |",
		"| 225 | 0.0022 | 220 | 5 | taker | 1.1 | 0.088 | 1.188 | 54.135338345865 |",
		"| 100 | 2.7 | 99.9 | 0.1 | BELOW_MINIMUM |", "| 100 | 0 | 0 | 100 | NO_WHOLE_LOT |",
		"| 225 | 2 | 210 | 15 | maker | 5.2 | 0.42 | 5.62 |"} {
		if !strings.Contains(md, want) {
			t.Fatal(want, md)
		}
	}
}

func TestTier3FeeAuditCLIRefusals(t *testing.T) {
	dir := makerTempDir(t)
	path := filepath.Join(dir, "private-marker.json")
	reject := func(args ...string) {
		t.Helper()
		var out, diag bytes.Buffer
		err := run(append([]string{"tier3-fee-audit"}, args...), nil, &out, &diag)
		if err == nil || out.Len() != 0 || diag.Len() != 0 || strings.Contains(err.Error(), "private-marker") {
			t.Fatal(args, err, out.String(), diag.String())
		}
	}
	for _, pair := range [][2]string{
		{`"tier3_locked":true`, `"tier3_locked":false`},
		{`"tier3_locked":true,`, ""},
		{`"tier3_locked":true`, `"tier3_locked":false,"tier3_locked":true`},
		{`"tier3_locked":true`, `"tier3_locked":true,"TIER3_LOCKED":false`},
		{`"synthetic":true`, `"synthetic":false`},
		{`"synthetic":true`, `"synthetic":"true"`},
		{`"profiles":`, `"live":true,"profiles":`},
		{`"vertical-example"`, `"vertical-example","tier3_locked":false`},
		{`"vertical-example"`, `"vertical-example","id":"private-marker"`},
		{`"vertical-example"`, `"zero-etf-example"`},
		{`"maker_bps":"0","taker_bps":"0"`, `"maker_bps":"10","taker_bps":"20"`},
		{`"taker_bps":"25"`, `"taker_bps":25`},
		{`"maker_bps":"10",`, ""},
		{`"contracts_per_unit":2`, `"contracts_per_unit":null`},
		{`"minimum_usd":"10"`, `"minimum_usd":"0"`},
	} {
		data := strings.Replace(feeSample875, pair[0], pair[1], 1)
		if data == feeSample875 || !json.Valid([]byte(data)) {
			t.Fatal("bad control", pair)
		}
		writeMakerSample(t, path, data)
		reject("--profiles", path)
		reject("--profiles", path, "--format", "md")
	}
	for _, bad := range []string{feeSample875 + "{}", feeSample875[:len(feeSample875)-1], feeSample875 + strings.Repeat(" ", 16<<10)} {
		writeMakerSample(t, path, bad)
		reject("--profiles", path)
	}
	writeMakerSample(t, path, feeSample875)
	for _, args := range [][]string{nil, {"--profiles"}, {"--profiles", path, "extra"}, {"--profiles", path, "--profiles", path},
		{"--profiles", path, "--format", "md", "--format", "json"}, {"--profiles", path, "--format", "csv"},
		{"--profiles", path, "--live"}, {"--profiles", "https://example.invalid/private-marker.json"}} {
		reject(args...)
	}
	link := filepath.Join(dir, "link.json")
	if err := os.Symlink(path, link); err != nil {
		t.Fatal(err)
	}
	reject("--profiles", link)
}
