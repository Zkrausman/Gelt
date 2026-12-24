//go:build linux

package shadow_e2e

import (
	"bytes"
	"context"
	"encoding/json"
	"os/exec"
	"testing"
	"time"

	"gelt/internal/money"
	optionbook "gelt/internal/options"
)

// The command driver injects an in-memory collector transport, runs the
// canonical CLI for the initial watch and reuses its output on every session.
func TestForwardOptionsWatch(t *testing.T) {
	scratch := t.TempDir()
	driver := optionsDriver(t, scratch)
	start := time.Now()
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, driver, "-test.run=^TestForwardWatchDriver$") // #nosec G204 -- test binary in private scratch
	cmd.Env = []string{"TMPDIR=" + scratch, "GOMAXPROCS=2"}
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("forward watch driver failed: %v %s", err, out)
	}
	_, raw, ok := bytes.Cut(out, []byte("forward-watch "))
	require(t, ok, "missing forward watch receipt", string(out))
	raw, _, _ = bytes.Cut(raw, []byte("\n"))
	var report struct {
		Status string `json:"status"`
		Feed   string `json:"feed"`
		Count  *int   `json:"active_watch_count"`
		optionbook.SnapshotReplay
	}
	check(t, json.Unmarshal(raw, &report))
	require(t, report.Status == "NOT_QUALIFIED" && report.Feed == "indicative" && report.Tier3Locked &&
		report.Route == "ROUTE_SHADOW_ONLY" && report.OptionsLiveUnlockUSD == "2500.00" && report.CloseDTE == 2 &&
		report.Count != nil && *report.Count == 0, "unsafe or nonempty watch after exit", string(raw))
	days := []int{3, 4, 7, 8, 9, 10, 11, 14, 15, 16}
	require(t, len(report.Marks) == len(days), "missing observation", len(report.Marks))
	d := money.MustParse
	for i, m := range report.Marks {
		b := m.Book
		require(t, m.At.Equal(time.Date(2026, 12, days[i], 19, 45, 0, 0, time.UTC)) &&
			b.Long == "SPY261218C00100000" && b.Short == "SPY261218C00105000" && !b.ExitPending, "changed leg or time", m)
		require(t, b.Cash.Add(b.Basis) == d("250").Add(b.Realized) &&
			b.Equity == d("250").Add(b.Realized).Add(b.Unrealized), "unbalanced cash or equity", m)
		if days[i] < 16 {
			require(t, b.Remaining == 1 && b.Fees == d("1.30") && b.Cash == d("1.30"), "premature liquidation", m)
		}
	}
	first, mid, last := report.Marks[0].Book, report.Marks[5].Book, report.Marks[9].Book
	require(t, first.Debit == d("247.40") && mid.Unrealized == d("-7.40"), "15 or 8 DTE pricing", first, mid)
	require(t, last.Remaining == 0 && last.Cash == d("290") && last.Realized == d("40") && last.Fees == d("2.60"), "2 DTE exit", last)
	elapsed := time.Since(start)
	require(t, elapsed < 5*time.Second, "slow synthetic watch lifecycle", elapsed)
	t.Logf("collector through forward CLI and exit in %s, excluding test binary compilation", elapsed)
}
