package main

import (
	"bytes"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestBarbellPaths(t *testing.T) {
	dir := collectorScratch(t)
	input := filepath.Join(dir, "tape.json")
	out := filepath.Join(dir, "out.json")
	run := func(in, path string, extra ...string) error {
		args := []string{"-op", "replay-barbell500", "-etf-tape", in, "-crypto-tape", in, "-out", path}
		tr := collectTransport(func(*http.Request) (*http.Response, error) { t.Fatal("network"); return nil, nil })
		return operatorWithTransport(append(args, extra...), io.Discard, tr)
	}
	raw := []byte(`{"tier3_locked":true,"route":"ROUTE_SHADOW_ONLY","source":"synthetic","sessions":[],"bars":{}}`)
	write := func(data []byte) {
		t.Helper()
		if err := os.WriteFile(input, data, 0600); err != nil {
			t.Fatal(err)
		}
	}
	write(raw)
	if _, err := barbellTape(input); err != nil {
		t.Fatal(err)
	}
	for _, bad := range [][]byte{
		bytes.Replace(raw, []byte("{"), []byte(`{"source":"synthetic",`), 1),
		bytes.Replace(raw, []byte("source"), []byte("Source"), 1),
		bytes.Replace(raw, []byte("true"), []byte("false"), 1),
		append(bytes.Clone(raw), '0'),
		bytes.Repeat([]byte(" "), barbellLimit+1),
	} {
		write(bad)
		if _, err := barbellTape(input); err == nil {
			t.Fatal("bad wire accepted")
		}
	}
	write(raw)
	alias := filepath.Join(dir, "link.json")
	parent := filepath.Join(dir, "link")
	if os.Symlink(input, alias) != nil || os.Symlink(dir, parent) != nil {
		t.Fatal("fixture links")
	}
	for _, path := range []string{"tape.json", dir + "/./tape.json", alias, filepath.Join(parent, "tape.json"), dir + "/SEALED-HOLDOUT-fixture.json"} {
		if _, err := barbellTape(path); err == nil {
			t.Fatal("unsafe input", path)
		}
	}
	if os.Chmod(input, 0644) != nil { // #nosec G302 -- intentionally public synthetic file must be refused.
		t.Fatal("chmod")
	}
	if _, err := barbellTape(input); err == nil {
		t.Fatal("public input")
	}
	if os.Chmod(input, 0600) != nil || os.Link(input, filepath.Join(dir, "hard.json")) != nil {
		t.Fatal("fixture")
	}
	if _, err := barbellTape(input); err == nil {
		t.Fatal("hard link")
	}
	if _, err := barbellRoot(filepath.Join(parent, "out.json")); err == nil {
		t.Fatal("parent link")
	}
	for _, extra := range [][]string{nil, {"-json"}, {"-env-file", "no"}, {"-op", "collect-bars"}, {"-etf-tape", input}} {
		if run(input, out, extra...) == nil {
			t.Fatal("invalid invocation")
		}
	}
	if _, err := os.Lstat(out); !os.IsNotExist(err) {
		t.Fatal("published failed replay")
	}
	root, err := barbellRoot(out)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = root.Close() }()
	if publishBarbell(root, alias, raw) == nil || publishBarbell(root, input, raw) == nil {
		t.Fatal("replaced existing path")
	}
	if err := publishBarbell(root, out, raw); err != nil {
		t.Fatal(err)
	}
	if publishBarbell(root, out, []byte("overwrite")) == nil {
		t.Fatal("overwrite")
	}
	got, err := readPrivate(root, "out.json", barbellLimit)
	if err != nil || !bytes.Equal(got, raw) {
		t.Fatal("bad private output")
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		if strings.HasPrefix(entry.Name(), ".barbell-") {
			t.Fatal("stale temporary")
		}
	}
}
