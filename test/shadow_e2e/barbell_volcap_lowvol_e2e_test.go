//go:build linux

package shadow_e2e

import (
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

func benchBinary704(t *testing.T) string {
	t.Helper()
	bin := filepath.Join(t.TempDir(), "gelt-shadow-fleet")
	build := exec.CommandContext(t.Context(), "go", "build", "-p", "2", "-buildvcs=false",
		"-mod=readonly", "-o", bin, "./cmd/gelt-shadow-fleet") // #nosec G204 -- fixed local package and private test destination
	build.Dir = "../.."
	build.Env = []string{"GOPROXY=off", "GONOPROXY=none", "GOWORK=off", "GOENV=off", "GOTOOLCHAIN=local", "GOMAXPROCS=2"}
	for _, key := range []string{"PATH", "HOME", "GOCACHE", "GOMODCACHE", "GOPATH", "GOTMPDIR"} {
		if value := os.Getenv(key); value != "" {
			build.Env = append(build.Env, key+"="+value)
		}
	}
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("offline build: %v: %s", err, out)
	}
	return bin
}

func benchTapes704() (barbell500.Tape, barbell500.Tape) {
	makeTape := func(first int64, weekdays bool, symbols ...string) barbell500.Tape {
		tape := barbell500.Tape{Tier3Locked: true, Route: "ROUTE_SHADOW_ONLY", Source: "synthetic", Bars: map[string][][]string{}}
		for ts := first; ts < 1757548800; ts += 86400 {
			at := time.Unix(ts, 0).UTC()
			if weekdays && (at.Weekday() == time.Saturday || at.Weekday() == time.Sunday) {
				continue
			}
			tape.Sessions = append(tape.Sessions, ts)
			for _, s := range symbols {
				o, c := "100", "100"
				switch at.Format(time.DateOnly) {
				case "2023-04-29":
					if s == "ETH/USD" {
						c = "130" // The volatile breakout must be vetoed.
					}
				case "2023-05-03":
					if s == "GLD" || s == "BTC/USD" {
						c = "105"
					}
				case "2023-05-04":
					if s == "GLD" || s == "BTC/USD" {
						o, c = "225", "106" // Thursday entry, both held into Friday.
					}
				case "2023-05-05":
					// At 1x the units are 1/1.0005 and 1/1.0015.
					// Gross marks are exactly 200 and 175, plus 50 reserve.
					if s == "GLD" {
						o, c = "200.1", "99"
					}
					if s == "BTC/USD" {
						o, c = "175.2625", "107"
					}
				case "2023-05-06", "2023-05-07":
					if s == "BTC/USD" {
						o, c = "240", "99"
					}
				case "2023-05-08":
					if s == "GLD" {
						o = "240"
					}
				case "2023-08-01":
					if s == "ETH/USD" {
						c = "105" // Quiet entry only if the account can rearm.
					}
				}
				tape.Bars[s] = append(tape.Bars[s], []string{o, c})
			}
		}
		return tape
	}
	return makeTape(1609718400, true, "GLD", "QQQ", "SMH", "SPY", "TLT", "XLE"),
		makeTape(1677974400, false, "BTC/USD", "ETH/USD")
}

func TestBarbellVolcapLowvolCLI(t *testing.T) {
	bin := benchBinary704(t)
	// The operator refuses directories inside Git checkouts.
	dir, err := os.MkdirTemp("/tmp", "barbell704-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := os.RemoveAll(dir); err != nil {
			t.Error(err)
		}
	})
	etf, crypto := benchTapes704()
	write := func(name string, tape barbell500.Tape) string {
		t.Helper()
		data, err := json.Marshal(tape)
		if err != nil {
			t.Fatal(err)
		}
		path := filepath.Join(dir, name+".json")
		if err := os.WriteFile(path, data, 0600); err != nil {
			t.Fatal(err)
		}
		return path
	}
	left, right := write("etf", etf), write("crypto", crypto)

	// Time the compiled operator, including private reads, replay, durable
	// publication and receipt verification. The build is test setup.
	run := func(name string) []barbell500.Run {
		t.Helper()
		path := filepath.Join(dir, name+".json")
		started := time.Now()
		ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
		defer cancel()
		cmd := exec.CommandContext(ctx, bin, "-op", "replay-barbell500-bench",
			"-etf-tape", left, "-crypto-tape", right, "-out", path, "-enforce-breaker") // #nosec G204 -- test-built local binary and private synthetic tapes
		cmd.Env = []string{"TZ=UTC", "GOMAXPROCS=2"}
		receipt, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("bench: %v %s", err, receipt)
		}
		data, err := os.ReadFile(filepath.Clean(path))
		if err != nil || string(receipt) != fmt.Sprintf("{\"sha256\":\"%x\"}\n", sha256.Sum256(data)) {
			t.Fatal("missing or incorrect receipt", err)
		}
		var report struct {
			barbell500.Result
			Status, Candidate string
			Enforce           bool   `json:"enforce_breaker"`
			Manifest          string `json:"manifest_sha256"`
		}
		if json.Unmarshal(data, &report) != nil || report.Status != "NOT_QUALIFIED" ||
			report.Candidate != "barbell500-volcap-lowvol" || !report.Enforce ||
			report.Manifest != "0e1af1ad0391172aca2b0b14c32a26afb8a0bde81dd4b69a5d53b1b338cb403f" ||
			!report.Tier3Locked || report.Route != "ROUTE_SHADOW_ONLY" || report.Source != "synthetic" ||
			report.MinHoldSessions != 1 || len(report.Runs) != 3 {
			t.Fatal("invalid bench report")
		}
		elapsed := time.Since(started)
		if elapsed >= 5*time.Second {
			t.Fatalf("CLI took %s", elapsed)
		}
		t.Logf("%s compiled replay and receipt: %s", name, elapsed)
		return report.Runs
	}

	runs := run("equality")
	if runs[0].MaxDD != money.MustParse("0.15") || money.Int(500).Mul(money.Int(1).Sub(runs[0].MaxDD)) != money.Int(425) {
		t.Fatal("expected exact inclusive 425 USD / 15% crossing")
	}
	for i, r := range runs {
		if r.Stress != int64(i+1) || !r.Halted || r.Dust != 0 ||
			!slices.Equal(r.Hard, []string{"2023-05-05"}) || !slices.Equal(r.Peak, r.Hard) ||
			len(r.Flattened) != 2 || r.Flattened["BTC/USD"] != "2023-05-06" || r.Flattened["GLD"] != "2023-05-08" ||
			r.Sides != [2]int{2, 2} || r.Switches != r.Sides {
			t.Fatalf("halt/flatten tier %d: %+v", i+1, r)
		}
		want := money.Int(50)
		for _, bps := range [][2]int64{{5, 5}, {15, 25}} {
			want = want.Add(money.Int(240).Mul(money.Int(10000 - bps[1]*r.Stress)).Quo(money.Int(10000 + bps[0]*r.Stress)))
		}
		if r.Final != want {
			t.Fatalf("unexpected liquidation proceeds: %s", r.Final.String())
		}
	}

	// Raise the breach open by the smallest accepted decimal step.
	// The 1x control stays active and takes the later quiet ETH breakout.
	friday := slices.Index(crypto.Sessions, time.Date(2023, 5, 5, 0, 0, 0, 0, time.UTC).Unix())
	crypto.Bars["BTC/USD"][friday][0] = "175.262500000000000001"
	right = write("above", crypto)
	control := run("control")
	if control[0].Halted || len(control[0].Hard)+len(control[0].Peak) != 0 ||
		control[0].Sides != [2]int{2, 4} || control[0].Dust != 0 || !control[1].Halted || !control[2].Halted {
		t.Fatalf("adjacent price failed to isolate the inclusive trigger: %+v", control)
	}
}
