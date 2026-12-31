package accounting_test

import (
	"reflect"
	"testing"
	"time"

	"gelt/internal/accounting"
	"gelt/internal/money"
)

func m6Opening() accounting.M6Snapshot {
	floor := money.MustParse("0.000207247")
	return accounting.M6Snapshot{
		At: time.Date(2024, 4, 1, 12, 0, 0, 0, time.UTC), Tier3Locked: true,
		OwnerBTC: floor, TotalBTC: floor, SettledCash: money.Int(500),
		SpendableCash: money.Int(500), TotalEquity: money.Int(500),
	}
}

func requireM6Violation(t *testing.T, book []accounting.M6Snapshot, index int, code accounting.ViolationCode) {
	t.Helper()
	r := accounting.AuditM6Conservation(book)
	if r.Verified != index || r.Violation == nil || r.Violation.Snapshot != index || r.Violation.Code != code {
		t.Fatalf("want %s at %d, got %+v violation %+v", code, index, r, r.Violation)
	}
}

func TestM6AllSleevesRoundTrip(t *testing.T) {
	d := money.MustParse
	buy, sell := m6Opening(), m6Opening()
	sell.At = buy.At.Add(time.Hour)
	for _, asset := range []string{
		"XLB", "XLC", "XLE", "XLF", "XLI", "XLK", "XLP", "XLRE", "XLU", "XLV", "XLY",
		"GLD", "IEF", "TLT", "QQQ", "SMH", "SPY", "BIL", "SGOV", "BTC/USD", "ETH/USD",
	} {
		// Each lot costs $10 before fees and sells for $10.10.
		q, price := d("0.1"), d("100")
		switch asset {
		case "BTC/USD":
			q, price = d("0.0001"), d("100000")
		case "ETH/USD":
			q, price = d("0.005"), d("2000")
		}
		f := accounting.AccountFill{Fill: accounting.Fill{ID: "buy-" + asset, Asset: asset, At: buy.At,
			Side: "buy", Quantity: q, Price: price, Fee: d("0.01")}, Requested: q.Add(d("0.000000001")), LotStep: q}
		buy.Fills = append(buy.Fills, f)
		buy.Positions = append(buy.Positions, accounting.StrategyPosition{Asset: asset, Quantity: q, Mark: price})
		f.ID, f.At, f.Side, f.Method = "sell-"+asset, sell.At, "sell", accounting.FIFO
		f.Price, f.Fee, f.Requested = price.Mul(d("1.01")), d("0.02"), q
		sell.Fills = append(sell.Fills, f)
	}
	buy.TotalBTC, buy.ETFValue, buy.CryptoStrategyValue = d("0.000307247"), d("190"), d("20")
	buy.SettledCash, buy.SpendableCash, buy.Fees, buy.TotalEquity = d("289.79"), d("289.79"), d("0.21"), d("499.79")
	sell.SettledCash, sell.SpendableCash, sell.Fees, sell.TotalEquity = d("501.47"), d("501.47"), d("0.63"), d("501.47")
	book := []accounting.M6Snapshot{buy, sell}
	if got := accounting.AuditM6Conservation(book); !reflect.DeepEqual(got, accounting.ConservationReport{Verified: 2}) {
		t.Fatal(got, got.Violation)
	}
	for i, s := range book {
		for j, f := range s.Fills {
			s.Fills[j].Requested = f.Quantity.Add(f.LotStep)
			requireM6Violation(t, book, i, accounting.LotDrift)
			if f.Asset == "BTC/USD" && f.Side == "sell" {
				// Even a correctly truncated request cannot reach into owner custody.
				s.Fills[j].Requested = d("0.000100001")
				requireM6Violation(t, book, i, accounting.NegativeUnits)
			}
			s.Fills[j] = f
		}
	}
}

func TestM6Receivables(t *testing.T) {
	d := money.MustParse
	for _, kind := range []string{"dividend", "sweep"} {
		t.Run(kind, func(t *testing.T) {
			s := m6Opening()
			pending := d("50.000000000001")
			if kind == "dividend" {
				s.PendingDividendUSD = pending
			} else {
				s.PendingSweepUSD = pending
			}
			s.Fills = []accounting.AccountFill{{Fill: accounting.Fill{ID: "reserve", Asset: "BIL", At: s.At,
				Side: "buy", Quantity: d("1"), Price: d("449.99"), Fee: d("0.01")}}}
			s.Positions = []accounting.StrategyPosition{{Asset: "BIL", Quantity: d("1"), Mark: d("450")}}
			s.SettledCash, s.SpendableCash, s.Fees, s.ETFValue = d("50"), d("50"), d("0.01"), d("450")
			s.TotalEquity = d("550.000000000001")
			next := s
			next.At, next.Fills = s.At.Add(time.Hour), nil
			book := []accounting.M6Snapshot{s, next}
			if r := accounting.AuditM6Conservation(book); r.Verified != 2 || r.Violation != nil {
				t.Fatal(r, r.Violation)
			}
			book[1].TotalEquity = d("500")
			requireM6Violation(t, book, 1, accounting.EquityDrift)
			book[1] = next
			book[1].SpendableCash = d("100.000000000001")
			requireM6Violation(t, book, 1, accounting.SpendableCashDrift)
			book[1].SettledCash = book[1].SpendableCash
			book[1].PendingDividendUSD, book[1].PendingSweepUSD = d("0"), d("0")
			requireM6Violation(t, book, 1, accounting.CashDrift)
			book[1] = next
			book[1].SettledCash, book[1].SpendableCash = d("49.999999999999"), d("49.999999999999")
			book[1].TotalEquity = d("550")
			requireM6Violation(t, book, 1, accounting.ReserveBreach)

			for _, tc := range []struct {
				cost string
				code accounting.ViolationCode
			}{
				{"0.000000000001", accounting.ReserveBreach},
				{"50.000000000001", accounting.NegativeCash},
			} {
				// An immediate sale restores closing cash and hides the breach.
				buy := accounting.AccountFill{Fill: accounting.Fill{ID: "probe", Asset: "SGOV", At: next.At,
					Side: "buy", Quantity: d("1"), Price: d(tc.cost)}}
				sell := buy
				sell.ID, sell.Side, sell.Method = "undo", "sell", accounting.FIFO
				book[1] = next
				book[1].Fills = []accounting.AccountFill{buy, sell}
				requireM6Violation(t, book, 1, tc.code)
			}
		})
	}
}

func TestM6Refusals(t *testing.T) {
	d := money.MustParse
	type snapshot = accounting.M6Snapshot
	for _, tc := range []struct {
		name   string
		code   accounting.ViolationCode
		change func(*snapshot)
	}{
		{"negative dividend", accounting.NegativeDividend, func(s *snapshot) {
			s.PendingDividendUSD, s.PendingSweepUSD = d("-0.01"), d("0.01")
		}},
		{"negative sweep", accounting.NegativeSweep, func(s *snapshot) {
			s.PendingDividendUSD, s.PendingSweepUSD = d("0.01"), d("-0.01")
		}},
		{"invalid receivable", accounting.InvalidSnapshot, func(s *snapshot) {
			s.PendingDividendUSD = d("1e308").Mul(d("2"))
		}},
		{"unlocked", accounting.UnlockedTier, func(s *snapshot) { s.Tier3Locked = false }},
		{"owner short", accounting.OwnerLeak, func(s *snapshot) { s.OwnerBTC, s.TotalBTC = d("0.000207246"), d("0.000207246") }},
		{"custody short", accounting.OwnerLeak, func(s *snapshot) { s.TotalBTC = d("0.000207246") }},
		{"owner in position", accounting.PositionDrift, func(s *snapshot) {
			s.Positions = []accounting.StrategyPosition{{Asset: "BTC/USD", Quantity: s.OwnerBTC, Mark: d("100000")}}
		}},
		{"sell owner", accounting.NegativeUnits, func(s *snapshot) {
			s.Fills = []accounting.AccountFill{{Fill: accounting.Fill{ID: "owner", At: s.At, Asset: "BTC/USD",
				Side: "sell", Method: accounting.FIFO, Quantity: s.OwnerBTC, Price: d("100000")}}}
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := m6Opening()
			tc.change(&s)
			requireM6Violation(t, []snapshot{s}, 0, tc.code)
		})
	}
	for _, asset := range []string{"BTC", "ETH", "XYZ", "btc/usd", "BIL ", "SHY"} {
		s := m6Opening()
		s.Positions = []accounting.StrategyPosition{{Asset: asset, Mark: d("1")}}
		requireM6Violation(t, []snapshot{s}, 0, accounting.UnknownM6Asset)
		s.Positions = nil
		s.Fills = []accounting.AccountFill{{Fill: accounting.Fill{ID: "unknown", At: s.At, Asset: asset,
			Side: "buy", Quantity: d("1"), Price: d("1")}}}
		requireM6Violation(t, []snapshot{s}, 0, accounting.UnknownM6Asset)
	}
}

func TestM6LegacyParity(t *testing.T) {
	d := money.MustParse
	s := m6Opening()
	legacy := accounting.SmallAccountSnapshot{At: s.At, Tier3Locked: true, OwnerBTC: s.OwnerBTC,
		TotalBTC: d("0.000307247"), Cash: d("420"), ETFValue: d("60"), CryptoStrategyValue: d("20"), TotalEquity: d("500")}
	for _, asset := range []string{"GLD", "QQQ", "SMH", "TLT", "XLE", "SPY", "BTC/USD", "ETH/USD"} {
		legacy.Fills = append(legacy.Fills, accounting.AccountFill{Fill: accounting.Fill{
			ID: asset, Asset: asset, At: s.At, Side: "buy", Quantity: d("0.0001"), Price: d("100000")}})
		legacy.Positions = append(legacy.Positions, accounting.StrategyPosition{Asset: asset, Quantity: d("0.0001"), Mark: d("100000")})
	}
	s.Fills, s.Positions, s.TotalBTC = legacy.Fills, legacy.Positions, legacy.TotalBTC
	s.SettledCash, s.SpendableCash, s.ETFValue, s.CryptoStrategyValue = legacy.Cash, legacy.Cash, legacy.ETFValue, legacy.CryptoStrategyValue
	want := accounting.ConservationReport{Verified: 1}
	if got := accounting.AuditM6Conservation([]accounting.M6Snapshot{s}); !reflect.DeepEqual(got, want) {
		t.Fatal(got, got.Violation)
	}
	if got := accounting.AuditSmallAccount([]accounting.SmallAccountSnapshot{legacy}); !reflect.DeepEqual(got, want) {
		t.Fatal(got, got.Violation)
	}
	legacy.Fills[0].Asset, legacy.Positions[0].Asset = "SGOV", "SGOV"
	if got := accounting.AuditSmallAccount([]accounting.SmallAccountSnapshot{legacy}); got.Violation == nil || got.Violation.Code != accounting.InvalidFill {
		t.Fatal(got, got.Violation)
	}
}
