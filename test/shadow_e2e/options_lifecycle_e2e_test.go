//go:build linux

package shadow_e2e

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"runtime/debug"
	"testing"
	"time"

	"gelt/internal/money"
	optionbook "gelt/internal/options"
)

// A command package cannot be imported. Compile its test-only loopback
// driver with the same Go toolchain, without fetching any dependencies.
// The actual lifecycle runs in a separate process with an empty credential
// environment. No transport selector is added to the production binary.
func optionsDriver(t *testing.T, scratch string) string {
	t.Helper()
	exe := filepath.Join(scratch, "fleet.test")
	args := []string{"test", "-c", "-p", "2", "-mod=readonly", "-buildvcs=false", "-o", exe}
	if info, ok := debug.ReadBuildInfo(); ok {
		for _, setting := range info.Settings {
			if setting.Key == "-race" && setting.Value == "true" {
				args = append(args, "-race")
			}
		}
	}
	args = append(args, "./cmd/gelt-shadow-fleet")
	build := exec.CommandContext(t.Context(), "go", args...) // #nosec G204 -- fixed local test package
	build.Dir = "../.."
	build.Env = []string{"GOTOOLCHAIN=local", "GOPROXY=off", "GOENV=off", "GOWORK=off", "GOMAXPROCS=2",
		"GOTMPDIR=" + scratch, "TMPDIR=" + scratch}
	for _, key := range []string{"PATH", "HOME", "GOPATH", "GOMODCACHE", "GOCACHE", "CGO_ENABLED"} {
		if v, ok := os.LookupEnv(key); ok {
			build.Env = append(build.Env, key+"="+v)
		}
	}
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build options driver: %v: %s", err, out)
	}
	return exe
}

func TestOptionsWatchLifecycle(t *testing.T) {
	scratch := t.TempDir()
	driver := optionsDriver(t, scratch)
	// Time the whole capture-to-CLI operation, excluding Go compilation.
	start := time.Now()
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, driver, "-test.run=^TestOptionsWatchLifecycleDriver$") // #nosec G204 -- local test binary in t.TempDir
	cmd.Env = []string{"TMPDIR=" + scratch, "GOMAXPROCS=2"}
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("watch lifecycle: %v: %s", err, out)
	}
	_, after, ok := bytes.Cut(out, []byte("options-lifecycle "))
	if !ok {
		t.Fatalf("driver did not produce a receipt: %s", out)
	}
	raw, _, _ := bytes.Cut(after, []byte("\n"))
	var receipt struct {
		Feed string `json:"feed"`
		optionbook.SnapshotReplay
	}
	check(t, json.Unmarshal(raw, &receipt))
	require(t, receipt.Feed == "indicative" && receipt.Tier3Locked &&
		receipt.Route == "ROUTE_SHADOW_ONLY" && receipt.OptionsLiveUnlockUSD == "2500.00" &&
		receipt.CloseDTE == 2, "unexpected replay policy", string(raw))

	days := []int{3, 4, 7, 8, 9, 10, 11, 14, 15, 16, 17}
	marks := receipt.Marks
	require(t, len(marks) == len(days), "missing or inferred observations", len(marks))
	d := money.MustParse
	for i, m := range marks {
		want := time.Date(2026, 12, days[i], 19, 45, 0, 0, time.UTC)
		b := m.Book
		require(t, m.At.Equal(want) && m.At.Location() == time.UTC && b.Long == "SPY261218C00100000" && b.Short == "SPY261218C00105000",
			"unexpected observation or leg substitution", m)
		require(t, !b.ExitPending && b.Cash.Add(b.Basis) == d("250").Add(b.Realized) &&
			b.Equity == d("250").Add(b.Realized).Add(b.Unrealized), "book conservation", m)
		if days[i] < 16 {
			require(t, b.Remaining == 1 && b.Fees == d("1.30") && b.Cash == d("1.30"), "early fill", m)
		}
	}
	// Entry buys at 3.474 and sells at 1.00. The watched 8 DTE mark
	// uses 3.50 - 1.10. The 2 DTE exit uses 4.00 - 1.10.
	open, mid, closed := marks[0].Book, marks[5].Book, marks[9].Book
	require(t, open.Debit == d("247.40") && mid.Unrealized == d("-7.40"), "natural entry or mark", open, mid)
	require(t, closed.Remaining == 0 && closed.Fees == d("2.60") && closed.Cash == d("290") &&
		closed.Realized == d("40") && closed == marks[10].Book, "forced exit or later mutation", closed)
	if elapsed := time.Since(start); elapsed >= 5*time.Second {
		t.Fatalf("watch lifecycle took %s", elapsed)
	} else {
		t.Logf("synthetic watch lifecycle including CLI took %s", elapsed)
	}
}
