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

func TestBarbellSPYScaleCLI(t *testing.T) {
	bin := benchBinary704(t)
	dir, err := os.MkdirTemp("/tmp", "spyscale-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := os.RemoveAll(dir); err != nil {
			t.Error(err)
		}
	})
	write := func(name string, tape barbell500.Tape) string {
		t.Helper()
		path := filepath.Join(dir, name+".json")
		data, err := json.Marshal(tape)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, data, 0600); err != nil {
			t.Fatal(err)
		}
		return path
	}

	etf, crypto := benchTapes704()
	// The held BTC mark is exactly 162.50 at 1x on Friday.
	friday := slices.Index(crypto.Sessions, time.Date(2023, 5, 5, 0, 0, 0, 0, time.UTC).Unix())
	crypto.Bars["BTC/USD"][friday][0] = "162.74375"
	right := write("crypto", crypto)
	wed := slices.Index(etf.Sessions, time.Date(2023, 5, 3, 0, 0, 0, 0, time.UTC).Unix())
	spy := etf.Bars["SPY"]
	// The old 25% jump produces 20 higher reference variances.
	// Wednesday's 4% move beats the other 232, so Thursday sizes at half.
	for i := wed - 60; i < len(spy); i++ {
		spy[i][1] = "125"
		if i >= wed {
			spy[i][1] = "130"
		}
	}
	half := write("half", etf)
	// Remove the earlier jump. Now all 252 reference variances are zero.
	for i := 0; i < wed; i++ {
		spy[i][1] = "125"
	}
	quarter := write("quarter", etf)

	run := func(name, left string) []barbell500.Run {
		t.Helper()
		path := filepath.Join(dir, name+".json")
		ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
		defer cancel()
		cmd := exec.CommandContext(ctx, bin, "-op", "replay-barbell500-bench", "-variant", "spyscale",
			"-etf-tape", left, "-crypto-tape", right, "-out", path, "-enforce-breaker") // #nosec G204 -- locally built CLI and private synthetic inputs
		cmd.Env = []string{"TZ=UTC", "GOMAXPROCS=2"}
		receipt, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("%s: %v %s", name, err, receipt)
		}
		data, err := os.ReadFile(filepath.Clean(path))
		if err != nil || string(receipt) != fmt.Sprintf("{\"sha256\":\"%x\"}\n", sha256.Sum256(data)) {
			t.Fatal("bad digest", err)
		}
		var report struct {
			barbell500.Result
			Status, Candidate string
			Enforce           bool   `json:"enforce_breaker"`
			Manifest          string `json:"manifest_sha256"`
		}
		if json.Unmarshal(data, &report) != nil || report.Status != "NOT_QUALIFIED" ||
			report.Candidate != "barbell500-volcap-lowvol-spyscale" || !report.Enforce ||
			report.Manifest != "7efd317b7b95d70df4b1e8171c09313b68fc3bc09b81264fc6dac5d437ababd4" ||
			!report.Tier3Locked || report.Route != "ROUTE_SHADOW_ONLY" || report.Source != "synthetic" || len(report.Runs) != 3 {
			t.Fatal("invalid bench report", name)
		}
		return report.Runs
	}
	// Time both compiled invocations, publication, receipts and assertions.
	started := time.Now()
	trimmed := run("half-run", half)
	cash := run("quarter-run", quarter)
	if trimmed[0].MaxDD != money.MustParse("0.15") {
		t.Fatal("half book should hit 425 exactly: 50 + 112.50 + 100 + 162.50")
	}
	for i, r := range trimmed {
		if r.Stress != int64(i+1) || !r.Halted || r.Dust != 0 || r.Sides != [2]int{2, 2} ||
			!slices.Equal(r.Hard, []string{"2023-05-05"}) || !slices.Equal(r.Peak, r.Hard) ||
			len(r.Flattened) != 2 || r.Flattened["BTC/USD"] != "2023-05-06" || r.Flattened["GLD"] != "2023-05-08" {
			t.Fatalf("half book: %+v", r)
		}
		// Both exit at 240. Only half the ETF capital entered at 225.
		want := money.MustParse("162.5")
		for _, leg := range [][3]int64{{120, 5, 5}, {240, 15, 25}} {
			want = want.Add(money.Int(leg[0]).Mul(money.Int(10000 - leg[2]*r.Stress)).Quo(money.Int(10000 + leg[1]*r.Stress)))
		}
		if r.Final != want {
			t.Fatal("incorrect half-cap liquidation", r.Final.String())
		}
		q := cash[i]
		if q.Stress != r.Stress || q.Halted || q.Dust != 0 || q.Sides != [2]int{0, 4} || !q.Fees[0].IsZero() ||
			len(q.Hard)+len(q.Peak)+len(q.Flattened) != 0 {
			t.Fatalf("quarter target must stay cash and allow the later quiet ETH trade: %+v", q)
		}
	}
	if elapsed := time.Since(started); elapsed >= 5*time.Second {
		t.Fatalf("compiled scenarios took %s", elapsed)
	} else {
		t.Logf("two compiled replays: %s", elapsed)
	}
}
