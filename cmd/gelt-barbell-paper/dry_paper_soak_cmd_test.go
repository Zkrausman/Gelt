package main

import (
	"bytes"
	"encoding/json"
	"testing"
)

func TestDryPaperSoakCLI(t *testing.T) {
	var out bytes.Buffer
	var first string
	for _, flag := range []string{"-soak-dry-paper", "--soak-dry-paper", "-soak-dry-paper"} {
		// quoteRun traps all transport calls (including POST/DELETE) and the clock.
		if err := quoteRun(t, &out, flag, "--dry-run=true"); err != nil {
			t.Fatal(err)
		}
		var r struct {
			Schema    string            `json:"schema"`
			Dry       bool              `json:"dry_run"`
			Locked    bool              `json:"tier3_locked"`
			Submitted *int              `json:"submitted_orders"`
			Floor     string            `json:"owner_btc_floor"`
			Reserve   string            `json:"reserve_cash"`
			Sessions  []json.RawMessage `json:"sessions"`
		}
		if err := json.Unmarshal(out.Bytes(), &r); err != nil || r.Schema != "gelt.synthetic.dry_paper_soak.v1" ||
			!r.Dry || !r.Locked || r.Submitted == nil || *r.Submitted != 0 || r.Floor != "0.000207247" ||
			r.Reserve != "50.00" || len(r.Sessions) != 7 || first != "" && first != out.String() {
			t.Fatal(err, out.String())
		}
		first = out.String()
	}
}

func TestDryPaperSoakIsolated(t *testing.T) {
	const flag, dry = "-soak-dry-paper", "--dry-run=true"
	var out bytes.Buffer
	for _, args := range [][]string{
		{flag}, {flag, "--dry-run"}, {flag, "--dry-run=false"}, {flag, "--dry-run=1"},
		{flag, dry, dry}, {flag, dry, "--dry-run=false"}, {flag, dry, flag},
		{flag, dry, "--fetch-snapshot"}, {"--fetch-snapshot", flag, dry}, {dry, flag},
		{flag, dry, "--mock-replies", "mock.json"}, {flag, dry, "--snapshot", "account.json"},
		{flag, dry, "--quotes", "book.json"}, {flag, dry, "fixture.json"},
	} {
		if err := quoteRun(t, &out, args...); err == nil || out.Len() != 0 {
			t.Fatal(args, err, out.String())
		}
	}
}
