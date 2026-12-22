package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"gelt/internal/shadowfleet"
)

func TestReplayExport(t *testing.T) {
	tape := filepath.Join(t.TempDir(), "bars.csv")
	if err := os.WriteFile(tape, []byte("symbol,t,o,h,l,c,v\nBTC/USD,2024-01-01T00:00:00Z,10,10,10,10,0\nETH/USD,2024-01-01T00:00:00Z,20,20,20,20,0\n"), 0600); err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	states, err := shadowfleet.Run(t.Context(), shadowfleet.Options{Mode: "replay", Dir: dir, Tape: tape, Manifests: "../gelt-shadow-fleet/manifests"})
	if err != nil || len(states) == 0 {
		t.Fatal(err)
	}
	args := []string{"-fleet", filepath.Join(dir, "fleet.export.json"), "-policy", "policy.example.json", "-as-of", "2024-01-02T00:00:00Z", "-state", t.TempDir()}
	for _, want := range []int{len(states), 0} {
		if n, err := run(args); err != nil || n != want {
			t.Fatal(n, err)
		}
	}
}

// Use the producer's mocked forward file, narrowed to a healthy book.
func TestForwardContinuityAndGapEdges(t *testing.T) {
	raw, err := os.ReadFile("../../internal/shadowfleet/testdata/forward-gap.json")
	if err != nil {
		t.Fatal(err)
	}
	var f struct {
		Schema   string
		Mode     string `json:"mode"`
		Expected string `json:"expected_bar_ts"`
		Source   struct {
			Mode, SHA256, Start string
			Enrolled            map[string]string
		}
		Fleet []map[string]any
	}
	if err = json.Unmarshal(raw, &f); err != nil {
		t.Fatal(err)
	}
	f.Fleet = f.Fleet[1:2]
	s := f.Fleet[0]
	id := s["strategy_id"].(string)
	enrolled := s["trade_from"].(string)
	f.Source.Enrolled = map[string]string{id: enrolled}
	input := filepath.Join(t.TempDir(), "fleet.forward.json")
	dir := t.TempDir()
	check := func(want, alerts int) {
		t.Helper()
		data, err := json.Marshal(f)
		if err != nil {
			t.Fatal(err)
		}
		if err = os.WriteFile(input, data, 0600); err != nil {
			t.Fatal(err)
		}
		n, err := run([]string{"-fleet", input, "-policy", "policy.example.json", "-as-of", f.Expected, "-state", dir})
		if want < 0 {
			if err == nil {
				t.Error("accepted changed or unproven forward identity")
			}
		} else if err != nil || n != want {
			t.Fatalf("got %d, want %d: %v", n, want, err)
		}
		audit, err := os.ReadFile(filepath.Join(dir, "alerts.jsonl")) // #nosec G304 -- temporary test directory
		if err != nil || bytes.Count(audit, []byte(`"event_type":"feed_gap"`)) != alerts {
			t.Errorf("want %d gap alerts, got %s %v", alerts, audit, err)
		}
	}
	check(1, 0)
	check(0, 0)
	s["Freshness"] = "gap"
	f.Expected = "2024-06-02T00:00:00Z"
	check(0, 1)
	check(0, 1)
	s["bar_ts"] = f.Expected
	check(1, 1)
	s["Freshness"] = "current"
	check(0, 1)
	s["Freshness"] = "gap"
	check(0, 2)
	s["Freshness"] = "current"
	f.Expected = "2024-06-03T00:00:00Z"
	s["bar_ts"] = f.Expected
	start := f.Source.Start
	f.Source.Start = "2024-05-29T00:00:00Z"
	check(-1, 2)
	f.Source.Start = ""
	check(-1, 2)
	f.Source.Start = start
	delete(f.Source.Enrolled, id)
	check(-1, 2)
	f.Source.Enrolled[id] = "2024-06-02T00:00:00Z"
	s["trade_from"] = f.Source.Enrolled[id]
	check(-1, 2)
	f.Source.Enrolled[id] = enrolled
	check(-1, 2)
	s["trade_from"] = enrolled
	check(1, 2)
	check(0, 2)
	f.Source.Enrolled["later"] = "2024-06-05T00:00:00Z"
	check(0, 2)
	delete(f.Source.Enrolled, "later")
	check(-1, 2)
	f.Source.Enrolled["later"] = "2024-06-05T00:00:00Z"
	path := filepath.Join(dir, "binding.json")
	data, err := os.ReadFile(path) // #nosec G304 -- temporary test directory
	if err != nil {
		t.Fatal(err)
	}
	var pin map[string]any
	if err = json.Unmarshal(data, &pin); err != nil {
		t.Fatal(err)
	}
	pin["Enrolled"] = map[string]string{}
	data, err = json.Marshal(pin)
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(path, data, 0600); err != nil {
		t.Fatal(err)
	}
	check(-1, 2)
}

func TestDigestCommand(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "alerts.jsonl")
	if err := os.WriteFile(file, []byte(`{"table":"alerts","ts_utc":"2025-01-02T00:00:00Z","message":"api_key=do-not-echo"}`), 0600); err != nil {
		t.Fatal(err)
	}
	args := []string{"-digest", "-period", "daily", "-as-of", "2025-01-02T00:00:00Z", "-store", file, "-fleet", filepath.Join(dir, "missing")}
	var first, again, markdown bytes.Buffer
	for _, out := range []*bytes.Buffer{&first, &again} {
		if _, err := execute(args, out); err != nil {
			t.Fatal(err)
		}
	}
	var report struct {
		Markdown string
		Store    struct{ Counts map[string]int }
	}
	if !bytes.Equal(first.Bytes(), again.Bytes()) || json.Unmarshal(first.Bytes(), &report) != nil || report.Store.Counts["redacted_alerts"] != 1 || bytes.Contains(first.Bytes(), []byte("do-not-echo")) {
		t.Fatal("invalid digest output")
	}
	if _, err := execute(append(args, "-format", "markdown"), &markdown); err != nil || report.Markdown != markdown.String() || !bytes.Contains(markdown.Bytes(), []byte("## Shadowfleet snapshot\n\nunavailable")) {
		t.Fatal("inconsistent Markdown", err)
	}
	for _, extra := range [][]string{{"-state", dir}, {"-period", "monthly"}, {"-as-of", "do-not-echo"}, {"-format", "html"}} {
		var out bytes.Buffer
		if _, err := execute(append(args, extra...), &out); err == nil || bytes.Contains([]byte(err.Error()), []byte("do-not-echo")) || out.Len() != 0 {
			t.Fatal("unsafe digest arguments accepted")
		}
	}
	if entries, err := os.ReadDir(dir); err != nil || len(entries) != 1 {
		t.Fatal("unexpected writes", err)
	}
}

func TestDigestParseErrorRedaction(t *testing.T) {
	for _, args := range [][]string{
		{"-digest=api_key=synthetic-secret"},
		{"--digest=synthetic-secret"},
		{"-synthetic-secret", "-digest"},
	} {
		var out bytes.Buffer
		_, err := execute(args, &out)
		if err == nil || err.Error() != "invalid digest options" || out.Len() != 0 {
			t.Fatal("digest parse error was not sanitized")
		}
	}
}
