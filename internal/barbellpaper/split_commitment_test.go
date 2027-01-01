package barbellpaper

import (
	"strings"
	"testing"
)

const splitOrderJSON = `{"schema":"gelt.synthetic.split_commitment.v1","tier3_locked":true,
"order":{"side":"buy","symbol":"GLD","order_date":"2024-02-28",
"quantity":"1.5","limit_price":"100.00","filled_quantity":"0"}`

const forwardSplitJSON = `,"split":{"numerator":2,"denominator":1,"effective_date":"2024-02-29","evidence_id":"notice-1"}`

func TestSplitCommitmentConservation(t *testing.T) {
	for _, tc := range []struct {
		name, side, ratio, before, after        string
		qty, limit, filled, original, remaining string
	}{
		{"forward", "buy", "2:1", "0", "", "3", "50.00", "0", "150.00", "150.00"},
		{"later fill", "buy", "2:1", "0", "1", "3", "50.00", "1", "150.00", "100.00"},
		{"earlier fill", "buy", "2:1", "0.5", "", "3", "50.00", "1", "100.00", "100.00"},
		{"both fills", "sell", "2:1", "0.5", "0.25", "3", "50.00", "1.25", "100.00", "87.50"},
		{"reverse", "sell", "1:4", "0.25", "0.125", "0.375", "400.00", "0.1875", "125.00", "75.00"},
		{"recurring shares", "buy", "1:3", "0.5", "", "0.5", "300.00", "1/6", "100.00", "100.00"},
		{"recurring limit", "buy", "3:2", "0", "1", "2.25", "200/3", "1", "150.00", "250/3"},
		{"subcent", "buy", "2:1", "0.000001", "0.000001", "3", "50.00", "0.000003", "149.9999", "149.99985"},
		{"final fill", "buy", "1:2", "0.5", "0.5", "0.75", "200.00", "0.75", "100.00", "0.00"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			num, den, _ := strings.Cut(tc.ratio, ":")
			raw := strings.NewReplacer(`"buy"`, `"`+tc.side+`"`, `"0"`, `"`+tc.before+`"`,
				`"numerator":2`, `"numerator":`+num, `"denominator":1`, `"denominator":`+den).Replace(splitOrderJSON + forwardSplitJSON)
			if tc.after != "" {
				raw += `,"post_split_fill":"` + tc.after + `"`
			}
			got, err := AdjustSplitCommitment([]byte(raw + "}"))
			if err != nil || got.Status != "ADJUSTED" || got.Evidence != "notice-1" ||
				got.Order.Side != tc.side || got.Order.Symbol != "GLD" || got.Order.Quantity != tc.qty ||
				got.Order.Limit != tc.limit || got.Order.Filled != tc.filled ||
				got.Original != tc.original || got.Remaining != tc.remaining {
				t.Fatalf("report %+v, error %v", got, err)
			}
		})
	}
}

func TestSplitCommitmentHoldPreservesOriginal(t *testing.T) {
	order := strings.Replace(splitOrderJSON, `"0"`, `"0.5"`, 1)
	want, err := AdjustSplitCommitment([]byte(order + "}"))
	if err != nil || want.Status != "UNCHANGED" || want.Remaining != "100.00" || want.Original != want.Remaining {
		t.Fatal(want, err)
	}
	want.Status = "HOLD"
	for _, tc := range [][2]string{
		{`,"evidence_id":"notice-1"`, ""}, {"notice-1", ""}, {"notice-1", " "},
		{"notice-1", "&"}, {"notice-1", "<"}, {"notice-1", ">"},
		{"notice-1", "\u2028"}, {"notice-1", "\u2029"},
		{`"evidence_id":`, `"evidence_id":"","evidence_id":`},
		{`"numerator":2`, `"numerator":0`}, {`"numerator":2`, `"numerator":-2`},
		{`"denominator":1`, `"denominator":0`}, {`"denominator":1`, `"denominator":-1`},
		{"2024-02-29", "2024-02-27"}, {"2024-02-29", "2024-02-30"},
		{forwardSplitJSON, `,"split":null`},
	} {
		raw := order + strings.Replace(forwardSplitJSON, tc[0], tc[1], 1) + `,"post_split_fill":"1"}`
		if got, err := AdjustSplitCommitment([]byte(raw)); err != nil || got != want {
			t.Fatal(tc, got, err)
		}
	}
}

func TestSplitCommitmentRejectsInvalidOrders(t *testing.T) {
	const raw = splitOrderJSON + forwardSplitJSON + `,"post_split_fill":"1"}`
	for _, tc := range [][2]string{
		{"true", "false"}, {`"tier3_locked":true`, `"tier3_locked":false,"tier3_locked":true`},
		{"notice-1", `\&`}, {"buy", "hold"}, {"GLD", ""}, {"2024-02-28", "2024-02-31"}, {"100.00", "0"},
		{"1.5", "-1"}, {"100.00", "1e2"}, {`"0"`, `"-1"`}, {`"0"`, `"1.5"`},
		{`"0"`, `"1.01"`}, {`"1"`, `"-1"`}, {`"1"`, `"3.000000000000000001"`},
		{forwardSplitJSON, ""}, {`"side":`, `"side":"sell","side":`},
	} {
		if got, err := AdjustSplitCommitment([]byte(strings.Replace(raw, tc[0], tc[1], 1))); err == nil || got != (SplitCommitment{}) {
			t.Fatal(tc, got, err)
		}
	}
}
