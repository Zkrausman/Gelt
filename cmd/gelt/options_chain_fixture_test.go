package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"gelt/pkg/broker"
)

func TestOptionsChainFixtureCLI(t *testing.T) {
	dir := t.TempDir()
	body1 := []byte(`{"snapshots":{"DEMO260821P00200000":{}},"next_page_token":"fixture-private-cursor"}`)
	body2 := []byte(`{"snapshots":{"DEMO260821C00200000":{"latestQuote":{"bp":0,"ap":0.25,"t":"2026-08-20T14:03:04Z"},"impliedVolatility":0.125}},"next_page_token":null}`)
	path1, path2 := filepath.Join(dir, "p1.json"), filepath.Join(dir, "p2.json")
	for i, path := range []string{path1, path2} {
		if err := os.WriteFile(path, [][]byte{body1, body2}[i], 0600); err != nil {
			t.Fatal(err)
		}
	}
	args := []string{"DEMO", "2026-08-21", "indicative", path1, path2}
	var out, diagnostic bytes.Buffer
	if code := runOptionsChainFixture(args, &out, &diagnostic); code != 0 || diagnostic.Len() != 0 {
		t.Fatalf("code=%d stderr=%q", code, diagnostic.String())
	}
	for _, want := range []string{"OFFLINE FIXTURE ONLY", "live lookup, source and page linkage unverified", "Returned records: 2 | completed pages: 2", "DEMO260821C00200000 | quote bid=0 ask=0.25", "IV=0.125", "DEMO260821P00200000 | quote=N/A"} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("missing %q", want)
		}
	}
	if strings.Contains(out.String(), "fixture-private-cursor") {
		t.Fatal("cursor disclosed")
	}
	for i, path := range []string{path1, path2} {
		after, err := os.ReadFile(path)
		if err != nil || !bytes.Equal(after, [][]byte{body1, body2}[i]) {
			t.Fatalf("input mutated: %v", err)
		}
	}
	out.Reset()
	if code := runOptionsChainFixture(args[:4], &out, &diagnostic); code != 1 || out.Len() != 0 || diagnostic.String() != "options-chain: invalid_fixture\n" {
		t.Fatalf("missing continuation code=%d stdout=%q stderr=%q", code, out.String(), diagnostic.String())
	}
	diagnostic.Reset()
	if code := runOptionsChainFixture([]string{"DEMO", "2026-08-21", "indicative", filepath.Join(dir, "private-missing.json")}, &out, &diagnostic); code != 1 || out.Len() != 0 || diagnostic.String() != "options-chain: input_file\n" {
		t.Fatalf("missing file code=%d stdout=%q stderr=%q", code, out.String(), diagnostic.String())
	}
	diagnostic.Reset()
	if code := runOptionsChainFixture(args, optionsFixtureShortWriter{}, &diagnostic); code != 1 || diagnostic.String() != "options-chain: output_error\n" {
		t.Fatalf("short write code=%d stderr=%q", code, diagnostic.String())
	}
}

func TestOptionsChainFixtureHelp(t *testing.T) {
	for _, args := range [][]string{{"help", "options-chain"}, {"--help", "options-chain"}, {"-h", "options-chain"}, {"options-chain", "--help"}, {"options-chain", "-h"}} {
		var out, diagnostic bytes.Buffer
		if handled, code := runOfflineHelp(args, &out, &diagnostic); !handled || code != 0 || out.String() != optionsChainFixtureHelp || diagnostic.Len() != 0 {
			t.Fatalf("incorrect static help %q", args)
		}
	}
	if !strings.Contains(globalHelp(Version), "options-chain") {
		t.Fatal("missing global discovery")
	}
}

type optionsFixtureShortWriter struct{}

func (optionsFixtureShortWriter) Write(p []byte) (int, error) { return len(p) - 1, nil }

func TestOptionsChainFixtureCLIBoundaries(t *testing.T) {
	path := filepath.Join(t.TempDir(), "oversize.json")
	if err := os.WriteFile(path, []byte(strings.Repeat(" ", broker.OptionsChainFixtureMaxPageBytes+1)), 0600); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		args []string
		want string
	}{
		{nil, "invalid_arguments"},
		{[]string{"DEMO", "2026-08-21", "indicative", path, path, path, path}, "invalid_arguments"},
		{[]string{"DEMO", "2026-08-21", "indicative", path}, "invalid_fixture"},
		{[]string{"DEMO", "2026-08-21", "indicative", filepath.Dir(path)}, "input_file"},
	} {
		var out, diagnostic bytes.Buffer
		if code := runOptionsChainFixture(tc.args, &out, &diagnostic); code != 1 || out.Len() != 0 || diagnostic.String() != "options-chain: "+tc.want+"\n" {
			t.Fatalf("code=%d stdout=%q stderr=%q", code, out.String(), diagnostic.String())
		}
	}
}
