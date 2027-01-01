//go:build linux

package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"gelt/internal/alerts"
)

const alertFixtureJSON = `{
	"synthetic":true,"tier3_locked":true,"cooldown_seconds":10,
	"alerts":[
		{"timestamp":"2025-01-01T00:00:00Z","code":"SLOW","message":"feed delayed"},
		{"timestamp":"2025-01-01T00:00:09.999999999Z","code":"SLOW","message":"feed delayed"},
		{"timestamp":"2025-01-01T00:00:10Z","code":"SLOW","message":"feed delayed"},
		{"timestamp":"2025-01-01T00:00:11Z","code":"BREAKER_LATCHED","message":"Bearer invented-a"},
		{"timestamp":"2025-01-01T00:00:12Z","code":"BREAKER_LATCHED","message":"Bearer invented-a"},
		{"timestamp":"2025-01-01T00:00:13Z","code":"WARN","message":"secret=invented-b"},
		{"timestamp":"2025-01-01T00:00:14Z","code":"WARN","message":"API_KEY: invented-c"}
	]
}`

func writeAlertFixture(t *testing.T, path, data string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(data), 0600); err != nil {
		t.Fatal(err)
	}
}

func TestAuditAlertsCLI(t *testing.T) {
	path := filepath.Join(privateReplayDir(t), "alerts.json")
	writeAlertFixture(t, path, alertFixtureJSON)
	raw := runOperatorCLI(t, 0, "audit-alerts", "--fixture", path)
	var r alerts.AuditReport
	if bytes.Contains(raw, []byte("invented")) || json.Unmarshal(raw, &r) != nil ||
		!r.Synthetic || !r.Tier3Locked || r.CooldownSeconds != 10 || r.Suppressed != 1 || len(r.Emitted) != 6 ||
		r.Emitted[0].Message != "feed delayed" || r.Emitted[1].Timestamp.Second() != 10 {
		t.Fatal("unexpected alert report")
	}
	for i, e := range r.Emitted[2:] {
		if e.Message != "[REDACTED]" || e.Critical != (i < 2) || i < 2 && e.Code != "BREAKER_LATCHED" {
			t.Errorf("incorrect critical bypass or redaction at %d", i+2)
		}
	}
	if !bytes.Equal(raw, runOperatorCLI(t, 0, "audit-alerts", "-fixture="+path)) {
		t.Fatal("non-deterministic report")
	}
	for _, replacement := range []string{"bad", "00:00:10Z", "00:00:14.1234567890Z"} {
		writeAlertFixture(t, path, strings.Replace(alertFixtureJSON, "00:00:14Z", replacement, 1))
		if len(runOperatorCLI(t, 1, "audit-alerts", "--fixture", path)) != 0 {
			t.Fatal("emitted partial report on invalid final timestamp")
		}
	}
}

func TestAuditAlertsStrictFixture(t *testing.T) {
	path := filepath.Join(privateReplayDir(t), "alerts.json")
	for _, tc := range []struct{ from, to string }{
		{`"synthetic":true`, `"synthetic":false`},
		{`"tier3_locked":true`, `"tier3_locked":false`},
		{`"tier3_locked":true`, `"tier3_locked":false,"tier3_locked":true`},
		{`"tier3_locked"`, `"TIER3_LOCKED"`},
		{`"cooldown_seconds":10,`, ""},
		{`"cooldown_seconds":10`, `"cooldown_seconds":-1`},
		{`"cooldown_seconds":10`, `"cooldown_seconds":null`},
		{`"cooldown_seconds":10`, `"cooldown_seconds":0.5`},
		{`"cooldown_seconds":10`, `"cooldown_seconds":9223372036854775808`},
		{`"code":"SLOW"`, `"code":"SLOW","code":"SLOW"`},
		{`"message"`, `"Message"`},
		{`"message":"feed delayed"`, `"message":null`},
		{`"alerts"`, `"extra":true,"alerts"`},
		{alertFixtureJSON, alertFixtureJSON + "{}"},
	} {
		writeAlertFixture(t, path, strings.Replace(alertFixtureJSON, tc.from, tc.to, 1))
		var out bytes.Buffer
		if err := auditAlerts([]string{"--fixture", path}, &out); err == nil || out.Len() != 0 || strings.Contains(err.Error(), "invented") {
			t.Errorf("unsafe result for replacement %q", tc.to)
		}
	}
}

func TestAuditAlertsPathsAndFlags(t *testing.T) {
	dir := privateReplayDir(t)
	path := filepath.Join(dir, "alerts.json")
	writeAlertFixture(t, path, alertFixtureJSON)
	blocked := filepath.Join(dir, "SeAlEd-HoLdOuT-synthetic.json")
	writeAlertFixture(t, blocked, alertFixtureJSON)
	link := filepath.Join(dir, "alias.json")
	if err := os.Symlink(path, link); err != nil {
		t.Fatal(err)
	}
	if len(runOperatorCLI(t, 1, "-mode", "replay", "audit-alerts", "--fixture", path)) != 0 {
		t.Fatal("misplaced command reached replay")
	}
	for _, args := range [][]string{
		{}, {"--fixture", blocked}, {"--fixture", link}, {"--fixture", "relative.json"},
		{"--fixture", path, "--fixture", path}, {"--fixture", path, "--op", "status"},
		{"--fixture", path, "--watch-file", path}, {"--fixture", path, "--paper"},
		{"--fixture", path, "extra"}, {"--fixture", path, "--"},
	} {
		if len(runOperatorCLI(t, 1, append([]string{"audit-alerts"}, args...)...)) != 0 {
			t.Errorf("unexpected output for %v", args)
		}
	}
}
