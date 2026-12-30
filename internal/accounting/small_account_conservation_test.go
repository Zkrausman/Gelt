package accounting_test

import (
	"reflect"
	"testing"
	"time"

	"gelt/internal/accounting"
	"gelt/internal/money"
)

func syntheticBook() []accounting.SmallAccountSnapshot {
	d := money.MustParse
	at := time.Date(2024, 3, 1, 12, 0, 0, 0, time.UTC)
	fund := accounting.Fill{ID: "fund", Asset: "GLD", Side: "buy", At: at,
		Quantity: d("2"), Price: d("112"), Fee: d("1")}
	btc := accounting.Fill{ID: "btc", Asset: "BTC/USD", Side: "buy", At: at,
		Quantity: d("0.002"), Price: d("112000"), Fee: d("1")}
	exit := accounting.Fill{ID: "exit", Asset: "BTC/USD", Side: "sell", At: at.Add(time.Hour),
		Quantity: d("0.0019"), Price: d("110000"), Fee: d("0.5"), Method: accounting.FIFO}
	floor := d("0.000207247")
	return []accounting.SmallAccountSnapshot{
		{At: at, Tier3Locked: true, Cash: d("50"), Fees: d("2"), OwnerBTC: floor, TotalBTC: d("0.002207247"),
			ETFValue: d("224"), CryptoStrategyValue: d("224"), TotalEquity: d("498"),
			Fills:     []accounting.AccountFill{{Fill: fund}, {Fill: btc, Requested: d("0.002099999999"), LotStep: d("0.0001")}},
			Positions: []accounting.StrategyPosition{{Asset: "GLD", Quantity: d("2"), Mark: d("112")}, {Asset: "BTC/USD", Quantity: d("0.002"), Mark: d("112000")}}},
		{At: exit.At, Tier3Locked: true, Cash: d("258.5"), Fees: d("2.5"), OwnerBTC: floor, TotalBTC: d("0.000307247"),
			ETFValue: d("156.5"), CryptoStrategyValue: d("10"), TotalEquity: d("425"),
			Fills:     []accounting.AccountFill{{Fill: exit}},
			Positions: []accounting.StrategyPosition{{Asset: "GLD", Quantity: d("2"), Mark: d("78.25")}, {Asset: "BTC/USD", Quantity: d("0.0001"), Mark: d("100000")}}},
		{At: at.Add(2 * time.Hour), Tier3Locked: true, Cash: d("258.5"), Fees: d("2.5"), OwnerBTC: floor, TotalBTC: d("0.000307247"),
			ETFValue: d("156.5"), CryptoStrategyValue: d("9.9999999999"), TotalEquity: d("424.9999999999"),
			Positions: []accounting.StrategyPosition{{Asset: "BTC/USD", Quantity: d("0.0001"), Mark: d("99999.999999")}, {Asset: "GLD", Quantity: d("2"), Mark: d("78.25")}}},
	}
}

func TestSmallAccountConservation(t *testing.T) {
	book := syntheticBook()
	want := accounting.ConservationReport{Verified: 3, BreakerAt: []int{1, 2},
		Dust: []accounting.StrandedDust{{Snapshot: 2, Asset: "BTC/USD", ValueUSD: money.MustParse("9.9999999999")}}}
	for range 2 {
		if got := accounting.AuditSmallAccount(book); !reflect.DeepEqual(got, want) || !reflect.DeepEqual(book, syntheticBook()) {
			t.Fatalf("got %+v, violation %+v", got, got.Violation)
		}
	}
	// Close the remaining strategy lot at exactly $10. Custody still has
	// the floor, but there is no crypto value or stranded exit left.
	last := &book[2]
	sale := book[1].Fills[0]
	sale.ID, sale.At, sale.Quantity, sale.Price = "flat", last.At, money.MustParse("0.0001"), money.Int(100000)
	last.Fills = []accounting.AccountFill{sale}
	last.Cash, last.Fees, last.TotalEquity = money.Int(268), money.Int(3), money.MustParse("424.5")
	last.TotalBTC, last.CryptoStrategyValue, last.Positions = last.OwnerBTC, money.Int(0), last.Positions[1:]
	want.Dust = nil
	if got := accounting.AuditSmallAccount(book); !reflect.DeepEqual(got, want) {
		t.Fatal(got, got.Violation)
	}
}

func TestSmallAccountViolations(t *testing.T) {
	d := money.MustParse
	type snapshot = accounting.SmallAccountSnapshot
	for _, tc := range []struct {
		name   string
		index  int
		code   accounting.ViolationCode
		change func(*snapshot)
	}{
		{"unlock later", 1, accounting.UnlockedTier, func(s *snapshot) { s.Tier3Locked = false }},
		{"owner changed", 0, accounting.OwnerLeak, func(s *snapshot) { s.OwnerBTC = d("0.000207246") }},
		{"custody missing", 1, accounting.OwnerLeak, func(s *snapshot) { s.TotalBTC = d("0.000307246") }},
		{"floor as strategy", 1, accounting.PositionDrift, func(s *snapshot) { s.Positions[1].Quantity = s.TotalBTC }},
		{"sell floor", 1, accounting.NegativeUnits, func(s *snapshot) { s.Fills[0].Quantity = d("0.002000001") }},
		{"negative position", 0, accounting.NegativeUnits, func(s *snapshot) { s.Positions[1].Quantity = d("-0.1") }},
		{"cash negative", 1, accounting.NegativeCash, func(s *snapshot) { s.Cash = d("-0.0001") }},
		{"cash under reserve", 0, accounting.ReserveBreach, func(s *snapshot) { s.Cash = d("49.999999999999") }},
		{"fee twice", 1, accounting.FeeDrift, func(s *snapshot) { s.Fees = d("3"); s.Cash = d("258"); s.TotalEquity = d("424.5") }},
		{"net charged twice", 1, accounting.CashDrift, func(s *snapshot) { s.Cash = d("258"); s.TotalEquity = d("424.5") }},
		{"one step", 0, accounting.LotDrift, func(s *snapshot) { s.Fills[1].Requested = d("0.0021") }},
		{"rounded up", 0, accounting.LotDrift, func(s *snapshot) { s.Fills[1].Requested = d("0.00199999") }},
		{"off grid", 0, accounting.LotDrift, func(s *snapshot) { s.Fills[1].LotStep = d("0.0003") }},
		{"no step", 0, accounting.LotDrift, func(s *snapshot) { s.Fills[1].LotStep = d("0") }},
		{"cash drift", 0, accounting.CashDrift, func(s *snapshot) { s.Cash = d("50.000000000001"); s.TotalEquity = d("498.000000000001") }},
		{"equity drift", 1, accounting.EquityDrift, func(s *snapshot) { s.TotalEquity = d("425.000000000001") }},
		{"shift between sleeves", 1, accounting.ValueDrift, func(s *snapshot) { s.ETFValue = d("156.51"); s.CryptoStrategyValue = d("9.99") }},
		{"duplicate execution", 1, accounting.DuplicateFill, func(s *snapshot) { s.Fills[0].ID = "fund" }},
		{"invalid lots", 1, accounting.InvalidFill, func(s *snapshot) { s.Fills[0].Method = accounting.SpecificID }},
		{"out of order", 0, accounting.InvalidFill, func(s *snapshot) { s.Fills[1].At = s.At.Add(-time.Second) }},
		{"late", 1, accounting.InvalidFill, func(s *snapshot) { s.Fills[0].At = s.At.Add(time.Second) }},
		{"stale", 1, accounting.InvalidFill, func(s *snapshot) { s.Fills[0].At = s.At.Add(-time.Hour) }},
		{"duplicate time", 2, accounting.InvalidSnapshot, func(s *snapshot) { s.At = s.At.Add(-time.Hour) }},
		{"missing holding", 1, accounting.PositionDrift, func(s *snapshot) { s.Positions = s.Positions[:1] }},
		{"duplicate holding", 1, accounting.InvalidSnapshot, func(s *snapshot) { s.Positions = append(s.Positions, s.Positions[0]) }},
		{"alias", 0, accounting.InvalidFill, func(s *snapshot) { s.Fills[1].Asset = "BTC" }},
		{"invalid mark", 1, accounting.InvalidSnapshot, func(s *snapshot) { s.Positions[0].Mark = d("0") }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			book := syntheticBook()
			tc.change(&book[tc.index])
			r := accounting.AuditSmallAccount(book)
			if r.Verified != tc.index || r.Violation == nil || r.Violation.Code != tc.code || r.Violation.Snapshot != tc.index || len(r.Dust) != 0 || (tc.index <= 1 && len(r.BreakerAt) != 0) {
				t.Fatalf("%+v violation %+v", r, r.Violation)
			}
		})
	}
}

func TestSmallAccountTransientBreach(t *testing.T) {
	if r := accounting.AuditSmallAccount(nil); r.Violation == nil || r.Violation.Code != accounting.InvalidSnapshot {
		t.Fatal(r)
	}
	for _, tc := range []struct {
		price string
		code  accounting.ViolationCode
	}{
		{"0.000001", accounting.ReserveBreach}, {"51", accounting.NegativeCash},
	} {
		book := syntheticBook()
		s := &book[1]
		buy := book[0].Fills[0]
		buy.ID, buy.At, buy.Quantity, buy.Price, buy.Fee = "temporary", s.At, money.Int(1), money.MustParse(tc.price), money.Int(0)
		sell := buy
		sell.ID, sell.Side, sell.Method = "undo", "sell", accounting.HIFO
		s.Fills = append([]accounting.AccountFill{buy, sell}, s.Fills...)
		r := accounting.AuditSmallAccount(book)
		want := accounting.ConservationViolation{Snapshot: 1, Code: tc.code, Asset: "GLD", FillID: "temporary"}
		if r.Violation == nil || *r.Violation != want {
			t.Fatal(r.Violation)
		}
	}
}

func TestSmallAccountDustPerSymbol(t *testing.T) {
	d := money.MustParse
	at := time.Date(2024, 4, 1, 0, 0, 0, 0, time.UTC)
	idle := accounting.SmallAccountSnapshot{At: at, Tier3Locked: true, Cash: d("500"), TotalEquity: d("500"),
		OwnerBTC: d("0.000207247"), TotalBTC: d("0.000207247")}
	s := idle
	s.At = at.Add(time.Hour)
	s.TotalBTC, s.Cash = d("0.000307247"), d("470")
	s.TotalEquity, s.CryptoStrategyValue = d("485"), d("15")
	for _, p := range []accounting.StrategyPosition{
		{Asset: "ETH/USD", Quantity: d("0.005"), Mark: d("1600")},
		{Asset: "BTC/USD", Quantity: d("0.0001"), Mark: d("70000")},
	} {
		s.Positions = append(s.Positions, p)
		s.Fills = append(s.Fills, accounting.AccountFill{Fill: accounting.Fill{
			ID: p.Asset, Asset: p.Asset, Side: "buy", At: s.At, Quantity: p.Quantity, Price: p.Mark.Mul(d("2")),
		}})
	}
	want := accounting.ConservationReport{Verified: 2, Dust: []accounting.StrandedDust{
		{Snapshot: 1, Asset: "BTC/USD", ValueUSD: d("7")},
		{Snapshot: 1, Asset: "ETH/USD", ValueUSD: d("8")},
	}}
	if got := accounting.AuditSmallAccount([]accounting.SmallAccountSnapshot{idle, s}); !reflect.DeepEqual(got, want) {
		t.Fatal(got, got.Violation)
	}
}
