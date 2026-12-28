package observer

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"gelt/internal/execsim"
	"gelt/internal/money"
)

const (
	buy  = `{"idempotency_key":"b","symbol":"BTC/USD","side":"buy","fill_price":100,"fee_bps":0}`
	sell = `{"symbol":"BTC/USD","bar_utc":"2025-01-01T12:00:00Z","side":"sell","fill_price":100,"fee_bps":5}`
)

func TestDriftExecsimParity(t *testing.T) {
	// Direct 1x receipt at a $100 midpoint. Compare per-unit fees even
	// though Paper filled a different quantity from shadow.
	for _, side := range []string{"buy", "sell"} {
		fee := money.MustParse("0.25")
		paper := execsim.Receipt{Price: money.MustParse("100.25"), Qty: money.Int(2), Fee: &fee}
		q := execsim.Quote{Time: time.Unix(1, 0), Symbol: "BTC/USD", Source: "synthetic",
			Bid: money.MustParse("99.9"), Ask: money.MustParse("100.1"), BidSize: money.Int(5), AskSize: money.Int(5)}
		r, err := execsim.Simulate(execsim.Decision{Strategy: "demo", Symbol: q.Symbol, Side: side,
			Qty: money.Int(3), Participation: money.Int(1), Taker: money.Int(10), Quotes: []execsim.Quote{q}, Paper: &paper})
		if err != nil {
			t.Fatal(err)
		}
		row := func(px, fee money.Decimal) []byte {
			return fmt.Appendf(nil, `{"idempotency_key":"a","strategy_id":"demo","symbol":"BTC/USD","side":%q,"decision_price":100,"fill_price":%q,"fee_bps":%q}`, side, px.String(), fee.String())
		}
		a, err := CompareShadowVsPaperFills(row(r.Fill.Price, r.Fee), row(paper.Price, money.MustParse("12.5")), money.Decimal{})
		if err != nil || a.Matched != 1 || a.FailClosed || a.Fills[0].SlippageBPS.String() != r.Drift.Fixed(12) ||
			a.MedianAbsDriftBPS.String() != r.Drift.Abs().Fixed(12) || a.RecommendAction != "DEMOTE_SLIPPAGE_DRIFT" || a.Reason != "SLIPPAGE_DRIFT" {
			t.Fatalf("%s: %+v %v, expected %s", side, a, err, r.Drift)
		}
	}
}

func TestDriftMedianAndRecalibration(t *testing.T) {
	pSell := strings.NewReplacer("00Z", "00.000Z", "100,", "99.9,", "bps\":5", "bps\":4").Replace(sell)
	pBuy := strings.Replace(buy, "100,", "99.8,", 1)
	shadow := buy + "\n" + sell + "\n" + strings.Replace(buy, `"b"`, `"unfilled"`, 1)
	a, err := CompareShadowVsPaperFills([]byte(shadow), []byte(pSell+"\n"+pBuy+"\n"), money.Decimal{})
	if err != nil || a.Matched != 2 || a.UnmatchedShadow != 1 || a.MedianAbsDriftBPS.String() != "14.500000000000" ||
		a.SpreadFloorAdjustmentBPS["BTC/USD"].String() != "0.000000000000" {
		t.Fatalf("%+v %v", a, err)
	}
	first, second := a.Fills[0], a.Fills[1]
	if first.FillBPS.String() != "10.000000000000" || first.FeeBPS.String() != "-1.000000000000" ||
		first.AbsFeeBPS.String() != "1.000000000000" || first.SlippageBPS.String() != "9.000000000000" ||
		second.FillBPS.String() != "-20.000000000000" || second.AbsFillBPS.String() != "20.000000000000" ||
		second.AbsSlippageBPS.String() != "20.000000000000" {
		t.Fatal(a.Fills)
	}
}

func TestDriftThresholdBeforeRounding(t *testing.T) {
	for _, tc := range []struct {
		price     string
		threshold int64
		breach    bool
	}{
		{"100.1", 0, false}, {"100.10000000000000001", 0, true}, {"99.9", 10, false},
		{"99.89999999999999999", 10, true}, {"100.11", 11, false}, {"100.11", 9, true},
	} {
		p := strings.Replace(buy, "100,", tc.price+",", 1)
		a, err := CompareShadowVsPaperFills([]byte(buy), []byte(p), money.Int(tc.threshold))
		if err != nil || (a.RecommendAction != "") != tc.breach || (a.SpreadFloorAdjustmentBPS != nil) != tc.breach {
			t.Errorf("%+v: %+v %v", tc, a, err)
		}
	}
}

func TestDriftRecurringWireAndOddMedian(t *testing.T) {
	var shadow, paper []string
	for i, price := range []string{"3.5", "3.01", "3"} {
		id := fmt.Sprintf(`"b%d"`, i)
		s := strings.NewReplacer(`"b"`, id, "100,", "3,").Replace(buy)
		shadow = append(shadow, s)
		paper = append(paper, strings.Replace(s, "3,", price+",", 1))
	}
	a, err := CompareShadowVsPaperFills([]byte(strings.Join(shadow, "\n")), []byte(strings.Join(paper, "\n")), money.Decimal{})
	if err != nil || a.MedianAbsDriftBPS.String() != "33.333333333333" || a.SpreadFloorAdjustmentBPS["BTC/USD"] != a.MedianAbsDriftBPS {
		t.Fatal(a, err)
	}
	raw, err := json.Marshal(a)
	var roundTrip DriftAudit
	if err != nil || strings.Contains(string(raw), "100/3") || json.Unmarshal(raw, &roundTrip) != nil || roundTrip.MedianAbsDriftBPS != a.MedianAbsDriftBPS {
		t.Fatal(string(raw), err)
	}
}

func TestDriftIdentity(t *testing.T) {
	keyed := strings.Replace(sell, "{", `{"idempotency_key":"k",`, 1)
	other := strings.Replace(sell, "{", `{"strategy_id":"other",`, 1)
	for _, pair := range [][2]string{{keyed, sell}, {sell, keyed}, {other + "\n" + sell, sell + "\n" + other}} {
		a, err := CompareShadowVsPaperFills([]byte(pair[0]), []byte(pair[1]), money.Decimal{})
		if err != nil || a.FailClosed || a.UnmatchedShadow != 0 {
			t.Fatal(a, err)
		}
	}
}

func TestDriftFailClosed(t *testing.T) {
	keyed := strings.Replace(sell, "{", `{"idempotency_key":"k",`, 1)
	for name, pair := range map[string][2]string{
		"duplicate key":       {buy, buy + "\n" + buy},
		"duplicate tuple":     {sell, sell + "\n" + sell},
		"same intent twice":   {keyed, keyed + "\n" + sell},
		"duplicate shadow":    {buy + "\n" + buy, buy},
		"ambiguous tuple":     {keyed + "\n" + sell, sell},
		"missing after valid": {buy, buy + "\n" + sell},
		"wrong key":           {keyed, strings.Replace(keyed, `"k"`, `"z"`, 1)},
		"wrong side":          {buy, strings.Replace(buy, "buy", "sell", 1)},
		"wrong symbol":        {buy, strings.Replace(buy, "BTC", "ETH", 1)},
		"wrong strategy":      {buy, strings.Replace(buy, "{", `{"strategy_id":"x",`, 1)},
		"wrong bar":           {keyed, strings.Replace(keyed, "12:", "13:", 1)},
		"wrong benchmark":     {buy, strings.Replace(buy, "{", `{"decision_price":12,`, 1)},
		"no decision":         {buy, strings.Replace(buy, `"idempotency_key":"b",`, "", 1)},
		"bad time":            {sell, strings.Replace(sell, "00Z", "00.0000000001Z", 1)},
		"empty shadow":        {"", buy}, "empty paper": {buy, ""},
		"nonpositive":        {buy, strings.Replace(buy, "100,", "0,", 1)},
		"missing fee":        {buy, strings.Replace(buy, `,"fee_bps":0`, "", 1)},
		"negative fee":       {buy, strings.Replace(buy, ":0}", ":-1}", 1)},
		"null fee":           {buy, strings.Replace(buy, ":0}", ":null}", 1)},
		"wrong tier":         {buy, strings.Replace(buy, "{", `{"tier":"2x",`, 1)},
		"duplicate JSON key": {buy, strings.Replace(buy, "{", `{"fee_bps":12,`, 1)},
		"trailing":           {buy, buy + "{}"},
		"overflow":           {strings.Replace(buy, "100,", "1e-300,", 1), buy},
	} {
		t.Run(name, func(t *testing.T) {
			a, err := CompareShadowVsPaperFills([]byte(pair[0]), []byte(pair[1]), money.Decimal{})
			if err == nil || !a.FailClosed || a.Reason == "" || a.RecommendAction != "" || len(a.Fills) != 0 || a.Matched != 0 {
				t.Fatalf("unexpected audit %+v %v", a, err)
			}
		})
	}
	if a, err := CompareShadowVsPaperFills([]byte(buy), []byte(buy), money.Int(-1)); err == nil || !a.FailClosed {
		t.Fatal(a, err)
	}
}
