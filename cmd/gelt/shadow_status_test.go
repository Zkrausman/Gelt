package main

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"gelt/pkg/shadow"
)

func TestShadowStatusRecordedRows(t *testing.T) {
	path := filepath.Join(t.TempDir(), "shadow.json")
	data := []byte(`[
		{"id":"open-known","plan_name":"synthetic","symbol":"A","status":"OPEN","pnl_usd":1.25},
		{"id":"open-zero","plan_name":"synthetic","symbol":"B","status":"OPEN","pnl_usd":0,"entry_price":10,"market_price":20},
		{"id":"open-missing","plan_name":"synthetic","symbol":"C","status":"OPEN"},
		{"id":"closed-gain","status":"CLOSED","pnl_usd":2},
		{"id":"closed-loss","status":"CLOSED","pnl_usd":-0.5},
		{"id":"closed-zero","status":"CLOSED","pnl_usd":0,"exit_price":10}
	]`)
	if err := os.WriteFile(path, data, 0600); err != nil {
		t.Fatal(err)
	}
	var out, diagnostic bytes.Buffer
	if code := writeShadowStatus(shadow.NewStore(path, ""), &out, &diagnostic); code != 0 || diagnostic.Len() != 0 {
		t.Fatalf("code=%d stderr=%q", code, diagnostic.String())
	}
	for _, want := range []string{
		"RECORDED SIMULATION ONLY; NOT LIVE", `id="open-known" plan="synthetic" symbol="A" simulated_pnl_usd=1.25`,
		`id="open-zero" plan="synthetic" symbol="B" simulated_pnl_usd=unknown`, `id="open-missing" plan="synthetic" symbol="C" simulated_pnl_usd=unknown`,
		"Recorded entries: 6 (open=3 closed=3)", "Recorded open simulated P&L (USD): unknown (1/3 known)", "Recorded closed simulated P&L (USD): 1.5 (3/3 known)",
	} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("missing %q in %s", want, out.String())
		}
	}
	after, err := os.ReadFile(path)
	if err != nil || !bytes.Equal(after, data) {
		t.Fatalf("journal changed: %v", err)
	}
	files, err := os.ReadDir(filepath.Dir(path))
	if err != nil || len(files) != 1 {
		t.Fatalf("unexpected side effects: %v %v", files, err)
	}
}

func TestShadowStatusUnknownAndInvalid(t *testing.T) {
	for _, test := range []struct {
		name, data, want string
		code             int
	}{
		{"empty", `[]`, "Recorded entries: 0 (open=0 closed=0)", 0},
		{"missing P&L", `[{"id":"closed","status":"CLOSED","exit_price":10}]`, "Recorded closed simulated P&L (USD): unknown (0/1 known)", 0},
		{"null P&L", `[{"id":"closed","status":"CLOSED","pnl_usd":null,"exit_price":10}]`, "Recorded closed simulated P&L (USD): unknown (0/1 known)", 0},
		{"placeholder", `[{"id":"closed","status":"CLOSED","pnl_usd":0}]`, "Recorded closed simulated P&L (USD): unknown (0/1 known)", 0},
		{"malformed", `[{`, "", 1},
		{"bad status", `[{"id":"x","status":"UNKNOWN"}]`, "", 1},
		{"duplicate IDs", `[{"id":"x","status":"CLOSED"},{"id":"X","status":"CLOSED"}]`, "", 1},
	} {
		t.Run(test.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "shadow.json")
			if err := os.WriteFile(path, []byte(test.data), 0600); err != nil {
				t.Fatal(err)
			}
			var out, diagnostic bytes.Buffer
			if got := writeShadowStatus(shadow.NewStore(path, ""), &out, &diagnostic); got != test.code {
				t.Fatalf("code=%d, stderr=%s", got, diagnostic.String())
			}
			if test.code != 0 {
				if out.Len() != 0 || diagnostic.Len() == 0 {
					t.Fatal("failure must not print summary")
				}
			} else if !strings.Contains(out.String(), test.want) || diagnostic.Len() != 0 {
				t.Fatalf("output=%q stderr=%q", out.String(), diagnostic.String())
			}
		})
	}
}

func TestShadowStatusJSONRejectsDuplicateJournalKeys(t *testing.T) {
	for _, data := range []string{
		`[{"id":"x","status":"CLOSED","status":"OPEN"}]`,
		`[{"id":"x","status":"OPEN","Status":"CLOSED"}]`,
		`[{"id":"x","ID":"other","status":"CLOSED"}]`,
	} {
		t.Run(data, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "shadow.json")
			if err := os.WriteFile(path, []byte(data), 0600); err != nil {
				t.Fatal(err)
			}
			var out, diagnostic bytes.Buffer
			if code := writeShadowStatusJSON(shadow.NewStore(path, ""), &out, &diagnostic); code != 1 || out.Len() != 0 || diagnostic.String() != "shadow-status: journal replay unavailable\n" {
				t.Fatalf("code=%d out=%q diagnostic=%q", code, out.String(), diagnostic.String())
			}
		})
	}
}

func TestShadowStatusUnexpectedArguments(t *testing.T) {
	var out, diagnostic bytes.Buffer
	if code := runShadowStatus([]string{"--daemon"}, &out, &diagnostic); code != 1 || out.Len() != 0 || diagnostic.String() != "Usage: gelt shadow-status [--json]\n" {
		t.Fatalf("code=%d out=%q stderr=%q", code, out.String(), diagnostic.String())
	}
}

func TestShadowStatusJSONIsSanitizedAndPreservesMissingness(t *testing.T) {
	path := filepath.Join(t.TempDir(), "shadow.json")
	data := []byte(`[
		{"id":"private-id-canary","plan_name":"private-plan-canary","symbol":"private-symbol-canary","status":"OPEN","pnl_usd":1.25},
		{"id":"closed-known","status":"CLOSED","pnl_usd":-0.5},
		{"id":"closed-missing","status":"CLOSED"}
	]`)
	if err := os.WriteFile(path, data, 0600); err != nil {
		t.Fatal(err)
	}
	var out, diagnostic bytes.Buffer
	if code := writeShadowStatusJSON(shadow.NewStore(path, ""), &out, &diagnostic); code != 0 || diagnostic.Len() != 0 {
		t.Fatalf("code=%d stderr=%q", code, diagnostic.String())
	}
	want := "{\"data_basis\":\"recorded_simulation_only\",\"entry_count\":3,\"open_count\":1,\"closed_count\":2,\"open_simulated_pnl_usd\":1.25,\"open_pnl_known_count\":1,\"closed_simulated_pnl_usd\":null,\"closed_pnl_known_count\":1,\"analytical_observation_count\":0,\"supplied_risk_within_limits_count\":0,\"supplied_risk_limit_exceeded_count\":0,\"supplied_risk_unavailable_count\":0,\"supplied_circuit_breaker_clear_count\":0,\"supplied_circuit_breaker_halted_count\":0,\"supplied_circuit_breaker_unavailable_count\":0}\n"
	if out.String() != want || strings.Contains(out.String(), "private-") {
		t.Fatalf("unexpected sanitized JSON: %s", out.String())
	}
	after, err := os.ReadFile(path)
	if err != nil || !bytes.Equal(after, data) {
		t.Fatalf("journal changed: %v", err)
	}
}

func TestShadowStatusJSONRejectsEntryCountAboveReportLimit(t *testing.T) {
	path := filepath.Join(t.TempDir(), "shadow.json")
	var data strings.Builder
	data.WriteByte('[')
	for i := 0; i <= shadow.RecordedReplayMaxEntries; i++ {
		if i > 0 {
			data.WriteByte(',')
		}
		fmt.Fprintf(&data, `{"id":"closed-%d","status":"CLOSED"}`, i)
	}
	data.WriteByte(']')
	if err := os.WriteFile(path, []byte(data.String()), 0600); err != nil {
		t.Fatal(err)
	}
	var out, diagnostic bytes.Buffer
	if code := writeShadowStatusJSON(shadow.NewStore(path, ""), &out, &diagnostic); code != 1 || out.Len() != 0 || diagnostic.String() != "shadow-status: journal replay unavailable\n" {
		t.Fatalf("code=%d out=%q diagnostic=%q", code, out.String(), diagnostic.String())
	}
}

func TestShadowStatusJSONRejectsJournalAboveByteLimitBeforeDecode(t *testing.T) {
	path := filepath.Join(t.TempDir(), "shadow.json")
	file, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := file.Write([]byte("[")); err != nil {
		t.Fatal(err)
	}
	if err := file.Truncate(shadow.RecordedStatusReportMaxBytes + 1); err != nil {
		t.Fatal(err)
	}
	if err := file.Close(); err != nil {
		t.Fatal(err)
	}
	var out, diagnostic bytes.Buffer
	if code := writeShadowStatusJSON(shadow.NewStore(path, ""), &out, &diagnostic); code != 1 || out.Len() != 0 || diagnostic.String() != "shadow-status: journal replay unavailable\n" {
		t.Fatalf("code=%d out=%q diagnostic=%q", code, out.String(), diagnostic.String())
	}
}

func TestShadowStatusFailsClosedOnCorruptObservationJournal(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	tradePath := filepath.Join(home, ".gelt", "journals", "shadow_journal.json")
	observationPath := shadow.ShadowObservationJournalPath(tradePath)
	if err := os.MkdirAll(filepath.Dir(observationPath), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(observationPath, []byte(`[{`), 0600); err != nil {
		t.Fatal(err)
	}
	var out, diagnostic bytes.Buffer
	if code := runShadowStatus([]string{"--json"}, &out, &diagnostic); code != 1 || out.Len() != 0 || diagnostic.String() != "shadow-status: journal replay unavailable\n" {
		t.Fatalf("code=%d out=%q stderr=%q", code, out.String(), diagnostic.String())
	}
}

func TestShadowStatusDefaultJournalPath(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	var out, diagnostic bytes.Buffer
	if code := runShadowStatus(nil, &out, &diagnostic); code != 0 || !strings.Contains(out.String(), "Recorded entries: 0 (open=0 closed=0)") || diagnostic.Len() != 0 {
		t.Fatalf("code=%d out=%q diagnostic=%q", code, out.String(), diagnostic.String())
	}
	if _, err := os.Stat(filepath.Join(home, ".gelt")); !os.IsNotExist(err) {
		t.Fatalf("read created a home directory: %v", err)
	}
	path := filepath.Join(home, ".gelt", "journals", "shadow_journal.json")
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(`[{"id":"recorded","status":"CLOSED","pnl_usd":-2}]`), 0600); err != nil {
		t.Fatal(err)
	}
	out.Reset()
	if code := runShadowStatus(nil, &out, &diagnostic); code != 0 || !strings.Contains(out.String(), "Recorded closed simulated P&L (USD): -2 (1/1 known)") || diagnostic.Len() != 0 {
		t.Fatalf("code=%d out=%q diagnostic=%q", code, out.String(), diagnostic.String())
	}
	out.Reset()
	if code := runShadowStatus([]string{"--json"}, &out, &diagnostic); code != 0 || out.String() != "{\"data_basis\":\"recorded_simulation_only\",\"entry_count\":1,\"open_count\":0,\"closed_count\":1,\"open_simulated_pnl_usd\":null,\"open_pnl_known_count\":0,\"closed_simulated_pnl_usd\":-2,\"closed_pnl_known_count\":1,\"analytical_observation_count\":0,\"supplied_risk_within_limits_count\":0,\"supplied_risk_limit_exceeded_count\":0,\"supplied_risk_unavailable_count\":0,\"supplied_circuit_breaker_clear_count\":0,\"supplied_circuit_breaker_halted_count\":0,\"supplied_circuit_breaker_unavailable_count\":0}\n" || diagnostic.Len() != 0 {
		t.Fatalf("JSON code=%d out=%q diagnostic=%q", code, out.String(), diagnostic.String())
	}
}
