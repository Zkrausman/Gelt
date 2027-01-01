package guard

import (
	"reflect"
	"testing"

	"gelt/internal/money"
)

func t1Example() T1Fixture {
	return T1Fixture{
		Synthetic: true, Tier3Locked: true, OpeningUSD: "500",
		NYSEHolidays: []string{"2025-02-17"}, AsOf: "2025-02-18T04:59:59.999999999Z",
		Trades: []T1Trade{
			{"buy-a", "2025-02-14T14:30:00Z", "ETF", "AAA", "BUY", "2", "400", ""},
			{"sell-a", "2025-02-14T15:00:00Z", "ETF", "AAA", "SELL", "2", "401.01", "buy-a"},
			{"buy-b", "2025-02-14T15:00:00.000000001Z", "ETF", "BBB", "BUY", "1", "250.005", ""},
		},
	}
}

func t1Check(t *testing.T, f T1Fixture) T1Report {
	t.Helper()
	r, err := AuditT1(f)
	if err != nil || !r.Synthetic || !r.Tier3Locked || r.AsOf != f.AsOf {
		t.Fatalf("invalid report %+v, %v", r, err)
	}
	// Independently reconcile the whole ETF ledger, including consumed sales.
	total := money.MustParse(f.OpeningUSD)
	for _, trade := range f.Trades {
		if trade.Asset == "ETF" {
			v := money.MustParse(trade.NetUSD)
			if trade.Side == "BUY" {
				total = total.Sub(v)
			} else {
				total = total.Add(v)
			}
		}
	}
	if money.MustParse(r.Settled).Add(money.MustParse(r.Unsettled)).Cmp(total) != 0 {
		t.Fatalf("cash conservation failed, expected %s, got %+v", total, r)
	}
	return r
}

func TestT1PartialFundingAndMaturity(t *testing.T) {
	f := t1Example()
	r := t1Check(t, f)
	if r.Settled != "0" || r.Unsettled != "251.005" || len(r.Findings) != 0 ||
		len(r.Sales) != 1 || r.Sales[0] != (T1Sale{"sell-a", "buy-a", "2025-02-18", "401.01", "251.005"}) ||
		len(r.Lots) != 2 || r.Lots[0].RemainingQty != "0" || r.Lots[1].Settled != "100" ||
		!reflect.DeepEqual(r.Lots[1].Funding, []T1Funding{{"sell-a", "2025-02-18", "150.005"}}) {
		t.Fatal(r)
	}
	// New York midnight matures only the remainder, even without a trade.
	f.AsOf = "2025-02-18T05:00:00Z"
	r = t1Check(t, f)
	if r.Settled != "251.005" || r.Unsettled != "0" || r.Sales[0].Unsettled != "0" {
		t.Fatal(r)
	}
	f.Trades = append(f.Trades, T1Trade{"sell-b", f.AsOf, "ETF", "BBB", "SELL", "1", "260", "buy-b"})
	r = t1Check(t, f)
	if len(r.Findings) != 0 || r.Settled != "251.005" || r.Unsettled != "260" || r.Sales[1].SettlementDate != "2025-02-19" {
		t.Fatal(r)
	}
	f.Trades = f.Trades[:3]
	f.Trades[2].At = f.AsOf
	r = t1Check(t, f)
	if len(r.Lots[1].Funding) != 0 || r.Lots[1].Settled != "250.005" || r.Settled != "251.005" {
		t.Fatal(r)
	}
}

func TestT1SettlementOnlyHoliday(t *testing.T) {
	f := T1Fixture{
		Synthetic: true, Tier3Locked: true, OpeningUSD: "160",
		NYSEHolidays: []string{}, SettlementOnlyHolidays: []string{"2024-10-14"},
		AsOf: "2024-10-15T03:59:59Z", // Still Monday in New York.
		Trades: []T1Trade{
			{"a", "2024-10-11T14:00:00Z", "ETF", "AAA", "BUY", "1", "100", ""},
			{"friday", "2024-10-11T15:00:00Z", "ETF", "AAA", "SELL", "1", "100", "a"},
			{"b", "2024-10-14T14:00:00Z", "ETF", "BBB", "BUY", "1", "100", ""},
			{"monday", "2024-10-14T15:00:00Z", "ETF", "BBB", "SELL", "1", "100", "b"},
		},
	}
	r := t1Check(t, f)
	if r.Settled != "0" || r.Unsettled != "160" || !reflect.DeepEqual(r.Sales, []T1Sale{
		{"friday", "a", "2024-10-15", "100", "60"},
		{"monday", "b", "2024-10-15", "100", "100"},
	}) || len(r.Lots) != 2 || r.Lots[1].Settled != "60" ||
		!reflect.DeepEqual(r.Lots[1].Funding, []T1Funding{{"friday", "2024-10-15", "40"}}) ||
		!reflect.DeepEqual(r.Findings, []T1Finding{{"GFV", "monday", "b", []string{"friday"}}}) {
		t.Fatal(r)
	}

	mature := f
	mature.AsOf = "2024-10-15T04:00:00Z"
	if got := t1Check(t, mature); got.Settled != "160" || got.Unsettled != "0" ||
		!reflect.DeepEqual(got.Findings, r.Findings) {
		t.Fatal(got)
	}

	fullySettled := f
	fullySettled.OpeningUSD = "200"
	if got := t1Check(t, fullySettled); got.Lots[1].Settled != "100" || len(got.Lots[1].Funding) != 0 ||
		len(got.Findings) != 0 || got.Unsettled != "200" {
		t.Fatal(got)
	}

	f.SettlementOnlyHolidays = nil
	legacy := t1Check(t, f)
	f.SettlementOnlyHolidays = []string{}
	if legacy.Sales[0].SettlementDate != "2024-10-14" || legacy.Lots[1].Settled != "100" ||
		len(legacy.Findings) != 0 || !reflect.DeepEqual(legacy, t1Check(t, f)) {
		t.Fatal(legacy)
	}
}

func TestT1ConsecutiveClosures(t *testing.T) {
	f := t1Example() // Monday is an NYSE holiday.
	f.SettlementOnlyHolidays = []string{"2025-02-18"}
	r := t1Check(t, f)
	if r.Sales[0].SettlementDate != "2025-02-19" || r.Lots[1].Funding[0].SettlementDate != "2025-02-19" {
		t.Fatal(r)
	}
}

func TestT1GFVMultipleBucketsAndPartialSales(t *testing.T) {
	f := t1Example()
	f.Trades[1].Qty, f.Trades[1].NetUSD = "1", "125.005"
	f.Trades = append(f.Trades[:2],
		T1Trade{"sale2", "2025-02-14T15:01:00Z", "ETF", "AAA", "SELL", "1", "175", "buy-a"},
		T1Trade{"b", "2025-02-14T15:02:00Z", "ETF", "BBB", "BUY", "1", "250.005", ""},
		T1Trade{"c", "2025-02-14T15:03:00Z", "ETF", "BBB", "BUY", "1", "150", ""},
		T1Trade{"early", "2025-02-14T15:04:00Z", "ETF", "BBB", "SELL", "0.25", "65", "b"},
		T1Trade{"early2", "2025-02-14T15:05:00Z", "ETF", "BBB", "SELL", "1", "151", "c"},
		T1Trade{"later", "2025-02-18T15:00:00Z", "ETF", "BBB", "SELL", "0.75", "199", "b"})
	f.AsOf = f.Trades[len(f.Trades)-1].At
	r := t1Check(t, f)
	if r.Settled != "216" || r.Unsettled != "199" || len(r.Lots) != 3 || r.Lots[1].RemainingQty != "0" ||
		!reflect.DeepEqual(r.Lots[1].Funding, []T1Funding{{"sell-a", "2025-02-18", "125.005"}, {"sale2", "2025-02-18", "25"}}) ||
		!reflect.DeepEqual(r.Lots[2].Funding, []T1Funding{{"sale2", "2025-02-18", "150"}}) ||
		!reflect.DeepEqual(r.Findings, []T1Finding{
			{"GFV", "early", "b", []string{"sell-a", "sale2"}},
			{"GFV", "early2", "c", []string{"sale2"}},
		}) {
		t.Fatal(r)
	}
}

func TestT1CryptoExcludedAndCalendar(t *testing.T) {
	f := t1Example()
	f.NYSEHolidays = []string{}
	f.Trades = append(f.Trades, T1Trade{"crypto", "2025-02-15T14:30:00Z", "CRYPTO_SPOT", "BTC/USD", "SELL", "0.01", "900", ""})
	r := t1Check(t, f)
	if r.Sales[0].SettlementDate != "2025-02-17" || r.Settled != "251.005" || len(r.Sales) != 1 ||
		!reflect.DeepEqual(r.CryptoIDs, []string{"crypto"}) || len(r.Findings) != 0 {
		t.Fatal(r)
	}
	f.Trades = append(f.Trades, T1Trade{"extra", "2025-02-17T15:00:00Z", "ETF", "BBB", "BUY", "1", "251.005000000000000001", ""})
	if _, err := AuditT1(f); err == nil {
		t.Fatal("crypto or rounding funded an ETF purchase")
	}
}

func TestT1RejectsInvalidLedger(t *testing.T) {
	for name, change := range map[string]func(*T1Fixture){
		"unlocked":          func(f *T1Fixture) { f.Tier3Locked = false },
		"real":              func(f *T1Fixture) { f.Synthetic = false },
		"missing calendar":  func(f *T1Fixture) { f.NYSEHolidays = nil },
		"bad date":          func(f *T1Fixture) { f.NYSEHolidays[0] = "2025-02-29" },
		"duplicate holiday": func(f *T1Fixture) { f.NYSEHolidays = append(f.NYSEHolidays, "2025-02-17") },
		"holiday":           func(f *T1Fixture) { f.Trades[2].At = "2025-02-17T15:00:00Z" },
		"weekend":           func(f *T1Fixture) { f.Trades[2].At = "2025-02-15T15:00:00Z" },
		"empty":             func(f *T1Fixture) { f.Trades = nil },
		"duplicate":         func(f *T1Fixture) { f.Trades[2].ID = "sell-a" },
		"tied":              func(f *T1Fixture) { f.Trades[2].At = f.Trades[1].At },
		"backwards":         func(f *T1Fixture) { f.Trades[2].At = "2025-02-14T14:59:59Z" },
		"future":            func(f *T1Fixture) { f.AsOf = f.Trades[1].At },
		"truncated":         func(f *T1Fixture) { f.Trades[2].At = "2025-02-14T15:00:00.0000000001Z" },
		"oversold":          func(f *T1Fixture) { f.Trades[1].Qty = "2.00000000000000001" },
		"wrong symbol":      func(f *T1Fixture) { f.Trades[1].Symbol = "BBB" },
		"unknown lot":       func(f *T1Fixture) { f.Trades[1].BuyID = "buy-b" },
		"zero":              func(f *T1Fixture) { f.Trades[1].NetUSD = "0" },
		"negative":          func(f *T1Fixture) { f.Trades[0].Qty = "-1" },
		"unfunded":          func(f *T1Fixture) { f.OpeningUSD = "399.99999999999999999" },
		"sale reused": func(f *T1Fixture) {
			f.Trades = append(f.Trades, T1Trade{"bad", "2025-02-14T15:01:00Z", "ETF", "BBB", "BUY", "1", "251.005000000000000001", ""})
		},
		"lot reused": func(f *T1Fixture) {
			f.Trades = append(f.Trades, T1Trade{"bad", "2025-02-14T15:01:00Z", "ETF", "AAA", "SELL", "1", "25", "buy-a"})
		},
		"bad settlement date": func(f *T1Fixture) { f.SettlementOnlyHolidays = []string{"2025-02-29"} },
		"overlap":             func(f *T1Fixture) { f.SettlementOnlyHolidays = []string{"2025-02-17"} },
		"duplicate settlement date": func(f *T1Fixture) {
			f.SettlementOnlyHolidays = []string{"2025-02-18", "2025-02-18"}
		},
	} {
		f := t1Example()
		change(&f)
		if r, err := AuditT1(f); err == nil || !reflect.DeepEqual(r, T1Report{}) {
			t.Fatalf("%s returned %+v %v", name, r, err)
		}
	}
}
