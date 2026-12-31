package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"gelt/internal/barbellpaper"
)

const dividendFlag = "--audit-dividend-settlement"

const dividendJSON = `{
 "schema":"gelt.synthetic.dividend_settlement.v1",
 "tier3_locked":true,"breaker_latched":false,"owner_btc":"0.000207247",
 "reserve_cash":"50.00","settled_free_cash":"149.90",
 "symbol":"BIL","shares":"2.25","price_basis":"unadjusted",
 "before_mark":"100.00","ex_mark":"99.60","distribution_per_share":"0.40",
 "ex_date":"2024-01-30","as_of":"2024-02-02",
 "daily_sweep_usd":[],"credits":[]
}`

func TestDividendCLI(t *testing.T) {
	dir := quoteDir(t)
	path := fixture(t, dir, "bil.json", dividendJSON)
	var out bytes.Buffer
	const want = `{"schema":"gelt.synthetic.dividend_settlement_audit.v1","tier3_locked":true,"owner_btc_floor":"0.000207247","reserve_cash":"50.00","breaker_latched":true,"before_nav":"424.90","ex_nav":"424.90","ex_etf_value":"224.10","dividend_earned":"0.90","dividend_posted":"0.00","dividend_receivable":"0.90","sweep_earned":"0.00","sweep_posted":"0.00","sweep_unposted":"0.00","unique_credits":0,"nav":"424.90","settled_free_cash":"149.90","crypto_entry":"150.00","fee":"0.75","required_cash":"150.75","shortfall":"0.85","verdict":"DEFER"}`
	for _, flag := range []string{dividendFlag, "-audit-dividend-settlement"} {
		if err := quoteRun(t, &out, flag, path); err != nil || out.String() != want+"\n" {
			t.Fatal(err, out.String())
		}
	}
	const div = `{"activity_id":"a1","type":"DIV","confirmed":true,"posted_on":"2024-02-02","symbol":"BIL","period":"2024-01-30","usd":"0.90"}`
	const sweep = `{"activity_id":"a2","type":"SWEEP","confirmed":true,"posted_on":"2024-02-01","symbol":"USD","period":"2024-01","usd":"0.01"}`
	paid := strings.NewReplacer(
		"149.90", "150.01",
		`"daily_sweep_usd":[]`, `"daily_sweep_usd":[{"date":"2024-01-31","usd":"0.01"}]`,
		`"credits":[]`, `"credits":[`+div+","+sweep+","+div+"]",
	).Replace(dividendJSON)
	path = fixture(t, dir, "paid.json", paid)
	if err := quoteRun(t, &out, dividendFlag, path); err != nil {
		t.Fatal(err)
	}
	var got barbellpaper.DividendSettlementAudit
	if err := json.Unmarshal(out.Bytes(), &got); err != nil || got.UniqueCredits != 2 ||
		got.NAV != "425.02" || got.Free != "150.92" || got.Latched || got.Verdict != "FUNDED_DRY_RUN" ||
		got.SweepPosted != "0.01" || got.Receivable != "0.00" || got.SweepAccrued != "0.00" {
		t.Fatal(got, err)
	}
	if files, err := os.ReadDir(dir); err != nil || len(files) != 2 {
		t.Fatal(files, err)
	}
}

func TestDividendCLIIsolated(t *testing.T) {
	dir := quoteDir(t)
	path := fixture(t, dir, "bil.json", dividendJSON)
	link := filepath.Join(dir, "link.json")
	if err := os.Symlink(path, link); err != nil {
		t.Fatal(err)
	}
	bad := fixture(t, dir, "adjusted.json", strings.Replace(dividendJSON, "unadjusted", "adjusted", 1))
	var out bytes.Buffer
	for _, args := range [][]string{
		{dividendFlag}, {dividendFlag, path, path}, {dividendFlag, path, "--fetch-snapshot"},
		{"--fetch-snapshot", dividendFlag, path}, {dividendFlag, path, "--dry-run=false"},
		{dividendFlag, path, "--mock-journal", dir}, {dividendFlag, link}, {dividendFlag, bad},
		{dividendFlag, fixture(t, dir, "wrong.jsonl", dividendJSON)},
		{dividendFlag, fixture(t, dir, "trailing.json", dividendJSON+"{}")},
	} {
		if err := quoteRun(t, &out, args...); err == nil || out.Len() != 0 || strings.Contains(err.Error(), dir) {
			t.Fatal(args, err, out.String())
		}
	}
}
