package main

import (
	"bytes"
	"path/filepath"
	"strings"
	"testing"

	"gelt/internal/execsim"
)

const quoteUnitsSample = `{"schema":"gelt.synthetic.equity_quotes.v1","tier3_locked":true,"synthetic":true,"quotes":[
{"session_date":"2025-10-31","feed":"sip","size_unit":"round_lots","schema_era":"pre_2025_11_03_cta_utp","ask":"100","size":"1"},
{"session_date":"2025-11-03","feed":"sip","size_unit":"shares","schema_era":"post_2025_11_03_shares","ask":"100","size":"100"}]}`

func TestNormalizeEquityQuotesCLI(t *testing.T) {
	const want = `{"schema":"gelt.execsim.equity_quotes.v1","tier3_locked":true,"synthetic":true,"quotes":[` +
		`{"session_date":"2025-10-31","feed":"sip","size_unit":"round_lots","schema_era":"pre_2025_11_03_cta_utp","ask":"100","size":"1","shares":"100","displayed_depth_usd":"10000","fill_guaranteed":false},` +
		`{"session_date":"2025-11-03","feed":"sip","size_unit":"shares","schema_era":"post_2025_11_03_shares","ask":"100","size":"100","shares":"100","displayed_depth_usd":"10000","fill_guaranteed":false}]}` + "\n"
	path := filepath.Join(makerTempDir(t), "quotes.json")
	for _, price := range []string{"100", "1.000000000000000000001"} {
		data := strings.ReplaceAll(quoteUnitsSample, `"ask":"100"`, `"ask":"`+price+`"`)
		expected := want
		if price != "100" {
			expected = strings.ReplaceAll(expected, `"ask":"100"`, `"ask":"1.000000000000000000001"`)
			expected = strings.ReplaceAll(expected, `"10000"`, `"100.0000000000000000001"`)
		}
		writeMakerSample(t, path, data)
		var out, diag bytes.Buffer
		err := run([]string{"-normalize-equity-quotes", path}, nil, &out, &diag)
		if err != nil || diag.Len() != 0 || out.String() != expected {
			t.Fatal(err, out.String(), diag.String())
		}
	}
}

func TestNormalizeEquityQuotesCLIRejectsWholeFixture(t *testing.T) {
	path := filepath.Join(makerTempDir(t), "quotes.json")
	for _, tc := range [][2]string{
		{`"feed":"sip",`, ""}, {`"feed":"sip"`, `"feed":"SIP"`},
		{`"size_unit":"shares",`, ""}, {`"size_unit":"shares"`, `"size_unit":null`},
		{`"size_unit":"shares"`, `"size_unit":"round_lots"`},
		{`"size_unit":"shares"`, `"size_unit":"round_lots","size_\u0075nit":"shares"`},
		{`"schema_era":"post_2025_11_03_shares",`, ""},
		{`"post_2025_11_03_shares"`, `"pre_2025_11_03_cta_utp"`},
		{`"2025-11-03"`, `"2025-10-31"`},
		{`"size":"100"`, `"size":"100","Feed":"sip"`},
		{`"size":"100"`, `"size":100`}, {`"size":"100"`, `"size":"1/3"`},
		{`"size":"100"`, `"size":"` + strings.Repeat("9", 128) + `"`},
		{`"tier3_locked":true`, `"tier3_locked":false`},
		{`"synthetic":true`, `"synthetic":false`},
		{`"quotes":`, `"quotes":[],"quotes":`}, {`]}`, `]} {}`},
	} {
		data := strings.Replace(quoteUnitsSample, tc[0], tc[1], 1)
		writeMakerSample(t, path, data)
		var out, diag bytes.Buffer
		err := run([]string{"-normalize-equity-quotes", path}, nil, &out, &diag)
		if err != execsim.ErrUnavailableUnitConversion || err.Error() != "UNAVAILABLE_UNIT_CONVERSION" || out.Len() != 0 || diag.Len() != 0 {
			t.Fatal(tc, err, out.String(), diag.String())
		}
	}
}

func TestNormalizeEquityQuotesArguments(t *testing.T) {
	if _, err := mode(nil); err == nil || !strings.Contains(err.Error(), quoteUnitsUsage) {
		t.Fatal("missing quote normalization usage")
	}
	for _, args := range [][]string{nil, {"a.json", "b.json"}, {"-input"}, {"../quotes.json"}, {"holdout.json"}} {
		var out, diag bytes.Buffer
		err := run(append([]string{"-normalize-equity-quotes"}, args...), nil, &out, &diag)
		if err == nil || out.Len() != 0 || diag.Len() != 0 {
			t.Fatal(args, err, out.String(), diag.String())
		}
	}
}
