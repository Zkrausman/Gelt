package risk

import (
	"slices"
	"strings"
	"testing"
)

const venueSample = `{
	"schema":"gelt.synthetic.venue_fee_regression.v1",
	"crypto_exit_usd":"10.00","etf_exit_usd":"1.00",
	"current":{
		"tier3_locked":true,"owner_btc_floor":"0.000207247",
		"account_drawdown_halt_usd":"425.00","cash_reserve_usd":"50.00",
		"crypto":{"fee_bps":"25","spread_bps":"5","min_order_usd":"10","settlement_days":0},
		"etf":{"fee_bps":"0","spread_bps":"2","min_order_usd":"1","settlement_days":1}
	},
	"candidate":{
		"tier3_locked":true,"owner_btc_floor":"0.000207247",
		"account_drawdown_halt_usd":"425.00","cash_reserve_usd":"50.00",
		"crypto":{"fee_bps":"24","spread_bps":"6","min_order_usd":"10","settlement_days":0},
		"etf":{"fee_bps":"1","spread_bps":"0.5","min_order_usd":"1","settlement_days":0}
	}
}`

func venueChange(t *testing.T, raw, old, replacement string) string {
	t.Helper()
	i := strings.LastIndex(raw, old)
	if i < 0 {
		t.Fatalf("missing mutation target %q", old)
	}
	return raw[:i] + replacement + raw[i+len(old):]
}

func venueDecision(t *testing.T, raw string, reasons ...string) VenueFeeReport {
	t.Helper()
	report := EvaluateVenueFeeRegression([]byte(raw))
	status := "PASS"
	if len(reasons) != 0 {
		status = "HOLD"
	}
	if !report.Tier3Locked || report.Status != status || !slices.Equal(report.Reasons, reasons) {
		t.Fatalf("got %+v, want %s %v with lock intact", report, status, reasons)
	}
	return report
}

func TestVenueFeeExactCost(t *testing.T) {
	r := venueDecision(t, venueSample)
	if r.Crypto == nil || r.ETF == nil || r.Crypto.ExitUSD != "10" || r.ETF.ExitUSD != "1" ||
		r.Crypto.Current != (VenueExitTerms{"30", "0.03", "10", 0}) ||
		r.Crypto.Candidate != r.Crypto.Current ||
		r.ETF.Current != (VenueExitTerms{"2", "0.0002", "1", 1}) ||
		r.ETF.Candidate != (VenueExitTerms{"1.5", "0.00015", "1", 0}) {
		t.Fatalf("unexpected comparison %+v %+v", r.Crypto, r.ETF)
	}

	// The ETF improvement more than offsets this crypto regression in
	// aggregate. Neither pooling nor rounding to cents may hide it.
	raw := venueChange(t, venueSample, `"6"`, `"6.000000000000000001"`)
	r = venueDecision(t, raw, "crypto_drag_regression")
	if r.Crypto.Candidate.DragUSD != "0.030000000000000000001" {
		t.Fatal(r.Crypto.Candidate)
	}
	venueDecision(t, venueChange(t, raw, `"24"`, `"23.999999999999999999"`))
	venueDecision(t, venueChange(t, venueSample, `"0.5"`, `"1.000000000000000001"`), "etf_drag_regression")
	venueDecision(t, venueChange(t, venueSample, `"24"`, `"25"`), "crypto_drag_regression")
}

func TestVenueFeeExitBoundaries(t *testing.T) {
	raw := venueChange(t, venueSample, `"10.00"`, `"9.999999999999999999"`)
	venueDecision(t, raw, "crypto_stranded_exit")
	// A smaller candidate minimum can rescue already stranded inventory.
	venueDecision(t, venueChange(t, raw, `"10"`, `"9.999999999999999999"`))
	venueDecision(t, venueChange(t, venueSample, `"1.00"`, `"0.99"`), "etf_stranded_exit")

	full := strings.NewReplacer(`"10.00"`, `"225"`, `"1.00"`, `"225"`).Replace(venueSample)
	r := venueDecision(t, full)
	if r.Crypto.Current.DragUSD != "0.675" || r.ETF.Candidate.DragUSD != "0.03375" {
		t.Fatal(r.Crypto, r.ETF)
	}
	for _, tc := range []struct{ old, increased, reason string }{
		{`"10"`, `"10.000000000000000001"`, "crypto_stranded_exit"},
		{`"min_order_usd":"1"`, `"min_order_usd":"1.01"`, "etf_stranded_exit"},
	} {
		// Even matching profiles cannot redefine a protected boundary.
		venueDecision(t, strings.ReplaceAll(full, tc.old, tc.increased), tc.reason)
	}
	// A candidate can meet the $10 boundary yet strand a previously
	// supported $5 sale. Zero minimum means no lower bound.
	venueDecision(t, strings.Replace(full, `"10"`, `"5"`, 1), "crypto_stranded_exit")
	venueDecision(t, strings.ReplaceAll(full, `"10"`, `"0"`))
}

func TestVenueFeeLocks(t *testing.T) {
	for _, tc := range []struct{ old, changed string }{
		{`"tier3_locked":true`, `"tier3_locked":false`},
		{`"0.000207247"`, `"0.000207246999999999"`},
		{`"425.00"`, `"424.9999999999999999"`},
		{`"50.00"`, `"49.9999999999999999"`},
		{`"50.00"`, `"51"`},
	} {
		venueDecision(t, strings.Replace(venueSample, tc.old, tc.changed, 1), "current_lock_mismatch")
		venueDecision(t, venueChange(t, venueSample, tc.old, tc.changed), "candidate_lock_mismatch")
		venueDecision(t, strings.ReplaceAll(venueSample, tc.old, tc.changed),
			"current_lock_mismatch", "candidate_lock_mismatch")
	}
	venueDecision(t, strings.ReplaceAll(venueSample, `"425.00"`, `"425"`))
}

func TestVenueFeeChecklistOrder(t *testing.T) {
	raw := venueChange(t, venueSample, `"tier3_locked":true`, `"tier3_locked":false`)
	raw = venueChange(t, raw, `"24"`, `"26"`)
	raw = venueChange(t, raw, `"10"`, `"11"`)
	raw = strings.Replace(raw, `"10","settlement_days":0`, `"10","settlement_days":1`, 1)
	raw = venueChange(t, raw, `"11","settlement_days":0`, `"11","settlement_days":2`)
	raw = venueChange(t, raw, `"settlement_days":0`, `"settlement_days":2`)
	r := venueDecision(t, raw, "candidate_lock_mismatch", "crypto_drag_regression",
		"crypto_stranded_exit", "crypto_settlement_delay", "etf_settlement_delay")
	if r.Crypto.Current.SettlementDays != 1 || r.Crypto.Candidate.SettlementDays != 2 {
		t.Fatal(r.Crypto)
	}
	venueDecision(t, venueChange(t, venueSample, `"settlement_days":0`, `"settlement_days":1`))
}

func TestVenueFeeRejectsInvalidEvidence(t *testing.T) {
	invalid := func(raw string) {
		t.Helper()
		r := venueDecision(t, raw, "invalid_evidence")
		if r.Crypto != nil || r.ETF != nil {
			t.Fatal("unexpected partial comparison", r)
		}
	}
	for _, raw := range []string{"", "null", "[]", "{", venueSample + "{}", venueSample + "x",
		venueSample + strings.Repeat(" ", Tier3FixtureLimit)} {
		invalid(raw)
	}
	for _, tc := range []struct{ old, bad string }{
		{"synthetic", "production"},
		{`"current":`, `"current":{},"current":`},
		{`"candidate":`, `"CANDIDATE":`},
		{`"crypto":`, `"extra":1,"crypto":`},
		{`"tier3_locked":true,`, ""},
		{`"tier3_locked":true`, `"tier3_locked":false,"tier3_locked":true`},
		{`"tier3_locked":true`, `"tier3_locked":true,"tier3_locked":false`},
		{`"tier3_locked":true`, `"tier3_locked":null`},
		{`"fee_bps":`, `"fee_bps":"99","fee_\u0062ps":`},
		{`"spread_bps":"5",`, ""},
		{`"0.5"`, "null"},
		{`"10.00"`, `"0"`},
		{`"1.00"`, `"225.000000000000000001"`},
		{`"24"`, `"9994"`},
		{`"6"`, `"-1"`},
		{`"10"`, `"-0.01"`},
		{`"settlement_days":0`, `"settlement_days":null`},
		{`"settlement_days":0`, `"settlement_days":-1`},
		{`"settlement_days":0`, `"settlement_days":1.5`},
		{`"settlement_days":0`, `"settlement_days":4294967296`},
	} {
		invalid(venueChange(t, venueSample, tc.old, tc.bad))
	}
	for _, bad := range []string{`24`, `"024"`, `"2.4e1"`, `"-1"`, `"NaN"`, `"1/2"`, `""`, `"` + strings.Repeat("1", 129) + `"`} {
		invalid(venueChange(t, venueSample, `"24"`, bad))
	}
}
