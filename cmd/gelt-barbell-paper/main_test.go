package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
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

func TestDryRunAndFixtureReplay(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	dates, err := etfshadow.Sessions(time.Date(2025, 7, 2, 0, 0, 0, 0, time.UTC))
	if err != nil {
		t.Fatal(err)
	}
	receipt := fmt.Sprintf(`{"schema":"gelt.barbell.forward.v1","crypto_tape_sha256":"%s","etf_tape_sha256":"%s",
 "strategy":"barbell500-volcap-lowvol-invvol","mode":"invvol","state":"active","as_of":"2025-07-02T00:00:00Z",
 "tier3_locked":true,"route":"ROUTE_SHADOW_ONLY","status":"NOT_QUALIFIED","equity":"500.00","reserve_cash":"50.00",
 "etf_cap":"225.00","crypto_cap":"225.00","max_dd_pct":"0.000000","breaker_trips":0,"etf_held":"","crypto_held":"ETH/USD",
 "bars_processed":90,"etf_bars_processed":60,"crypto_first_date":"2025-04-03T00:00:00Z","etf_first_date":"%sT00:00:00Z","drawdown_episodes":[]}`,
		strings.Repeat("a", 64), strings.Repeat("b", 64), dates[len(dates)-60].Format(time.DateOnly))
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
