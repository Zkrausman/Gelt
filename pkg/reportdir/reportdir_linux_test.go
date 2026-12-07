//go:build linux

package reportdir

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strconv"
	"testing"
)

func TestLoadDirectoryReadsOnlyExactDirectChildReports(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "options-chain.json"), []byte(`{"records":2}`), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "notes.txt"), []byte("ignored"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(root, "nested"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "nested", "risk-report.json"), []byte(`{}`), 0600); err != nil {
		t.Fatal(err)
	}
	encoded, err := LoadDirectory(root)
	if err != nil {
		t.Fatal(err)
	}
	var got bundle
	if err := json.Unmarshal(encoded, &got); err != nil {
		t.Fatal(err)
	}
	if got.SchemaVersion != 1 || len(got.Reports) != 1 || got.Reports[0].FileName != "options-chain.json" || got.Reports[0].JSON != `{"records":2}` {
		t.Fatalf("unexpected bundle: %#v", got)
	}
}

func TestLoadDirectoryPreservesLargeMockMultipageM25Report(t *testing.T) {
	fixture, err := os.ReadFile(filepath.Join("..", "broker", "testdata", "m26-mock-options-chain.json.fixture"))
	if err != nil {
		t.Fatal(err)
	}
	if len(fixture) <= 256*1024 {
		t.Fatalf("fixture size=%d, want >256 KiB", len(fixture))
	}
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "options-chain.json"), fixture, 0600); err != nil {
		t.Fatal(err)
	}
	encoded, err := LoadDirectory(root)
	if err != nil {
		t.Fatal(err)
	}
	var got bundle
	if err := json.Unmarshal(encoded, &got); err != nil {
		t.Fatal(err)
	}
	if len(got.Reports) != 1 || got.Reports[0].FileName != "options-chain.json" || got.Reports[0].JSON != string(fixture) {
		t.Fatal("local scanner did not preserve the mock report bytes")
	}
}

func TestLoadEmptyDirectoryEmitsEmptyReportArray(t *testing.T) {
	root := t.TempDir()
	encoded, err := LoadDirectory(root)
	if err != nil {
		t.Fatalf("LoadDirectory(%q): %v", root, err)
	}
	var got bundle
	if err := json.Unmarshal(encoded, &got); err != nil {
		t.Fatal(err)
	}
	if got.Reports == nil || len(got.Reports) != 0 {
		t.Fatalf("reports=%#v; want an empty array", got.Reports)
	}
}

func TestLoadDirectoryRejectsSymlinkComponentsAndFiles(t *testing.T) {
	parent := t.TempDir()
	root := filepath.Join(parent, "reports")
	if err := os.Mkdir(root, 0700); err != nil {
		t.Fatal(err)
	}
	outside := filepath.Join(parent, "outside.json")
	if err := os.WriteFile(outside, []byte(`{"private":"outside"}`), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(root, "risk-report.json")); err != nil {
		t.Skipf("symlink unavailable: %v", err)
	}
	if _, err := LoadDirectory(root); err != ErrUnsafeEntry {
		t.Fatalf("symlink report error = %v", err)
	}
	link := filepath.Join(parent, "reports-link")
	if err := os.Symlink(root, link); err != nil {
		t.Skipf("symlink unavailable: %v", err)
	}
	if _, err := LoadDirectory(link); err == nil {
		t.Fatal("accepted symlink-selected directory")
	}
}

func TestLoadDirectoryRejectsOversizedFileAndDirectory(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "risk-report.json"), make([]byte, RiskReportMaxBytes+1), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadDirectory(root); err != ErrTooLarge {
		t.Fatalf("oversized report error = %v", err)
	}
	if err := os.Remove(filepath.Join(root, "risk-report.json")); err != nil {
		t.Fatal(err)
	}
	for i := 0; i <= MaxDirectoryEntries; i++ {
		name := filepath.Join(root, "entry-"+strconv.Itoa(i))
		if err := os.WriteFile(name, nil, 0600); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := LoadDirectory(root); err != ErrTooLarge {
		t.Fatalf("oversized directory error = %v", err)
	}
}

func TestLoadDirectoryRequiresAbsolutePath(t *testing.T) {
	if _, err := LoadDirectory("reports"); err == nil {
		t.Fatal("accepted relative directory")
	}
	root := t.TempDir()
	if _, err := LoadDirectory(root + string(filepath.Separator) + ".." + string(filepath.Separator) + filepath.Base(root)); err == nil {
		t.Fatal("accepted path traversal component")
	}
}
