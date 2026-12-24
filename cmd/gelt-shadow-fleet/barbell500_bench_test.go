package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"gelt/internal/barbell500"
)

func TestBarbellBenchManifest(t *testing.T) {
	const dir = "manifests/candidates/qualification/"
	raw, err := os.ReadFile(dir + "barbell500-volcap-lowvol.json")
	if err != nil || string(raw) != barbellBenchManifest || fmt.Sprintf("%x", sha256.Sum256(raw)) != barbellBenchPin {
		t.Fatal("bench manifest pin mismatch", err)
	}
	var doc struct {
		Schema, Candidate, Status, Route, Scope string
		Tier3Locked                             bool   `json:"tier3_locked"`
		Reference                               string `json:"reference_sha256"`
		ETF, Crypto                             struct{ Strategy string }
	}
	if json.Unmarshal(raw, &doc) != nil || doc.Schema != "gelt.barbell500.bench.v1" ||
		doc.Candidate != "barbell500-volcap-lowvol" || doc.Status != "NOT_QUALIFIED" ||
		doc.Route != "ROUTE_SHADOW_ONLY" || !doc.Tier3Locked || doc.Scope != "Train+Val" ||
		doc.ETF.Strategy != "macro6_lowvol_60" || doc.Crypto.Strategy != "crypto_55_20_volcap" {
		t.Fatal("unexpected bench contract")
	}
	report, err := os.ReadFile("../../docs/research/batch17-decorrelation-volcap-bench.json")
	if err != nil || doc.Reference != fmt.Sprintf("%x", sha256.Sum256(report)) {
		t.Fatal("bench reference mismatch", err)
	}
}

func TestBarbellBenchIsolation(t *testing.T) {
	etfPath, cryptoPath := weekendTape(t, false), weekendTape(t, true)
	path := filepath.Join(collectorScratch(t), "bench.json")
	args := []string{"-op", barbellBenchOp, "-etf-tape", etfPath, "-crypto-tape", cryptoPath, "-out", path}
	if !barbellBenchRequested(args) || !barbellBenchRequested([]string{"--op=" + barbellBenchOp}) ||
		barbellBenchRequested([]string{"-op", "replay-barbell500"}) {
		t.Fatal("incorrect bench dispatch")
	}
	for _, extra := range [][]string{
		{"-op", "replay-barbell500"}, {"--op=" + barbellBenchOp}, {"-watch-file", "unused"},
		{"-out", path}, {"-manifest", "unused"}, {"-json=false"}, {"-stress", "1"},
		{"-enforce-breaker=false"}, {"-enforce-breaker", "--enforce-breaker"}, {"--"}, {"extra"},
	} {
		var out bytes.Buffer
		if err := replayBarbellBench(append(slices.Clone(args), extra...), &out); err != errOperator || out.Len() != 0 {
			t.Fatal("accepted extra flags", extra)
		}
	}
	if _, err := os.Lstat(path); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("invalid invocation published output")
	}
	var receipt bytes.Buffer
	if err := replayBarbellBench(args, &receipt); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Clean(path))
	if err != nil || receipt.String() != fmt.Sprintf("{\"sha256\":\"%x\"}\n", sha256.Sum256(data)) {
		t.Fatal("bench receipt mismatch", err)
	}
	var report barbellBenchReport
	if json.Unmarshal(data, &report) != nil || report.EnforceBreaker || report.Status != "NOT_QUALIFIED" ||
		report.ManifestSHA256 != barbellBenchPin || report.Candidate != "barbell500-volcap-lowvol" {
		t.Fatal("bench did not default to audit")
	}
	receipt.Reset()
	if err := replayBarbellBench(args, &receipt); err != errOperator || receipt.Len() != 0 {
		t.Fatal("bench overwrote existing report")
	}
	etf, err := barbellTape(etfPath)
	if err != nil {
		t.Fatal(err)
	}
	crypto, err := barbellTape(cryptoPath)
	if err != nil {
		t.Fatal(err)
	}
	compare := func(got []byte, want barbell500.Result, err error) {
		t.Helper()
		raw, marshalErr := json.Marshal(want)
		if err != nil || marshalErr != nil || !bytes.Equal(got, raw) {
			t.Fatal("replay result bytes differ", err, marshalErr)
		}
	}
	got, err := json.Marshal(report.Result)
	if err != nil {
		t.Fatal(err)
	}
	want, err := barbell500.ReplayWithLowVol(etf, crypto, barbell500.Audit)
	compare(got, want, err)

	// The legacy path still publishes the bare report and its original digest.
	args[1] = "replay-barbell500"
	legacy := filepath.Join(collectorScratch(t), "legacy.json")
	args[len(args)-1] = legacy
	if err := operator(args, &receipt); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(filepath.Clean(legacy))
	if err != nil || receipt.String() != fmt.Sprintf("{\"sha256\":\"%x\"}\n", sha256.Sum256(raw)) {
		t.Fatal("legacy receipt mismatch", err)
	}
	want, err = barbell500.ReplayWithMode(etf, crypto, barbell500.Audit)
	compare(raw, want, err)
}
