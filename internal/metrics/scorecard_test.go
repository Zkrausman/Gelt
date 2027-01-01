package metrics

import (
	"encoding/json"
	"math"
	"strings"
	"testing"
)

func scoreInput(t *testing.T, bars ...scoreBar) []byte {
	t.Helper()
	open := scoreBar{"2024-01-02", "500.00", "500", "0", 0}
	raw, err := json.Marshal(scorecardFixture{"gelt.synthetic.scorecard.v1", true, open.Date, append([]scoreBar{open}, bars...)})
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

func TestScorecardNetGain(t *testing.T) {
	raw := scoreInput(t,
		scoreBar{"2024-01-03", "500", "500", "0", 0},
		scoreBar{"2024-01-04", "510", "5", "0.015", 1},
		scoreBar{"2024-01-05", "515", "105", "0.105", 2})
	got, err := ComputeScorecard(raw)
	want := Scorecard{
		Schema: "gelt.synthetic.scorecard_report.v1", Tier3Locked: true,
		NetReturnPct: "3", MaxDrawdownPct: "0", TotalFeesUSD: "0.12", FeeDragBPS: "2.4",
		SidesCount: 3, IdleCashPct: "40",
	}
	if err != nil || got != want {
		t.Fatalf("got %+v, %v, want %+v", got, err, want)
	}
}

func TestScorecardPeakAndDuration(t *testing.T) {
	// The deepest decline lasts one session. Equal recovery resets the
	// duration. A longer, shallower decline remains open at the end.
	raw := scoreInput(t,
		scoreBar{"2024-01-03", "600", "60", "0", 1},
		scoreBar{"2024-01-04", "425", "42.5", "0", 0},
		scoreBar{"2024-01-05", "600", "60", "0", 0},
		scoreBar{"2024-01-08", "590", "59", "0", 0},
		scoreBar{"2024-02-21", "580", "58", "0", 0},
		scoreBar{"2024-02-22", "575", "57.5", "0", 0})
	got, err := ComputeScorecard(raw)
	if err != nil || got.NetReturnPct != "15" || got.MaxDrawdownPct != "175/6" ||
		got.CalmarRatio == nil || *got.CalmarRatio != "18/35" ||
		got.MaxDrawdownSessions != 3 || got.BreakerBreaches != 1 || got.IdleCashPct != "10" {
		t.Fatal(got, err)
	}
}

func TestScorecardPrecisionAndBreaches(t *testing.T) {
	raw := scoreInput(t,
		scoreBar{"2024-01-03", "425.000000000000000001", "0", "0.000000000000000001", 1},
		scoreBar{"2024-01-04", "425", "0", "0", 0},
		scoreBar{"2024-01-05", "424.999999999999999999", "0", "0", 0},
		scoreBar{"2024-01-06", "425", "0", "0", 0})
	got, err := ComputeScorecard(raw)
	if err != nil || got.BreakerBreaches != 3 || got.MaxDrawdownSessions != 4 ||
		got.MaxDrawdownPct != "15.0000000000000000002" || got.NetReturnPct != "-15" ||
		got.CalmarRatio == nil || *got.CalmarRatio != "-75000000000000000000/75000000000000000001" ||
		got.TotalFeesUSD != "0.000000000000000001" || got.FeeDragBPS != "0.00000000000000002" {
		t.Fatal(got, err)
	}
}

func TestScorecardZeroEquityAndFlatRecovery(t *testing.T) {
	raw := scoreInput(t, scoreBar{"2024-01-03", "0", "0", "0", 1})
	got, err := ComputeScorecard(raw)
	if err != nil || got.NetReturnPct != "-100" || got.MaxDrawdownPct != "100" ||
		got.MaxDrawdownSessions != 1 || got.IdleCashPct != "0" || got.BreakerBreaches != 1 ||
		got.CalmarRatio == nil || *got.CalmarRatio != "-1" {
		t.Fatal(got, err)
	}
	raw = scoreInput(t, scoreBar{"2024-01-03", "425", "425", "0", 1}, scoreBar{"2024-01-04", "500", "0", "0", 1})
	got, err = ComputeScorecard(raw)
	if err != nil || got.CalmarRatio == nil || *got.CalmarRatio != "0" || got.IdleCashPct != "1700/37" {
		t.Fatal(got, err)
	}
}

func TestScorecardInvalidEvidence(t *testing.T) {
	reject := func(raw []byte) {
		t.Helper()
		if got, err := ComputeScorecard(raw); err == nil || got != (Scorecard{}) {
			t.Fatalf("unexpected score %+v, %v", got, err)
		}
	}
	reject(nil)
	reject(scoreInput(t))
	reject(scoreInput(t, scoreBar{"2024-01-03", "500", "0", "0", math.MaxInt64}, scoreBar{"2024-01-04", "500", "0", "0", 1}))
	base := string(scoreInput(t, scoreBar{"2024-01-03", "504", "100", "0.05", 2}))
	if _, err := ComputeScorecard([]byte(base)); err != nil {
		t.Fatal(err)
	}
	for _, tc := range [][2]string{
		{"v1", "v2"}, {"true", "false"}, {"true", `false,"tier3_locked":true`},
		{"true", `true,"unknown":0`}, {"tier3_locked", "Tier3_Locked"},
		{"2024-01-02", "2024-01-01"}, {"2024-01-03", "2024-01-02"},
		{"2024-01-03", "2024-01-01"}, {"2024-01-03", "2024-02-30"},
		{"500.00", "499.99"}, {`"500"`, `"499"`}, {`"0"`, `"0.01"`},
		{`"sides_count":0`, `"sides_count":1`}, {`,"sides_count":0`, ""},
		{`"sides_count":2`, `"sides_count":-1`}, {`"sides_count":2`, `"sides_count":null`},
		{"504", "-1"}, {"100", "-1"}, {"100", "505"}, {"0.05", "-0.05"},
		{"504", "5e2"}, {"504", "1/3"}, {"504", "1.0000000000000000001"},
		{`"504"`, "504"}, {`"504"`, `"504","net_equity_usd":"504"`}, {`}]}`, `}]}{}`},
	} {
		changed := strings.Replace(base, tc[0], tc[1], 1)
		if changed == base {
			t.Fatal("ineffective mutation", tc)
		}
		reject([]byte(changed))
	}
	reject([]byte(base + strings.Repeat(" ", ScorecardLimit)))
}
