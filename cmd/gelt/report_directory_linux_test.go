package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestRunReportDirectoryReturnsOnlyBoundedBundle(t *testing.T) {
	directory := t.TempDir()
	if err := os.WriteFile(filepath.Join(directory, "shadow-status.json"), []byte(`{"data_basis":"recorded_simulation_only"}`), 0600); err != nil {
		t.Fatal(err)
	}
	var stdout, stderr bytes.Buffer
	if code := runReportDirectory([]string{"--json", "--directory", directory}, &stdout, &stderr); code != 0 || stderr.Len() != 0 {
		t.Fatalf("code=%d stderr=%q", code, stderr.String())
	}
	for _, want := range []string{`"schema_version":1`, `"file_name":"shadow-status.json"`, `\"data_basis\":\"recorded_simulation_only\"`} {
		if !strings.Contains(stdout.String(), want) {
			t.Fatalf("bundle missing %q: %s", want, stdout.String())
		}
	}
	if strings.Contains(stdout.String(), directory) {
		t.Fatalf("bundle leaked selected path: %s", stdout.String())
	}
}

func TestRunReportDirectoryRejectsInvalidArgumentsAndReportsFailureGenerically(t *testing.T) {
	for _, args := range [][]string{{}, {"--json"}, {"--directory", "relative", "--json"}, {"--directory", "x", "--directory", "y", "--json"}, {"--directory", "/no/such/report-directory", "--json", "unexpected"}} {
		var stdout, stderr bytes.Buffer
		if code := runReportDirectory(args, &stdout, &stderr); code != 1 || stdout.Len() != 0 || stderr.Len() == 0 {
			t.Fatalf("args=%q code=%d stdout=%q stderr=%q", args, code, stdout.String(), stderr.String())
		}
		if strings.Contains(stderr.String(), "relative") || strings.Contains(stderr.String(), "/no/such") {
			t.Fatalf("diagnostic leaked path: %q", stderr.String())
		}
	}
}
