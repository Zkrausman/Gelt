//go:build linux

package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

const tapePin = "52aec2744b74dc5849afe172c261b50d33fcbc2dd616689151a0eea3325cd36f"

// Use the existing child entry point so dispatch, exit codes and stdout
// are tested together, including attempts to mix live and operator flags.
func runOperatorCLI(t *testing.T, want int, args ...string) []byte {
	t.Helper()
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	scratch := t.TempDir()
	cmd := exec.Command(exe, append([]string{"-test.run=^TestReplayCLI$", "--"}, args...)...) // #nosec G204 -- this test binary
	cmd.Env = []string{"GELT_FLEET_TEST_CHILD=1", "TMPDIR=" + scratch}
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if cmd.ProcessState == nil || cmd.ProcessState.ExitCode() != want {
		t.Fatalf("%v: want exit %d, got %v: %s", args, want, err, stderr.Bytes())
	}
	if files, err := os.ReadDir(scratch); err != nil || len(files) != 0 {
		t.Fatalf("scratch not cleaned: %v %v", files, err)
	}
	if len(out) > 0 && !json.Valid(out) {
		t.Fatalf("invalid JSON: %s", out)
	}
	return out
}

func TestOperatorSpine(t *testing.T) {
	const fixture = "../../test/shadow_e2e/testdata/"
	args := []string{"--json", "-manifests", fixture + "manifests", "-tape", fixture + "bars.json", "-sha256", tapePin}
	data := runOperatorCLI(t, 0, append(args, "-op", "status")...)
	var status struct {
		Fleet     []struct{ Mode, Equity string }
		Lifecycle struct {
			Locked bool `json:"tier3_locked"`
		}
	}
	if json.Unmarshal(data, &status) != nil || len(status.Fleet) != 2 || status.Fleet[0].Mode != "REPLAY" || status.Fleet[0].Equity != "11408.00" || !status.Lifecycle.Locked {
		t.Fatalf("unexpected status %s", data)
	}
	data = runOperatorCLI(t, 0, append(args, "--op=verify-invariants")...)
	var summary struct {
		Schema string
		Pin    string `json:"tape_sha256"`
		Books  []json.RawMessage
	}
	if json.Unmarshal(data, &summary) != nil || summary.Schema != "gelt.synthetic.spine.v1" || summary.Pin != tapePin || len(summary.Books) != 2 {
		t.Fatalf("unexpected reconciliation %s", data)
	}
	for _, forbidden := range []string{"-mode=live-forward", "-mode=replay", "-spine", "-spine-summary", "--tier3-unlock", "--submit", "--unknown", "-period=daily", "extra"} {
		if data := runOperatorCLI(t, 1, append(args, "-op", "status", forbidden)...); len(data) != 0 {
			t.Fatalf("accepted %q", forbidden)
		}
	}
	args[len(args)-1] = "wrong"
	if out := runOperatorCLI(t, 1, append(args, "-op", "verify-invariants")...); len(out) != 0 {
		t.Fatal("reported unpinned success")
	}
}

func TestOperatorReports(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "store.jsonl")
	if err := os.WriteFile(path, []byte(`{"table":"fills","bar_ts":"2025-01-01T00:00:00Z"}`), 0600); err != nil {
		t.Fatal(err)
	}
	data := runOperatorCLI(t, 0, "-op", "digest", "-period", "daily", "-as-of", "2025-01-01T00:00:00Z", "-store", path, "--json")
	if !bytes.Contains(data, []byte(`"fills":1`)) || !bytes.Contains(data, []byte(`"shadowfleet":{"status":"unavailable"}`)) {
		t.Fatal(string(data))
	}
	const pin = "ca3d163bab055381827226140568f3bef7eaac187cebd76878e0b63e9e442356"
	args := []string{"-op", "dossier", "-dir", filepath.Join(dir, "nonexistent"), "-sha256", pin, "--json"}
	if out := runOperatorCLI(t, 1, args...); !bytes.Contains(out, []byte(`"status":"MISSING_EVIDENCE"`)) {
		t.Fatalf("missing directory: %s", out)
	}
	args[3] = dir
	if out := runOperatorCLI(t, 1, args...); !bytes.Contains(out, []byte(`"status":"MISSING_EVIDENCE"`)) {
		t.Fatal(string(out))
	}
	if err := os.WriteFile(filepath.Join(dir, "manifest.json"), []byte("{}\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if out := runOperatorCLI(t, 1, args...); !bytes.Contains(out, []byte(`"status":"FAIL"`)) || !bytes.Contains(out, []byte(pin)) {
		t.Fatal(string(out))
	}
}

func TestOperatorRefusesLegacyAndMutation(t *testing.T) {
	dir := t.TempDir()
	for _, args := range [][]string{
		{"-mode", "live-forward", "-state", dir, "-op", "status"},
		{"-mode=live-forward", "--", "--op=status"},
		{"-mode=live-forward", "positional", "-op", "digest"},
		{"-op=", "-mode", "live-forward"},
		{"-op", "status", "-spine-summary", "-spine"},
		{"-op", "status", "-op", "dossier"},
		{"-op", "verify-invariants", "--tier3-unlock"},
		{"-op", "activate", "--json"},
		{"-op", "status", "-tape", "missing"},
		{"-op", "digest", "-period", "weekly", "-as-of", "2025-01-01T00:00:00Z"},
		{"-op", "dossier", "-dir", dir},
	} {
		if data := runOperatorCLI(t, 1, args...); len(data) != 0 {
			t.Fatalf("unexpected output for %v: %s", args, data)
		}
	}
	if files, err := os.ReadDir(dir); err != nil || len(files) != 0 {
		t.Fatal("legacy state modified")
	}
}

func TestCobaltBinding(t *testing.T) {
	for input, want := range map[string]string{"": "127.0.0.1:8090", "localhost:0": "127.0.0.1:0", "[::1]:8090": "[::1]:8090"} {
		if got, err := cobaltAddress(input); err != nil || got != want {
			t.Fatalf("%q: %q %v", input, got, err)
		}
	}
	for _, addr := range []string{"0.0.0.0:8090", ":8090", "[::]:8090", "127.0.0.2:80", "localhost.example:80", "[::ffff:127.0.0.1]:80", "localhost:http", "localhost:65536", "localhost:"} {
		if _, err := cobaltAddress(addr); err == nil {
			t.Errorf("accepted %q", addr)
		}
	}
	runOperatorCLI(t, 1, "-op", "serve-cobalt", "-addr", "0.0.0.0:8090")
	runOperatorCLI(t, 1, "-op", "serve-cobalt", "-addr", "127.0.0.1:0", "-tape", "ignored")
	runOperatorCLI(t, 1, "-op", "digest", "-period", "daily", "-as-of", "2025-01-01T00:00:00Z", "-addr", "localhost:0")
}

func TestCobaltReadOnly(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("GELT_PAPER_JOURNAL_DIR", "")
	fixtures, err := os.OpenRoot("../../pkg/server/testdata/ops")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = fixtures.Close() }()
	exports, err := os.OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = exports.Close() }()
	paths := map[string]string{}
	for flag, name := range map[string]string{"fleet": "fleet.export.json", "lifecycle": "snapshot.json", "research": "funnel.json"} {
		raw, err := fixtures.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		paths[flag] = filepath.Join(dir, name)
		if err := exports.WriteFile(name, raw, 0600); err != nil {
			t.Fatal(err)
		}
	}
	paths["store"] = filepath.Join(dir, "store.jsonl")
	if err := os.WriteFile(paths["store"], []byte(`{"table":"fills","bar_ts":"2025-01-01T00:00:00Z"}`), 0600); err != nil {
		t.Fatal(err)
	}
	const host = "127.0.0.1:8090"
	h := cobaltHandler(paths, host)
	request := func(method, path, authority string, want int) string {
		t.Helper()
		r := httptest.NewRequest(method, path, nil)
		r.Host = authority
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != want || method == "HEAD" && w.Body.Len() != 0 || want == 405 && w.Header().Get("Allow") != "GET, HEAD" {
			t.Fatalf("%s %s: status %d, size %d", method, path, w.Code, w.Body.Len())
		}
		return w.Body.String()
	}
	for _, path := range []string{"/", "/api/state", "/api/v1/digest", "/api/v1/paper-journal", "/events"} {
		request("HEAD", path, host, 200)
		for _, method := range []string{"POST", "PUT", "PATCH", "DELETE", "OPTIONS", "TRACE"} {
			request(method, path, host, 405)
		}
	}
	request("GET", "/", "other.example:8090", 403)
	request("GET", "/api/v1/strategies/dynamic", host, 404)
	request("GET", "/api/v1/health", host, 404)
	if !strings.Contains(request("GET", "/", "localhost:8090", 200), "/api/state") {
		t.Fatal("missing console")
	}
	state := request("GET", "/api/state", host, 200)
	for _, value := range []string{`"tier3_locked":true`, "REPLAY", "gelt.research.funnel.v1"} {
		if !strings.Contains(state, value) {
			t.Fatal(value, state)
		}
	}
	if !strings.Contains(request("GET", "/api/v1/digest", host, 200), `"fills":0`) {
		t.Fatal("missing store")
	}
	const journal = "/api/v1/paper-journal"
	const receipt = `{"State":"expired","Started":"2026-05-08T12:00:00Z","Ended":"2026-05-09T12:00:01Z","Expires":"2026-05-09T12:00:00Z","LastSample":"2026-05-09T11:55:43Z","Decision":"CASH","Pairs":283,"Gaps":5,"Extra":"private-marker"}`
	if err := os.WriteFile(filepath.Join(dir, "terminal"), []byte(receipt), 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("GELT_PAPER_JOURNAL_DIR", dir)
	if !strings.Contains(request("GET", journal+"?dir="+dir, host, 200), "UNAVAILABLE") {
		t.Fatal("read request or changed environment")
	}
	h = cobaltHandler(nil, host)
	if got := request("GET", journal, host, 200); !strings.Contains(got, "98.26") || strings.Contains(got, "private-marker") {
		t.Fatal(got)
	}
	h = cobaltHandler(map[string]string{"paper-journal": t.TempDir()}, host)
	if !strings.Contains(request("GET", journal, host, 200), "UNAVAILABLE") {
		t.Fatal("flag did not override environment")
	}
}

func TestServeCobaltShutdown(t *testing.T) {
	t.Setenv("GELT_PAPER_JOURNAL_DIR", "")
	for _, sig := range []os.Signal{os.Interrupt, syscall.SIGTERM} {
		t.Run(sig.String(), func(t *testing.T) {
			ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
			defer cancel()
			exe, err := os.Executable()
			if err != nil {
				t.Fatal(err)
			}
			cmd := exec.CommandContext(ctx, exe, "-test.run=^TestReplayCLI$", "--", "-op", "serve-cobalt", "-addr", "localhost:0", "-paper-journal", t.TempDir()) // #nosec G204 -- this test binary
			cmd.Env = []string{"GELT_FLEET_TEST_CHILD=1", "GORACE=atexit_sleep_ms=0"}
			out, err := cmd.StdoutPipe()
			if err != nil {
				t.Fatal(err)
			}
			if err := cmd.Start(); err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() {
				cancel()
				if cmd.ProcessState == nil {
					_ = cmd.Wait()
				}
			})
			line, err := bufio.NewReader(out).ReadString('\n')
			if err != nil || !strings.HasPrefix(line, "http://127.0.0.1:") {
				t.Fatal(line, err)
			}
			client := &http.Client{Timeout: 10 * time.Second, Transport: &http.Transport{}}
			base := strings.TrimSpace(line)
			resp, err := client.Get(base + "/events")
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = resp.Body.Close() }()
			if resp.StatusCode != http.StatusOK {
				t.Fatal(resp.Status)
			}
			if err := cmd.Process.Signal(sig); err != nil {
				t.Fatal(err)
			}
			if err := cmd.Wait(); err != nil {
				t.Fatal(err)
			}
			if _, err := io.Copy(io.Discard, resp.Body); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestLowVolOperatorIsolation(t *testing.T) {
	tr := collectTransport(func(*http.Request) (*http.Response, error) {
		t.Fatal("unexpected network call")
		return nil, nil
	})
	for _, args := range [][]string{
		{"-mode", "live-forward", "--lowvol"},
		{"positional", "--lowvol=false"},
		{"-op", "collect-etf-bars", "-out", "unused", "-lowvol"},
		{"-op", "collect-options", "-out", "unused", "-lowvol=false"},
		{"-op", "replay-barbell500", "-lowvol"},
		{"-op", "simulate-etf-shadow", "-tape", "unused", "-out", "unused", "-lowvol", "--lowvol=false"},
		{"-op", "simulate-etf-shadow", "-tape", "unused", "-out", "unused", "-lowvol=1"},
		{"-op", "simulate-etf-shadow", "-tape", "unused", "-out", "unused", "-lowvol", "-enforce-breaker"},
	} {
		var out bytes.Buffer
		if !operatorRequested(args) || operatorAt(args, &out, tr, time.Time{}) != errOperator || out.Len() != 0 {
			t.Fatalf("unsafe flags %v", args)
		}
	}
}

func TestOperatorQualificationPins(t *testing.T) {
	pins, err := digestPins(digestManifests)
	if err != nil || len(pins) != 6 {
		t.Fatal("expected exactly six pinned manifests", pins, err)
	}
	allowed := map[string]string{
		"barbell500-225-225":                      "f8dc7ebcc28402ba84a7468745372b15ec39246bcbeff9ec971165ea3b401069",
		"barbell500-120d-signedvar-volcap-invvol": "fde688217b9f845eb59d6daa74b16b901c9f19e7aed6c5654c64b443e460144b",
		"barbell500-lowvol-capped-core-invvol":    "7076aee92abdbd46189702bc5bbdf8ca880e18d16c7915c3f695f1d5860f5c18",
	}
	for _, p := range pins {
		candidate, err := pinnedQualification(p.SHA)
		want, ok := allowed[p.Candidate]
		if !ok {
			if err == nil || candidate.replay != nil {
				t.Fatal("benchmark authorized qualification", p)
			}
			continue
		}
		if err != nil || candidate.replay == nil || candidate.name != p.Candidate || candidate.pin != want || p.SHA != want {
			t.Fatal("incorrect qualification dispatch", p, err)
		}
		delete(allowed, p.Candidate)
	}
	if len(allowed) != 0 {
		t.Fatal("missing approved candidate", allowed)
	}
}

func TestHysteresisOperatorIsolation(t *testing.T) {
	for _, extra := range [][]string{{"-mode", "live-forward"}, {"-env-file", "unused"}, {"-op", "collect-bars"}, {"-invvol"}, {"-min-hold", "3"}, {"-json"}, {"-out", "unused"}, {"--"}} {
		args := []string{"-op", hysteresisOp, "-etf-tape", "a", "-coinbase-crypto-tape", "b", "-alpaca-crypto-tape", "c"}
		if err := operator(append(args, extra...), io.Discard); err != errOperator {
			t.Fatal(extra, err)
		}
	}
}
