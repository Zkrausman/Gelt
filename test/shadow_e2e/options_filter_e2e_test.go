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
	"strings"
	"testing"
	"time"

	"gelt/internal/money"
	optionbook "gelt/internal/options"
)

func TestOptionsSpreadFilterCLI(t *testing.T) {
	t.Setenv("GOTMPDIR", "/tmp")
	bin := benchBinary704(t)
	start := time.Now()
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	op := matrixOperator{ctx, bin}
	dir, inputs := matrixDir(t), matrixDir(t)
	watch := filepath.Join(inputs, "watch")
	sidecar := filepath.Join(inputs, "observed")
	args := []string{"-op", "sync-options-watch", "-dir", dir, "-observed-at-file", sidecar,
		"-root", "SPY", "-spot", "101", "-cash", "250", "-fee", "0.65", "-close-dte", "2", "-watch-out", watch}
	const long, short = "SPY250221C00120000", "SPY250221C00125000"
	const active = long + "\n" + short + "\n"
	type quote struct {
		Symbol string `json:"symbol"`
		Bid    string `json:"bid"`
		Ask    string `json:"ask"`
		At     string `json:"timestamp"`
	}
	type receipt struct {
		Status   string                       `json:"status"`
		Feed     string                       `json:"feed"`
		Count    *int                         `json:"active_watch_count"`
		Rejected []optionbook.SpreadRejection `json:"rejections"`
		optionbook.SnapshotReplay
	}
	var history strings.Builder
	var names []string
	capture := func(day int, fault string) string {
		t.Helper()
		date := fmt.Sprintf("2025-02-%02d", day)
		q := func(strike int, bid, ask, clock string) quote {
			return quote{fmt.Sprintf("SPY250221C%08d", strike*1000), bid, ask, date + "T" + clock + ":00Z"}
		}
		const fresh = "19:44"
		// A competing liquid pair in later snapshots cannot replace a
		// missing held leg. The held long is now too wide for new entry.
		rows := []quote{q(100, "2.2", "2.4", fresh), q(105, "1", "1.1", fresh), q(120, "2.5", "5", fresh), q(125, "1", "1.1", fresh)}
		switch day {
		case 6:
			// Dropping the zero bid would manufacture a tradable 100/110.
			rows = []quote{q(100, "2.2", "2.4", fresh), q(105, "0", "2", fresh), q(110, "1.2", "1.4", fresh),
				q(115, "1.4", "2", fresh), q(120, "1.9", "2", fresh), q(125, "1", "1.1", fresh),
				q(130, "0.9", "1", "19:29"), q(135, "0.8", "0.9", "19:46"), q(140, "0.7", "0.8", fresh)}
		case 19:
			rows[2] = q(120, "4", "6", fresh)
		}
		switch fault {
		case "missing":
			rows = rows[:3]
		case "stale":
			rows[3] = q(125, "1", "1.1", "19:29")
		case "future":
			rows[2] = q(120, "2.5", "5", "19:46")
		case "zero":
			rows[3] = q(125, "0", "1.1", fresh)
		}
		raw := matrixJSON(t, struct {
			Date   string  `json:"utc_date"`
			Feed   string  `json:"feed"`
			Quotes []quote `json:"quotes"`
		}{date, "indicative", rows})
		name := fmt.Sprintf("%x.json", sha256.Sum256(raw))
		path := matrixWrite(t, dir, name, raw)
		line := name + "=" + date + "T19:45:00Z\n"
		matrixWrite(t, inputs, "observed", []byte(history.String()+line))
		if fault == "" {
			history.WriteString(line)
			names = append(names, name)
		}
		return path
	}
	checkWatch := func(want string) {
		t.Helper()
		info, err := os.Lstat(watch)
		check(t, err)
		data, err := os.ReadFile(filepath.Clean(watch))
		check(t, err)
		require(t, info.Mode() == 0600 && string(data) == want, "watch changed", string(data))
	}
	run := func(count int, extra ...string) receipt {
		t.Helper()
		raw := op.run(t, append(args, extra...)...)
		var got receipt
		check(t, json.Unmarshal(raw, &got))
		require(t, got.Status == "NOT_QUALIFIED" && got.Feed == "indicative" && got.Tier3Locked &&
			got.Route == "ROUTE_SHADOW_ONLY" && got.OptionsLiveUnlockUSD == "2500.00" &&
			got.Count != nil && *got.Count == count, "watch contract", string(raw))
		return got
	}
	capture(6, "")
	none := run(0, "-max-spread-pct", "9")
	require(t, len(none.Marks) == 0 && len(none.Rejected) == 8, "fabricated entry", none)
	checkWatch("\n")
	open := run(2)
	checkWatch(active)
	require(t, len(open.Marks) == 1 && open.Marks[0].Book.Debit == money.Int(100) && len(open.Rejected) == 7, "wrong entry", open)
	for i, reason := range []string{"zero_bid", "zero_bid", "relative_spread", "relative_spread", "stale_quote", "stale_quote", "future_quote"} {
		rejection := open.Rejected[i]
		require(t, rejection.Reason == reason && rejection.Leg != "" && (rejection.Leg == rejection.Long || rejection.Leg == rejection.Short), rejection)
	}
	for _, fault := range []string{"missing", "stale", "future", "zero"} {
		path := capture(7, fault)
		cmd := exec.CommandContext(ctx, bin, args...) // #nosec G204 -- fixed test-built binary and synthetic paths
		cmd.Env = []string{"TZ=UTC", "GOMAXPROCS=2"}
		var stdout bytes.Buffer
		cmd.Stdout = &stdout
		err := cmd.Run()
		require(t, err != nil && cmd.ProcessState != nil && cmd.ProcessState.ExitCode() == 1 && stdout.Len() == 0, "accepted bad leg", fault)
		checkWatch(active)
		check(t, os.Remove(path))
	}
	for _, day := range []int{7, 10, 11, 12, 13, 14, 18} {
		capture(day, "")
	}
	held := run(2, "--max-spread-pct=25")
	checkWatch(active)
	require(t, len(held.Marks) == 8 && held.Marks[5].Book.Remaining == 1, "lost 8 DTE position")
	capture(19, "")
	closed := run(0)
	checkWatch("\n")
	require(t, len(closed.Marks) == len(names), "missing mark")
	for i, m := range closed.Marks {
		b := m.Book
		require(t, m.Name == names[i] && b.Long == long && b.Short == short && !b.ExitPending &&
			b.Cash.Add(b.Basis) == money.Int(250).Add(b.Realized) && b.Equity == money.Int(250).Add(b.Realized).Add(b.Unrealized), m)
	}
	last := closed.Marks[len(closed.Marks)-1].Book
	require(t, last.Remaining == 0 && last.Realized == money.MustParse("187.4") && last.Fees == money.MustParse("2.60"), last)
	elapsed := time.Since(start)
	require(t, elapsed < 5*time.Second, "compiled watch filter exceeded deadline", elapsed)
	t.Logf("messy chain to forced exit in %s, excluding compilation", elapsed)
}
