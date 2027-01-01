package risk

import (
	"strings"
	"testing"
)

const stressSnapshot = `{
 "schema":"gelt.synthetic.breaker_stress.v1","tier3_locked":true,
 "settled_cash_usd":"50","pending_receivables_usd":"0",
 "etf_mark_usd":"225","crypto_strategy_usd":"225",
 "owner_btc":"0.000207247","total_btc":"0.005207247",
 "etf_gap":{"bps":"0"},"crypto_gap":{"pct":"0"}
}`

func stressCase(t *testing.T, edits ...string) BreakerStressReport {
	t.Helper()
	raw := strings.NewReplacer(edits...).Replace(stressSnapshot)
	got, err := EvaluateBreakerStress([]byte(raw))
	if err != nil {
		t.Fatal(err)
	}
	if !got.Tier3Locked || !got.OwnerBTCConserved || got.OwnerBTCFloor != "0.000207247" ||
		got.ReferenceUSD != "500" || got.BreakerUSD != "425" {
		t.Fatal(got)
	}
	return got
}

func TestBreakerStressGaps(t *testing.T) {
	for _, tc := range []struct {
		name, etfBPS, cryptoPct, etf, crypto, equity, distance, bps string
		breach                                                      bool
	}{
		{"calm", "0", "0", "225", "225", "500", "75", "1500", false},
		{"overnight", "-1000", "0", "202.5", "225", "477.5", "52.5", "1050", false},
		{"weekend", "0", "-25", "225", "168.75", "443.75", "18.75", "375", false},
		{"combined", "-1000", "-25", "202.5", "168.75", "421.25", "-3.75", "-75", true},
		{"total loss", "-10000", "-100", "0", "0", "50", "-375", "-7500", true},
		{"fractional", "-0.1", "-0.001", "224.99775", "224.99775", "499.9955", "74.9955", "1499.91", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := stressCase(t, `"bps":"0"`, `"bps":"`+tc.etfBPS+`"`, `"pct":"0"`, `"pct":"`+tc.cryptoPct+`"`)
			if got.PostGapETFUSD != tc.etf || got.PostGapCryptoUSD != tc.crypto ||
				got.PostGapEquityUSD != tc.equity || got.DistanceUSD != tc.distance ||
				got.DistanceBPS != tc.bps || got.Breached != tc.breach || got.PendingWouldMaskBreach ||
				got.OwnerBTC != "0.000207247" || got.StrategyBTC != "0.005" {
				t.Fatal(got)
			}
		})
	}
	pct := stressCase(t, `"bps":"0"`, `"pct":"-10"`, `"pct":"0"`, `"bps":"-2500"`)
	bps := stressCase(t, `"bps":"0"`, `"bps":"-1000"`, `"pct":"0"`, `"pct":"-25"`)
	if pct != bps {
		t.Fatal(pct, bps)
	}
}

func TestBreakerStressPendingAndThreshold(t *testing.T) {
	for _, tc := range []struct {
		cash, pending, equity, usd, bps string
		breached, masked                bool
	}{
		{"50", "0", "425", "0", "0", true, false},
		{"50", "0.01", "425", "0", "0", true, true},
		{"49.90", "0.10", "424.9", "-0.1", "-2", true, false},
		{"49.90", "75.10", "424.9", "-0.1", "-2", true, true},
		{"49.999999999999999999", "500", "424.999999999999999999", "-0.000000000000000001", "-0.00000000000000002", true, true},
		{"50.000000000000000001", "500", "425.000000000000000001", "0.000000000000000001", "0.00000000000000002", false, false},
	} {
		got := stressCase(t, `"50"`, `"`+tc.cash+`"`, `"pending_receivables_usd":"0"`, `"pending_receivables_usd":"`+tc.pending+`"`,
			`"etf_mark_usd":"225"`, `"etf_mark_usd":"150"`)
		if got.PostGapEquityUSD != tc.equity || got.DistanceUSD != tc.usd || got.DistanceBPS != tc.bps ||
			got.Breached != tc.breached || got.PendingWouldMaskBreach != tc.masked {
			t.Fatal(tc, got)
		}
	}
}

func TestBreakerStressOwnerSegregation(t *testing.T) {
	got := stressCase(t, "0.000207247", "0.001", "0.005207247", "0.006")
	if got.StrategyBTC != "0.005" || got.OwnerBTC != "0.001" || got.PostGapEquityUSD != "500" {
		t.Fatal(got)
	}
	got = stressCase(t, "0.005207247", "0.000207247", `"crypto_strategy_usd":"225"`, `"crypto_strategy_usd":"0"`)
	if got.StrategyBTC != "0" || got.PostGapEquityUSD != "275" || !got.Breached {
		t.Fatal(got)
	}
}

func TestBreakerStressRefusals(t *testing.T) {
	reject := func(raw string) {
		t.Helper()
		got, err := EvaluateBreakerStress([]byte(raw))
		if err == nil || got != (BreakerStressReport{}) {
			t.Fatalf("accepted invalid snapshot: %s", raw)
		}
	}
	for _, edit := range [][2]string{
		{"v1", "v2"}, {"true", "false"}, {"true", `false,"tier3_locked":true`},
		{`"50"`, `"-1"`}, {`"50"`, `null`}, {`"50"`, `50`}, {`"50"`, `"5e1"`},
		{`"50"`, `"1/3"`}, {`"50"`, `"` + strings.Repeat("1", 129) + `"`},
		{`"pending_receivables_usd":"0"`, `"pending_receivables_usd":"-0.01"`},
		{`"pending_receivables_usd":"0",`, ""}, {"settled_cash_usd", "Settled_cash_usd"},
		{`"50"`, `"50","include_pending":true`}, {`"50"`, `"50","post_gap_equity_usd":"500"`},
		{`"225"`, `"-1"`}, {`"crypto_strategy_usd":"225"`, `"crypto_strategy_usd":"-1"`},
		{"0.000207247", "0.000207246999999999"}, {"0.005207247", "0.000207246"},
		{"0.005207247", "0.000207247"}, {"0.000207247", "0.01"},
		{`"bps":"0"`, `"bps":"-10000.00001"`}, {`"pct":"0"`, `"pct":"-100.00001"`},
		{`"pct":"0"`, `"pct":"0.1"`}, {`"bps":"0"`, `"bps":"1"`},
		{`"bps":"0"`, `"bps":"0","pct":"0"`}, {`"pct":"0"`, `"pct":"0","pct":"-1"`},
		{`"bps":"0"`, ""}, {`{"pct":"0"}`, "null"},
	} {
		raw := strings.Replace(stressSnapshot, edit[0], edit[1], 1)
		if raw == stressSnapshot {
			t.Fatal("ineffective mutation", edit)
		}
		reject(raw)
	}
	reject("")
	reject(stressSnapshot + "{}")
	reject(stressSnapshot + strings.Repeat(" ", BreakerStressLimit))
}
