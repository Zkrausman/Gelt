//go:build linux

package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
	"testing"
	"time"

	"gelt/internal/buildinfo"
	"gelt/pkg/store"
)

func TestReplayCLI(t *testing.T) {
	if os.Getenv("GELT_FLEET_TEST_CHILD") == "1" {
		os.Args = append([]string{"fleet"}, os.Args[3:]...)
		main()
		os.Exit(0)
	}
	dir := t.TempDir()
	tape := filepath.Join(t.TempDir(), "bars.csv")
	if err := os.WriteFile(tape, []byte("symbol,t,o,h,l,c,v\nBTC/USD,2025-01-01T00:00:00Z,1,2,1,1,0\nETH/USD,2025-01-01T00:00:00Z,1,2,1,2,0\nBTC/USD,2025-01-02T00:00:00Z,1,2,1,1,0\n"), 0600); err != nil {
		t.Fatal(err)
	}
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(exe, "-test.run=^TestReplayCLI$", "--", "-mode", "replay", "-state", dir, "-manifests", "manifests", "-tape", tape) // #nosec G204 -- this test binary
	cmd.Env = append(os.Environ(), "GELT_FLEET_TEST_CHILD=1")
	out, err := cmd.Output()
	var summary []struct{ Mode string }
	if err != nil || json.Unmarshal(out, &summary) != nil || len(summary) != 5 || summary[0].Mode != "replay" {
		t.Fatalf("%v %s", err, out)
	}
	raw, err := os.ReadFile(filepath.Join(dir, "fleet.export.json")) // #nosec G304 -- test fixture
	var x struct {
		Schema    string
		Lifecycle struct{ Strategies []struct{ Stage string } }
		Books     []struct{ Virtual map[string]string }
	}
	if err != nil || json.Unmarshal(raw, &x) != nil || x.Schema != "gelt.synthetic.replay.v1" || len(x.Lifecycle.Strategies) != 5 || x.Lifecycle.Strategies[0].Stage != "replay" || len(x.Books) != 5 || x.Books[0].Virtual["Cash"] != "10000000000" {
		t.Fatal(err, string(raw))
	}
}

func TestSpineCLI(t *testing.T) {
	dir, err := os.MkdirTemp("", "spine-cli-")
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := os.RemoveAll(dir); err != nil {
			t.Error(err)
		}
	}()
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	fixture := "../../test/shadow_e2e/testdata/"
	sentinel := t.TempDir()
	marker := filepath.Join(sentinel, "marker")
	if err := os.WriteFile(marker, []byte("untouched"), 0600); err != nil {
		t.Fatal(err)
	}
	run := func(args ...string) ([]byte, error) {
		flags := []string{"-test.run=^TestReplayCLI$", "--", "-spine", "-state", dir, "-tape", fixture + "bars.json", "-manifests", fixture + "manifests"}
		cmd := exec.Command(exe, append(flags, args...)...) // #nosec G204 -- this test binary
		cmd.Env = []string{"GELT_FLEET_TEST_CHILD=1", "GELT_TELEMETRY_BACKEND=thneed", "GELT_TELEMETRY_THNEED=true",
			"GELT_THNEED_BRAIN_PATH=" + sentinel, "GELT_BEADS_BRAIN_PATH=" + sentinel}
		return cmd.Output()
	}
	for _, args := range [][]string{{"-mode", "live-forward"}, {"-sha256", "wrong"},
		{"-spine=false", "-spine-summary"}, {"-spine=false", "-spine-summary", "-mode", "live-forward"},
		{"-spine-summary", "-mode", "live-forward"}, {"-spine-summary", "-sha256", "wrong"}} {
		if _, err = run(args...); err == nil {
			t.Fatalf("accepted %v", args)
		}
	}
	data, err := run()
	var view struct {
		Fleet     []struct{ Equity string }
		Lifecycle struct {
			Locked bool `json:"tier3_locked"`
		}
	}
	if err != nil || json.Unmarshal(data, &view) != nil || len(view.Fleet) != 2 || view.Fleet[0].Equity != "11408.00" || !view.Lifecycle.Locked {
		t.Fatalf("%v %s", err, data)
	}
	// A state alias is supported, but the spine child itself must be fresh.
	second, alias := filepath.Join(dir, "second"), filepath.Join(dir, "alias")
	if err := os.Mkdir(second, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("second", alias); err != nil {
		t.Fatal(err)
	}
	summary, err := run("-spine-summary", "-state", alias)
	if err != nil {
		t.Fatal(err)
	}
	for _, root := range []string{dir, second} {
		raw, err := os.ReadFile(filepath.Join(root, "spine", "reports", "shadow-status.json")) // #nosec G304 -- private replay output
		if err != nil || !json.Valid(summary) || !bytes.Equal(raw, summary) {
			t.Fatalf("summary mismatch: %v %s", err, summary)
		}
	}
	blocked := t.TempDir()
	if err := os.Symlink(sentinel, filepath.Join(blocked, "spine")); err != nil {
		t.Fatal(err)
	}
	if _, err := run("-spine-summary", "-state", blocked); err == nil {
		t.Fatal("accepted existing spine symlink")
	}
	entries, err := os.ReadDir(sentinel)
	if err != nil || len(entries) != 1 || entries[0].Name() != "marker" {
		t.Fatalf("unexpected legacy writes: %v %v", entries, err)
	}
	if raw, err := os.ReadFile(marker); err != nil || string(raw) != "untouched" { // #nosec G304 -- temporary sentinel
		t.Fatalf("sentinel changed: %v %s", err, raw)
	}
}

// Each invocation enters main in a fresh process. No registry, latches,
// cached grant or in-memory cursor can survive the split run.
func TestForwardSpineProcessRestart(t *testing.T) {
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	inbox := t.TempDir()
	const manifest = `{"version":1,"strategy_id":"alpha","fee_bps":25,"slippage_bps":5,"starting_cash":"10000","rules":[{"schema":"crypto-rules/v5","venue":"alpaca","symbol":"ETH/USD","timeframe":"1h","position":"LONG","cash":"zero","min_hold_hours":0,"cooldown_hours":0,"session_utc_start":0,"session_utc_end":0,"atr_period":0,"atr_trail_mult_bps":0,"signals":[{"kind":"donchian_channel","n":1,"m":1}]}]}`
	if err = os.WriteFile(filepath.Join(inbox, "alpha.json"), []byte(manifest), 0600); err != nil {
		t.Fatal(err)
	}
	var frames []json.RawMessage
	start := time.Date(2025, 1, 1, 0, 0, 0, 0, time.UTC)
	for i := range 24 {
		at := start.Add(time.Duration(i+1) * time.Hour)
		price := 100 + i
		frames = append(frames, fmt.Appendf(nil, `{"as_of":"%s","bars":[{"Symbol":"ETH/USD","T":"%s","O":"%d","H":"%d","L":"%d","C":"%d","V":"1","Timeframe":"1Hour","Closed":true}]}`,
			at.Format(time.RFC3339), at.Add(-time.Hour).Format(time.RFC3339), price, price, price, price))
	}
	run := func(state string, frames []json.RawMessage) *exec.Cmd {
		t.Helper()
		path := filepath.Join(dir, "input.json")
		raw, e := json.Marshal(frames)
		if e != nil {
			t.Fatal(e)
		}
		if e = os.WriteFile(path, raw, 0600); e != nil {
			t.Fatal(e)
		}
		cmd := exec.CommandContext(t.Context(), exe, "-test.run=^TestReplayCLI$", "--", "-spine", "-mode", "live-forward", "-state", state, "-manifests", inbox, "-tape", path) // #nosec G204 -- this test binary with private synthetic fixtures
		cmd.Env = []string{"GELT_FLEET_TEST_CHILD=1", "GORACE=atexit_sleep_ms=0", "GOMAXPROCS=2"}
		return cmd
	}
	play := func(state string, frames []json.RawMessage) []byte {
		t.Helper()
		raw, e := run(state, frames).CombinedOutput()
		var view struct {
			buildinfo.Metadata
			Fleet     []struct{ At time.Time }
			Lifecycle struct {
				Locked bool `json:"tier3_locked"`
			}
		}
		var last struct {
			At time.Time `json:"as_of"`
		}
		if e != nil || json.Unmarshal(frames[len(frames)-1], &last) != nil || json.Unmarshal(raw, &view) != nil || !view.Lifecycle.Locked || len(view.Fleet) != 1 || !view.Fleet[0].At.Add(time.Hour).Equal(last.At) {
			t.Fatalf("invalid CLI output %v %s", e, raw)
		}
		if view.Version != buildinfo.Version || view.Commit != buildinfo.Commit {
			t.Fatalf("forward provenance: %+v", view.Metadata)
		}
		return raw
	}
	transcript := func(state string) []byte {
		t.Helper()
		dsn := url.URL{Scheme: "file", Path: filepath.Join(state, "forward", "fleet.db"), RawQuery: "mode=ro"}
		db, e := store.OpenFleetStore(dsn.String())
		if e != nil {
			t.Fatal(e)
		}
		defer func() {
			if e := db.Close(); e != nil {
				t.Error(e)
			}
		}()
		var buf bytes.Buffer
		if e = db.ExportJSONL(t.Context(), &buf); e != nil {
			t.Fatal(e)
		}
		for _, file := range []string{"fleet.export.json", "snapshot.json", "routes.json"} {
			data, e := os.ReadFile(filepath.Clean(filepath.Join(state, "forward", "current", file)))
			if e != nil {
				t.Fatal(e)
			}
			buf.Write(data)
		}
		return buf.Bytes()
	}
	whole, split := t.TempDir(), t.TempDir()
	want := play(whole, frames)
	all := transcript(whole)
	if bytes.Count(all, []byte(`"table":"fills"`)) != 1 || bytes.Count(all, []byte(`"table":"lifecycle_receipts"`)) != len(frames) {
		t.Fatal("unexpected fill or receipt count")
	}
	first := play(split, frames[:4])
	before := transcript(split)
	if bytes.Count(before, []byte(`"table":"fills"`)) != 1 {
		t.Fatal("no fill before checkpoint")
	}
	if got := play(split, frames[3:4]); !bytes.Equal(first, got) || !bytes.Equal(before, transcript(split)) {
		t.Fatal("same bar mutated transcript")
	}
	if got := play(split, frames[4:]); !bytes.Equal(want, got) || !bytes.Equal(all, transcript(split)) {
		t.Fatal("fresh process diverged from uninterrupted run")
	}
	for _, sig := range []os.Signal{os.Interrupt, syscall.SIGTERM} {
		state := t.TempDir()
		cmd := run(state, frames)
		if err = cmd.Start(); err != nil {
			t.Fatal(err)
		}
		done := make(chan error, 1)
		go func() { done <- cmd.Wait() }()
		deadline := time.After(10 * time.Second)
		for {
			if _, e := os.Readlink(filepath.Join(state, "forward", "current")); e == nil {
				break
			}
			select {
			case e := <-done:
				t.Fatalf("exited before drain: %v", e)
			case <-deadline:
				t.Fatal("no committed bar before signal")
			case <-time.After(time.Millisecond):
			}
		}
		if err = cmd.Process.Signal(sig); err != nil {
			t.Fatal(err)
		}
		select {
		case e := <-done:
			if e != nil {
				t.Fatal(e)
			}
		case <-deadline:
			t.Fatal("drain blocked")
		}
		n := bytes.Count(transcript(state), []byte(`"table":"lifecycle_receipts"`))
		if n < 1 || n >= len(frames) {
			t.Fatalf("signal did not stop at a bar boundary: %d", n)
		}
		if got := play(state, frames); !bytes.Equal(want, got) || !bytes.Equal(all, transcript(state)) {
			t.Fatal("signal restart divergence")
		}
	}
}

func TestPaperOptInFailsBeforeState(t *testing.T) {
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{
		{"-paper", "-spine", "-mode", "live-forward", "-manifests", "manifests"},
		{"-paper", "-mode", "live-forward"}, {"-spine", "--paper"},
		{"-mode", "live-forward", "-manifests", "missing", "--", "-paper"},
		{"-mode", "live-forward", "-manifests", "-paper"},
		{"-mode", "live-forward", "-manifests", "missing", "-paper", "-paper=false"},
	} {
		dir := t.TempDir()
		flags := []string{"-test.run=^TestReplayCLI$", "--", "-state", dir}
		cmd := exec.CommandContext(t.Context(), exe, append(flags, args...)...) // #nosec G204 -- this test binary only
		cmd.Env = []string{"GELT_FLEET_TEST_CHILD=1", "GORACE=atexit_sleep_ms=0", "GOMAXPROCS=2"}
		out, err := cmd.CombinedOutput()
		if err == nil || !bytes.Contains(out, []byte("paper execution disabled")) {
			t.Fatal(err, string(out))
		}
		if files, err := os.ReadDir(dir); err != nil || len(files) != 0 {
			t.Fatal("opened state", err)
		}
	}
}
