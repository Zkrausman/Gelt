package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"gelt/internal/lifecycle"
	"gelt/internal/router"
)

const guardFixture = `{"source":"synthetic","prior_breaker_latched":false,"snapshots":[
{"at":"2027-01-01T00:00:00Z","tier3_locked":true,"owner_btc":"0.000207247","total_btc":"0.000207247",
"settled_cash_usd":50,"pending_sweep_usd":1,"pending_dividend_usd":1,"etf_value_usd":200,"crypto_strategy_value_usd":174},
{"at":"2027-01-02T00:00:00Z","tier3_locked":true,"owner_btc":"0.000207247","total_btc":"0.000207247",
"settled_cash_usd":52,"pending_sweep_usd":0,"pending_dividend_usd":0,"etf_value_usd":200,"crypto_strategy_value_usd":174}]}`

func TestCarryGuardCommand(t *testing.T) {
	path := multiFile(t, guardFixture)
	var one, two bytes.Buffer
	if n, err := execute([]string{"-carry-guard", path}, &one); err != nil || n != 0 {
		t.Fatal(n, err)
	}
	if _, err := execute([]string{"--carry-guard=" + path}, &two); err != nil || !bytes.Equal(one.Bytes(), two.Bytes()) {
		t.Fatal(err, one.String(), two.String())
	}
	var r lifecycle.CarryReport
	if err := json.Unmarshal(one.Bytes(), &r); err != nil || !r.Tier3Locked || r.OwnerBTC != router.OwnerBTCFloor ||
		!r.BreakerLatched || len(r.Decisions) != 2 {
		t.Fatal(err, one.String())
	}
	a, b := r.Decisions[0], r.Decisions[1]
	if a.BookEquity.String() != "426" || a.BookEquity != b.BookEquity || a.BreakerEquity.String() != "424" ||
		b.BreakerEquity.String() != "426" || !a.BreakerLatched || !b.BreakerLatched || !b.Pending.IsZero() ||
		!a.StrategyBTC.IsZero() || !b.SleeveAvailable.IsZero() {
		t.Fatal(r)
	}
	if _, err := execute([]string{"-carry-guard", path}, brokenSequenceWriter{}); err == nil {
		t.Fatal("ignored write failure")
	}
}

func TestCarryGuardCommandRefusals(t *testing.T) {
	reject := func(args ...string) {
		t.Helper()
		var out bytes.Buffer
		if _, err := execute(args, &out); err == nil || out.Len() != 0 || strings.Contains(err.Error(), "private-value") {
			t.Fatal(args, err, out.String())
		}
	}
	const flag = "-carry-guard"
	for _, pair := range [][2]string{
		{`"settled_cash_usd":50`, `"settled_cash_usd":49`}, {"0.000207247", "0.000207246"},
		{"true", "false"}, {"2027-01-02", "2027-01-01"}, {"synthetic", "private-value"},
	} {
		reject(flag, multiFile(t, strings.Replace(guardFixture, pair[0], pair[1], 1)))
	}
	path := multiFile(t, guardFixture)
	dir := filepath.Dir(path)
	sealed := filepath.Join(dir, "Sealed-Holdout-private-value.json")
	if err := os.WriteFile(sealed, []byte(guardFixture), 0600); err != nil {
		t.Fatal(err)
	}
	alias := filepath.Join(t.TempDir(), "alias")
	if err := os.Symlink(dir, alias); err != nil {
		t.Fatal(err)
	}
	reject(flag, sealed)
	reject(flag, dir+"/sealed-holdout-private-value/../fixture.json")
	reject(flag, filepath.Join(alias, "fixture.json"))
	reject(flag, "https://private-value/fixture.json")
	reject(flag, multiFile(t, guardFixture+strings.Repeat(" ", 256<<10)))
	reject(flag)
	reject(flag + "=")
	reject(flag, path, "-state", dir)
	reject("-state", dir, flag, path)
	reject("--", flag, path)
	reject("-sequence-audit", flag, path)
	reject(flag, path, flag, path)
}
