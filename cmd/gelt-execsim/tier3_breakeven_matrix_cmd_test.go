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

const matrixJSON902 = `{
  "schema":"gelt.synthetic.tier3_breakeven_matrix.v1","synthetic":true,
  "tier3_locked":true,"shadow_only":true,"options_live_unlock_usd":"2500.00",
  "profiles":[
    {"id":"fund","market":"alpaca_etf","notional_usd":"225","spread_bps":"2","maker_offset_bps":"0","maker_bps":"0","taker_bps":"0","contract_fee_usd":"0"},
    {"id":"crypto","market":"alpaca_crypto","notional_usd":"225","spread_bps":"4","maker_offset_bps":"1","maker_bps":"10","taker_bps":"25","contract_fee_usd":"0"},
    {"id":"advanced-a","market":"coinbase_advanced","notional_usd":"225","spread_bps":"4","maker_offset_bps":"1","maker_bps":"5","taker_bps":"30","contract_fee_usd":"0"},
    {"id":"advanced-b","market":"coinbase_advanced","notional_usd":"225","spread_bps":"4","maker_offset_bps":"1","maker_bps":"2","taker_bps":"8","contract_fee_usd":"0"},
    {"id":"vertical","market":"debit_vertical","notional_usd":"105","spread_bps":"20","maker_offset_bps":"10","maker_bps":"0","taker_bps":"0","contract_fee_usd":"0.65"}
  ]
}`

func TestTier3BreakevenMatrixCLI(t *testing.T) {
	path := filepath.Join(makerTempDir(t), "profiles.json")
	writeMakerSample(t, path, matrixJSON902)
	var first string
	for range 2 {
		var out, diag bytes.Buffer
		err := run([]string{"tier3-breakeven-matrix", "--profiles", path}, nil, &out, &diag)
		if err != nil || diag.Len() != 0 || first != "" && first != out.String() {
			t.Fatal(err, out.String(), diag.String())
		}
		first = out.String()
	}
	const prefix = `{"schema":"gelt.execsim.tier3_breakeven_matrix.v1","synthetic":true,"tier3_locked":true,"shadow_only":true,"options_live_unlock_usd":"2500.00","live_allocated":"0.00","route":"ROUTE_SHADOW_ONLY","status":"NOT_QUALIFIED","rows":[`
	var r execsim.BreakevenMatrix
	if !strings.HasPrefix(first, prefix) || strings.Count(first, "\n") != 1 || !strings.HasSuffix(first, "\n") ||
		strings.Contains(first, "/") || json.Unmarshal([]byte(first), &r) != nil || len(r.Rows) != 5 ||
		r.Rows[0].Profile.ID != "advanced-a" || r.Rows[2].Taker.GrossEdgeBPS != "54.135338345865" ||
		r.Rows[4].Taker.AccountEdgeBPS != "11.240000000000" {
		t.Fatal(first)
	}
}

func TestTier3BreakevenMatrixCLIRefusals(t *testing.T) {
	dir := makerTempDir(t)
	path := filepath.Join(dir, "private-marker.json")
	reject := func(args ...string) {
		t.Helper()
		var out, diag bytes.Buffer
		err := run(append([]string{"tier3-breakeven-matrix"}, args...), nil, &out, &diag)
		if err == nil || out.Len() != 0 || diag.Len() != 0 || strings.Contains(err.Error(), "private-marker") {
			t.Fatal(err, out.String(), diag.String())
		}
	}
	for _, change := range [][2]string{
		{`"synthetic":true`, `"synthetic":false`},
		{`"tier3_locked":true`, `"tier3_locked":false`},
		{`"tier3_locked":true`, `"tier3_locked":false,"tier3_locked":true`},
		{`"shadow_only":true,`, ""},
		{`"2500.00"`, `"2499.99"`},
		{`"profiles":`, `"live_allocated":"1","profiles":`},
		{`"contract_fee_usd":"0.65"`, `"contract_fee_usd":null`},
		{`"maker_bps":"5"`, `"maker_bps":5`},
		{`"maker_bps":"5"`, `"maker_bps":"9","maker_bps":"5"`},
		{`"notional_usd":"105"`, `"NOTIONAL_USD":"105"`},
		{`"advanced-b"`, `"advanced-a"`},
	} {
		bad := strings.Replace(matrixJSON902, change[0], change[1], 1)
		if bad == matrixJSON902 || !json.Valid([]byte(bad)) {
			t.Fatal("invalid control", change)
		}
		writeMakerSample(t, path, bad)
		reject("--profiles", path)
	}
	writeMakerSample(t, path, matrixJSON902+"{}")
	reject("--profiles", path)
	writeMakerSample(t, path, matrixJSON902)
	link := filepath.Join(dir, "link.json")
	if err := os.Symlink(path, link); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{nil, {"--profiles"}, {"--profiles", path, "--live"},
		{"--profiles", path, "--profiles", path}, {"--profiles", link}, {"--profiles", "https://example.invalid/private-marker.json"}} {
		reject(args...)
	}
}
