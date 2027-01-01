package portfolio

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"gelt/internal/money"
)

const taxFixture = `{"principal_usd":"36500","sweep_apy":0.04,"tbill_yield":"0.041",
"tbill_expense_ratio":0.001,"round_trip_bps":10,"federal_tax_rate":0.25,
"state_tax_rate":%s,"hold_days":%d,"treasury_exempt_pct":0.95,"tier3_locked":true}`

func TestAfterTaxCarryBrackets(t *testing.T) {
	// At $36,500 the two legs earn $4/day before tax and after expense.
	// The ETF pays state tax on $0.20/day and costs $36.50 once.
	for _, tc := range []struct {
		state, sweepDaily, billDaily, crossing string
		winners                                []string
	}{
		{"0", "3", "3", "", []string{"sweep", "sweep", "sweep", "sweep", "sweep"}},
		{"0.05", "2.8", "2.99", "3650/19", []string{"sweep", "sweep", "sweep", "sweep", "tbill"}},
		{"0.093", "2.628", "2.9814", "182500/1767", []string{"sweep", "sweep", "sweep", "sweep", "tbill"}},
		{"0.133", "2.468", "2.9734", "182500/2527", []string{"sweep", "sweep", "sweep", "tbill", "tbill"}},
	} {
		for i, days := range []int64{5, 10, 30, 90, 365} {
			raw := []byte(fmt.Sprintf(taxFixture, tc.state, days))
			r, err := CompareAfterTaxCarry(raw)
			if err != nil {
				t.Fatal(err)
			}
			crossing := ""
			if r.BreakevenDays != nil {
				crossing = r.BreakevenDays.String()
			}
			d := money.Int(days)
			sweep := money.MustParse(tc.sweepDaily).Mul(d)
			bill := money.MustParse(tc.billDaily).Mul(d).Sub(money.MustParse("36.5"))
			if !r.Tier3Locked || r.HoldDays != days || r.RoundTripUSD.String() != "36.5" ||
				r.Sweep.NetCarryUSD != sweep || r.TBill.NetCarryUSD != bill ||
				r.Sweep.NetAPY != sweep.Quo(d.Mul(money.Int(100))) || r.TBill.NetAPY != bill.Quo(d.Mul(money.Int(100))) ||
				crossing != tc.crossing || r.Winner != tc.winners[i] {
				t.Fatalf("state %s days %d: %+v", tc.state, days, r)
			}
		}
	}
}

func TestAfterTaxCarryEdges(t *testing.T) {
	for _, tc := range []struct {
		yield, cost, days, winner, crossing, netUSD string
	}{
		{"0.0775", "10", "9", "sweep", "10", "29.2"},
		{"0.0775", "10", "10", "tie", "10", "36.5"},
		{"0.0775", "10", "11", "tbill", "10", "43.8"},
		{"0.077500000000000000001", "10", "10", "tbill", "", "36.500000000000000001"},
		{"0.041", "0", "5", "tie", "0", "18.25"},
		{"0.05", "0", "5", "tbill", "0", "22.75"},
		{"0.04", "0", "5", "sweep", "null", "17.75"},
		{"0.041", "0.5", "5", "sweep", "null", "16.425"},
		{"0", "0", "5", "sweep", "null", "-2.25"},
	} {
		raw := fmt.Sprintf(`{"principal_usd":36500,"sweep_apy":"0.0365","tbill_yield":%s,
			"tbill_expense_ratio":0.0045,"round_trip_bps":%s,"federal_tax_rate":0,
			"state_tax_rate":0,"hold_days":%s,"treasury_exempt_pct":1,"tier3_locked":true}`, tc.yield, tc.cost, tc.days)
		r, err := CompareAfterTaxCarry([]byte(raw))
		crossing, marshalErr := json.Marshal(r.BreakevenDays)
		if err != nil || marshalErr != nil || r.Winner != tc.winner || r.TBill.NetCarryUSD.String() != tc.netUSD ||
			tc.crossing != "" && string(crossing) != tc.crossing {
			t.Fatal(tc, err, marshalErr, r)
		}
	}
}

func TestAfterTaxCarryTaxLimits(t *testing.T) {
	base := fmt.Sprintf(taxFixture, "1", 365)
	for _, tc := range []struct{ federal, exempt, yield, cost, net string }{
		{"0", "1", "0.041", "0", "1460"},
		{"1", "0", "1", "0", "0"},
		{"1", "1", "0", "10000", "-36536.5"},
	} {
		raw := strings.NewReplacer("0.25", tc.federal, "0.95", tc.exempt, "0.041", tc.yield, ":10,", ":"+tc.cost+",").Replace(base)
		r, err := CompareAfterTaxCarry([]byte(raw))
		if err != nil || !r.Sweep.NetCarryUSD.IsZero() || r.TBill.NetCarryUSD.String() != tc.net {
			t.Fatal(tc, err, r)
		}
	}
}

func TestAfterTaxCarryZeroRates(t *testing.T) {
	raw := []byte(`{"principal_usd":0.01,"sweep_apy":0,"tbill_yield":0,"tbill_expense_ratio":0,
		"round_trip_bps":0,"federal_tax_rate":0,"state_tax_rate":0,"hold_days":9223372036854775807,
		"treasury_exempt_pct":0,"tier3_locked":true}`)
	r, err := CompareAfterTaxCarry(raw)
	if err != nil || r.Winner != "tie" || r.BreakevenDays == nil || !r.BreakevenDays.IsZero() ||
		r.Sweep != (CarryReturn{}) || r.TBill != (CarryReturn{}) {
		t.Fatal(err, r)
	}
}

func TestAfterTaxCarryRejects(t *testing.T) {
	base := fmt.Sprintf(taxFixture, "0.093", 30)
	reject := func(raw string) {
		t.Helper()
		if r, err := CompareAfterTaxCarry([]byte(raw)); err == nil || r != (AfterTaxCarryReport{}) {
			t.Fatalf("accepted %s", raw)
		}
	}
	for _, field := range []string{"sweep_apy", "tbill_yield", "tbill_expense_ratio", "federal_tax_rate", "state_tax_rate", "treasury_exempt_pct"} {
		var input map[string]json.RawMessage
		if err := json.Unmarshal([]byte(base), &input); err != nil {
			t.Fatal(err)
		}
		for _, value := range []string{"-0.0001", "1.000000000000000001", "null", `"1/3"`} {
			input[field] = json.RawMessage(value)
			raw, err := json.Marshal(input)
			if err != nil {
				t.Fatal(err)
			}
			reject(string(raw))
		}
	}
	for _, pair := range [][2]string{
		{`"36500"`, "0"}, {`"36500"`, "-1"}, {":30,", ":0,"}, {":30,", ":-1,"}, {":30,", ":1.5,"},
		{":10,", ":10000.001,"}, {":10,", ":-1,"}, {"true", "false"}, {"true", "null"},
		{"true", `false,"tier3_locked":true`}, {"true", `true,"TIER3_LOCKED":true`},
		{`"sweep_apy":0.04,`, ""}, {"state_tax_rate", "extra"}, {"0.95", `"NaN"`},
	} {
		reject(strings.Replace(base, pair[0], pair[1], 1))
	}
	reject(base + "{}")
	reject(base + strings.Repeat(" ", 256<<10))
}
