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
	"slices"
	"testing"
	"time"

	"gelt/internal/barbell500"
	"gelt/internal/money"
)

func TestBarbellInvVolCLI(t *testing.T) {
	bin := benchBinary704(t)
	t.Setenv("GOTMPDIR", "/tmp")
	dir := matrixDir(t)
	etf, crypto := benchTapes704()
	left := matrixWrite(t, dir, "etf.json", matrixJSON(t, etf))
	right := matrixWrite(t, dir, "crypto.json", matrixJSON(t, crypto))
	type report struct {
		barbell500.Result
		Candidate string `json:"candidate"`
		Status    string `json:"status"`
		Manifest  string `json:"manifest_sha256"`
		Enforce   bool   `json:"enforce_breaker"`
	}
	const basePin = "0e1af1ad0391172aca2b0b14c32a26afb8a0bde81dd4b69a5d53b1b338cb403f"
	const invPin = "2d5b913c232e38d5042af0bab3268f76b85b8277ef04c50f569c027407906d7d"
	// One shared deadline for all compiled invocations and receipt checks.
	started := time.Now()
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	run := func(name string, extra ...string) report {
		t.Helper()
		path := filepath.Join(dir, name+".json")
		args := []string{"-op", "replay-barbell500-bench", "-etf-tape", left, "-crypto-tape", right, "-out", path}
		cmd := exec.CommandContext(ctx, bin, append(args, extra...)...) // #nosec G204 -- local test build and synthetic private files
		cmd.Env = []string{"TZ=UTC", "GOMAXPROCS=2"}
		digest, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("bench %s: %v %s", name, err, digest)
		}
		data, err := os.ReadFile(filepath.Clean(path))
		check(t, err)
		require(t, string(digest) == fmt.Sprintf("{\"sha256\":\"%x\"}\n", sha256.Sum256(data)), "unbound receipt")
		var got report
		check(t, json.Unmarshal(data, &got))
		require(t, got.Tier3Locked && got.Route == "ROUTE_SHADOW_ONLY" && got.Status == "NOT_QUALIFIED" &&
			got.Source == "synthetic" && len(got.Runs) == 3 && got.MinHoldSessions == 1, "unsafe report")
		if len(extra) == 0 {
			want, err := barbell500.ReplayWithLowVol(etf, crypto, barbell500.Audit)
			check(t, err)
			require(t, bytes.Equal(data, matrixJSON(t, report{want, "barbell500-volcap-lowvol", "NOT_QUALIFIED", basePin, false})), "default bench changed")
		} else {
			require(t, got.Candidate == "barbell500-volcap-lowvol-invvol" && got.Manifest == invPin && got.Enforce, "wrong variant")
		}
		return got
	}
	run("default")
	// Friday 1x gross values are exactly $200 and $175 after allowing
	// for the new variant's symmetric 25 bp crypto cost. The reserve is $50.
	friday := slices.Index(crypto.Sessions, time.Date(2023, 5, 5, 0, 0, 0, 0, time.UTC).Unix())
	crypto.Bars["BTC/USD"][friday][0] = "175.4375"
	right = matrixWrite(t, dir, "boundary.json", matrixJSON(t, crypto))
	got := run("equality", "-invvol", "-enforce-breaker")
	require(t, got.Runs[0].MaxDD == money.MustParse("0.15"), "missed exact $425 boundary")
	for i, r := range got.Runs {
		require(t, r.Stress == int64(i+1) && r.Halted && r.Dust == 0 && slices.Equal(r.Hard, []string{"2023-05-05"}) &&
			slices.Equal(r.Peak, r.Hard) && len(r.Flattened) == 2 && r.Flattened["BTC/USD"] == "2023-05-06" &&
			r.Flattened["GLD"] == "2023-05-08" && r.Sides == [2]int{2, 2} && r.Switches == r.Sides, "incorrect latch or flatten", r)
		cash := money.Int(50)
		for _, bps := range []int64{5, 25} {
			fee := bps * r.Stress
			cash = cash.Add(money.Int(240).Mul(money.Int(10000 - fee)).Quo(money.Int(10000 + fee)))
		}
		require(t, r.Final == cash, "incorrect liquidation cash", r.Final)
	}
	crypto.Bars["BTC/USD"][friday][0] = "175.437500000000000001"
	right = matrixWrite(t, dir, "above.json", matrixJSON(t, crypto))
	control := run("control", "-enforce-breaker", "--invvol=true").Runs
	require(t, !control[0].Halted && len(control[0].Hard)+len(control[0].Peak) == 0 && control[0].Sides[1] == 4 &&
		control[1].Halted && control[2].Halted, "adjacent decimal did not isolate trigger", control)
	elapsed := time.Since(started)
	require(t, elapsed < 5*time.Second, "compiled replays exceeded budget", elapsed)
	t.Logf("three compiled replays and receipts: %s", elapsed)
}
