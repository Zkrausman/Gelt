package main

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"gelt/internal/etfshadow"
)

func replayBundleJSON(t *testing.T) string {
	t.Helper()
	var bars []string
	for i := range 2 {
		day := time.Date(2025, 7, 2+i, 0, 0, 0, 0, time.UTC)
		dates, err := etfshadow.Sessions(day)
		if err != nil {
			t.Fatal(err)
		}
		f := strings.NewReplacer("2025-07-02", day.Format(time.DateOnly), "2025-04-03", day.AddDate(0, 0, -90).Format(time.DateOnly)).Replace(paperForward(t))
		f = f[:strings.Index(f, `"etf_first_date"`)] + fmt.Sprintf(`"etf_first_date":"%sT00:00:00Z","drawdown_episodes":[]}`, dates[len(dates)-60].Format(time.DateOnly))
		at := day.Add(21 * time.Hour)
		account := func(when time.Time) string {
			return fmt.Sprintf(`{"at":"%s","equity":"500.00","free_cash":"500.00","positions":[{"symbol":"BTC/USD","qty":"0.000207247","available":"0.000207247","price":"100000.000000000"}]}`, when.Format(time.RFC3339))
		}
		book := strings.Replace(exactBook, "99.9", "90", 1)
		book = strings.Replace(book, "2025-07-02T20:59:59Z", at.Add(-time.Second-time.Duration(i)).Format(time.RFC3339Nano), 1)
		bars = append(bars, fmt.Sprintf(`{"forward":%s,"before":%s,"book":%s,"results":[],"after":%s}`, f, account(at), book, account(at.Add(time.Second))))
	}
	return `{"schema":"gelt.synthetic.collar_replay.v1","tier3_locked":true,"sessions":[` + strings.Join(bars, ",") + `]}`
}

func TestCollarReplayCLI(t *testing.T) {
	dir := quoteDir(t)
	body := replayBundleJSON(t)
	path := fixture(t, dir, "replay.json", body)
	const want = `{"schema":"gelt.synthetic.collar_audit.v1","sessions":2,"fills":0,"deferred_wide_spread":1,"refused_stale_quote":1,"median_price_drift_bps":null,"p95_price_drift_bps":null,"median_exposure_completion_bps":null,"max_unfinished_notional_usd":"0.00","breaker_latched_preserved":true,"owner_btc_floor_intact":true,"tier3_locked":true}`
	var out bytes.Buffer
	for _, flag := range []string{"--audit-collar-replay", "-audit-collar-replay"} {
		if err := quoteRun(t, &out, flag, path); err != nil || out.String() != want+"\n" {
			t.Fatal(err, out.String())
		}
	}
	if files, err := os.ReadDir(dir); err != nil || len(files) != 1 {
		t.Fatal(files, err)
	}
	link := filepath.Join(dir, "link.json")
	if err := os.Symlink(path, link); err != nil {
		t.Fatal(err)
	}
	for _, bad := range []string{link, fixture(t, dir, "unlock.json", strings.Replace(body, "true", "false", 1)),
		fixture(t, dir, "duplicate.json", strings.Replace(body, `"sessions":`, `"sessions":[],"sessions":`, 1)),
		fixture(t, dir, "unknown.json", strings.Replace(body, `"sessions":`, `"account":{},"sessions":`, 1)),
		fixture(t, dir, "invalid.json", body+"{}"), fixture(t, dir, "holdout.json", body)} {
		if err := quoteRun(t, &out, "--audit-collar-replay", bad); err == nil || out.Len() != 0 {
			t.Fatal(bad, err, out.String())
		}
	}
}
