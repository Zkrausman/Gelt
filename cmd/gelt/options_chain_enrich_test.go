package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const enrichAsOf = "2026-12-07T15:00:00Z"

func enrichFixture(quote string) string {
	return `{"source":"synthetic-only","snapshots":{"DEMO270115C00100000":{"latestQuote":` + quote + `,"unknown_metadata":{"keep":"yes"}}},"next_page_token":null}`
}

func TestOptionsChainEnrichProducesIVAndGreeksAndPreservesInput(t *testing.T) {
	path := filepath.Join(t.TempDir(), "chain.json")
	raw := enrichFixture(`{"bp":4,"ap":4.2,"bs":2,"as":3,"t":"2026-12-07T14:59:00Z"}`)
	t.Chdir(filepath.Dir(path))
	if err := os.WriteFile(path, []byte(raw), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(".env", []byte("APCA_API_SECRET_KEY=must-not-be-read"), 0600); err != nil {
		t.Fatal(err)
	}
	var out, diagnostic bytes.Buffer
	args := []string{"--enrich", path, "--spot", "100", "--rate", "0.03", "--as-of", enrichAsOf}
	if code := runOptionsChain(args, &out, &diagnostic); code != 0 || diagnostic.Len() != 0 {
		t.Fatalf("code=%d stderr=%q", code, diagnostic.String())
	}
	var report struct {
		Analysis struct {
			DataBasis string              `json:"data_basis"`
			Options   []chainEnrichOption `json:"options"`
		} `json:"analysis"`
		Input json.RawMessage `json:"input"`
	}
	if err := json.Unmarshal(out.Bytes(), &report); err != nil {
		t.Fatal(err)
	}
	if report.Analysis.DataBasis != "caller_supplied_unverified" || len(report.Analysis.Options) != 1 {
		t.Fatalf("unexpected report: %s", out.String())
	}
	row := report.Analysis.Options[0]
	if row.ImpliedVol == nil || row.Delta == nil || row.Gamma == nil || row.Vega == nil || row.Theta == nil || row.Rho == nil || len(row.Flags) != 0 || *row.Midpoint != 4.1 {
		t.Fatalf("missing model result: %+v", row)
	}
	var original, retained any
	if err := json.Unmarshal([]byte(raw), &original); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(report.Input, &retained); err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(report.Input, []byte(`"source": "synthetic-only"`)) || !bytes.Contains(report.Input, []byte(`"keep": "yes"`)) || !equalJSON(original, retained) {
		t.Fatalf("input provenance/metadata was not retained: %s", report.Input)
	}
	if !strings.Contains(optionsChainFixtureHelp, "options-chain --enrich INPUT.json") {
		t.Fatal("enrichment syntax missing from options-chain help")
	}
}

func TestOptionsChainEnrichFlagsSuppressModelValues(t *testing.T) {
	tests := []struct{ name, quote, flag string }{
		{"missing", `null`, "missing_quote"},
		{"crossed", `{"bp":4.2,"ap":4,"bs":2,"as":3,"t":"2026-12-07T14:59:00Z"}`, "crossed_market"},
		{"stale", `{"bp":4,"ap":4.2,"bs":2,"as":3,"t":"2026-12-07T14:00:00Z"}`, "stale_quote"},
		{"illiquid zero bid", `{"bp":0,"ap":4.2,"bs":2,"as":3,"t":"2026-12-07T14:59:00Z"}`, "illiquid"},
		{"illiquid no size", `{"bp":4,"ap":4.2,"t":"2026-12-07T14:59:00Z"}`, "illiquid"},
		{"illiquid fractional size", `{"bp":4,"ap":4.2,"bs":1.5,"as":3,"t":"2026-12-07T14:59:00Z"}`, "illiquid"},
		{"missing timestamp", `{"bp":4,"ap":4.2,"bs":2,"as":3}`, "missing_quote_timestamp"},
		{"invalid timestamp", `{"bp":4,"ap":4.2,"bs":2,"as":3,"t":"bad"}`, "missing_quote_timestamp"},
		{"locked", `{"bp":4,"ap":4,"bs":2,"as":3,"t":"2026-12-07T14:59:00Z"}`, "locked_market"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			selection, err := parseChainEnrichArgs([]string{"chain.json", "--spot=100", "--rate=0.03", "--as-of=" + enrichAsOf})
			if err != nil {
				t.Fatal(err)
			}
			rows, err := enrichOptionChain([]byte(enrichFixture(tc.quote)), selection)
			if err != nil || len(rows) != 1 {
				t.Fatalf("rows=%v err=%v", rows, err)
			}
			if !hasAnyFlag(rows[0].Flags, tc.flag) {
				t.Fatalf("flags=%v want %s", rows[0].Flags, tc.flag)
			}
			if rows[0].ImpliedVol != nil || rows[0].Delta != nil || rows[0].Midpoint == nil && tc.name != "missing" && tc.name != "crossed" {
				t.Fatalf("invalid observation acquired model data: %+v", rows[0])
			}
		})
	}
}

func TestOptionsChainEnrichRejectsUnsafeOrUnsupportedInput(t *testing.T) {
	for _, raw := range []string{
		`{"snapshots":{},"next_page_token":"more"}`,
		`{"snapshots":null,"next_page_token":null}`,
		`{"snapshots":{"DEMO270115C00100000":null},"next_page_token":null}`,
	} {
		if err := requireEnrichRejected(raw); err != nil {
			t.Fatal(err)
		}
	}
	for _, raw := range []string{
		`{"snapshots":{},"next_page_token":null,"snapshots":{}}`,
		`{"snapshots":{},"next_page_token":null} {}`,
	} {
		if validChainEnrichJSON([]byte(raw)) {
			t.Fatalf("accepted duplicate/trailing JSON: %s", raw)
		}
	}
	for _, args := range [][]string{
		{"x", "--spot", "NaN", "--rate", "0", "--as-of", enrichAsOf},
		{"x", "--spot", "100", "--rate", "1.01", "--as-of", enrichAsOf},
		{"x", "--spot", "100", "--rate", "0", "--as-of", "bad"},
		{"x", "--spot", "100", "--rate", "0", "--as-of", enrichAsOf, "--max-quote-age", "25h"},
		{"x", "--spot", "100", "--rate", "0", "--as-of", enrichAsOf, "--spot", "101"},
	} {
		if _, err := parseChainEnrichArgs(args); err == nil {
			t.Fatalf("accepted invalid arguments %q", args)
		}
	}
}

func requireEnrichRejected(raw string) error {
	selection, err := parseChainEnrichArgs([]string{"x", "--spot=100", "--rate=0", "--as-of=" + enrichAsOf})
	if err != nil {
		return err
	}
	if _, err := enrichOptionChain([]byte(raw), selection); err == nil {
		return fmt.Errorf("accepted invalid input %s", raw)
	}
	return nil
}

func equalJSON(a, b any) bool {
	left, e1 := json.Marshal(a)
	right, e2 := json.Marshal(b)
	return e1 == nil && e2 == nil && bytes.Equal(left, right)
}

func FuzzValidChainEnrichJSON(f *testing.F) {
	f.Add(enrichFixture(`{"bp":1,"ap":2,"bs":1,"as":1,"t":"2026-12-07T14:59:00Z"}`))
	f.Add(`{"x":1,"x":2}`)
	f.Add(`[]`)
	f.Fuzz(func(t *testing.T, input string) {
		if len(input) > optionsChainEnrichMaxInputBytes || !validChainEnrichJSON([]byte(input)) {
			return
		}
		selection, err := parseChainEnrichArgs([]string{"fixture.json", "--spot=100", "--rate=0.02", "--as-of=" + enrichAsOf})
		if err != nil {
			t.Fatal(err)
		}
		_, _ = enrichOptionChain([]byte(input), selection)
	})
}
