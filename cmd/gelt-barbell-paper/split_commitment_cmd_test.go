package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const splitFlag = "-split-commitment"
const splitInput = `{"schema":"gelt.synthetic.split_commitment.v1","tier3_locked":true,
"order":{"side":"buy","symbol":"GLD","order_date":"2024-04-01","quantity":"1.5","limit_price":"100.00","filled_quantity":"0"},
"split":{"numerator":2,"denominator":1,"effective_date":"2024-04-01","evidence_id":"example"},
"post_split_fill":"1"}`

func TestSplitCommitmentCLI(t *testing.T) {
	const prefix = `{"schema":"gelt.synthetic.split_commitment_report.v1","tier3_locked":true,"owner_btc_floor":"0.000207247",`
	const adjusted = prefix + `"status":"ADJUSTED","evidence_id":"example","order":{"side":"buy","symbol":"GLD","order_date":"2024-04-01",` +
		`"quantity":"3","limit_price":"50.00","filled_quantity":"1"},"original_commitment_usd":"150.00","remaining_commitment_usd":"100.00"}` + "\n"
	const hold = prefix + `"status":"HOLD","order":{"side":"buy","symbol":"GLD","order_date":"2024-04-01",` +
		`"quantity":"1.5","limit_price":"100.00","filled_quantity":"0"},"original_commitment_usd":"150.00","remaining_commitment_usd":"150.00"}` + "\n"
	dir := quoteDir(t)
	path := fixture(t, dir, "order.json", splitInput)
	missing := fixture(t, dir, "missing.json", strings.Replace(splitInput, `,"evidence_id":"example"`, "", 1))
	malformed := fixture(t, dir, "evidence.json", strings.Replace(splitInput, "example", "&", 1))
	var out bytes.Buffer
	for _, flag := range []string{splitFlag, "--split-commitment", splitFlag} {
		if err := quoteRun(t, &out, flag, path); err != nil || out.String() != adjusted {
			t.Fatal(err, out.String())
		}
		for _, invalid := range []string{missing, malformed} {
			if err := quoteRun(t, &out, flag, invalid); err == nil || err.Error() != "HOLD" || out.String() != hold {
				t.Fatal(err, out.String())
			}
		}
	}
}

func TestSplitCommitmentCLIIsolation(t *testing.T) {
	dir := quoteDir(t)
	path := fixture(t, dir, "order.json", splitInput)
	blocked := filepath.Join(dir, "Sealed-Holdout-synthetic")
	if err := os.Mkdir(blocked, 0700); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(dir, "link.json")
	if err := os.Symlink(path, link); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	for _, args := range [][]string{
		{splitFlag}, {splitFlag, path, path}, {splitFlag, path, "--fetch-snapshot"},
		{"--fetch-snapshot", splitFlag, path}, {splitFlag, path, "--dry-run=false"},
		{splitFlag, link}, {splitFlag, fixture(t, dir, "sealed-holdout-test.json", splitInput)},
		{splitFlag, fixture(t, blocked, "order.json", splitInput)},
		{splitFlag, fixture(t, dir, "unlocked.json", strings.Replace(splitInput, "true", "false", 1))},
		{splitFlag, fixture(t, dir, "bad.json", splitInput+"{}")},
	} {
		if err := quoteRun(t, &out, args...); err == nil || out.Len() != 0 || strings.Contains(err.Error(), dir) {
			t.Fatal(args, err, out.String())
		}
	}
}
