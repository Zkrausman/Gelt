package observer

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
)

const (
	soakBTC    = `{"idempotency_key":"a","symbol":"BTC/USD","side":"buy","bar_utc":"2025-01-02T15:00:00Z","fill_price":100,"fee_bps":0}`
	soakETF    = `{"idempotency_key":"b","symbol":"QQQ","side":"sell","bar_utc":"2025-01-03T15:00:00Z","fill_price":100,"fee_bps":1}`
	soakShadow = soakBTC + "\n" + soakETF
	soakPaper  = `{"idempotency_key":"b","symbol":"QQQ","side":"sell","fill_price":"99.87","fee_bps":0}
{"idempotency_key":"a","symbol":"BTC/USD","side":"buy","fill_price":100.06,"fee_bps":2}`
	soakBalance  = `{"bar_utc":"2025-01-02T15:00:00Z","qty":"0.000207247","available":0.000207247}`
	soakLater    = `{"bar_utc":"2025-01-03T15:00:00Z","qty":1,"available":0.5}`
	soakA        = `{"idempotency_key":"a","status":"filled","filled_qty":1}`
	soakB        = `{"idempotency_key":"b","status":"filled","filled_qty":"0.25"}`
	soakEvidence = `{"tier3_locked":true,"btc_balance_history":[` + soakBalance + "," + soakLater + `],"order_outcomes":[` + soakA + "," + soakB + `]}`
)

func auditSoak(t *testing.T, shadow, paper string, evidence []byte, minFills int, want string) SoakKPIVerdict {
	t.Helper()
	v, err := EvaluateSoakKPI([]byte(shadow), []byte(paper), evidence, minFills)
	if err != nil || v.Verdict != want {
		t.Fatalf("wanted %s, got %+v, %v", want, v, err)
	}
	return v
}

func TestSoakMultiCycle(t *testing.T) {
	v := auditSoak(t, soakShadow, soakPaper, []byte(soakEvidence), 2, "PASS")
	if !v.FloorHeld || !v.Locked || v.Matched != 2 || v.UnmatchedShadow != 0 || v.UnmatchedPaper != 0 ||
		v.Median.String() != "10.000000000000" || v.P95.String() != "12.000000000000" ||
		v.Max.String() != "12.000000000000" || v.FeeDelta.String() != "1.000000000000" {
		t.Fatal(v)
	}
	for _, tc := range []struct {
		s          SoakStats
		drift, fee string
	}{
		{v.BySleeve["crypto"], "8.000000000000", "2.000000000000"},
		{v.BySide["buy"], "8.000000000000", "2.000000000000"},
		{v.BySleeve["etf"], "12.000000000000", "-1.000000000000"},
		{v.BySide["sell"], "12.000000000000", "-1.000000000000"},
	} {
		if tc.s.Matched != 1 || tc.s.Median.String() != tc.drift || tc.s.Max.String() != tc.drift ||
			tc.s.P95.String() != tc.drift || tc.s.FeeDelta.String() != tc.fee {
			t.Fatal(tc.s)
		}
	}
	above := strings.Replace(soakPaper, "100.06", "100.06000000000000001", 1)
	bad := auditSoak(t, soakShadow, above, []byte(soakEvidence), 2, "FAIL")
	if bad.Reason != "median_drift" || *bad.Median != *v.Median {
		t.Fatal("threshold applied after rounding", bad)
	}
	if r := auditSoak(t, soakShadow, soakPaper, []byte(soakEvidence), 3, "FAIL"); r.Reason != "too_few_fills" {
		t.Fatal(r)
	}
	missing := auditSoak(t, soakShadow, soakPaper, nil, 2, "INSUFFICIENT_EVIDENCE")
	if missing.FloorHeld || missing.Locked || *missing.Median != *v.Median || missing.FeeDelta != v.FeeDelta {
		t.Fatal(missing)
	}
}

func TestSoakNearestRankAndEmptyGroup(t *testing.T) {
	var s, p strings.Builder
	for i := 20; i > 0; i-- {
		row := fmt.Sprintf(`{"idempotency_key":"%d","symbol":"ETH/USD","side":"sell","fill_price":100,"fee_bps":0}`, i)
		s.WriteString(row + "\n")
		p.WriteString(strings.Replace(row, `"fee_bps":0`, fmt.Sprintf(`"fee_bps":%d`, i), 1) + "\n")
	}
	v := auditSoak(t, s.String(), p.String(), nil, 20, "INSUFFICIENT_EVIDENCE")
	if v.Median.String() != "10.500000000000" || v.P95.String() != "19.000000000000" ||
		v.Max.String() != "20.000000000000" || v.BySide["buy"].Median != nil || v.BySleeve["etf"].Max != nil {
		t.Fatal(v)
	}
	if raw, err := json.Marshal(v); err != nil || !strings.Contains(string(raw), `"median_drift_bps":null`) {
		t.Fatalf("%s %v", raw, err)
	}
}

func TestSoakBalanceEvidence(t *testing.T) {
	for _, pair := range [][2]string{
		{soakBalance + "," + soakLater, ""},
		{soakLater, soakBalance},
		{"2025-01-03", "2025-02-30"},
		{`"qty":1`, `"qty":"0.0002072469999999999"`},
		{`"available":0.5`, `"available":"0.0002072469999999999"`},
		{`"available":0.5`, `"available":1.01`},
		{`"available":0.5`, `"available":0,"available":1`},
		{`"qty":1,`, ""},
	} {
		e := strings.Replace(soakEvidence, pair[0], pair[1], 1)
		v := auditSoak(t, soakShadow, soakPaper, []byte(e), 2, "FAIL")
		if v.FloorHeld || v.Reason != "btc_floor_unproven" {
			t.Fatal(pair, v)
		}
	}
}

func TestSoakRejectInvalidEvidence(t *testing.T) {
	for _, e := range []string{"", "null", soakEvidence + "{}", soakEvidence + "\xff",
		strings.Replace(soakEvidence, "true", "false", 1),
		strings.Replace(soakEvidence, "true", `false,"tier3_locked":true`, 1),
		strings.Replace(soakEvidence, "tier3_locked", "Tier3_locked", 1),
		strings.Replace(soakEvidence, "true", `true,"unknown":1`, 1),
		strings.Replace(soakEvidence, soakA+","+soakB, "null", 1),
		strings.Replace(soakEvidence, soakA+","+soakB, soakA, 1),
		strings.Replace(soakEvidence, soakA, soakA+","+soakA, 1),
		strings.Replace(soakEvidence, `"a"`, `"other"`, 1),
		strings.Replace(soakEvidence, `"filled"`, `"open"`, 1),
		strings.Replace(soakEvidence, `"filled_qty":1`, `"filled_qty":null`, 1),
		strings.Replace(soakEvidence, `"filled_qty":1`, `"filled_qty":-1`, 1),
		strings.Replace(soakEvidence, `"filled_qty":1`, `"filled_qty":0`, 1),
		strings.Replace(soakEvidence, `"filled_qty":1`, `"filled_qty":0,"filled_qty":1`, 1),
	} {
		v := auditSoak(t, soakShadow, soakPaper, []byte(e), 2, "FAIL")
		if v.Matched != 2 || v.Reason == "" {
			t.Fatal(v)
		}
	}
}

func TestSoakOrderCoverage(t *testing.T) {
	for _, status := range []string{"partial_fill", "canceled", "expired"} {
		e := strings.Replace(soakEvidence, `"filled"`, `"`+status+`"`, 1)
		if v := auditSoak(t, soakShadow, soakPaper, []byte(e), 2, "FAIL"); v.Partial != 1 {
			t.Fatal(v)
		}
	}
	for _, status := range []string{"canceled", "expired", "rejected"} {
		b := fmt.Sprintf(`{"idempotency_key":"b","status":%q,"filled_qty":0}`, status)
		e := strings.Replace(soakEvidence, soakB, b, 1)
		want := "PASS"
		if status == "rejected" {
			want = "FAIL"
		}
		v := auditSoak(t, soakShadow, soakBTC, []byte(e), 1, want)
		if v.UnmatchedShadow != 1 || v.Matched != 1 || (v.Rejected == 1) != (status == "rejected") {
			t.Fatal(v)
		}
		auditSoak(t, soakShadow, soakPaper, []byte(e), 1, "FAIL")
	}
	auditSoak(t, soakShadow, soakBTC, []byte(soakEvidence), 1, "FAIL")
	orphan := strings.Replace(soakETF, `"b"`, `"orphan"`, 1)
	v := auditSoak(t, soakShadow, soakPaper+"\n"+orphan, []byte(soakEvidence), 2, "FAIL")
	if v.UnmatchedPaper != 1 || v.Matched != 2 || v.Reason != "unmatched_paper" {
		t.Fatal(v)
	}
}

func TestSoakIdentityAndInput(t *testing.T) {
	unkeyed := strings.Replace(soakBTC, `"idempotency_key":"a",`, "", 1)
	bridge := unkeyed + "\n" + soakETF
	auditSoak(t, bridge, soakShadow, []byte(soakEvidence), 2, "PASS")
	auditSoak(t, bridge, bridge, []byte(soakEvidence), 2, "FAIL")
	for _, bad := range []string{"", soakBTC + "\n" + soakBTC, strings.Replace(soakBTC, "BTC/USD", "UNKNOWN", 1),
		strings.Replace(soakBTC, `"fee_bps"`, `"qty":1,"fee_bps"`, 1)} {
		for _, pair := range [][2]string{{bad, soakPaper}, {soakShadow, bad}} {
			if v, err := EvaluateSoakKPI([]byte(pair[0]), []byte(pair[1]), nil, 1); err == nil || v.Verdict != "FAIL" {
				t.Fatal(v, err)
			}
		}
	}
}
