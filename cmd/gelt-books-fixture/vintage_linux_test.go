package main

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
)

const vintageJSON = `{"cutoff_utc":"2025-09-11T00:00:00Z","holdout_materialized":false,
"cftc":[{"market":"BTC","trader_class":"leveraged_money","release_kind":"initial",
"contract_code":"133741","contract_size_btc":"5","report_date":"2024-01-02",
"published_utc":"2024-01-05T20:30:00Z","long":10,"short":30,"open_interest":100}],
"cpi":[{"series_id":"CPIAUCNS","date":"2024-01-01","realtime_start":"2024-02-12",
"release_kind":"initial","value":"302.10"}]}`

const vintageOutput = `{"schema":"gelt.vintage.coverage.v1","status":"NOT_QUALIFIED","route":"ROUTE_SHADOW_ONLY","tier3_locked":true,"evidence":"SUPPLIED_UNVERIFIED","cutoff_utc":"2025-09-11T00:00:00Z","holdout_materialized":false,"contract_code":"133741","contract_size_btc":"5","min_cftc_lag_days":3,"min_cpi_lag_days":42,"quarters":[{"quarter":"2024-Q1","cftc_reports":1,"cftc_publications":1,"last_net_share":"-0.2","cpi_months":1,"cpi_prints":1,"last_cpi":"302.1","btc_opens":0,"btc_with_prior_report":0,"etf_opens":0,"etf_with_prior_print":0}]}` + "\n"

func vintageFile(t *testing.T) string {
	t.Helper()
	// A random numeric temporary directory suffix can itself spell a cutoff date.
	for range 10 {
		dir, err := os.MkdirTemp("/tmp", "gelt-vintage-")
		check(t, err)
		t.Cleanup(func() { check(t, os.RemoveAll(dir)) })
		path := filepath.Join(dir, "normalized.json")
		if vintagePathOK(path) {
			check(t, os.WriteFile(path, []byte(vintageJSON), 0600))
			return path
		}
	}
	t.Fatal("cannot create undated fixture directory")
	return ""
}

func TestVintageCLI(t *testing.T) {
	path := vintageFile(t)
	for range 3 {
		var out bytes.Buffer
		check(t, vintageCLI([]string{vintageFlag, path}, &out))
		if out.String() != vintageOutput {
			t.Fatal(out.String())
		}
	}
	reject := func(args ...string) {
		t.Helper()
		var out bytes.Buffer
		if vintageCLI(args, &out) == nil || out.Len() != 0 {
			t.Fatalf("not rejected cleanly: %q", args)
		}
	}
	reject(vintageFlag)
	reject(vintageFlag, path, "--out", "other")
	reject(vintageFlag, "-")
	reject(vintageFlag, filepath.Dir(path))
	reject(vintageFlag, filepath.Dir(path)+"/../normalized.json")
	for _, bad := range []string{"SEALED-HOLDOUT-btc", "X-sealed-holdout", "2025-09-11",
		"20250912", "2026/01/01", "2024/01/2025-09-11", "2025_12_01T120000Z", "2025.9.11", "gelt-datalake", "etf-8-1d-catalog"} {
		if vintagePathOK("/tmp/" + bad + "/file.json") {
			t.Fatal("unsafe path", bad)
		}
	}
	if !vintagePathOK("/tmp/2025-09-10/data.json") {
		t.Fatal("last pre-cutoff date refused")
	}
	dir := filepath.Dir(path)
	alias := filepath.Join(dir, "alias")
	check(t, os.Symlink(path, alias))
	reject(vintageFlag, alias)
	check(t, os.Symlink(dir, alias+"dir"))
	reject(vintageFlag, filepath.Join(alias+"dir", "normalized.json"))
	check(t, syscall.Mkfifo(alias+"fifo", 0600))
	reject(vintageFlag, alias+"fifo")
	check(t, os.WriteFile(path, []byte(strings.Replace(vintageJSON, "133741", "133742", 1)), 0600))
	reject(vintageFlag, path)
	check(t, os.WriteFile(path, []byte(vintageJSON), 0600))
	check(t, os.Link(path, alias+"hard"))
	reject(vintageFlag, alias+"hard")
	check(t, os.Remove(alias+"hard"))
	sealed := filepath.Join(dir, "sealed-holdout-test")
	check(t, os.Mkdir(sealed, 0700))
	check(t, os.Rename(path, filepath.Join(sealed, "normalized.json")))
	t.Chdir(sealed)
	var out bytes.Buffer
	if err := vintageCLI([]string{vintageFlag, "normalized.json"}, &out); !errors.Is(err, errVintageInput) || out.Len() != 0 {
		t.Fatal("relative path missed sealed parent", err)
	}
}
