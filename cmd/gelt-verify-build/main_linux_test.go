package main

import (
	"crypto/sha256"
	"fmt"
	"os"
	"path/filepath"
	"testing"
)

func TestReplacementBeforeReceipt(t *testing.T) {
	dir := t.TempDir()
	a := artifact{path: filepath.Join(dir, "candidate")}
	replacement := filepath.Join(dir, "replacement")
	data := []byte("same bytes, different inode")
	for _, path := range []string{a.path, replacement} {
		if err := os.WriteFile(path, data, 0600); err != nil {
			t.Fatal(err)
		}
	}
	pin := fmt.Sprintf("%x", sha256.Sum256(data))
	if _, ok := a.read(pin, 1024); !ok || !a.unchanged() {
		t.Fatal("original rejected")
	}
	if err := os.Rename(replacement, a.path); err != nil {
		t.Fatal(err)
	}
	if a.unchanged() {
		t.Fatal("replacement accepted")
	}
}
