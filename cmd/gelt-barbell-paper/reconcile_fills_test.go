package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"testing"
	"time"

	"gelt/internal/barbellpaper"
	"gelt/internal/observer"
)

func startReconcile(t *testing.T) (string, []string, string, string, string) {
	t.Helper()
	t.Setenv("GOTMPDIR", "/tmp") // sticky parent for stateDirectory, as in setupFetch
	dir := t.TempDir()
	root, err := os.OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = root.Close() })
	if err := root.Chmod(".", 0700); err != nil {
		t.Fatal(err)
	}
	btc := `{"symbol":"BTC/USD","qty":"0.000207247","available":"0.000207247","price":"100000.000000000"}`
	args := []string{"--forward", fixture(t, dir, "forward.json", paperForward(t)),
		"--snapshot", fixture(t, dir, "opening.json", `{"at":"2025-07-02T21:00:00Z","equity":"100000.00","free_cash":"99980.00","positions":[`+btc+`]}`),
		"--sleeve-budget", fixture(t, dir, "sleeve-budget.json", `{"realized_pnl_usd":"0.00","fees_paid_usd":"0.00","positions":[]}`)}
	var out bytes.Buffer
	var p barbellpaper.Plan
	if err := run(t.Context(), args, &out); err != nil || json.Unmarshal(out.Bytes(), &p) != nil {
		t.Fatal(err)
	}
	id := p.Intents[0].Order.ID
	url := "https://paper-api.alpaca.markets/v2/orders:by_client_order_id?client_order_id=" + id
	mock := fmt.Sprintf(`[{"url":"%s","status":404,"body":{"code":40410000,"message":"order not found"}},
	{"url":"https://paper-api.alpaca.markets/v2/orders","status":200,"body":{"client_order_id":"%s","symbol":"ETH/USD","side":"buy","status":"new"}}]`, url, id)
	if err := run(t.Context(), append(args, "--dry-run=false", "--mock-journal", dir, "--mock-replies", fixture(t, dir, "start.json", mock)), io.Discard); err != nil {
		t.Fatal(err)
	}
	return dir, args, btc, url, id
}

func TestReconcileFillsCLI(t *testing.T) {
	dir, args, btc, url, id := startReconcile(t)
	var out bytes.Buffer
	var p barbellpaper.Plan
	fixture(t, dir, "post.json", `{"at":"2025-07-02T22:00:00Z","equity":"99999.44","free_cash":"99755.00","positions":[`+btc+`,{"symbol":"ETH/USD","qty":"2.244375000","available":"2.244375000","price":"100.000000000"}]}`)
	path := fixture(t, dir, "terminal.json", fmt.Sprintf(`[{"url":"%s","status":200,"body":{"client_order_id":"%s","symbol":"ETH/USD","side":"buy","status":"filled","id":"12345678-1234-1234-1234-123456789abc","filled_qty":"2.25","filled_avg_price":"100","fee_bps":"25"}}]`, url, id))
	call := func(args ...string) error {
		out.Reset()
		return runWith(t.Context(), args, &out, roundTrip(func(*http.Request) (*http.Response, error) { panic("transport") }), func() time.Time { panic("clock") })
	}
	link := filepath.Join(t.TempDir(), "linked")
	if err := os.Symlink(dir, link); err != nil {
		t.Fatal(err)
	}
	for _, bad := range [][]string{{"-reconcile-fills", link}, {"--fetch-snapshot", "-reconcile-fills", dir}, {"-reconcile-fills", dir, "--dry-run=false"}, {"-reconcile-fills"}} {
		if call(bad...) == nil || out.Len() != 0 {
			t.Fatal(bad)
		}
	}
	if os.Rename(path, path+".real") != nil || os.Symlink("terminal.json.real", path) != nil ||
		call("-reconcile-fills", dir) == nil || os.Rename(path+".real", path) != nil {
		t.Fatal("symlink")
	}
	if err := call("-reconcile-fills", dir); err != nil {
		t.Fatal(err)
	}
	first := out.String()
	ledger, _, err := read(args[5], ".json")
	fields := object(ledger)
	if err != nil || fields.str("virtual_cash") != "275.00" || fields.str("virtual_equity") != "499.4375" {
		t.Fatal("missing virtual balances in budget", string(ledger), err)
	}
	var result barbellpaper.Publication
	if json.Unmarshal(out.Bytes(), &result) != nil || result.VirtualEquity != "499.4375" ||
		call("--reconcile-fills", dir) != nil || out.String() != first {
		t.Fatal(first, out.String())
	}
	paper, _, err := read(filepath.Join(dir, "paper.jsonl"), ".jsonl")
	if err != nil {
		t.Fatal(err)
	}
	safety, _, err := read(filepath.Join(dir, "evidence.json"), ".json")
	if err != nil {
		t.Fatal(err)
	}
	v, err := observer.EvaluateSoakKPI(paper, paper, safety, 1)
	if err != nil || v.Verdict != "PASS" {
		t.Fatal(v, err)
	}
	args[3] = filepath.Join(dir, "post.json")
	out.Reset()
	if err := run(t.Context(), args, &out); err != nil || json.Unmarshal(out.Bytes(), &p) != nil || *p.Sleeve != *result.SleeveBalances {
		t.Fatal("published ledger cannot feed next plan", err)
	}
}

func TestReconcileFillsFilename(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)
	name := "reconcile-fills=forward.json"
	fixture(t, dir, name, paperForward(t))
	fixture(t, dir, "account.json", largeSnapshot)
	fixture(t, dir, "budget.json", openBudget)
	if err := run(t.Context(), []string{"--forward", name, "--snapshot", "account.json", "--sleeve-budget", "budget.json"}, io.Discard); err != nil {
		t.Fatal(err)
	}
}

func TestReconcilePartialExposureCLI(t *testing.T) {
	dir, _, btc, url, id := startReconcile(t)
	fixture(t, dir, "post.json", `{"at":"2025-07-02T22:00:00Z","equity":"99999.44","free_cash":"99756.00","positions":[`+btc+`,{"symbol":"ETH/USD","qty":"2.234400000","available":"2.234400000","price":"100.000000000"}]}`)
	fixture(t, dir, "terminal.json", fmt.Sprintf(`[{"url":"%s","status":200,"body":{"client_order_id":"%s","symbol":"ETH/USD","side":"buy","status":"partially_filled","id":"12345678-1234-1234-1234-123456789abc","filled_qty":"2.24","filled_avg_price":"100","fee_bps":"25","closed":true}}]`, url, id))
	shadow := fmt.Sprintf(`{"idempotency_key":"%s","strategy_id":"barbell500-volcap-lowvol-invvol","symbol":"ETH/USD","side":"buy","fill_price":"100","fee_bps":"25"}`, id)
	args := []string{"--audit-paper-drift", fixture(t, dir, "shadow.jsonl", shadow), "--confirmed-cycle", dir}
	var out bytes.Buffer
	call := func(args ...string) error {
		out.Reset()
		return runWith(t.Context(), args, &out, roundTrip(func(*http.Request) (*http.Response, error) { panic("transport") }), func() time.Time { panic("clock") })
	}
	if call(args...) == nil || out.Len() != 0 {
		t.Fatal("audited an unconfirmed cycle")
	}
	if err := call("--reconcile-fills", dir); err != nil || object(out.Bytes()).str("fees_paid_usd") != "0.56" {
		t.Fatal(out.String(), err)
	}
	for range 2 {
		err := call(args...)
		got := object(out.Bytes())
		if err != nil || got.str("intended_notional_usd") != "225.00" || got.str("filled_notional_usd") != "224.00" ||
			got.str("unfinished_notional_usd") != "1.00" || got.str("exposure_completion_bps") != "9955.56" ||
			got.str("exposure_shortfall_bps") != "44.44" || got.str("median_abs_drift_bps") != "0.000000000000" ||
			got.str("threshold_bps") != "10.000000000000" || string(got["matched"]) != "1" {
			t.Fatal(out.String(), err)
		}
	}
	if call(args[0], filepath.Join(dir, "paper.jsonl"), args[2], dir) == nil || out.Len() != 0 {
		t.Fatal("self comparison")
	}
}

func TestAuditZeroExposureCLI(t *testing.T) {
	dir, _, btc, url, id := startReconcile(t)
	fixture(t, dir, "post.json", `{"at":"2025-07-02T22:00:00Z","equity":"100000.00","free_cash":"99980.00","positions":[`+btc+`]}`)
	fixture(t, dir, "terminal.json", fmt.Sprintf(`[{"url":"%s","status":200,"body":{"client_order_id":"%s","symbol":"ETH/USD","side":"buy","status":"expired","id":"12345678-1234-1234-1234-123456789abc","filled_qty":"0","filled_avg_price":"0","fee_bps":"0"}}]`, url, id))
	if err := run(t.Context(), []string{"--reconcile-fills", dir}, io.Discard); err != nil {
		t.Fatal(err)
	}
	shadow := fmt.Sprintf(`{"idempotency_key":"%s","symbol":"ETH/USD","side":"buy","fill_price":"100","fee_bps":"0"}`, id)
	var out bytes.Buffer
	err := run(t.Context(), []string{"--audit-paper-drift", fixture(t, dir, "shadow.jsonl", shadow), "--confirmed-cycle", dir}, &out)
	got := object(out.Bytes())
	if err == nil || string(got["fail_closed"]) != "true" || string(got["matched"]) != "0" ||
		got.str("exposure_completion_bps") != "0.00" || got.str("unfinished_notional_usd") != "225.00" {
		t.Fatal(out.String(), err)
	}
}
