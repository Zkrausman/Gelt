package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"gelt/pkg/portfolio"
)

const taxFlag = "-after-tax-carry"
const taxJSON = `{"principal_usd":"36500","sweep_apy":0.04,"tbill_yield":0.041,
"tbill_expense_ratio":0.001,"round_trip_bps":10,"federal_tax_rate":"0.25",
"state_tax_rate":%s,"hold_days":%d,"treasury_exempt_pct":"0.95","tier3_locked":true}`

func TestAfterTaxCarryCLI(t *testing.T) {
	for _, tc := range []struct {
		state                    string
		days                     int
		winner, sweep, bill, apy string
	}{
		{"0", 5, "sweep", "15", "-21.5", "-0.043"},
		{"0.05", 10, "sweep", "28", "-6.6", "-0.0066"},
		{"0.093", 30, "sweep", "78.84", "52.942", "26471/1500000"},
		{"0.133", 90, "tbill", "222.12", "231.106", "115553/4500000"},
		{"0.133", 365, "tbill", "900.82", "1048.791", "0.028734"},
	} {
		path := multiFile(t, fmt.Sprintf(taxJSON, tc.state, tc.days))
		var one, two bytes.Buffer
		if n, err := execute([]string{taxFlag, path}, &one); err != nil || n != 0 {
			t.Fatal(n, err)
		}
		if _, err := execute([]string{"-" + taxFlag + "=" + path}, &two); err != nil || !bytes.Equal(one.Bytes(), two.Bytes()) {
			t.Fatal(err, one.String(), two.String())
		}
		var r portfolio.AfterTaxCarryReport
		if err := json.Unmarshal(one.Bytes(), &r); err != nil || !r.Tier3Locked || r.Winner != tc.winner ||
			r.Sweep.NetCarryUSD.String() != tc.sweep || r.TBill.NetCarryUSD.String() != tc.bill ||
			r.TBill.NetAPY.String() != tc.apy || r.RoundTripUSD.String() != "36.5" ||
			tc.state == "0.133" && (r.BreakevenDays == nil || *r.BreakevenDays != "182500/2527") {
			t.Fatal(tc, err, one.String())
		}
	}
}

func TestAfterTaxCarryTinySpread(t *testing.T) {
	// For x = 1e-126 the ETF retains x - (1-x)*x of its yield x.
	// Payback at full round-trip cost is exactly 365/x³ days.
	rate := "0." + strings.Repeat("9", 126)
	raw := fmt.Sprintf(`{"principal_usd":1,"sweep_apy":0,"tbill_yield":1e-126,
		"tbill_expense_ratio":0,"round_trip_bps":10000,"federal_tax_rate":%[1]s,
		"state_tax_rate":%[1]s,"hold_days":1,"treasury_exempt_pct":%[1]s,"tier3_locked":true}`, rate)
	var out bytes.Buffer
	if _, err := execute([]string{taxFlag, multiFile(t, raw)}, &out); err != nil {
		t.Fatal(err)
	}
	var r portfolio.AfterTaxCarryReport
	if err := json.Unmarshal(out.Bytes(), &r); err != nil || r.Winner != "sweep" ||
		r.BreakevenDays == nil || *r.BreakevenDays != "365"+strings.Repeat("0", 378) {
		t.Fatal(err, out.String())
	}
}

func TestAfterTaxCarryCLIRefusals(t *testing.T) {
	raw := fmt.Sprintf(taxJSON, "0.133", 90)
	path := multiFile(t, raw)
	if _, err := execute([]string{taxFlag, path}, brokenSequenceWriter{}); err == nil {
		t.Fatal("ignored output failure")
	}
	reject := func(args ...string) {
		t.Helper()
		var out bytes.Buffer
		if _, err := execute(args, &out); err == nil || out.Len() != 0 || strings.Contains(err.Error(), "private-value") {
			t.Fatal(args, err, out.String())
		}
	}
	for _, pair := range [][2]string{
		{"true", "false"}, {"0.133", "1.01"}, {"0.95", "-0.1"}, {"36500", "0"}, {":90,", ":0,"},
		{":10,", ":-1,"}, {"true", `true,"private-value":0`},
	} {
		reject(taxFlag, multiFile(t, strings.Replace(raw, pair[0], pair[1], 1)))
	}
	dir := filepath.Dir(path)
	sealed := filepath.Join(dir, "Sealed-Holdout-private-value.json")
	if err := os.WriteFile(sealed, []byte(raw), 0600); err != nil {
		t.Fatal(err)
	}
	alias := filepath.Join(t.TempDir(), "alias")
	if err := os.Symlink(dir, alias); err != nil {
		t.Fatal(err)
	}
	reject(taxFlag, sealed)
	reject(taxFlag, dir+"/sealed-holdout-private-value/../fixture.json")
	reject(taxFlag, filepath.Join(alias, "fixture.json"))
	reject(taxFlag, "https://private-value/fixture.json")
	reject(taxFlag, dir)
	reject(taxFlag, multiFile(t, raw+strings.Repeat(" ", 256<<10)))
	reject(taxFlag)
	reject(taxFlag + "=")
	reject(taxFlag, path, "-state", dir)
	reject("-state", dir, taxFlag+"=private-value")
	reject("--", taxFlag, path)
	reject("-sequence-audit", taxFlag, path)
	reject(taxFlag, path, taxFlag, path)
}
