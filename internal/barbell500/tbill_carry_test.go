package barbell500

import (
	"encoding/json"
	"testing"

	"gelt/internal/money"
)

func billFixture() overlayMarket {
	dates := make([]int64, 45)
	e := panel{rows: map[string][]bar{}}
	for s, v := range map[string]int64{"GLD": 25, "BIL": 100, "SGOV": 50} {
		for i := range dates {
			dates[i] = bearStart + int64(i)*day
			e.rows[s] = append(e.rows[s], bar{money.Int(v), money.Int(v)})
		}
	}
	return overlayMarket{dates: dates, e: e, policy: pathPolicy{defense: &defensePlan{symbols: make([]string, len(dates))}}}
}

func TestTBillExactRoundTrip(t *testing.T) {
	for stress := int64(1); stress <= 3; stress++ {
		for k, r := range billRules {
			m := billFixture()
			a := newBillAccount(m, stress, r)
			rate := money.Int(5 * stress).Quo(money.Int(10000))
			gross := money.Int(225).Quo(one.Add(rate))
			var want money.Decimal
			for n := range m.dates {
				if err := a.advance(m, n, len(m.dates)-1); err != nil {
					t.Fatal(err)
				}
				held := ""
				if k != 0 && n+1 >= r.confirm && n < len(m.dates)-1 {
					held = r.symbol
					want = gross.Mul(rate).Mul(money.Int(2))
				}
				if k != 0 && n == len(m.dates)-1 {
					want = want.Mul(money.Int(2))
				}
				for _, b := range a.books {
					if b.held != held || held != "" && b.units.Mul(b.rows[held][n].open) != gross {
						t.Fatal("wrong bill or confirmation", k, n, b.held)
					}
				}
				if a.fees != want || a.audit.Final.Add(want) != money.Int(500) || a.audit.Halted {
					t.Fatal("incorrect two-sleeve drag", n, k, stress, a.fees, want)
				}
			}
			if a.trips != []int{0, 2, 2, 2}[k] {
				t.Fatal("round trips", a.trips)
			}
		}
	}
}

func TestTBillHoldAndEmergency(t *testing.T) {
	for _, r := range billRules[1:] {
		for _, crash := range []bool{false, true} {
			m := billFixture()
			a := newBillAccount(m, 1, r)
			entry := r.confirm - 1
			exit := entry + r.hold
			if crash {
				exit = entry + 1
				m.e.rows[r.symbol][exit].open = money.Int(30)
			}
			for n := 0; n <= exit; n++ {
				if n > entry {
					m.policy.defense.symbols[n] = "GLD"
				}
				if err := a.advance(m, n, len(m.dates)-1); err != nil {
					t.Fatal(err)
				}
				if n >= entry && n < exit && a.books[0].held != r.symbol {
					t.Fatal("early switch", r, n)
				}
			}
			if crash {
				if !a.audit.Halted || a.trips != 2 || a.books[0].held != "" || a.books[1].held != "" {
					t.Fatal("hold blocked emergency", r)
				}
			} else if a.audit.Halted || a.trips != 1 || a.books[0].held != "GLD" || a.books[1].held != r.symbol {
				t.Fatal("missed first eligible exit", r)
			}
		}
	}
}

func TestTBillFrozenControlGapAndRebound(t *testing.T) {
	m := billFixture()
	for i, open := range []int64{25, 15, 20, 25} {
		m.e.rows["GLD"][i].open = money.Int(open)
		m.policy.defense.symbols[i] = "GLD"
	}
	fee := money.MustParse("0.0005")
	units := money.Int(225).Quo(one.Add(fee)).Quo(money.Int(25))
	gap := money.Int(275).Add(units.Mul(money.Int(15)))
	liquidated := func(open int64) money.Decimal {
		return money.Int(275).Add(units.Mul(money.Int(open)).Mul(one.Sub(fee)))
	}
	for _, rule := range billRules {
		t.Run(rule.id, func(t *testing.T) {
			a := newBillAccount(m, 1, rule)
			step := func(n int) {
				t.Helper()
				if err := a.advance(m, n, len(m.dates)-1); err != nil {
					t.Fatal(err)
				}
			}
			step(0)
			if a.books[0].units != units || a.audit.Halted {
				t.Fatal("expected a funded GLD position")
			}
			step(1)
			if !a.audit.Halted || !a.audit.hard || !a.audit.peak {
				t.Fatal("gap failed to latch both thresholds")
			}
			want := liquidated(15)
			if rule.id == "idle_cash_0pct" {
				if a.books[0].held != "GLD" || a.books[0].units != units || a.audit.Final != gap ||
					a.audit.MaxDD != one.Sub(gap.Quo(money.Int(500))) {
					t.Fatal("control must record the gap before liquidation", a.audit.Final)
				}
				want = liquidated(20)
			} else if a.books[0].held != "" || a.audit.Final != want {
				t.Fatal("carry arm must liquidate at the gap", a.audit.Final)
			}
			for _, n := range []int{2, 3} {
				step(n)
				if !a.audit.Halted || a.books[0].held != "" || a.books[0].sides != 2 || a.audit.Final != want {
					t.Fatal("incorrect exit or reentry after recovery", n, a.audit.Final, want)
				}
			}
		})
	}
}

func TestTBillLimits(t *testing.T) {
	m := billFixture()
	a := newBillAccount(m, 1, billRules[1])
	for j := 0; j < 5; j++ {
		if a.target(0, j, 13, "") != "" {
			t.Fatal("insufficient sessions to finish hold")
		}
	}
	if a.target(0, 5, 44, "GLD") != "GLD" || a.target(0, 6, 44, "") != "" {
		t.Fatal("streak not reset")
	}
	a.books[0].cash = money.MustParse("150.01")
	if err := a.trade([2]int{4, 4}, [2]string{"BIL", ""}, false); err != nil || !a.audit.Halted ||
		a.books[0].held != "" || !a.fees.IsZero() {
		t.Fatal("projected breach spent cash", err)
	}
	for _, limit := range []string{"100.049999999999999999", "100.05"} {
		a = newBillAccount(m, 1, billRules[1])
		a.ctrl.limits[0] = money.MustParse(limit)
		if err := a.trade([2]int{4, 4}, [2]string{"BIL", ""}, false); err != nil || (a.books[0].held == "BIL") != (limit == "100.05") {
			t.Fatal("fee-inclusive gross entry floor", limit, err)
		}
	}
}

func TestTBillSeries(t *testing.T) {
	origin := map[string]any{"feed": "iex", "timeframe": "1d", "adjustment": "all", "dividends": true, "splits": true, "total_return": true}
	for _, bad := range []string{"", "cutoff", "missing", "zero", "bounds", "gap", "provenance", "hash"} {
		row := map[string]any{"ts": end - day, "o": "1", "h": "2", "l": "1", "c": "1.25"}
		m := billHeader{crisisHeader: crisisHeader{Sessions: []int64{end - day}, Pins: map[string]string{}},
			Provenance: billOrigin{"all", true, "iex", "", true, "1d", true}}
		switch bad {
		case "cutoff":
			row["ts"] = end
		case "missing":
			delete(row, "h")
		case "zero":
			row["l"] = "0"
		case "bounds":
			row["c"] = "2.01"
		case "gap":
			row["ts"] = end - 2*day
		case "provenance":
			m.Provenance.Feed = "sip"
		}
		raw, err := json.Marshal(map[string]any{"symbol": "BIL", "provenance": origin, "bars": []any{row}})
		if err != nil {
			t.Fatal(err)
		}
		if bad != "hash" {
			m.Pins["BIL"] = digest(raw)
		}
		if _, err := billSeries(raw, "BIL", m); (err == nil) != (bad == "") {
			t.Fatal(bad, err)
		}
	}
}
