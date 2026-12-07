package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"gelt/pkg/shadow"
)

func TestShadowReceiptCLI(t *testing.T) {
	fixture, err := os.ReadFile(filepath.Join("..", "..", "pkg", "shadow", "testdata", "m13-synthetic-order-journal.json.fixture"))
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "receipt.json")
	if err := os.WriteFile(path, fixture, 0600); err != nil {
		t.Fatal(err)
	}
	var out, diagnostic bytes.Buffer
	var previous string
	for i := 0; i < 2; i++ {
		out.Reset()
		if code := runShadowReceipt([]string{path}, &out, &diagnostic); code != 0 || diagnostic.Len() != 0 {
			t.Fatalf("code=%d diagnostic=%q", code, diagnostic.String())
		}
		var receipt shadow.SyntheticOrderReceipt
		if err := json.Unmarshal(out.Bytes(), &receipt); err != nil || receipt.Source != "SYNTHETIC-FIXTURE-ONLY" || receipt.State != "FULL_FILL_RECORDED" || receipt.RequestedQuantity != 2 || receipt.RecordedFillQuantity != 2 {
			t.Fatalf("bad receipt: %v", err)
		}
		if i == 1 && previous != out.String() {
			t.Fatal("output was not deterministic")
		}
		previous = out.String()
	}
	actual, err := os.ReadFile(path)
	if err != nil || !bytes.Equal(actual, fixture) {
		t.Fatal("input journal changed")
	}
	files, err := os.ReadDir(filepath.Dir(path))
	if err != nil || len(files) != 1 {
		t.Fatal("unexpected journal side effects")
	}
	if err := os.WriteFile(path, []byte(`[{`), 0600); err != nil {
		t.Fatal(err)
	}
	out.Reset()
	if code := runShadowReceipt([]string{path}, &out, &diagnostic); code != 1 || out.Len() != 0 || diagnostic.String() != "shadow-receipt: invalid_journal\n" {
		t.Fatal("invalid data returned receipt")
	}
}

func TestShadowReceiptHelpAndArguments(t *testing.T) {
	for _, args := range [][]string{{"help", "shadow-receipt"}, {"shadow-receipt", "--help"}, {"shadow-receipt", "-h"}} {
		var out, diagnostic bytes.Buffer
		if handled, code := runOfflineHelp(args, &out, &diagnostic); !handled || code != 0 || out.String() != shadowReceiptHelp || diagnostic.Len() != 0 {
			t.Fatal("static help mismatch")
		}
	}
	if !strings.Contains(globalHelp(Version), "shadow-receipt") {
		t.Fatal("missing command discovery")
	}
	var out, diagnostic bytes.Buffer
	if code := runShadowReceipt([]string{"--submit", "private-canary"}, &out, &diagnostic); code != 1 || out.Len() != 0 || diagnostic.String() != "shadow-receipt: invalid_arguments\n" {
		t.Fatal("unexpected arguments accepted")
	}
}

type shadowReceiptShortWriter struct{}

func (shadowReceiptShortWriter) Write(p []byte) (int, error) { return len(p) - 1, nil }

func TestShadowReceiptFileAndOutputBoundaries(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "large.json")
	if err := os.WriteFile(path, []byte(strings.Repeat(" ", shadow.SyntheticOrderJournalMaxBytes+1)), 0600); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ path, want string }{{path, "resource_limit"}, {dir, "input_file"}, {filepath.Join(dir, "private-missing"), "input_file"}} {
		var out, diagnostic bytes.Buffer
		if code := runShadowReceipt([]string{tc.path}, &out, &diagnostic); code != 1 || out.Len() != 0 || diagnostic.String() != "shadow-receipt: "+tc.want+"\n" {
			t.Fatal("file error was not sanitized")
		}
	}
	fixture, err := os.ReadFile(filepath.Join("..", "..", "pkg", "shadow", "testdata", "m13-synthetic-order-journal.json.fixture"))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, fixture, 0600); err != nil {
		t.Fatal(err)
	}
	var diagnostic bytes.Buffer
	if code := runShadowReceipt([]string{path}, shadowReceiptShortWriter{}, &diagnostic); code != 1 || diagnostic.String() != "shadow-receipt: output_error\n" {
		t.Fatal("short write accepted")
	}
}
