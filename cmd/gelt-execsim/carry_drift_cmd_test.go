package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"gelt/internal/observer"
)

const carryJSON = `{
 "schema":"gelt.synthetic.carry_drift.v1","synthetic":true,"tier3_locked":true,
 "as_of":"2027-02-03T00:00:00Z","opening_settled_usd":"50","spendable_usd":"0.01",
 "claims":[
  {"claim_id":"a","kind":"SWEEP","status":"pending","earned_at":"2027-01-31T20:00:00Z","expected_usd":"0.03","realized_usd":"0.03"},
  {"claim_id":"b","kind":"BIL","status":"posted","earned_at":"2027-02-01T00:00:00Z","posted_at":"2027-02-02T00:00:00Z","expected_usd":"0.10","realized_usd":"0.10"},
  {"claim_id":"c","kind":"SGOV","status":"pending","earned_at":"2027-02-01T00:00:00Z","expected_usd":"0.04"}
 ],
 "spends":[{"at":"2027-02-02T00:00:00Z","usd":"0.09","claim_id":"b"}]
}`

func TestCarryDriftCLI(t *testing.T) {
	path := filepath.Join(makerTempDir(t), "carry.json")
	audit := func(data string) (observer.CarryReport, string) {
		t.Helper()
		writeMakerSample(t, path, data)
		var out, diag bytes.Buffer
		if err := run([]string{"carry-drift", path}, nil, &out, &diag); err != nil || diag.Len() != 0 {
			t.Fatal(err, diag.String())
		}
		var r observer.CarryReport
		if err := json.Unmarshal(out.Bytes(), &r); err != nil {
			t.Fatal(err)
		}
		return r, out.String()
	}
	r, first := audit(carryJSON)
	_, second := audit(carryJSON)
	if first != second || r.Schema != "gelt.execsim.carry_drift.v1" || !r.Locked || !r.Synthetic || r.Breach ||
		r.SweepPending != "0.03" || r.SweepPosted != "0" || r.DividendPosted != "0.1" || r.DividendPending != "0.04" ||
		r.Spendable != "0.01" || r.Settled != "50.01" || len(r.Monthly) != 1 || len(r.Daily) != 1 {
		t.Fatal(first, second)
	}
	short, _ := audit(strings.Replace(carryJSON, `"realized_usd":"0.03"`, `"realized_usd":"0.02"`, 1))
	if !short.Breach || short.Daily[0].Absolute != "0.01" || short.Monthly[0].BPS.String() != "-3333.333333333333" {
		t.Fatal(short)
	}
	gap, _ := audit(strings.Replace(carryJSON, `"expected_usd":"0.10"`, `"expected_usd":"0.12"`, 1))
	if !gap.Breach || gap.Withholding != "0.02" || gap.DividendPending != "0.04" || gap.Spendable != "0.01" {
		t.Fatal(gap)
	}
}

func TestCarryDriftCLIRefusals(t *testing.T) {
	dir := makerTempDir(t)
	path := filepath.Join(dir, "carry.json")
	reject := func(args ...string) {
		t.Helper()
		var out, diag bytes.Buffer
		err := run(append([]string{"carry-drift"}, args...), nil, &out, &diag)
		if err == nil || out.Len() != 0 || diag.Len() != 0 || strings.Contains(err.Error(), dir) {
			t.Fatal(err, out.String(), diag.String())
		}
	}
	for _, pair := range [][2]string{
		{`"tier3_locked":true`, `"tier3_locked":false`},
		{`"tier3_locked":true`, `"tier3_locked":false,"tier3_locked":true`},
		{`"synthetic":true`, `"synthetic":false`},
		{`"schema":`, `"Schema":`},
		{`"as_of":`, `"extra":0,"as_of":`},
		{`"50"`, `"-50"`}, {`"50"`, `50`},
		{`"spendable_usd":"0.01"`, `"spendable_usd":"0.05"`},
		{`"claim_id":"c"`, `"claim_id":"b"`},
		{`"claim_id":"c"`, `"claim_id":"b","claim_id":"c"`},
		{`"realized_usd":"0.03"`, `"realized_usd":"-0.03"`},
		{`"realized_usd":"0.10"`, `"realized_usd":null`},
		{`"earned_at":"2027-01-31T20:00:00Z",`, ""},
		{`"posted_at":"2027-02-02T00:00:00Z",`, ""},
		{`"at":"2027-02-02T00:00:00Z"`, `"at":"2027-02-01T23:59:59.999999999Z"`},
		{`"usd":"0.09","claim_id":"b"`, `"usd":"0.09","claim_id":"c"`},
		{`"usd":"0.09"`, `"usd":"0.09","usd":"0.09"`},
		{`"at":"2027-02-02T00:00:00Z",`, ""},
		{`"claim_id":"b"}]`, `"claim_id":""}]`},
	} {
		data := strings.Replace(carryJSON, pair[0], pair[1], 1)
		if data == carryJSON {
			t.Fatal("unchanged mutation", pair)
		}
		writeMakerSample(t, path, data)
		reject(path)
	}
	writeMakerSample(t, path, carryJSON+" {}")
	reject(path)
	writeMakerSample(t, path, carryJSON)
	reject()
	reject(path, path)
	reject("-")
	reject("https://example.invalid/fixture.json")
	for _, name := range []string{"x-sealed-holdout-test.json", "SEALED-HOLDOUT-x"} {
		bad := filepath.Join(dir, name)
		if !strings.HasSuffix(name, ".json") {
			if err := os.Mkdir(bad, 0700); err != nil {
				t.Fatal(err)
			}
			bad = filepath.Join(bad, "fixture.json")
		}
		writeMakerSample(t, bad, carryJSON)
		reject(bad)
	}
	link := filepath.Join(dir, "alias.json")
	if err := os.Symlink(path, link); err != nil {
		t.Fatal(err)
	}
	reject(link)
}

func TestCarryDriftInheritedDirectory(t *testing.T) {
	root := makerTempDir(t)
	for _, tc := range []struct {
		physical, logical string
		accept            bool
	}{
		{"ordinary", "alias-ok", true},
		{"Sealed-Holdout-synthetic", "alias", false},
		{"ordinary-two", "sealed-holdout-alias", false},
	} {
		t.Run(tc.physical, func(t *testing.T) {
			dir, alias := filepath.Join(root, tc.physical), filepath.Join(root, tc.logical)
			if err := os.Mkdir(dir, 0700); err != nil {
				t.Fatal(err)
			}
			writeMakerSample(t, filepath.Join(dir, "fixture.json"), carryJSON)
			if err := os.Symlink(dir, alias); err != nil {
				t.Fatal(err)
			}
			t.Chdir(alias)
			t.Setenv("PWD", alias)
			var out, diag bytes.Buffer
			err := run([]string{"carry-drift", "fixture.json"}, nil, &out, &diag)
			if (err == nil) != tc.accept || (out.Len() > 0) != tc.accept || diag.Len() != 0 {
				t.Fatalf("accepted=%v output bytes=%d diagnostic bytes=%d", err == nil, out.Len(), diag.Len())
			}
		})
	}
}
