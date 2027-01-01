package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"gelt/internal/barbellpaper"
)

const washFlag = "-wash-sale-audit"
const washJSON = `{
 "schema":"gelt.synthetic.wash_sale.v1","tier3_locked":true,
 "equivalence_groups":[["BIL","SGOV"]],
 "trades":[
  {"at":"2023-12-01T12:00:00Z","symbol":"BIL","side":"buy","qty":"2","price_usd":"100"},
  {"at":"2024-02-29T12:00:00Z","symbol":"BIL","side":"sell","qty":"2","price_usd":"99.25"},
  {"at":"2024-03-30T23:59:59Z","symbol":"SGOV","side":"buy","qty":"0.5","price_usd":"98"}
 ]
}`

func TestWashSaleCLI(t *testing.T) {
	dir := quoteDir(t)
	path := fixture(t, dir, "rotation.json", washJSON)
	var out bytes.Buffer
	const want = `{"schema":"gelt.synthetic.wash_sale_audit.v1","tier3_locked":true,"model":"hypothetical_fifo","risk_detected":true,"disallowed_loss_usd":"0.375","basis_adjustment_usd":"0.375","matches":[{"source_buy":1,"sale":2,"replacement_buy":3,"qty":"0.5","disallowed_loss_usd":"0.375"}]}`
	for _, flag := range []string{washFlag, "--wash-sale-audit"} {
		if err := quoteRun(t, &out, flag, path); err != nil || out.String() != want+"\n" {
			t.Fatal(err, out.String())
		}
	}
	exact := strings.Replace(washJSON, `"symbol":"SGOV"`, `"symbol":"BIL"`, 1)
	exact = strings.Replace(exact, `"equivalence_groups":[["BIL","SGOV"]],`, "", 1)
	const prior = `{"schema":"gelt.synthetic.wash_sale.v1","tier3_locked":true,"trades":[
		{"at":"2023-12-01T12:00:00Z","symbol":"BIL","side":"buy","qty":"2","price_usd":"100"},
		{"at":"2024-01-30T00:00:00Z","symbol":"BIL","side":"buy","qty":"0.5","price_usd":"98"},
		{"at":"2024-02-29T12:00:00Z","symbol":"BIL","side":"sell","qty":"2","price_usd":"99.25"}]}`
	for _, tc := range []struct {
		name, raw, total string
	}{
		{"exact", exact, "0.375"},
		{"prior", prior, "0.375"},
		{"gain", strings.Replace(exact, "99.25", "101", 1), "0.00"},
		{"expired", strings.Replace(exact, "03-30", "03-31", 1), "0.00"},
		{"distinct", strings.Replace(washJSON, `[["BIL","SGOV"]]`, "[]", 1), "0.00"},
	} {
		file := fixture(t, dir, tc.name+".json", tc.raw)
		var got barbellpaper.WashSaleAudit
		if err := quoteRun(t, &out, washFlag, file); err != nil || json.Unmarshal(out.Bytes(), &got) != nil ||
			got.Risk != (tc.total != "0.00") || got.DisallowedLoss != tc.total || got.BasisAdjustment != tc.total {
			t.Fatal(tc.name, err, out.String())
		}
	}
}

func TestWashSaleCLIIsolated(t *testing.T) {
	dir := quoteDir(t)
	path := fixture(t, dir, "rotation.json", washJSON)
	blocked := filepath.Join(dir, "sealed-holdout-synthetic")
	if err := os.Mkdir(blocked, 0700); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(dir, "link.json")
	if err := os.Symlink(path, link); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	for _, args := range [][]string{
		{washFlag}, {washFlag, path, path}, {washFlag, path, "--fetch-snapshot"},
		{"--fetch-snapshot", washFlag, path}, {washFlag, path, "--dry-run=false"},
		{washFlag, path, "--mock-journal", dir}, {washFlag, link},
		{washFlag, fixture(t, blocked, "rotation.json", washJSON)},
		{washFlag, fixture(t, dir, "sealed-holdout-test.json", washJSON)},
		{washFlag, fixture(t, dir, "wrong.jsonl", washJSON)},
		{washFlag, fixture(t, dir, "unlocked.json", strings.Replace(washJSON, "true", "false", 1))},
		{washFlag, fixture(t, dir, "trailing.json", washJSON+"{}")},
		{washFlag, fixture(t, dir, "negative.json", strings.Replace(washJSON, "99.25", "-1", 1))},
		{washFlag, fixture(t, dir, "unordered.json", strings.Replace(washJSON, "03-30", "01-30", 1))},
	} {
		if err := quoteRun(t, &out, args...); err == nil || out.Len() != 0 || strings.Contains(err.Error(), dir) {
			t.Fatal(args, err, out.String())
		}
	}
}
