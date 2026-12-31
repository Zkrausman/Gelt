package main

import (
	"bytes"
	"path/filepath"
	"strings"
	"testing"
)

// Independently pinned compact JSON hashes for the two FLEET-922 example rows.
const collarQuotePin = "79f6e7da859c3b28aa32493abd5bc2a886f5126a87b1766e2e9486188e9ae6c5"
const collarObservationPin = "f20154b4cb6b045cb55696645e570488b224a78fe1c370e669a68bc4aa194636"

func collarFixtureCLI(t *testing.T, dir string) string {
	t.Helper()
	path := filepath.Join(dir, "quotes.json")
	writeMakerSample(t, path, quoteUnitsSample)
	var quotes, diag bytes.Buffer
	if err := run([]string{"-normalize-equity-quotes", path}, nil, &quotes, &diag); err != nil || diag.Len() != 0 {
		t.Fatal(err, diag.String())
	}
	return `{"schema":"gelt.synthetic.collar_calibration.v1","synthetic":true,"tier3_locked":true,"normalized_quotes":` + quotes.String() +
		`,"observations":{"quotes_sha256":"` + collarQuotePin + `","orders":[
		{"order_id":"A","side":"buy","bid":"99.9","limit_price":"100","qty":"2","status":"closed_partial","filled_qty":"1","filled_avg_price":"99.95"},
		{"order_id":"B","side":"buy","bid":"99.9","limit_price":"100","qty":"1","status":"expired","filled_qty":"0","filled_avg_price":"0"}]},
		"observations_sha256":"` + collarObservationPin + `"}`
}

func TestCollarSealCLI(t *testing.T) {
	dir := makerTempDir(t)
	path, seal := filepath.Join(dir, "fixture.json"), filepath.Join(dir, "collar-calibration.seal.json")
	writeMakerSample(t, path, collarFixtureCLI(t, dir))
	const want = `{"schema":"gelt.execsim.collar_calibration.seal.v1","synthetic":true,"tier3_locked":true,"quote_units_normalized":true,` +
		`"quotes_sha256":"` + collarQuotePin + `","observations_sha256":"` + collarObservationPin + `",` +
		`"orders":2,"fills":1,"full_fills":0,"fill_rate_bps":"5000.000000000000","full_fill_rate_bps":"0.000000000000",` +
		`"intended_notional_usd":"300","filled_notional_usd":"100","unfinished_notional_usd":"200",` +
		`"exposure_completion_bps":"3333.333333333333","exposure_shortfall_bps":"6666.666666666667"}` + "\n"
	for range 2 {
		var out, diag bytes.Buffer
		err := run([]string{"-seal-collar-calibration", path}, nil, &out, &diag)
		if err != nil || diag.Len() != 0 || out.String() != want {
			t.Fatal(err, out.String(), diag.String())
		}
	}
	for _, data := range []string{want, "", want + "{}", strings.Replace(want, "5000.", "5001.", 1),
		strings.Replace(want, collarQuotePin, "", 1), strings.Replace(want, collarObservationPin, collarQuotePin, 1),
		strings.Replace(want, `"tier3_locked":true`, `"tier3_locked":false`, 1)} {
		writeMakerSample(t, seal, data)
		var out, diag bytes.Buffer
		err := run([]string{"-seal-collar-calibration", path, "--verify", seal}, nil, &out, &diag)
		if (err == nil) != (data == want) || out.Len() != 0 || diag.Len() != 0 {
			t.Fatal(err, data, out.String(), diag.String())
		}
	}
}

func TestCollarSealCLIInvalid(t *testing.T) {
	dir := makerTempDir(t)
	path := filepath.Join(dir, "fixture.json")
	fixture := collarFixtureCLI(t, dir)
	reject := func(args ...string) {
		t.Helper()
		var out, diag bytes.Buffer
		err := run(append([]string{"-seal-collar-calibration"}, args...), nil, &out, &diag)
		if err == nil || out.Len() != 0 || diag.Len() != 0 || strings.Contains(err.Error(), dir) {
			t.Fatal(err, out.String(), diag.String())
		}
	}
	for _, tc := range [][2]string{
		{collarObservationPin, ""}, {collarObservationPin, collarQuotePin},
		{collarQuotePin, ""}, {collarQuotePin, collarObservationPin},
		{`"observations_sha256":`, `"unrecognized":`}, {`"99.95"`, `"99.96"`},
		{`"shares":"100"`, `"shares":"1"`}, {`,"fill_guaranteed":false`, ""},
		{`"tier3_locked":true`, `"tier3_locked":false,"tier3_locked":true`},
		{`"schema":`, `"Schema":`}, {`"synthetic":true`, `"synthetic":null`},
		{`"synthetic":true`, `"synthetic":true,"other":true`},
	} {
		writeMakerSample(t, path, strings.Replace(fixture, tc[0], tc[1], 1))
		reject(path)
	}
	writeMakerSample(t, path, fixture+" {}")
	reject(path)
	writeMakerSample(t, path, fixture)
	reject()
	reject(path, "--verify")
	reject(path, "--verify", path)
	reject(path, "--other", path)
	reject("../fixture.json")
	reject("holdout.json")
}
