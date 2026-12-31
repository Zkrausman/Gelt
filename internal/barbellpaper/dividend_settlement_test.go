package barbellpaper

import (
	"encoding/json"
	"strings"
	"testing"
)

func bilDistribution() dividendFixture {
	return dividendFixture{
		Schema: "gelt.synthetic.dividend_settlement.v1", Locked: true,
		OwnerBTC: "0.000207247", Reserve: "50.00", Free: "149.90",
		Symbol: "BIL", Shares: "2.25", Basis: "unadjusted", Before: "100.00",
		Ex: "99.60", PerShare: "0.40", ExDate: "2024-01-30", AsOf: "2024-03-01",
		Daily: []dailySweep{}, Credits: []postedCredit{},
	}
}

func confirmedDIV() postedCredit {
	return postedCredit{"d-1", "DIV", true, "2024-02-02", "BIL", "2024-01-30", "0.90"}
}

func januarySweep() postedCredit {
	return postedCredit{"s-1", "SWEEP", true, "2024-02-01", "USD", "2024-01", "0.85"}
}

func auditDistribution(t *testing.T, f dividendFixture) DividendSettlementAudit {
	t.Helper()
	raw, err := json.Marshal(f)
	if err != nil {
		t.Fatal(err)
	}
	r, err := AuditDividendSettlement(raw)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func TestDividendExDateAndPosting(t *testing.T) {
	f := bilDistribution()
	r := auditDistribution(t, f)
	if r.BeforeNAV != "424.90" || r.ExNAV != r.BeforeNAV || r.NAV != r.BeforeNAV ||
		r.ExValue != "224.10" || r.Entitlement != "0.90" || r.Receivable != "0.90" ||
		r.Free != "149.90" || r.DividendPosted != "0.00" || r.UniqueCredits != 0 ||
		r.Entry != "150.00" || r.Fee != "0.75" || r.Required != "150.75" ||
		r.Shortfall != "0.85" || r.Verdict != "DEFER" || !r.Latched ||
		!r.Locked || r.Reserve != "50.00" || r.OwnerFloor != "0.000207247" {
		t.Fatalf("ex date %+v", r)
	}

	f.Credits = []postedCredit{confirmedDIV(), confirmedDIV()}
	paid := auditDistribution(t, f)
	if paid.NAV != r.NAV || paid.Receivable != "0.00" || paid.DividendPosted != "0.90" ||
		paid.Free != "150.80" || paid.Shortfall != "0.00" || paid.UniqueCredits != 1 ||
		paid.Verdict != "DEFER" || !paid.Latched {
		t.Fatalf("posting %+v", paid)
	}
}

func TestDividendCashAloneGatesFunding(t *testing.T) {
	// Keep NAV above the stop even without either receivable.
	f := bilDistribution()
	f.Shares = "2.50"
	f.Free = "150.74"
	f.Daily = []dailySweep{{"2024-01-30", "0.01"}}
	r := auditDistribution(t, f)
	if r.Latched || r.Receivable != "1.00" || r.SweepAccrued != "0.01" ||
		r.Shortfall != "0.01" || r.Verdict != "DEFER" || r.NAV != "450.75" {
		t.Fatal(r)
	}
	one, rest := confirmedDIV(), confirmedDIV()
	one.USD, rest.USD, rest.ID = "0.01", "0.99", "d-2"
	f.Credits = []postedCredit{one}
	exact := auditDistribution(t, f)
	if exact.Free != "150.75" || exact.Receivable != "0.99" || exact.NAV != r.NAV ||
		exact.Shortfall != "0.00" || exact.Verdict != "FUNDED_DRY_RUN" {
		t.Fatal(exact)
	}
	f.Credits = []postedCredit{one, rest, one}
	all := auditDistribution(t, f)
	if all.Free != "151.74" || all.UniqueCredits != 2 || all.Receivable != "0.00" ||
		all.DividendPosted != "1.00" || all.NAV != r.NAV {
		t.Fatal(all)
	}
	f.Latched = true
	if got := auditDistribution(t, f); !got.Latched || got.Verdict != "DEFER" {
		t.Fatal(got)
	}
}

func TestDividendSweepMonthConservation(t *testing.T) {
	f := bilDistribution()
	f.Free = "150.00" // exactly $425 before accrual
	f.Daily = []dailySweep{
		{"2024-01-30", "0.425000001"}, {"2024-01-31", "0.424999999"},
		{"2024-02-29", "0.02"},
	}
	accrued := auditDistribution(t, f)
	if accrued.ExNAV != "425.00" || accrued.NAV != "425.87" || !accrued.Latched ||
		accrued.Free != "150.00" || accrued.Shortfall != "0.75" || accrued.SweepAccrued != "0.87" ||
		accrued.SweepPosted != "0.00" || accrued.SweepEarned != "0.87" {
		t.Fatal(accrued)
	}
	jan := januarySweep()
	f.Credits = []postedCredit{jan, jan}
	first := auditDistribution(t, f)
	if first.SweepAccrued != "0.02" || first.SweepPosted != "0.85" ||
		first.Free != "150.85" || first.Receivable != "0.90" || first.UniqueCredits != 1 ||
		first.NAV != accrued.NAV || !first.Latched || first.Verdict != "DEFER" {
		t.Fatal(first)
	}
	feb := postedCredit{"s-2", "SWEEP", true, "2024-02-29", "USD", "2024-02", "0.02"}
	f.Credits = append(f.Credits, confirmedDIV(), feb, jan, confirmedDIV())
	last := auditDistribution(t, f)
	if last.Free != "151.77" || last.NAV != accrued.NAV || last.SweepAccrued != "0.00" ||
		last.SweepPosted != "0.87" || last.Receivable != "0.00" || last.UniqueCredits != 3 {
		t.Fatal(last)
	}
}

func TestDividendNoRoundingIntoFunding(t *testing.T) {
	f := bilDistribution()
	f.Shares = "2.500000001"
	f.PerShare, f.Ex = "0.000000001", "99.999999999"
	f.Daily = []dailySweep{{"2024-01-31", "0.849999999"}}
	r := auditDistribution(t, f)
	if r.Receivable != "0.000000002500000001" || r.NAV != "450.750000099" ||
		r.SweepAccrued != "0.849999999" || r.Free != "149.90" || r.Shortfall != "0.85" || r.Latched {
		t.Fatal(r)
	}
}

func TestDividendRejectInvalidEvidence(t *testing.T) {
	for name, change := range map[string]func(*dividendFixture){
		"unlocked":          func(f *dividendFixture) { f.Locked = false },
		"floor":             func(f *dividendFixture) { f.OwnerBTC = "0.000207246" },
		"reserve":           func(f *dividendFixture) { f.Reserve = "49.99" },
		"adjusted":          func(f *dividendFixture) { f.Basis = "adjusted" },
		"reinvested mark":   func(f *dividendFixture) { f.Ex = "100.00" },
		"symbol":            func(f *dividendFixture) { f.Symbol = "BTC/USD" },
		"zero shares":       func(f *dividendFixture) { f.Shares = "0" },
		"negative":          func(f *dividendFixture) { f.Free = "-0.01" },
		"exponent":          func(f *dividendFixture) { f.PerShare = "4e-1" },
		"future ex":         func(f *dividendFixture) { f.AsOf = "2024-01-29" },
		"bad ex":            func(f *dividendFixture) { f.ExDate = "2024-01-32" },
		"missing ledger":    func(f *dividendFixture) { f.Credits = nil },
		"missing daily":     func(f *dividendFixture) { f.Daily = nil },
		"duplicate day":     func(f *dividendFixture) { f.Daily = append(f.Daily, f.Daily[0]) },
		"future day":        func(f *dividendFixture) { f.Daily[0].Date = "2024-03-02" },
		"invalid day":       func(f *dividendFixture) { f.Daily[0].Date = "2024-02-30" },
		"negative accrual":  func(f *dividendFixture) { f.Daily[0].USD = "-0.85" },
		"rounded statement": func(f *dividendFixture) { f.Daily[0].USD = "0.849999999" },
		"wrong period":      func(f *dividendFixture) { f.Credits[0].Period = "2024-02" },
		"premature":         func(f *dividendFixture) { f.Credits[0].Date = "2024-01-30" },
		"unposted":          func(f *dividendFixture) { f.Credits[0].Confirmed = false },
		"wrong currency":    func(f *dividendFixture) { f.Credits[0].Symbol = "EUR" },
		"second statement": func(f *dividendFixture) {
			f.Credits[0].ID = "s-2"
			f.Credits = append(f.Credits, januarySweep())
		},
		"cross kind reuse":   func(f *dividendFixture) { f.Credits[1].ID = "s-1" },
		"empty id":           func(f *dividendFixture) { f.Credits[1].ID = "" },
		"whitespace":         func(f *dividendFixture) { f.Credits[1].ID = "d-1 " },
		"pending DIV":        func(f *dividendFixture) { f.Credits[1].Confirmed = false },
		"wrong ETF":          func(f *dividendFixture) { f.Credits[1].Symbol = "GLD" },
		"wrong distribution": func(f *dividendFixture) { f.Credits[1].Period = "2024-01-29" },
		"pre ex":             func(f *dividendFixture) { f.Credits[1].Date = "2024-01-29" },
		"future payment":     func(f *dividendFixture) { f.Credits[1].Date = "2024-03-02" },
		"unknown type":       func(f *dividendFixture) { f.Credits[1].Kind = "CASH" },
		"overpayment":        func(f *dividendFixture) { f.Credits[1].USD = "0.91" },
		"duplicate payout": func(f *dividendFixture) {
			f.Credits[1].ID = "d-2"
			f.Credits = append(f.Credits, confirmedDIV())
		},
		"changed id payload": func(f *dividendFixture) {
			a, b := confirmedDIV(), confirmedDIV()
			a.USD, b.USD = "0.10", "0.20"
			f.Credits = []postedCredit{a, b}
		},
	} {
		t.Run(name, func(t *testing.T) {
			f := bilDistribution()
			f.Daily = []dailySweep{{"2024-01-30", "0.85"}}
			f.Credits = []postedCredit{januarySweep(), confirmedDIV()}
			change(&f)
			raw, err := json.Marshal(f)
			if err != nil {
				t.Fatal(err)
			}
			if got, err := AuditDividendSettlement(raw); err == nil || got != (DividendSettlementAudit{}) {
				t.Fatal(got, err)
			}
		})
	}
}

func TestDividendRejectAmbiguousJSON(t *testing.T) {
	b, err := json.Marshal(bilDistribution())
	if err != nil {
		t.Fatal(err)
	}
	s := string(b)
	for _, raw := range []string{
		s + "{}", s + strings.Repeat(" ", 4<<20),
		strings.Replace(s, `"tier3_locked":`, `"tier3_locked":false,"tier3_locked":`, 1),
		strings.Replace(s, `"breaker_latched":false,`, "", 1),
		strings.Replace(s, `"shares":"2.25"`, `"shares":2.25`, 1),
		strings.Replace(s, `"credits":[]`, `"credits":[],"free_cash":"900.00"`, 1),
	} {
		if _, err := AuditDividendSettlement([]byte(raw)); err == nil {
			t.Fatal("ambiguous fixture accepted")
		}
	}
}
