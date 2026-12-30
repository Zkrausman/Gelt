package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"gelt/internal/barbellpaper"
	"gelt/internal/observer"
)

func TestCollarCLI(t *testing.T) {
	dir, journal := quoteDir(t), t.TempDir()
	receipt := fmt.Sprintf(`{"schema":"gelt.barbell.forward.v1","crypto_tape_sha256":"%s","etf_tape_sha256":"%s",
"strategy":"barbell500-lowvol-capped-core-invvol","mode":"invvol","state":"active","as_of":"2025-07-02T00:00:00Z",
"tier3_locked":true,"route":"ROUTE_SHADOW_ONLY","status":"NOT_QUALIFIED","equity":"500.00","reserve_cash":"50.00",
"etf_cap":"225.00","crypto_cap":"225.00","max_dd_pct":"0.000000","breaker_trips":0,"etf_held":"","crypto_held":"ETH/USD",
"bars_processed":90,"etf_bars_processed":60,"crypto_first_date":"2025-04-03T00:00:00Z","etf_first_date":"2025-04-04T00:00:00Z"}`,
		strings.Repeat("a", 64), strings.Repeat("b", 64))
	account := `{"at":"2025-07-02T21:00:00Z","equity":"500.00","free_cash":"500.00","positions":[]}`
	base := []string{"--forward", fixture(t, dir, "book.json", receipt), "--snapshot", fixture(t, dir, "account.json", account)}
	q := fixture(t, dir, "quotes.json", `{"max_age_ms":1000,"quotes":[{"symbol":"ETH/USD","ts_utc":"2025-07-02T21:00:00Z","bid":"99.75","ask":"100","bid_size":"10","ask_size":"10"}]}`)
	var rows []string
	for _, sym := range []string{"BTC", "ETH", "SOL", "AVAX", "LTC", "LINK"} {
		value := "35"
		if sym == "BTC" {
			value = "20"
		}
		if sym == "ETH" {
			rows = append(rows, `{"symbol":"ETH/USD","matched":15,"median_abs_drift_bps":"11.0000000000000","current_floor_bps":"20","new_floor_bps":"31","action":"RAISED_FLOOR"}`)
			continue
		}
		rows = append(rows, fmt.Sprintf(`{"symbol":"%s/USD","matched":0,"current_floor_bps":"%s","new_floor_bps":"%s","action":"HOLD_INSUFFICIENT_SAMPLES"}`, sym, value, value))
	}
	floors := fixture(t, dir, "floors.json", `{"schema":"gelt.execsim.spread_floors.v1","max_floor_bps":"200","floors":[`+strings.Join(rows, ",")+`]}`)
	var out bytes.Buffer
	invoke := func(flags ...string) error {
		out.Reset()
		return run(t.Context(), append(base, flags...), &out)
	}
	for _, flags := range [][]string{
		{"--spread-floors", floors}, {"--quotes="}, {"--quotes", q, "--quotes", q},
		{"--quotes", fixture(t, dir, "malformed.json", "{"), "--quotes", q},
		{"--quotes", q, "--spread-floors", q}, {"--quotes", floors},
	} {
		if invoke(flags...) == nil || out.Len() != 0 {
			t.Fatal(flags, out.String())
		}
	}
	if err := invoke("--quotes", q); err != nil || !strings.Contains(out.String(), "SPREAD_SPIKE_VETO") {
		t.Fatal(err, out.String())
	}
	flags := []string{"--quotes", q, "--spread-floors", floors}
	var p barbellpaper.Plan
	if err := invoke(flags...); err != nil || json.Unmarshal(out.Bytes(), &p) != nil || len(p.Intents) != 1 {
		t.Fatal(err, out.String())
	}
	o := p.Intents[0].Order
	if o == nil || o.Type != "limit" || o.Qty.String() != "2.250000000" || o.LimitPrice.String() != "100.000000000" {
		t.Fatal(o)
	}
	query := p.Origin + "/v2/orders:by_client_order_id?client_order_id=" + o.ID
	start := fmt.Sprintf(`[{"url":"%s","status":404,"body":{"code":40410000,"message":"order not found"}},
{"url":"%s/v2/orders","status":200,"body":{"client_order_id":"%s","symbol":"ETH/USD","side":"buy","status":"new"}}]`, query, p.Origin, o.ID)
	flags = append(flags, "--dry-run=false", "--mock-journal", journal, "--mock-replies", fixture(t, dir, "start.json", start))
	if err := invoke(flags...); err != nil || !strings.Contains(out.String(), "submitted") {
		t.Fatal(err, out.String())
	}
	root, err := os.OpenRoot(journal)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := root.ReadFile(o.ID + ".json")
	_ = root.Close()
	want := fmt.Sprintf(`{"client_order_id":"%s","symbol":"ETH/USD","side":"buy","type":"limit","time_in_force":"gtc","qty":"2.250000000","limit_price":"100.000000000"}`, o.ID)
	if err != nil || string(raw) != want || invoke(flags...) == nil {
		t.Fatal(err, string(raw))
	}
	end := fmt.Sprintf(`[{"url":"%s","status":200,"body":{"client_order_id":"%s","symbol":"ETH/USD","side":"buy","status":"filled","id":"12345678-1234-1234-1234-123456789abc","filled_qty":"2.25","filled_avg_price":"99","fee_bps":"0"}}]`, query, o.ID)
	post := `{"at":"2025-07-02T21:01:00Z","equity":"502.25","free_cash":"277.25","positions":[{"symbol":"ETH/USD","qty":"2.250000000","available":"2.250000000","price":"100.000000000"}]}`
	flags[len(flags)-1] = fixture(t, dir, "end.json", end)
	flags = append(flags, "--post-snapshot", fixture(t, dir, "after.json", post))
	if err := invoke(flags...); err != nil {
		t.Fatal(err, out.String())
	}
	shadow := fmt.Sprintf(`{"idempotency_key":"%s","strategy_id":"barbell500-lowvol-capped-core-invvol","symbol":"ETH/USD","bar_utc":"2025-07-02T00:00:00Z","side":"buy","fill_price":"99","fee_bps":"0"}`, o.ID)
	out.Reset()
	err = run(t.Context(), []string{"--audit-paper-drift", fixture(t, dir, "shadow.jsonl", shadow), filepath.Join(journal, "paper.jsonl")}, &out)
	var audit observer.DriftAudit
	if err != nil || json.Unmarshal(out.Bytes(), &audit) != nil || audit.Matched != 1 || audit.FailClosed ||
		audit.MedianAbsDriftBPS.String() != "0.000000000000" {
		t.Fatal(err, out.String())
	}
}
