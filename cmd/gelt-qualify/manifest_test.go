package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"gelt/internal/barbell500"
	"gelt/internal/money"
)

var manifestSlots = make(chan struct{}, max(1, runtime.GOMAXPROCS(0)))
var manifestDir string

// The first caller's t.TempDir would disappear while parallel tests still
// need the binary. Keep it until all tests in this process have finished.
func TestMain(m *testing.M) {
	code := m.Run()
	if manifestDir != "" {
		if err := os.RemoveAll(manifestDir); err != nil {
			fmt.Fprintln(os.Stderr, err)
			code = 1
		}
	}
	os.Exit(code)
}

// Build lazily so TestQualifyMain helper processes never rebuild the CLI.
// Rebuild the child CLI with the same explicit batch selection as this test.
// Exclude inherited GOFLAGS (including -race) and disable module downloads.
var manifestBinary = sync.OnceValues(func() (string, error) {
	dir, err := os.MkdirTemp("", "gelt-qualify-*")
	if err != nil {
		return "", err
	}
	manifestDir = dir
	bin := filepath.Join(dir, "gelt-qualify")
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	build := exec.CommandContext(ctx, "go", "build",
		"-p", "2", "-tags="+legacyBatchTags, "-buildvcs=false", "-mod=readonly", "-o", bin, ".") // #nosec G204 -- local toolchain and fixed package.
	build.Env = []string{"GOENV=off", "GOPROXY=off", "GONOPROXY=none", "GOWORK=off", "GOTOOLCHAIN=local", "GOMAXPROCS=2"}
	for _, key := range []string{"PATH", "HOME", "GOCACHE", "GOMODCACHE", "GOPATH", "GOTMPDIR"} {
		if value := os.Getenv(key); value != "" {
			build.Env = append(build.Env, key+"="+value)
		}
	}
	if out, err := build.CombinedOutput(); err != nil {
		return "", fmt.Errorf("build gelt-qualify: %w (context: %v): %s", err, ctx.Err(), out)
	}
	return bin, nil
})

func TestManifestDispatchMissingValue(t *testing.T) {
	if code := barbellManifest([]string{"-barbell-manifest"}); code != 2 {
		t.Fatalf("missing manifest value: got exit %d, want 2", code)
	}
}

func runManifest(t *testing.T, code int, args ...string) []byte {
	t.Helper()
	exe, err := manifestBinary()
	if err != nil {
		t.Fatal(err)
	}
	manifestSlots <- struct{}{}
	defer func() { <-manifestSlots }()
	cmd := exec.CommandContext(t.Context(), exe, args...) // #nosec G204 -- locally built CLI with synthetic fixture paths.
	cmd.Env = []string{"GOMAXPROCS=1"}
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if cmd.ProcessState == nil || cmd.ProcessState.ExitCode() != code || (code == 2 && len(out) != 0) {
		t.Fatalf("%v: want exit %d, got %v, stdout=%s stderr=%s", args, code, err, out, stderr.String())
	}
	return out
}

func writeFixture(t *testing.T, path string, v any) {
	t.Helper()
	raw, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, raw, 0600); err != nil {
		t.Fatal(err)
	}
}

func reference(t *testing.T, name string) []byte {
	t.Helper()
	raw, err := fs.ReadFile(os.DirFS("../../testdata/barbell_manifests"), name+".json")
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

// A first-session ETF winner coincides with a SPY volatility spike.
// Later crypto breakouts distinguish the quiet and uncapped selectors.
func manifestFixture(spot bool) barbell500.Tape {
	tape := barbell500.Tape{Source: "synthetic", Tier3Locked: true, Route: barbell500.Route, Bars: map[string][][]string{}}
	first, symbols := int64(1609718400), []string{"GLD", "QQQ", "SMH", "SPY", "TLT", "XLE"}
	if spot {
		first, symbols = 1677974400, []string{"BTC/USD", "ETH/USD"}
	}
	for ts := first; ts < 1757548800; ts += 86400 {
		wd := time.Unix(ts, 0).UTC().Weekday()
		if !spot && (wd == time.Saturday || wd == time.Sunday) {
			continue
		}
		tape.Sessions = append(tape.Sessions, ts)
		for _, s := range symbols {
			tape.Bars[s] = append(tape.Bars[s], []string{"100", "100"})
		}
		if !spot && ts == 1678060800 {
			i := len(tape.Sessions) - 1
			tape.Bars["GLD"][i-1][1] = "110"
			tape.Bars["SPY"][i-1][1] = "125"
		}
		if !spot && ts == 1678147200 {
			tape.Bars["GLD"][len(tape.Sessions)-1][0] = "110"
		}
	}
	if spot {
		btc, eth := tape.Bars["BTC/USD"], tape.Bars["ETH/USD"]
		btc[55][1], btc[56][1], btc[57][0] = "105", "99", "110"
		eth[150][1], eth[151][1], eth[152][0] = "135", "99", "120"
	}
	return tape
}

const lowVolID = "barbell500-volcap-lowvol"

func checkManifestYears(t *testing.T, report barbell500.ManifestReport) {
	t.Helper()
	if len(report.Years) != 9 || len(report.Runs) != 3 {
		t.Fatal("missing yearly scores")
	}
	for i, run := range report.Runs {
		equity := money.Int(500)
		trips := 0
		for j, y := range report.Years[3*i : 3*i+3] {
			if y.Stress != run.Stress || y.Year != 2023+j || y.Opening != equity ||
				y.MaxDD.Sign() < 0 || y.MaxDD.Cmp(run.MaxDD) > 0 {
				t.Fatalf("unexpected annual slice: %+v", y)
			}
			equity = equity.Mul(money.Int(1).Add(y.Net))
			if y.Closing != equity {
				t.Fatalf("return fails to compound: %+v", y)
			}
			trips += y.Trips
		}
		dates := map[string]bool{}
		for _, events := range [][]string{run.Hard, run.Peak} {
			for _, date := range events {
				dates[date] = true
			}
		}
		if equity != run.Final || trips != len(dates) {
			t.Fatalf("annual path disagrees with stress %d", run.Stress)
		}
	}
}

func TestManifestCLIParity(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	e, c := manifestFixture(false), manifestFixture(true)
	ep, cp := filepath.Join(dir, "etf"), filepath.Join(dir, "crypto")
	writeFixture(t, ep, e)
	writeFixture(t, cp, c)
	type replay func(barbell500.Tape, barbell500.Tape, barbell500.Mode) (barbell500.Result, error)
	seen := make(map[string]bool)
	for _, tc := range []struct {
		id     string
		direct replay
	}{
		{"macro", barbell500.ReplayWithMode},
		{"macro-volcap", barbell500.ReplayWithVolCap},
		{"barbell500-120d-donchian-invvol", barbell500.ReplayWith120dDonchianInvVol},
		{"barbell500-120d-volcap-invvol", barbell500.ReplayWith120dVolCapInvVol},
		{lowVolID, barbell500.ReplayWithLowVol},
		{lowVolID + "-spyscale", barbell500.ReplayWithSPYScale},
		{lowVolID + "-invvol", barbell500.ReplayWithInvVol},
	} {
		t.Run(tc.id, func(t *testing.T) {
			var raw []byte
			if strings.HasPrefix(tc.id, "macro") {
				crypto := "volcap_55_20"
				if tc.id == "macro" {
					crypto = "donchian_55_20"
				}
				raw = []byte(strings.NewReplacer(lowVolID, tc.id, "macro6_lowvol_60", "macro6_120d", "volcap_55_20", crypto).Replace(string(reference(t, lowVolID))))
			} else if strings.HasPrefix(tc.id, "barbell500-120d-") {
				var err error
				raw, err = fs.ReadFile(os.DirFS("testdata/manifests"), tc.id+".json")
				if err != nil {
					t.Fatal(err)
				}
			} else {
				raw = reference(t, tc.id)
			}
			path, out := filepath.Join(dir, "manifest"), filepath.Join(dir, "report")
			if err := os.WriteFile(path, raw, 0600); err != nil {
				t.Fatal(err)
			}
			// Run the independent control while the subprocess replays its
			// own file copies. Each subtest waits before reusing the paths.
			type control struct {
				result barbell500.Result
				err    error
			}
			done := make(chan control, 1)
			go func() {
				result, err := tc.direct(e, c, barbell500.EnforceBreaker)
				done <- control{result, err}
			}()
			data := runManifest(t, 0, "-barbell-manifest", path, "-crypto-tape", cp, "-etf-tape", ep, "-out", out)
			direct := <-done
			want := direct.result
			if direct.err != nil || len(want.Runs) != 3 || want.Runs[0].Sides[1] == 0 {
				t.Fatalf("invalid control: %+v %v", want, direct.err)
			}
			file, err := fs.ReadFile(os.DirFS(dir), "report")
			if err != nil || !bytes.Equal(file, data) {
				t.Fatal("report differs from stdout", err)
			}
			var got barbell500.ManifestReport
			profile := "legacy_etf_5_5_crypto_15_25_bp"
			if strings.HasSuffix(tc.id, "-invvol") {
				profile = "batch23_etf_5_5_crypto_25_25_bp"
			}
			if err := json.Unmarshal(data, &got); err != nil || !reflect.DeepEqual(got.Result, want) ||
				got.Status != "EVALUATED" || !got.Gates.Passed || got.Qualification != "NOT_QUALIFIED" ||
				got.Candidate != tc.id || got.CostProfile != profile || !got.EnforceBreaker ||
				got.ManifestSHA256 != fmt.Sprintf("%x", sha256.Sum256(raw)) {
				t.Fatalf("replay mismatch %v: %s vs %+v", err, data, want)
			}
			checkManifestYears(t, got)
			key := want.Runs[0].Final.String()
			if seen[key] {
				t.Fatalf("fixture failed to distinguish %s at 1x: %s", tc.id, key)
			}
			seen[key] = true
			for i, r := range got.Runs {
				if delta := r.Final.Sub(want.Runs[i].Final); !delta.IsZero() || delta.Fixed(6) != "0.000000" {
					t.Fatalf("%dx drift %s", r.Stress, delta)
				}
			}
		})
	}
}

func TestManifestCLIRefusals(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	path, out := filepath.Join(dir, "manifest"), filepath.Join(dir, "out")
	ep, cp := filepath.Join(dir, "etf"), filepath.Join(dir, "crypto")
	e, c := manifestFixture(false), manifestFixture(true)
	c.Bars["BTC/USD"][57][0] = "50"
	writeFixture(t, ep, e)
	writeFixture(t, cp, c)
	raw := reference(t, lowVolID)
	if err := os.WriteFile(path, raw, 0600); err != nil {
		t.Fatal(err)
	}
	args := []string{"-barbell-manifest", path, "-etf-tape", ep, "-crypto-tape", cp}
	data := runManifest(t, 1, args...)
	var fail barbell500.ManifestReport
	if json.Unmarshal(data, &fail) != nil || fail.Status != "FAIL" || fail.Gates.Passed || len(fail.Runs) != 3 || !fail.Runs[0].Halted {
		t.Fatalf("missing enforced breach: %s", data)
	}
	for _, extra := range [][]string{
		{"-barbell-manifest", path}, {"-crypto-tape", cp}, {"-etf-tape", ep}, {"-out", out, "-out", out},
		{"-out"}, {"-out", ""}, {"-out", "-out"}, {"-other", "value"}, {"extra"}, {"-dossier", "."},
		{"-out", ep}, {"-out", dir},
	} {
		runManifest(t, 2, append(args, extra...)...)
	}
	runManifest(t, 2, args[:4]...)
	runManifest(t, 2, args[0], path, "-crypto-tape", cp)
	runManifest(t, 2, args[0])
	full := append(args, "-out", out)
	for _, bad := range []string{
		strings.Replace(string(raw), "{", `{"unknown":1,`, 1),
		strings.Replace(string(raw), "425.00", "425.01", 1),
		strings.Replace(string(raw), "0.15", "bad", 1),
		strings.Replace(string(raw), "[1, 2, 3]", "[1, 2]", 1),
		strings.Replace(string(raw), "volcap_55_20", "donchian_55_20", 1),
		strings.Replace(string(raw), "{", `{"crypto_tape_sha256":"`+strings.Repeat("0", 64)+`",`, 1),
	} {
		if err := os.WriteFile(path, []byte(bad), 0600); err != nil {
			t.Fatal(err)
		}
		runManifest(t, 2, full...)
	}
	if err := os.WriteFile(path, raw, 0600); err != nil {
		t.Fatal(err)
	}
	e.Sessions[1] = 1757548800
	writeFixture(t, ep, e)
	runManifest(t, 2, full...)
	writeFixture(t, ep, manifestFixture(false))
	c.Sessions[1] = 1757548800
	writeFixture(t, cp, c)
	runManifest(t, 2, full...)
	entries, err := os.ReadDir(dir)
	if err != nil || len(entries) != 3 {
		t.Fatalf("unexpected output or temp file: %v %v", entries, err)
	}
}

func TestSkew252ManifestCLI(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	e, c := manifestFixture(false), manifestFixture(true)
	for i, ts := range e.Sessions {
		switch ts {
		case 1680220800: // March 31 close
			e.Bars["XLE"][i][1] = "115"
		case 1682899200: // May 1 open
			e.Bars["XLE"][i][0] = "120"
		}
	}
	ep, cp := filepath.Join(dir, "etf"), filepath.Join(dir, "crypto")
	writeFixture(t, ep, e)
	writeFixture(t, cp, c)
	for _, tc := range []struct {
		allocator, profile string
		diagnostics        int
		replay             func(barbell500.Tape, barbell500.Tape, barbell500.Mode) (barbell500.Result, error)
	}{
		{"fixed", "legacy_etf_5_5_crypto_15_25_bp", 7, barbell500.ReplayWithSkew252Fixed},
		{"invvol", "batch23_etf_5_5_crypto_25_25_bp", 3, barbell500.ReplayWithSkew252InvVol},
	} {
		name := "barbell500-volcap-skew252-" + tc.allocator
		path := filepath.Join("testdata", "manifests", name+".json")
		data := runManifest(t, 0, "-barbell-manifest", path, "-etf-tape", ep, "-crypto-tape", cp)
		want, err := tc.replay(e, c, barbell500.EnforceBreaker)
		var got barbell500.ManifestReport
		if err != nil || json.Unmarshal(data, &got) != nil || !reflect.DeepEqual(got.Result, want) ||
			got.Status != "EVALUATED" || got.Qualification != "NOT_QUALIFIED" || got.Candidate != name ||
			!got.EnforceBreaker || got.CostProfile != tc.profile || len(got.Monthly) != tc.diagnostics ||
			len(got.Runs) != 3 || got.Runs[0].Sides[0] < 2 || got.Runs[0].Sides[1] < 2 {
			t.Fatalf("%s: manifest dispatch, profile or fills mismatch: %v", name, err)
		}
		checkManifestYears(t, got)
	}
}

func TestBatch30ManifestCLI(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	e, c := manifestFixture(false), manifestFixture(true)
	// LowVol buys GLD on the first open, then vetoes a still-positive
	// winner at the 21-session low. The weekly control holds five sessions.
	for i, ts := range e.Sessions {
		if ts == 1678060800 {
			for j := i - 20; j < i-1; j++ {
				e.Bars["GLD"][j][1] = "108"
			}
			e.Bars["GLD"][i][1] = "105"
			e.Bars["GLD"][i+2][0] = "120"
			e.Bars["GLD"][i+5][0] = "115"
		}
	}
	// Keep the quiet breakout until the last open, avoiding repeated
	// full-window scans of a flat crypto tail.
	btc := c.Bars["BTC/USD"]
	btc[56][1], btc[57][0], btc[len(btc)-1][0] = "100", "100", "110"
	ep, cp := filepath.Join(dir, "etf"), filepath.Join(dir, "crypto")
	writeFixture(t, ep, e)
	writeFixture(t, cp, c)
	for _, tc := range []struct {
		name, profile, saleRatio string
		replay                   func(barbell500.Tape, barbell500.Tape, barbell500.Mode) (barbell500.Result, error)
	}{
		{"barbell500-120d-volcap-fixed-25bp", "batch23_etf_5_5_crypto_25_25_bp", "1.15", barbell500.ReplayWith120dVolCapFixed25bp},
		{"barbell500-volcap-lowvol-fixed-25bp", "batch23_etf_5_5_crypto_25_25_bp", "1.2", barbell500.ReplayWithLowVolFixed25bp},
		{"barbell500-volcap-monthmin-fixed", "legacy_etf_5_5_crypto_15_25_bp", "1.1", barbell500.ReplayWithMonthMinFixed},
		{"barbell500-volcap-monthmin-invvol", "batch23_etf_5_5_crypto_25_25_bp", "1.1", barbell500.ReplayWithMonthMinInvVol},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			path := filepath.Join("testdata/manifests", tc.name+".json")
			data := runManifest(t, 0, "-barbell-manifest", path, "-etf-tape", ep, "-crypto-tape", cp)
			var got barbell500.ManifestReport
			want, err := tc.replay(e, c, barbell500.EnforceBreaker)
			if err != nil || json.Unmarshal(data, &got) != nil || got.Candidate != tc.name || got.CostProfile != tc.profile ||
				got.Status != "EVALUATED" || !got.EnforceBreaker || !got.Tier3Locked || got.Route != barbell500.Route ||
				got.Qualification != "NOT_QUALIFIED" || !reflect.DeepEqual(got.Result, want) || len(got.Runs) != 3 ||
				got.Runs[0].Sides[0] != 2 || got.Runs[0].Sides[1] != 2 {
				t.Fatalf("compiled replay mismatch: %v %+v", err, got)
			}
			// All ETF fills precede the first eligible inverse-vol resize.
			for _, run := range got.Runs {
				f := money.Int(5 * run.Stress).Quo(money.Int(10000))
				wantFees := money.Int(225).Quo(money.Int(1).Add(f)).Mul(f).Mul(money.Int(1).Add(money.MustParse(tc.saleRatio)))
				if run.Fees[0] != wantFees {
					t.Fatalf("unexpected ETF exit for %s: %s", tc.name, run.Fees[0])
				}
			}
			checkManifestYears(t, got)
		})
	}
}

func TestSignedCLI(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	ep, cp := filepath.Join(dir, "etf"), filepath.Join(dir, "crypto")
	writeFixture(t, ep, manifestFixture(false))
	writeFixture(t, cp, manifestFixture(true))
	for _, id := range []string{"barbell500-120d-signedvar-invvol", "barbell500-lowvol-signedvar-invvol",
		"barbell500-120d-signedvar-volcap-invvol", "barbell500-lowvol-signedvar-volcap-invvol"} {
		raw := runManifest(t, 0, "-barbell-manifest", filepath.Join("testdata/manifests", id+".json"), "-etf-tape", ep, "-crypto-tape", cp)
		var report barbell500.ManifestReport
		if err := json.Unmarshal(raw, &report); err != nil || report.Candidate != id || !report.Gates.Passed ||
			report.Qualification != "NOT_QUALIFIED" || !report.Tier3Locked || report.Route != barbell500.Route {
			t.Fatalf("%s: %v", id, err)
		}
		checkManifestYears(t, report)
		for _, r := range report.Runs {
			if r.Sides[1] != 2 {
				t.Fatal("flat BTC variance admitted second breakout")
			}
		}
	}
}
