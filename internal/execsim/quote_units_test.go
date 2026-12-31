package execsim

import (
	"testing"

	"gelt/internal/money"
)

func TestEquityQuoteSizeParity(t *testing.T) {
	for _, tc := range []struct {
		date, unit, era, ask, size, shares, depth string
	}{
		{"2025-10-31", "round_lots", "pre_2025_11_03_cta_utp", "100", "1", "100", "10000"},
		{"2025-11-03", "shares", "post_2025_11_03_shares", "100", "100", "100", "10000"},
		{"2025-11-04", "shares", "post_2025_11_03_shares", "100", "1", "1", "100"},
		{"2025-11-04", "shares", "post_2025_11_03_shares", "0.0000000000000000001", "9007199254740993", "9007199254740993", "0.0009007199254740993"},
	} {
		got, err := NormalizeEquityQuote(EquityQuote{
			SessionDate: tc.date, Feed: "sip", SizeUnit: tc.unit, SchemaEra: tc.era,
			Ask: money.MustParse(tc.ask), Size: money.MustParse(tc.size),
		})
		if err != nil || got.Shares.String() != tc.shares || got.DisplayedDepthUSD.String() != tc.depth {
			t.Fatalf("%+v: got %+v, %v", tc, got, err)
		}
	}
}

func TestEquityQuoteUnavailable(t *testing.T) {
	for name, change := range map[string]func(*EquityQuote){
		"missing feed":    func(q *EquityQuote) { q.Feed = "" },
		"other feed":      func(q *EquityQuote) { q.Feed = "iex" },
		"missing era":     func(q *EquityQuote) { q.SchemaEra = "" },
		"missing unit":    func(q *EquityQuote) { q.SizeUnit = "" },
		"wrong unit":      func(q *EquityQuote) { q.SizeUnit = "shares" },
		"wrong era":       func(q *EquityQuote) { q.SchemaEra = "post_2025_11_03_shares" },
		"missing date":    func(q *EquityQuote) { q.SessionDate = "" },
		"bad date":        func(q *EquityQuote) { q.SessionDate = "2025-02-29" },
		"stale pair":      func(q *EquityQuote) { q.SessionDate = "2025-11-03" },
		"zero ask":        func(q *EquityQuote) { q.Ask = money.Int(0) },
		"negative size":   func(q *EquityQuote) { q.Size = money.Int(-1) },
		"recurring price": func(q *EquityQuote) { q.Ask = money.Int(1).Quo(money.Int(3)) },
		"lot overflow":    func(q *EquityQuote) { q.Size = money.MustParse("1e308") },
		"depth overflow":  func(q *EquityQuote) { q.Ask = money.MustParse("1e308") },
	} {
		t.Run(name, func(t *testing.T) {
			q := EquityQuote{SessionDate: "2025-10-31", Feed: "sip", SizeUnit: "round_lots", SchemaEra: "pre_2025_11_03_cta_utp", Ask: money.Int(100), Size: money.Int(1)}
			change(&q)
			if got, err := NormalizeEquityQuote(q); err != ErrUnavailableUnitConversion || got != (EquityDepth{}) {
				t.Fatal(got, err)
			}
		})
	}
}
