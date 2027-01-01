package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"gelt/pkg/risk"
	"golang.org/x/sys/unix"
)

const breakerFixture = `{
 "schema":"gelt.synthetic.breaker_stress.v1","tier3_locked":true,
 "settled_cash_usd":"50","pending_receivables_usd":"4",
 "etf_mark_usd":"225","crypto_strategy_usd":"225",
 "owner_btc":"0.000207247","total_btc":"0.005207247",
 "etf_gap":{"pct":"-10"},"crypto_gap":{"bps":"-2500"}
}`

func TestBreakerStressCLI(t *testing.T) {
	for _, tc := range []struct {
		etf, crypto, equity, distance, bps string
		breach                             bool
	}{
		{"0", "0", "500", "75", "1500", false},
		{"-10", "0", "477.5", "52.5", "1050", false},
		{"0", "-2500", "443.75", "18.75", "375", false},
		{"-10", "-2500", "421.25", "-3.75", "-75", true},
	} {
		path := multiFile(t, strings.NewReplacer("-10", tc.etf, "-2500", tc.crypto).Replace(breakerFixture))
		var first string
		for _, args := range [][]string{{"-breaker-stress", path}, {"--breaker-stress=" + path}} {
			var out bytes.Buffer
			var got risk.BreakerStressReport
			n, err := execute(args, &out)
			if err != nil || n != 0 || json.Unmarshal(out.Bytes(), &got) != nil ||
				got.Schema != "gelt.synthetic.breaker_stress_report.v1" || !got.Tier3Locked ||
				got.PostGapEquityUSD != tc.equity || got.DistanceUSD != tc.distance || got.DistanceBPS != tc.bps ||
				got.Breached != tc.breach || got.PendingWouldMaskBreach != tc.breach || got.PendingExcludedUSD != "4" ||
				!got.OwnerBTCConserved || got.StrategyBTC != "0.005" || got.OwnerBTCFloor != "0.000207247" {
				t.Fatal(err, out.String())
			}
			if first != "" && out.String() != first {
				t.Fatal("nondeterministic report")
			}
			first = out.String()
		}
	}
	if _, err := execute([]string{"-breaker-stress", multiFile(t, breakerFixture)}, brokenSequenceWriter{}); err == nil {
		t.Fatal("lost output error")
	}
}

func TestBreakerStressCLIRefusals(t *testing.T) {
	const flag = "-breaker-stress"
	reject := func(args ...string) {
		t.Helper()
		var out bytes.Buffer
		if _, err := execute(args, &out); err == nil || out.Len() != 0 || strings.Contains(err.Error(), "private-value") {
			t.Fatal(args, err, out.String())
		}
	}
	for _, edit := range [][2]string{
		{"true", "false"}, {"0.000207247", "0.000207246"}, {"0.005207247", "0.000207246"},
		{"-10", "-101"}, {"-2500", "-10001"}, {`"225"`, `"-1"`}, {`"50"`, `"-1"`},
		{`"4"`, `"4","include_pending":true`}, {`"4"`, `"private-value"`},
	} {
		reject(flag, multiFile(t, strings.Replace(breakerFixture, edit[0], edit[1], 1)))
	}
	path := multiFile(t, breakerFixture)
	dir := filepath.Dir(path)
	reject(flag)
	reject(flag + "=")
	reject(flag, path, "-state", dir)
	reject("-digest", flag, path)
	reject("--", flag, path)
	reject(flag, "https://private-value/fixture.json")
	reject(flag, multiFile(t, breakerFixture+strings.Repeat(" ", risk.BreakerStressLimit)))
	reject(flag, dir+"/sealed-holdout-private-value/../fixture.json")
	alias := filepath.Join(dir, "alias")
	fifo := filepath.Join(dir, "fifo.json")
	if os.Symlink(dir, alias) != nil || unix.Mkfifo(fifo, 0600) != nil {
		t.Fatal("fixture setup")
	}
	reject(flag, filepath.Join(alias, "fixture.json"))
	reject(flag, fifo)
	sealed := filepath.Join(dir, "Sealed-Holdout-private-value")
	if err := os.Mkdir(sealed, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(path, filepath.Join(sealed, "fixture.json")); err != nil {
		t.Fatal(err)
	}
	reject(flag, filepath.Join(sealed, "fixture.json"))
	t.Chdir(sealed)
	reject(flag, "fixture.json")
}
