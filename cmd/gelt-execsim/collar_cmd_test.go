package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"os"
	"strings"
	"testing"
	"testing/iotest"
)

const collarInput = `{"strategy_id":"barbell","symbol":"GLD","side":"sell","qty":"2.25","maker_bps":"5","taker_bps":25,"quotes":[{"ts_utc":"2025-06-02T14:00:00Z","symbol":"GLD","bid":"99.9","ask":100.1,"bid_size":3,"ask_size":4,"source":"fixture"}]}`

func TestCollarJSONL(t *testing.T) {
	t.Chdir(t.TempDir())
	args := []string{"collar", "-collar-bps=5", "-max-spread-bps", "20"}
	wide := strings.Replace(collarInput, "99.9", "80", 1)
	emergency := strings.Replace(wide, `"qty"`, `"emergency_flatten":true,"latency_quotes":999,"qty"`, 1)
	input := strings.Join([]string{emergency, wide, collarInput}, "\n")
	var out, diag, again bytes.Buffer
	for _, w := range []io.Writer{&out, &again} {
		if err := run(args, strings.NewReader(input), w, &diag); err != nil || diag.Len() != 0 {
			t.Fatal(err, diag.String())
		}
	}
	if out.String() != again.String() || strings.Count(out.String(), "\n") != 3 {
		t.Fatal(out.String(), again.String())
	}
	var rows [3]collarReportJSON
	dec := json.NewDecoder(&out)
	for i := range rows {
		if err := dec.Decode(&rows[i]); err != nil || rows[i].Schema != "gelt.execsim.collar.v1" || rows[i].Symbol != "GLD" || rows[i].Strategy != "barbell" {
			t.Fatal(rows, err)
		}
	}
	if rows[0].Reason != "EMERGENCY_IMMEDIATE" || rows[0].FillPrice.String() != "80.000000000000000000" ||
		rows[0].Tiers[2].FeeUSD.String() != "1.350000000000" || rows[1].Action != "VETO_WIDE_SPREAD" ||
		rows[1].Tiers[0].CashDeltaUSD.String() != "0.000000000000" || rows[2].Action != "MAKER" ||
		rows[2].Tiers[2].NetSavedBPS.String() != "74.917500" {
		t.Fatal(rows)
	}
	if files, err := os.ReadDir("."); err != nil || len(files) != 0 {
		t.Fatal(files, err)
	}
}

func TestCollarQuotesPipeline(t *testing.T) {
	var quotes, out, diag bytes.Buffer
	input := `{"quotes":{"BTC/USD":{"bp":99900,"ap":100100,"bs":1.2,"as":0.6,"t":"2025-06-02T14:00:00Z"}}}`
	if err := run([]string{"quotes", "BTC/USD"}, strings.NewReader(input), &quotes, &diag); err != nil {
		t.Fatal(err)
	}
	line := `{"strategy_id":"crypto","symbol":"BTC/USD","side":"buy","qty":"1/3","ideal_bps":40,"latency_quotes":0,"k_bps":0,"max_participation_pct":1,"taker_bps":25,"quotes":[` + strings.TrimSpace(quotes.String()) + `]}`
	diag.Reset()
	if err := run([]string{"collar", "-max-spread-bps", "20", "-collar-bps", "0"}, strings.NewReader(line), &out, &diag); err != nil || diag.Len() != 0 {
		t.Fatal(err, diag.String())
	}
	var wire collarReportJSON
	if err := json.Unmarshal(out.Bytes(), &wire); err != nil {
		t.Fatal(err)
	}
	roundtrip, err := json.Marshal(wire)
	if err != nil || !bytes.Equal(roundtrip, bytes.TrimSpace(out.Bytes())) {
		t.Fatal("wire round trip", err, out.String())
	}
	for _, want := range []string{`"fill_qty":"0.333333333333333333"`, `"fill_price":"99900.000000000000000000"`, `"net_saved_bps":"45.025000"`, `"fee_usd":"0.000000000000"`} {
		if !strings.Contains(out.String(), want) {
			t.Fatal(want, out.String())
		}
	}
}

func TestCollarCLIRejectsAmbiguity(t *testing.T) {
	args := []string{"collar", "-max-spread-bps", "20", "-collar-bps", "5"}
	reject := func(argv []string, input string) {
		t.Helper()
		var out, diag bytes.Buffer
		err := run(argv, strings.NewReader(input), &out, &diag)
		if err == nil || strings.Contains(err.Error(), "private-marker") || out.Len() != 0 || diag.Len() != 0 {
			t.Fatal(argv, err, out.String(), diag.String())
		}
	}
	for _, argv := range [][]string{
		{"collar"}, args[:3], append(args, "extra"), append(args, "-collar-bps=1"),
		append(args, "-unknown=private-marker"), {"collar", "-max-spread-bps=-1", "-collar-bps=2"},
		{"collar", "-max-spread-bps=20", "-collar-bps=NaN"},
	} {
		reject(argv, collarInput)
	}
	for _, field := range []string{`"emergency_flatten":true,"emergency_flatten":false`, `"EMERGENCY_FLATTEN":true`,
		`"emergency_flatten":null`, `"emergency_flatten":"true"`, `"maker_bps":3`, `"unknown":"private-marker"`,
		`"max_participation_pct":0`, `"latency_quotes":1`, `"k_bps":2`} {
		reject(args, "{"+field+","+collarInput[1:])
	}
	for _, input := range []string{"", "null", "private-marker", collarInput + "{}", strings.Repeat("x", 4<<20),
		strings.Replace(collarInput, `"bid":`, `"bid":1,"bid":`, 1),
		strings.Replace(collarInput, `"quotes":[`, `"quotes":[{},`, 1),
		strings.Replace(collarInput, `"qty":"2.25"`, `"qty":"private-marker"`, 1),
		strings.Replace(collarInput, `"qty":"2.25"`, `"qty":"1e-25"`, 1),
		strings.Replace(collarInput, `"maker_bps":"5"`, `"maker_bps":"1e200"`, 1),
		strings.Replace(collarInput, `"ask":100.1`, `"ask":null`, 1)} {
		reject(args, input)
	}
	var out, diag bytes.Buffer
	err := run(args, strings.NewReader(collarInput+"\nprivate-marker"), &out, &diag)
	if err == nil || err.Error() != "line 2: invalid collar record" || strings.Count(out.String(), "\n") != 1 || diag.Len() != 0 {
		t.Fatal(err, out.String())
	}
	if err := run(args, iotest.ErrReader(io.ErrUnexpectedEOF), io.Discard, io.Discard); err == nil {
		t.Fatal("ignored input failure")
	}
	if err := run(args, strings.NewReader(collarInput), io.MultiWriter(io.Discard, collarFailedWriter{}), io.Discard); !errors.Is(err, io.ErrClosedPipe) {
		t.Fatal(err)
	}
}

type collarFailedWriter struct{}

func (collarFailedWriter) Write([]byte) (int, error) { return 0, io.ErrClosedPipe }
