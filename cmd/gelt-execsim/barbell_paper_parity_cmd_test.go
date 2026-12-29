package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"golang.org/x/sys/unix"
)

const parityFull = `{"schema":"gelt.synthetic.barbell_paper_parity.v1","tier3_locked":true,"suite":"full","mock_lookup_prefix":"https://paper-api.alpaca.markets/v2/orders:by_client_order_id?client_order_id=","mock_submit":"https://paper-api.alpaca.markets/v2/orders"}`
const parityCash = `{"schema":"gelt.synthetic.barbell_paper_parity.v1","tier3_locked":true,"suite":"cash"}`

func TestBarbellPaperParityCLI(t *testing.T) {
	path := filepath.Join(t.TempDir(), "synthetic.json")
	for suite, fixture := range map[string]string{"cash": parityCash, "full": parityFull} {
		if err := os.WriteFile(path, []byte(fixture), 0600); err != nil {
			t.Fatal(err)
		}
		for _, md := range []bool{false, true} {
			args := []string{"-barbell-paper-parity", path}
			if md {
				args = append(args, "--markdown")
			}
			var first []byte
			for range 2 {
				var out, diag bytes.Buffer
				err := run(args, nil, &out, &diag)
				if (err != nil) != (suite == "full") || diag.Len() != 0 || out.Len() == 0 || first != nil && !bytes.Equal(out.Bytes(), first) {
					t.Fatal(suite, md, err, out.String())
				}
				first = out.Bytes()
			}
			verdict := "MATCH"
			if suite == "full" {
				verdict = "DRIFT"
			}
			if md {
				if !bytes.Contains(first, []byte("· "+verdict)) || !bytes.Contains(first, []byte("tier3_locked: true")) {
					t.Fatal(string(first))
				}
			} else {
				var report struct {
					Verdict   string            `json:"verdict"`
					Locked    bool              `json:"tier3_locked"`
					Synthetic bool              `json:"synthetic"`
					Rows      []json.RawMessage `json:"observations"`
				}
				if json.Unmarshal(first, &report) != nil || report.Verdict != verdict || !report.Locked || !report.Synthetic || len(report.Rows) < 4 {
					t.Fatal(string(first))
				}
			}
			if suite == "full" && !bytes.Contains(first, []byte("75/667")) {
				t.Fatal("rounded drift")
			}
		}
	}
}

func TestBarbellPaperParityRefusals(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "fixture.json")
	refuse := func(args ...string) {
		t.Helper()
		var out bytes.Buffer
		err := run(append([]string{"-barbell-paper-parity"}, args...), nil, &out, &out)
		if err == nil || out.Len() != 0 || strings.Contains(err.Error(), dir) {
			t.Fatal(args, err, out.Len())
		}
	}
	refuse()
	for _, raw := range []string{"", "{}", parityCash + "{}", strings.Replace(parityCash, "cash", "full", 1),
		strings.Replace(parityFull, "paper-api.alpaca.markets", "fixture.invalid", 1),
		strings.Replace(parityFull, "client_order_id=", "id=", 1), strings.Replace(parityFull, "orders\"", "other\"", 1), strings.Replace(parityCash, "true", "false", 1),
		strings.Replace(parityCash, "cash", "custom", 1), strings.Replace(parityCash, "{", `{"tier3_locked":true,`, 1),
		strings.Replace(parityCash, "{", `{"extra":"ignored",`, 1), parityCash + strings.Repeat(" ", 4<<20)} {
		if err := os.WriteFile(path, []byte(raw), 0600); err != nil {
			t.Fatal(err)
		}
		refuse(path)
	}
	if err := os.WriteFile(path, []byte(parityCash), 0600); err != nil {
		t.Fatal(err)
	}
	refuse(path, "--markdown", "--markdown")
	refuse(path, "--unknown")
	for _, name := range []string{"link", "pipe", "dir", "parent", "hard"} {
		bad := filepath.Join(dir, name+".json")
		var err error
		switch name {
		case "link":
			err = os.Symlink(path, bad)
		case "pipe":
			err = unix.Mkfifo(bad, 0600)
		case "dir":
			err = os.Mkdir(bad, 0700)
		case "parent":
			err = os.Symlink(dir, bad)
			bad = filepath.Join(bad, "fixture.json")
		case "hard":
			err = os.Link(path, bad)
		}
		if err != nil {
			t.Fatal(err)
		}
		refuse(bad)
	}
}
