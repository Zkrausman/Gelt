package lifecycle

import (
	"strings"
	"testing"

	"gelt/internal/money"
)

const guardRow = `{"at":"2027-01-01T00:00:00Z","tier3_locked":true,
"settled_cash_usd":"50","pending_sweep_usd":"1.25","pending_dividend_usd":"0.75",
"etf_value_usd":"200","crypto_strategy_value_usd":"174",
"owner_btc":"0.000207247","total_btc":"0.001207247"}`

func guardInput(rows ...string) string {
	return `{"source":"synthetic","prior_breaker_latched":false,"snapshots":[` + strings.Join(rows, ",") + `]}`
}

func guardReport(t *testing.T, raw string) CarryReport {
	t.Helper()
	got, err := EvaluateCarryGuard([]byte(raw))
	if err != nil || !got.Tier3Locked || got.OwnerBTC != "0.000207247" || len(got.Decisions) == 0 {
		t.Fatal(got, err)
	}
	return got
}

func TestCarryGuardLatchThroughPosting(t *testing.T) {
	posted := strings.NewReplacer("01T", "02T", `"50"`, `"52"`, "1.25", "0", "0.75", "0").Replace(guardRow)
	for _, first := range []string{guardRow,
		strings.NewReplacer("1.25", "2", "0.75", "0").Replace(guardRow),
		strings.NewReplacer("1.25", "0", "0.75", "2").Replace(guardRow)} {
		r := guardReport(t, guardInput(first, posted))
		if len(r.Decisions) != 2 || !r.BreakerLatched {
			t.Fatal(r)
		}
		for i, d := range r.Decisions {
			if !d.BreakerLatched || d.BookEquity != money.Int(426) || !d.SleeveAvailable.IsZero() ||
				d.StrategyBTC != money.MustParse("0.001") || d.Pending != money.Int(int64(2-2*i)) ||
				d.BreakerEquity != money.Int(int64(424+2*i)) || d.Settled != money.Int(int64(50+2*i)) {
				t.Fatal(i, d)
			}
		}
	}
	if guardReport(t, guardInput(posted)).BreakerLatched {
		t.Fatal("fresh settled snapshot should be above the breaker")
	}
}

func TestCarryGuardSettledCapacity(t *testing.T) {
	first := strings.NewReplacer(`"50"`, `"200.74"`, "1.25", "0.01", "0.75", "0").Replace(guardRow)
	second := strings.NewReplacer("01T", "02T", "200.74", "200.75", `"0.01"`, `"0"`).Replace(first)
	r := guardReport(t, guardInput(first, second))
	a, b := r.Decisions[0], r.Decisions[1]
	if a.BookEquity != b.BookEquity || a.SleeveAvailable.String() != "150.74" || b.SleeveAvailable.String() != "150.75" ||
		a.BreakerLatched || b.BreakerLatched {
		t.Fatal(r)
	}
	// Dropping the claim alone does not post the cent.
	unposted := strings.Replace(second, "200.75", "200.74", 1)
	if d := guardReport(t, guardInput(first, unposted)).Decisions[1]; d.SleeveAvailable != a.SleeveAvailable || d.BreakerEquity != a.BreakerEquity {
		t.Fatal("inferred cash from a claim decrease", d)
	}
	if d := guardReport(t, strings.Replace(guardInput(second), "false", "true", 1)).Decisions[0]; !d.BreakerLatched || !d.SleeveAvailable.IsZero() {
		t.Fatal("lost incoming latch", d)
	}
	for _, tc := range []struct {
		cash, capacity string
		halted         bool
	}{
		{"51", "0", true}, {"51.000000000001", "1.000000000001", false},
		{"274.999999999999", "224.999999999999", false}, {"275", "225", false}, {"500", "225", false},
	} {
		d := guardReport(t, guardInput(strings.Replace(guardRow, `"50"`, `"`+tc.cash+`"`, 1))).Decisions[0]
		if d.BreakerLatched != tc.halted || d.SleeveAvailable.String() != tc.capacity {
			t.Fatal(tc, d)
		}
	}
}

func TestCarryGuardTimestampPrecision(t *testing.T) {
	row := func(fraction string) string {
		return strings.Replace(guardRow, "00Z", "00"+fraction+"Z", 1)
	}
	if r, err := EvaluateCarryGuard([]byte(guardInput(row(".0000000001")))); err == nil || r.Decisions != nil {
		t.Fatal("lost sub-nanosecond precision", r, err)
	}
	r := guardReport(t, guardInput(guardRow, row(".000000001")))
	if r.Decisions[1].At.Nanosecond() != 1 {
		t.Fatal("lost nanosecond precision", r)
	}
}

func TestCarryGuardRejectsInvalidSequence(t *testing.T) {
	input := guardInput(guardRow)
	reject := func(raw string) {
		t.Helper()
		r, err := EvaluateCarryGuard([]byte(raw))
		if err == nil || r.Decisions != nil || r.Tier3Locked {
			t.Fatal(raw, r, err)
		}
	}
	reject(guardInput())
	reject(guardInput(guardRow, guardRow))
	reject(guardInput(guardRow, strings.Replace(guardRow, "2027", "2026", 1)))
	reject(guardInput(guardRow, strings.NewReplacer("01T", "02T", `"50"`, `"49.999999999999"`, `"200"`, `"210"`).Replace(guardRow)))
	for _, pair := range [][2]string{
		{"synthetic", "real"}, {`"prior_breaker_latched":false,`, ""}, {"false", "null"}, {"true", "false"},
		{`"tier3_locked":true`, `"tier3_locked":false,"tier3_locked":true`},
		{`"prior_breaker_latched":false`, `"prior_breaker_latched":true,"PRIOR_BREAKER_LATCHED":false`},
		{`"settled_cash_usd":"50"`, `"settled_cash_usd":"49","\u017fettled_cash_usd":"52"`},
		{`"1.25"`, "null"}, {`"pending_dividend_usd":"0.75",`, ""}, {"1.25", "1/3"},
		{"0.000207247", "0.000207246"}, {"0.000207247", "0.000207248"}, {"0.001207247", "0.000207246999"},
		{`"snapshots"`, `"state":"x","snapshots"`},
	} {
		reject(strings.Replace(input, pair[0], pair[1], 1))
	}
	for _, amount := range []string{"50", "1.25", "0.75", "200", "174", "0.000207247", "0.001207247"} {
		reject(strings.Replace(input, `"`+amount+`"`, `"-0.000000000001"`, 1))
	}
	reject(input + "{}")
	reject(strings.NewReplacer(`"200"`, `"1e308"`, `"174"`, `"1e308"`).Replace(input))
}
