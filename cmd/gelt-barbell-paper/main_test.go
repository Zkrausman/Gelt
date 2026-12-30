package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"gelt/internal/barbellpaper"
	"gelt/internal/etfshadow"
	"gelt/internal/observer"
)

func fixture(t *testing.T, dir, name, body string) string {
	t.Helper()
	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, []byte(body), 0600); err != nil {
		t.Fatal(err)
	}
	return path
}

func paperForward(t *testing.T) string {
	t.Helper()
	dates, err := etfshadow.Sessions(time.Date(2025, 7, 2, 0, 0, 0, 0, time.UTC))
	if err != nil {
		t.Fatal(err)
	}
	return fmt.Sprintf(`{"schema":"gelt.barbell.forward.v1","crypto_tape_sha256":"%s","etf_tape_sha256":"%s",
 "strategy":"barbell500-volcap-lowvol-invvol","mode":"invvol","state":"active","as_of":"2025-07-02T00:00:00Z",
 "tier3_locked":true,"route":"ROUTE_SHADOW_ONLY","status":"NOT_QUALIFIED","equity":"500.00","reserve_cash":"50.00",
 "etf_cap":"225.00","crypto_cap":"225.00","max_dd_pct":"0.000000","breaker_trips":0,"etf_held":"","crypto_held":"ETH/USD",
 "bars_processed":90,"etf_bars_processed":60,"crypto_first_date":"2025-04-03T00:00:00Z","etf_first_date":"%sT00:00:00Z","drawdown_episodes":[]}`,
		strings.Repeat("a", 64), strings.Repeat("b", 64), dates[len(dates)-60].Format(time.DateOnly))
}

func TestDryRunAndFixtureReplay(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	receipt := paperForward(t)
	args := []string{"--forward", fixture(t, dir, "barbell.invvol.forward.json", receipt), "--snapshot",
		fixture(t, dir, "account.json", `{"at":"2025-07-02T21:00:00Z","equity":"500.00","free_cash":"500.00","positions":[]}`)}
	var a, b bytes.Buffer
	if err := run(t.Context(), args, &a); err != nil {
		t.Fatal(err)
	}
	if err := run(t.Context(), append(args, "--dry-run"), &b); err != nil || a.String() != b.String() {
		t.Fatal(err)
	}
	var p barbellpaper.Plan
	files, err := os.ReadDir(dir)
	if err != nil || len(files) != 2 || json.Unmarshal(a.Bytes(), &p) != nil || len(p.Intents) != 1 || p.Intents[0].Order == nil {
		t.Fatal(a.String())
	}
	if run(t.Context(), append(args, "--dry-run=false"), &b) == nil {
		t.Fatal("missing mocks")
	}
	id := p.Intents[0].Order.ID
	mock := fmt.Sprintf(`[{"url":"https://paper-api.alpaca.markets/v2/orders:by_client_order_id?client_order_id=%s","status":404,"body":{"code":40410000,"message":"order not found"}},
 {"url":"https://paper-api.alpaca.markets/v2/orders","status":200,"body":{"client_order_id":"%s","symbol":"ETH/USD","side":"buy","status":"new"}}]`, id, id)
	args = append(args, "--dry-run=false", "--mock-journal", dir, "--mock-replies", fixture(t, dir, "script.json", mock))
	b.Reset()
	if err := run(t.Context(), args, &b); err != nil || !strings.Contains(b.String(), `"submitted"`) {
		t.Fatal(err, b.String())
	}
	if err := run(t.Context(), args, &b); err == nil {
		t.Fatal("duplicate accepted")
	}
	terminal := fmt.Sprintf(`[{"url":"https://paper-api.alpaca.markets/v2/orders:by_client_order_id?client_order_id=%s","status":200,
 "body":{"client_order_id":"%s","symbol":"ETH/USD","side":"buy","status":"filled","id":"12345678-1234-1234-1234-123456789abc","filled_qty":"2.25","filled_avg_price":"100","fee_bps":"25"}}]`, id, id)
	args[len(args)-1] = fixture(t, dir, "terminal.json", terminal)
	args = append(args, "--post-snapshot", fixture(t, dir, "post.json", `{"at":"2025-07-02T22:00:00Z","equity":"499.44","free_cash":"275.00","positions":[{"symbol":"ETH/USD","qty":"2.244375000","available":"2.244375000","price":"100.000000000"}]}`))
	if err := run(t.Context(), args, &b); err != nil {
		t.Fatal(err)
	}
	shadow := fmt.Sprintf(`{"idempotency_key":"%s","strategy_id":"barbell500-volcap-lowvol-invvol","symbol":"ETH/USD","bar_utc":"2025-07-02T00:00:00Z","side":"buy","fill_price":"100","fee_bps":"24"}`, id)
	b.Reset()
	err = run(t.Context(), []string{"--audit-paper-drift", fixture(t, dir, "comparison.jsonl", shadow), filepath.Join(dir, "paper.jsonl")}, &b)
	var audit observer.DriftAudit
	if err != nil || json.Unmarshal(b.Bytes(), &audit) != nil || audit.Matched != 1 || audit.Fills[0].FeeBPS.String() != "1.000000000000" {
		t.Fatal(err, b.String())
	}
}

func TestAudit(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	fill := `{"idempotency_key":"x","symbol":"GLD","side":"buy","fill_price":"100","fee_bps":"0"}`
	var out bytes.Buffer
	err := run(t.Context(), []string{"--audit-paper-drift", fixture(t, dir, "shadow.jsonl", fill),
		fixture(t, dir, "paper.jsonl", strings.Replace(fill, "100", "100.01", 1))}, &out)
	var report observer.DriftAudit
	if err != nil || json.Unmarshal(out.Bytes(), &report) != nil || report.Matched != 1 || report.MedianAbsDriftBPS.String() != "1.000000000000" {
		t.Fatal(err, out.String())
	}
}

const (
	largeSnapshot = `{"at":"2025-07-02T21:00:00Z","equity":"99999.75","free_cash":"99989.60","positions":[]}`
	openBudget    = `{"initial_usd":"500.00","realized_pnl_usd":"0.00","fees_paid_usd":"0.00","positions":[]}`
)

func TestSleeveBudgetFiles(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	book := fixture(t, dir, "receipt.json", paperForward(t))
	snap := fixture(t, dir, "snapshot.json", largeSnapshot)
	budget := fixture(t, dir, "sleeve-budget.json", openBudget)
	link, fifo, folder := filepath.Join(dir, "link.json"), filepath.Join(dir, "fifo.json"), filepath.Join(dir, "dir.json")
	if err := os.Symlink(budget, link); err != nil {
		t.Fatal(err)
	}
	if err := syscall.Mkfifo(fifo, 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(folder, 0700); err != nil {
		t.Fatal(err)
	}
	base := []string{"--forward", book, "--snapshot", snap}
	reject := func(args ...string) {
		t.Helper()
		var out bytes.Buffer
		if err := run(t.Context(), args, &out); err == nil || out.Len() != 0 {
			t.Fatal("accepted ambiguous inputs", args, out.String())
		}
	}
	reject(base...)
	inline := largeSnapshot[:len(largeSnapshot)-1] + `,"sleeve_budget":` + openBudget + "}"
	reject("--forward", book, "--snapshot", fixture(t, dir, "inline.json", inline))
	reject(append(base, "--sleeve-budget=")...)
	reject(append(base, "--sleeve-budget", budget, "-sleeve-budget="+budget)...)
	reject(append(base, "--sleeve-budget", budget, "--snapshot", snap)...)
	for _, path := range []string{link, fifo, folder, filepath.Join(dir, "missing.json"),
		fixture(t, dir, "empty.json", ""), fixture(t, dir, "bad.txt", openBudget),
		fixture(t, dir, "large.json", openBudget+strings.Repeat(" ", 4<<20))} {
		reject(append(base, "--sleeve-budget", path)...)
	}
	for _, body := range []string{
		"null", "{}", "[]", openBudget + "{}",
		strings.Replace(openBudget, "500.00", "500.01", 1),
		strings.Replace(openBudget, `"fees_paid_usd":"0.00"`, `"fees_paid_usd":"-0.01"`, 1),
		strings.Replace(openBudget, `"500.00"`, `500`, 1),
		strings.Replace(openBudget, `"initial_usd"`, `"initial_usd":"1.00","initial_usd"`, 1),
		strings.Replace(openBudget, "[]", `[{"symbol":"GLD","qty":"1","cost_basis_usd":"200.00"}]`, 1),
	} {
		reject(append(base, "--sleeve-budget", fixture(t, dir, "invalid.json", body))...)
	}
	for _, raw := range []string{
		largeSnapshot[:len(largeSnapshot)-1] + `,"sleeve_budget":` + openBudget + "}",
		largeSnapshot[:len(largeSnapshot)-1] + `,"sleeve_budget":null}`,
		strings.Replace(largeSnapshot, `"equity"`, `"equity":"200.00","equity"`, 1),
	} {
		reject("--forward", book, "--snapshot", fixture(t, dir, "conflict.json", raw), "--sleeve-budget", budget)
	}
	for _, args := range [][]string{
		{"--fetch-snapshot", "--state-dir", dir, "--out", "snapshot.json", "--sleeve-budget", budget},
		{"--sleeve-budget", fifo, "--fetch-snapshot=true", "--state-dir", dir, "--out", "snapshot.json"},
	} {
		var out bytes.Buffer
		if err := runWith(t.Context(), args, &out, nil, func() time.Time {
			t.Fatal("entered fetch mode")
			return time.Time{}
		}); err != errArgs || out.Len() != 0 {
			t.Fatal(err, out.String())
		}
	}
}

func TestSleeveBudgetCLI(t *testing.T) {
	t.Parallel()
	dir, journal := t.TempDir(), t.TempDir()
	f := fixture(t, dir, "receipt.json", paperForward(t))
	snap := fixture(t, dir, "snapshot.json", largeSnapshot+"\n")
	budget := fixture(t, dir, "sleeve-budget.json", openBudget+"\n")
	base := []string{"--forward", f, "--snapshot", snap, "--sleeve-budget=" + budget}
	var out bytes.Buffer
	var p barbellpaper.Plan
	if err := run(t.Context(), base, &out); err != nil || json.Unmarshal(out.Bytes(), &p) != nil ||
		p.Sleeve == nil || p.Sleeve.VirtualCash != "500.00" || p.Remaining.String() != "275.00" ||
		len(p.Intents) != 1 || p.Intents[0].Order.Notional.String() != "225.00" {
		t.Fatal(err, out.String())
	}
	o := p.Intents[0].Order
	lookup := fmt.Sprintf(`[{"url":"%s/v2/orders:by_client_order_id?client_order_id=%s","status":200,
"body":{"client_order_id":"%s","symbol":"ETH/USD","side":"buy","status":"accepted"}}]`, p.Origin, o.ID, o.ID)
	replies := fixture(t, dir, "lookups.json", lookup)
	mock := append(base, "--dry-run=false", "--mock-journal", journal, "--mock-replies", replies)
	out.Reset()
	if err := run(t.Context(), mock, &out); err != nil || !strings.Contains(out.String(), `"existing"`) {
		t.Fatal(err, out.String())
	}
	// A changed post-fill book supplies its own ledger. Reusing the
	// opening ledger with the new account inventory must fail closed.
	post := `{"at":"2025-07-02T21:00:01Z","equity":"99999.75","free_cash":"99764.60",` +
		`"positions":[{"symbol":"ETH/USD","qty":"2.250000000","available":"2.250000000","price":"100.000000000"}]}`
	terminal := strings.Replace(lookup, `"accepted"`, `"filled","id":"12345678-1234-1234-1234-123456789abc",`+
		`"filled_qty":"2.25","filled_avg_price":"100","fee_bps":"0"`, 1)
	fixture(t, dir, "lookups.json", terminal)
	path := fixture(t, dir, "post.json", post)
	args := append(mock, "--post-snapshot", path)
	out.Reset()
	if run(t.Context(), args, &out) == nil || out.Len() != 0 {
		t.Fatal("stale ledger accepted", out.String())
	}
	updated := strings.Replace(openBudget, "[]", `[{"symbol":"ETH/USD","qty":"2.25","cost_basis_usd":"225.00"}]`, 1)
	fixture(t, dir, "post.json", post[:len(post)-1]+`,"sleeve_budget":`+updated+"}")
	if err := run(t.Context(), args, &out); err != nil || !strings.Contains(out.String(), `"virtual_cash":"275.00"`) {
		t.Fatal(err, out.String())
	}
}

func TestSleeveFlagLikeFilename(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)
	fixture(t, dir, "-snapshot=forward.json", paperForward(t))
	fixture(t, dir, "snapshot.json", largeSnapshot)
	fixture(t, dir, "-dry-run=ledger.json", openBudget)
	args := []string{"--forward", "-snapshot=forward.json", "--snapshot", "snapshot.json",
		"--dry-run=true", "--sleeve-budget", "-dry-run=ledger.json"}
	var out bytes.Buffer
	if err := run(t.Context(), args, &out); err != nil || !strings.Contains(out.String(), `"virtual_cash":"500.00"`) {
		t.Fatal("flag-like filenames must be consumed as values", err, out.String())
	}
	for _, duplicate := range []string{"-snapshot=snapshot.json", "--dry-run", "-sleeve-budget=-dry-run=ledger.json"} {
		out.Reset()
		if err := run(t.Context(), append(args, duplicate), &out); err != errArgs || out.Len() != 0 {
			t.Fatal("accepted duplicate option", duplicate, err)
		}
	}
}

func TestCollarReplayDispatchIsolation(t *testing.T) {
	path := fixture(t, quoteDir(t), "bundle.json", replayBundleJSON(t))
	for _, args := range [][]string{
		{"--audit-collar-replay"}, {"--audit-collar-replay=" + path},
		{"--audit-collar-replay", path, "--fetch-snapshot"},
		{"--fetch-snapshot", "--audit-collar-replay", path},
		{"--audit-collar-replay", path, "--dry-run=false"},
		{"--audit-collar-replay", path, "--mock-journal", path},
		{"--audit-collar-replay", path, "--audit-collar-replay", path},
	} {
		var out bytes.Buffer
		if err := quoteRun(t, &out, args...); err == nil || out.Len() != 0 {
			t.Fatal(args, err, out.String())
		}
	}
}
