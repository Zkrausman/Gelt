package main

import (
	"bytes"
	"encoding/json"
	"os"
	"strings"
	"testing"
)

func TestPipeline(t *testing.T) {
	raw, err := os.ReadFile("../../pkg/broker/testdata/m7-synthetic-option-snapshot.json.fixture")
	if err != nil {
		t.Fatal(err)
	}
	var fixture struct{ LatestQuote json.RawMessage }
	if err = json.Unmarshal(raw, &fixture); err != nil {
		t.Fatal(err)
	}
	bad := `{"quotes":{"BTC/USD":` + string(fixture.LatestQuote) + `}}`
	good := `{"quotes":{"BTC/USD":{"bp":99900,"ap":100100,"bs":1.2,"as":0.6,"t":"2026-01-01T00:00:00Z"}}}`
	var out, diag bytes.Buffer
	input := strings.Join([]string{bad, strings.Replace(good, "99900", "110000", 1), `{"quotes":{}}`, good}, "\n")
	if err = run([]string{"quotes", "BTC/USD"}, strings.NewReader(input), &out, &diag); err != nil || diag.String() != "{\"INVALID_QUOTE\":2,\"quote_gap\":1,\"records\":4}\n" || !strings.Contains(out.String(), "gelt.execsim.quote.v1") {
		t.Fatal(err, diag.String(), out.String())
	}
	line := `{"strategy_id":"abc","symbol":"BTC/USD","qty":"1/3","side":"buy","ideal_bps":"81/2","max_participation_pct":1,"taker_bps":25,"quotes":[` + strings.TrimSpace(out.String()) + `]}`
	out.Reset()
	if err = run([]string{"simulate"}, strings.NewReader(line), &out, &diag); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"gelt.execsim.shortfall.v1", `"qty":"1/3"`, `"quote_sim_bps":5.475`, `"paper_actual_bps":null`} {
		if !strings.Contains(out.String(), want) {
			t.Fatal(out.String())
		}
	}
}
