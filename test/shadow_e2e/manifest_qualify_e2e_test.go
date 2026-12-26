//go:build linux

package shadow_e2e

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"runtime/debug"
	"slices"
	"sync"
	"testing"
	"time"

	"gelt/internal/barbell500"
	"gelt/internal/money"
)

const manifestCutoff int64 = 1757548800

// Build the actual operator with the local Go toolchain. Neither the compiler
// nor the resulting process inherits credentials or a data location.
func qualifyBinary(t *testing.T, ctx context.Context, dir string) string {
	t.Helper()
	bin := filepath.Join(dir, "gelt-qualify")
	build := exec.CommandContext(ctx, "go", "build", "-p", "2", "-buildvcs=false",
		"-mod=readonly", "-o", bin, "./cmd/gelt-qualify") // #nosec G204 -- local Go toolchain and fixed package
	build.Dir = "../.."
	build.Env = []string{"GOENV=off", "GOPROXY=off", "GONOPROXY=none", "GOWORK=off", "GOTOOLCHAIN=local", "GOMAXPROCS=2"}
	for _, key := range []string{"PATH", "HOME", "GOCACHE", "GOMODCACHE", "GOPATH", "GOTMPDIR"} {
		if value := os.Getenv(key); value != "" {
			build.Env = append(build.Env, key+"="+value)
		}
	}
	if output, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build gelt-qualify: %v (context: %v): %s", err, ctx.Err(), output)
	}
	return bin
}

// Use the full invented calendars accepted by the native synthetic parser.
// All prices start flat. A few isolated signals distinguish the seven paths.
func qualifyTapes(t *testing.T) (barbell500.Tape, barbell500.Tape) {
	t.Helper()
	const start int64 = 1677974400 // Sunday, 2023-03-05
	const day = 86400
	makeTape := func(first int64, weekdays bool, symbols ...string) barbell500.Tape {
		tape := barbell500.Tape{
			Source: "synthetic", Tier3Locked: true, Route: "ROUTE_SHADOW_ONLY",
			Bars: make(map[string][][]string),
		}
		for ts := first; ts < manifestCutoff; ts += day {
			wd := time.Unix(ts, 0).UTC().Weekday()
			if weekdays && (wd == time.Saturday || wd == time.Sunday) {
				continue
			}
			tape.Sessions = append(tape.Sessions, ts)
			for _, symbol := range symbols {
				tape.Bars[symbol] = append(tape.Bars[symbol], []string{"100", "100"})
			}
		}
		return tape
	}
	etf := makeTape(1609718400, true, "GLD", "QQQ", "SMH", "SPY", "TLT", "XLE")
	crypto := makeTape(start, false, "BTC/USD", "ETH/USD")
	i := slices.Index(etf.Sessions, start+day)
	require(t, i >= 200 && i%5 == 0, "expected a warmed-up weekly rebalance")

	// Monday's GLD winner fails its SMA. Daily and weekly books sell it
	// at different opens. SPY's volatility spike sidelines the scaled
	// book through a second, above-SMA QQQ signal on Wednesday.
	gld := etf.Bars["GLD"]
	gld[i-180][1], gld[i-1][1] = "2200", "110"
	gld[i+1][0], gld[i+5][0] = "112", "107"
	etf.Bars["SPY"][i-1][1] = "125"
	etf.Bars["QQQ"][i+1][1], etf.Bars["QQQ"][i+3][0] = "105", "104"

	// Once SPY volatility subsides the scaled book can trade as well.
	etf.Bars["SMH"][i+30][1], etf.Bars["SMH"][i+32][0] = "104", "108"

	// Only Donchian takes volatile ETH. All seven take quiet BTC.
	// Hold it across the flat tail instead of rescanning two 55-day
	// breakout windows every idle day. The same 99 close and exit open
	// still trigger a normal sale one day before terminal liquidation.
	eth, btc := crypto.Bars["ETH/USD"], crypto.Bars["BTC/USD"]
	eth[55][1], eth[56][1], eth[57][0] = "130", "99", "108"
	n := len(btc)
	btc[80][1], btc[n-3][1], btc[n-2][0] = "105", "99", "99"
	return etf, crypto
}

type qualifyReplay func(barbell500.Tape, barbell500.Tape, barbell500.Mode) (barbell500.Result, error)

type qualifyCase struct {
	etf, crypto, allocator string
	direct                 qualifyReplay
}

func (c qualifyCase) name() string {
	return c.etf + "-" + c.crypto + "-" + c.allocator
}

func (c qualifyCase) manifest(t *testing.T) []byte {
	t.Helper()
	return matrixJSON(t, map[string]any{
		"schema": "gelt.barbell.candidate.v1", "candidate": c.name(), "split": "trainval",
		"etf_variant": c.etf, "crypto_variant": c.crypto, "allocator": c.allocator,
		"hard_floor_usd": "425.00", "peak_dd_pct": "0.15", "enforce_breaker": true,
		"cost_multipliers": []int{1, 2, 3},
	})
}

func qualifyHash(data []byte) string {
	return fmt.Sprintf("%x", sha256.Sum256(data))
}

// A rejected document must exit through the parser, before emitting a score
// or replacing the caller's last good report.
func invokeQualify(t *testing.T, ctx context.Context, bin, manifest, etf, crypto, out, refusal string) []byte {
	t.Helper()
	cmd := exec.CommandContext(ctx, bin, "-barbell-manifest", manifest, "-etf-tape", etf,
		"-crypto-tape", crypto, "-out", out) // #nosec G204 -- isolated test build and synthetic inputs
	cmd.Env = []string{"GOMAXPROCS=2", "TZ=UTC"}
	cmd.Dir = filepath.Dir(bin)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	started := time.Now()
	stdout, err := cmd.Output()
	t.Logf("CLI %s duration=%s context=%v", filepath.Base(manifest), time.Since(started), ctx.Err())
	if refusal != "" {
		if cmd.ProcessState == nil || cmd.ProcessState.ExitCode() != 2 || len(stdout) != 0 ||
			stderr.String() != refusal+"\n" {
			t.Fatalf("expected refusal %q and exit 2: %v, stdout=%q stderr=%q", refusal, err, stdout, &stderr)
		}
		return nil
	}
	if err != nil || stderr.Len() != 0 {
		t.Fatalf("%s: expected exit 0: %v, context=%v, stderr=%q", filepath.Base(manifest), err, ctx.Err(), &stderr)
	}
	return stdout
}

func checkQualifyReport(t *testing.T, tc qualifyCase, want barbell500.Result, stdout, raw, etf, crypto []byte) {
	t.Helper()
	var got barbell500.ManifestReport
	check(t, json.Unmarshal(stdout, &got))
	profile := "legacy_etf_5_5_crypto_15_25_bp"
	if tc.allocator == "invvol" {
		profile = "batch23_etf_5_5_crypto_25_25_bp"
	}
	if got.Candidate != tc.name() || got.Split != "trainval" || got.Source != "synthetic" ||
		got.Status != "EVALUATED" || got.Qualification != "NOT_QUALIFIED" ||
		!got.Tier3Locked || got.Route != "ROUTE_SHADOW_ONLY" || !got.EnforceBreaker ||
		got.CostProfile != profile || got.ManifestSHA256 != qualifyHash(raw) ||
		got.ETFSHA256 != qualifyHash(etf) || got.CryptoSHA256 != qualifyHash(crypto) {
		t.Fatalf("%s: wrong identity, fee profile or authority", tc.name())
	}
	if !got.Gates.Passed || !got.Gates.PositiveNet2x || !got.Gates.DrawdownOK ||
		!got.Gates.NoTrips || !got.Gates.NoDust || len(got.Runs) != 3 {
		t.Fatalf("%s: unexpected gates or tiers: %+v", tc.name(), got.Gates)
	}
	for j, run := range got.Runs {
		delta := run.Final.Sub(want.Runs[j].Final)
		if run.Stress != int64(j+1) || !delta.IsZero() || delta.Fixed(6) != "0.000000" {
			t.Fatalf("%s %dx: equity delta %s", tc.name(), j+1, delta)
		}
	}
	// Compare every exact value, including recurring fees and drawdowns,
	// and the full trade counts, breaker dates and liquidation maps.
	if !reflect.DeepEqual(got.Result, want) {
		t.Fatalf("%s: compiled result %+v differs from direct %+v", tc.name(), got.Result, want)
	}
}

func TestManifestQualifyE2E(t *testing.T) {
	start := time.Now()
	// The non-race budget includes setup, compilation, direct controls and
	// all comparisons.
	const budget = 5 * time.Second
	race := false
	if info, ok := debug.ReadBuildInfo(); ok {
		race = slices.Contains(info.Settings, debug.BuildSetting{Key: "-race", Value: "true"})
	}
	suite := t.Context()
	if !race {
		var cancel context.CancelFunc
		suite, cancel = context.WithDeadline(suite, start.Add(budget))
		defer cancel()
	}

	cases := []qualifyCase{
		{"macro6_120d", "donchian_55_20", "fixed", barbell500.ReplayWithMode},
		{"macro6_120d", "volcap_55_20", "fixed", barbell500.ReplayWithVolCap},
		{"macro6_lowvol_60", "volcap_55_20", "fixed", barbell500.ReplayWithLowVol},
		{"macro6_lowvol_60", "volcap_55_20", "invvol", barbell500.ReplayWithInvVol},
		{"macro6_lowvol_60", "volcap_55_20", "spyscale", barbell500.ReplayWithSPYScale},
		{"macro6_trend200", "volcap_55_20", "fixed", barbell500.ReplayWithTrend200Fixed},
		{"macro6_trend200", "volcap_55_20", "invvol", barbell500.ReplayWithTrend200InvVol},
	}
	dir := matrixDir(t)
	e, c := qualifyTapes(t)
	etf, crypto := matrixJSON(t, e), matrixJSON(t, c)
	ep := matrixWrite(t, dir, "etf.json", etf)
	cp := matrixWrite(t, dir, "crypto.json", crypto)
	out := filepath.Join(dir, "report.json")

	// Compute controls directly, independently of the CLI build and
	// executions. Only the CLI sees the serialized copies. Join before
	// reading any direct result, including on early test failure.
	controls := make([]barbell500.Result, len(cases))
	var directErr error
	var workers sync.WaitGroup
	workers.Go(func() {
		for i, tc := range cases {
			before := time.Now()
			controls[i], directErr = tc.direct(e, c, barbell500.EnforceBreaker)
			t.Logf("direct %s duration=%s", tc.name(), time.Since(before))
			if directErr != nil {
				return
			}
		}
	})
	defer workers.Wait()
	bin := qualifyBinary(t, suite, dir)
	t.Logf("build and setup %s, race=%v", time.Since(start), race)

	// One deadline covers all ten compiled executions and publication checks.
	cliBudget := budget
	if race {
		// Finish instrumented controls before timing the CLI on two-core runners.
		workers.Wait()
		cliBudget = 15 * time.Second
	}
	started := time.Now()
	ctx, cancel := context.WithTimeout(suite, cliBudget)
	defer cancel()
	reports := make([][]byte, len(cases))
	for i, tc := range cases {
		raw := tc.manifest(t)
		path := matrixWrite(t, dir, tc.name()+".json", raw)
		reports[i] = invokeQualify(t, ctx, bin, path, ep, cp, out, "")
		file, err := os.ReadFile(filepath.Clean(out))
		check(t, err)
		require(t, bytes.Equal(file, reports[i]), tc.name(), "published report differs from stdout")
	}

	// Change only the copied final timestamp to isolate each refusal.
	last := reports[len(reports)-1]
	raw := cases[0].manifest(t)
	path := matrixWrite(t, dir, "candidate.json", raw)
	refuse := func(candidate, left, right, reason string) {
		t.Helper()
		invokeQualify(t, ctx, bin, candidate, left, right, out, reason)
		after, err := os.ReadFile(filepath.Clean(out))
		check(t, err)
		require(t, bytes.Equal(after, last), reason, "refusal replaced the last valid report")
	}
	atCutoff := func(tape barbell500.Tape) []byte {
		tape.Sessions = slices.Clone(tape.Sessions)
		tape.Sessions[len(tape.Sessions)-1] = manifestCutoff
		return matrixJSON(t, tape)
	}
	badETF := matrixWrite(t, dir, "invalid-etf.json", atCutoff(e))
	badCrypto := matrixWrite(t, dir, "invalid-crypto.json", atCutoff(c))
	refuse(path, badETF, cp, "ETF: session outside trainval")
	refuse(path, ep, badCrypto, "crypto: session outside trainval")
	unknown := bytes.Replace(raw, []byte("{"), []byte(`{"unknown":true,`), 1)
	refuse(matrixWrite(t, dir, "unknown.json", unknown), ep, cp, "invalid barbell candidate manifest")
	elapsed := time.Since(started)
	require(t, elapsed < cliBudget, "compiled suite exceeded budget", elapsed)
	workers.Wait()
	check(t, directErr)
	// A swapped tuple must be observable even at 1x.
	seen := make(map[money.Decimal]string)
	for i, tc := range cases {
		want := controls[i]
		require(t, len(want.Runs) == 3, tc.name(), "missing control tiers")
		for _, run := range want.Runs {
			require(t, run.Sides[0] > 0 && run.Sides[1] > 0, tc.name(), "inactive sleeve", run)
		}
		equity := want.Runs[0].Final
		if previous, ok := seen[equity]; ok {
			t.Fatalf("fixture did not distinguish %s from %s at 1x", tc.name(), previous)
		}
		seen[equity] = tc.name()
		checkQualifyReport(t, tc, want, reports[i], tc.manifest(t), etf, crypto)
	}
	total := time.Since(start)
	if !race {
		require(t, total < budget, "focused manifest suite exceeded budget", total)
	}
	t.Logf("7 distinct replays, 21 exact tier matches, 3 exit-2 refusals. CLI %s, total %s, race=%t", elapsed, total, race)
}
