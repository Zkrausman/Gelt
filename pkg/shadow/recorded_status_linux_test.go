//go:build linux

package shadow

import (
	"os"
	"path/filepath"
	"syscall"
	"testing"
)

func TestLoadRecordedStatusForReportRejectsSymlinks(t *testing.T) {
	root := t.TempDir()
	realDirectory := filepath.Join(root, "real")
	if err := os.Mkdir(realDirectory, 0700); err != nil {
		t.Fatal(err)
	}
	journal := filepath.Join(realDirectory, "journal.json")
	if err := os.WriteFile(journal, []byte(`[]`), 0600); err != nil {
		t.Fatal(err)
	}
	fileLink := filepath.Join(root, "file-link.json")
	if err := os.Symlink(journal, fileLink); err != nil {
		t.Fatal(err)
	}
	directoryLink := filepath.Join(root, "directory-link")
	if err := os.Symlink(realDirectory, directoryLink); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{fileLink, filepath.Join(directoryLink, "journal.json")} {
		t.Run(path, func(t *testing.T) {
			if entries, err := NewStore(path, "").LoadRecordedStatusForReport(); err == nil || entries != nil {
				t.Fatalf("symlink path accepted: entries=%v err=%v", entries, err)
			}
		})
	}
}

func TestLoadRecordedStatusForReportRejectsFIFOWithoutBlocking(t *testing.T) {
	path := filepath.Join(t.TempDir(), "journal.json")
	if err := syscall.Mkfifo(path, 0600); err != nil {
		t.Fatal(err)
	}
	if entries, err := NewStore(path, "").LoadRecordedStatusForReport(); err == nil || entries != nil {
		t.Fatalf("FIFO accepted: entries=%v err=%v", entries, err)
	}
}
