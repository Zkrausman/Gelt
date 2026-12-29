package options

import (
	"bytes"
	"encoding/json"
	"slices"
	"testing"
	"time"

	"gelt/internal/money"
)

func calibrationSeries(t *testing.T, roots ...string) (ContractTerms, []Snapshot, map[string]money.Decimal) {
	t.Helper()
	series, spots := ledgerSeries(t, roots...)
	var symbols []string
	series[0] = changeLedgerDay(t, series[0], func(r *chainRecord) {
		for i := range r.Quotes {
			symbols = append(symbols, r.Quotes[i].Symbol)
			if i%2 == 0 {
				r.Quotes[i].Bid = "1.48"
			} else {
				r.Quotes[i].Ask = "1.005"
			}
		}
	})
	return creditTerms(t, symbols...), series, spots
}

func TestLiquidityNaturalLifecycle(t *testing.T) {
	terms, tape, spots := calibrationSeries(t, "SPY")
	d := money.MustParse
	replay := func(tape []Snapshot, closeDTE int) LiquidityReport {
		t.Helper()
		r, err := terms.ReplayLiquidityCalibration(tape, spots, money.Int(2500), d("0.655"), closeDTE)
		if err != nil {
			t.Fatal(err)
		}
		return r
	}
	report := replay(tape, 2)
	want := StressLocks{"NOT_QUALIFIED", "ROUTE_SHADOW_ONLY", true, "2500.00", "0.00"}
	if report.StressLocks != want || report.Feed != "indicative" || report.Sessions != 9 || len(report.InputSHA256) != 64 {
		t.Fatal(report)
	}
	for i, c := range report.Grid {
		if c.StressLocks != want || c.Cap != money.Int(int64(i/3+1)*5) ||
			c.MinDTE != [...]int{14, 22, 31}[i%3] || c.MaxDTE != [...]int{21, 30, 45}[i%3] {
			t.Fatal(i, c)
		}
		if i%3 != 0 {
			if c.Candidates != 0 || c.Trades != 0 || c.FilterSurvival != nil || c.ExitSurvival != nil ||
				!c.Drag.IsZero() || c.Equity == nil || *c.Equity != report.Cash {
				t.Fatal("fabricated outcome", c)
			}
			continue
		}
		if c.Candidates != 1 || c.Passed != 1 || c.Trades != 1 || c.Closed != 1 || c.Open != 0 || c.Unresolved != 0 ||
			c.Due != 1 || *c.ExitSurvival != d("1") || *c.FilterSurvival != d("1") || c.Fees != d("2.62") ||
			c.Realized != d("22.38") || !c.Unrealized.IsZero() || c.Drag != d("13.75") ||
			c.Cash != d("2522.38") || *c.Equity != c.Cash || !c.OpenRisk.IsZero() || !c.ExitReserve.IsZero() {
			t.Fatal(c)
		}
		roll := c.Rolls[0]
		if *roll.EntryAsk != d("1.5") || *roll.EntryBid != d("1") || *roll.ExitBid != d("1.8") || *roll.ExitAsk != d("1.05") ||
			*roll.CloseDTE != 2 || !roll.ClosedAt.Equal(tape[7].At) || roll.State != "CLOSED" {
			t.Fatal(roll)
		}
		obs := c.Observations
		if len(obs) != 8 || obs[0].DTE != 14 || *obs[0].Unrealized != d("-2.5") || obs[1].DTE != 11 ||
			*obs[1].Unrealized != d("-15") || obs[7].DTE != 2 || obs[7].Realized != c.Realized {
			t.Fatal(obs)
		}
	}
	a, err := json.Marshal(report)
	b, err2 := json.Marshal(replay(tape, 2))
	if err != nil || err2 != nil || !bytes.Equal(a, b) {
		t.Fatal("unstable grid", err, err2)
	}
	open := replay(tape[:2], 2).Grid[0]
	if open.Closed != 0 || open.Open != 1 || open.ExitSurvival != nil || open.Realized != d("-1.31") ||
		*open.Unrealized != d("-15") || open.OpenRisk != d("52.62") || open.ExitReserve != d("1.31") || open.Drag != d("1.25") {
		t.Fatal(open)
	}
	// Feb 17 was a holiday. The last safe session is Feb 14.
	early := replay(tape[:6], 4).Grid[0]
	if early.Closed != 1 || *early.Rolls[0].CloseDTE != 7 || early.Realized != d("-17.62") {
		t.Fatal(early)
	}
}

func TestLiquidityBandAndCapEdges(t *testing.T) {
	_, tape, spots := calibrationSeries(t, "SPY")
	for _, tc := range []struct {
		dte, band int
		bid       string
		firstCap  int
	}{
		{13, -1, "1.48", 0}, {14, 0, "1.48", 0}, {21, 0, "1.4799999999999999", 1},
		{22, 1, "1.455", 1}, {30, 1, "1.4549999999999999", 2},
		{31, 2, "1.43", 2}, {45, 2, "1.4299999999999999", 3},
	} {
		expiry := tape[0].At.AddDate(0, 0, tc.dte).Format("060102")
		long, short := "SPY"+expiry+"P00100000", "SPY"+expiry+"P00095000"
		series := slices.Clone(tape[:2])
		for i := range series {
			series[i] = changeLedgerDay(t, series[i], func(r *chainRecord) {
				stamp := r.Quotes[0].Timestamp
				r.Quotes = []chainQuote{{short, "1", "1.005", stamp}, {long, tc.bid, "1.50", stamp}}
			})
		}
		r, err := creditTerms(t, long, short).ReplayLiquidityCalibration(series, spots, money.Int(250), money.Int(0), 2)
		if err != nil {
			t.Fatal(tc, err)
		}
		for i, c := range r.Grid {
			passes := i%3 == tc.band && i/3 >= tc.firstCap
			if (c.Candidates == 1) != (i%3 == tc.band) || (c.Trades == 1) != passes || c.Passed != c.Trades ||
				passes && (c.Rolls[0].Long != long || c.Rolls[0].Short != short) {
				t.Fatal(tc, i, c)
			}
		}
	}
}

func TestLiquidityMissingExitAndBudget(t *testing.T) {
	terms, series, spots := calibrationSeries(t, "IBIT", "QQQ", "SPY")
	d := money.MustParse
	for _, index := range []int{1, 7} {
		tape := slices.Clone(series)
		tape[index] = changeLedgerDay(t, tape[index], func(r *chainRecord) {
			r.Quotes = slices.Delete(r.Quotes, 1, 2)
		})
		r, err := terms.ReplayLiquidityCalibration(tape, spots, d("105.24"), d("0.655"), 2)
		if err != nil {
			t.Fatal(err)
		}
		c := r.Grid[0]
		if c.Trades != 2 || c.SkippedBudget != 1 || c.Due != 2 || c.Closed != 1 || *c.ExitSurvival != d("0.5") ||
			c.Open != 1 || c.Unresolved != 1 || c.Unrealized != nil || c.Equity != nil || c.OpenRisk != d("52.62") ||
			c.Realized != d("21.07") || c.Cash != d("76.31") || c.ExitReserve != d("1.31") {
			t.Fatal(c)
		}
		hold := c.Rolls[0]
		if hold.Root != "IBIT" || hold.State != "UNRESOLVED_HOLD" || hold.Reason != "short_missing" ||
			!hold.HeldAt.Equal(tape[index].At) || hold.ExitBid != nil || hold.ClosedAt != nil || c.Rolls[1].Root != "QQQ" {
			t.Fatal(c.Rolls)
		}
	}
}

func TestLiquidityRefusesInvalidTapes(t *testing.T) {
	terms, series, spots := calibrationSeries(t, "SPY")
	reject := func(terms ContractTerms, tape []Snapshot, closeDTE int) {
		t.Helper()
		if _, err := terms.ReplayLiquidityCalibration(tape, spots, money.Int(500), money.Int(0), closeDTE); err == nil {
			t.Fatal("accepted invalid input")
		}
	}
	reject(ContractTerms{}, series, 2)
	reject(creditTerms(t, callShort), series, 2)
	reject(seriesTermsAdjusted(t), series, 2)
	reject(terms, series, 1)
	reject(terms, series, 45)
	reject(terms, series[:1], 2)
	reject(terms, []Snapshot{series[0], series[2]}, 2)
	reject(terms, []Snapshot{series[1], series[0]}, 2)
	bad := slices.Clone(series)
	bad[len(bad)-1].Name = "invalid.json"
	reject(terms, bad, 2)
	bad = slices.Clone(series)
	bad[len(bad)-1] = changeLedgerDay(t, bad[len(bad)-1], func(r *chainRecord) {
		r.Quotes[1].Symbol = "SPY250221C00106000"
	})
	reject(terms, bad, 2)
	earlier := ledgerFixture(t, 7, "QQQ")
	later := series[0]
	later.At = later.At.Add(time.Minute)
	later = changeLedgerDay(t, later, func(r *chainRecord) {
		for i := range r.Quotes {
			r.Quotes[i].Timestamp = later.At.Format(time.RFC3339Nano)
		}
	})
	reject(terms, []Snapshot{earlier, later, series[1]}, 2)
}

func seriesTermsAdjusted(t *testing.T) ContractTerms {
	t.Helper()
	return testTerms(t, map[string]json.RawMessage{
		callShort:            json.RawMessage(standardRow),
		"SPY250221C00105000": json.RawMessage(`{"multiplier":"100","deliverable_shares":"100","adjusted":true}`),
	})
}

func TestLiquidityIndependentSelection(t *testing.T) {
	_, series, spots := calibrationSeries(t, "SPY")
	symbols := []string{callShort, "SPY250221C00105000", "SPY250221C00110000", "SPY250221C00115000"}
	// The first pair costs $50 at exactly 5%, the next $25 at 10%.
	// The third pair is too wide. All three candidates stay in the denominator.
	for i := range series[:2] {
		series[i] = changeLedgerDay(t, series[i], func(r *chainRecord) {
			stamp := r.Quotes[0].Timestamp
			r.Quotes = append(r.Quotes, chainQuote{symbols[2], "0.755", "0.775", stamp},
				chainQuote{symbols[3], "0.5", "0.65", stamp})
		})
	}
	// Keep the same natural prices in the second observation.
	series[1] = changeLedgerDay(t, series[1], func(r *chainRecord) {
		r.Quotes[0].Bid, r.Quotes[1].Ask = "1.48", "1.005"
	})
	r, err := creditTerms(t, symbols...).ReplayLiquidityCalibration(series[:2], spots, money.Int(500), money.Int(0), 2)
	if err != nil {
		t.Fatal(err)
	}
	tight, loose := r.Grid[0], r.Grid[3]
	if tight.Trades != 1 || loose.Trades != 1 || tight.Rolls[0].Long != symbols[0] || loose.Rolls[0].Long != symbols[1] ||
		tight.OpenRisk != money.Int(50) || loose.OpenRisk != money.Int(25) ||
		tight.FilterSurvival.String() != "1/3" || loose.FilterSurvival.String() != "2/3" {
		t.Fatal(tight, loose)
	}
}

func TestLiquidityNoUnfundedClose(t *testing.T) {
	terms, series, spots := calibrationSeries(t, "SPY")
	series[7] = changeLedgerDay(t, series[7], func(r *chainRecord) {
		r.Quotes[0].Bid = "1.04"
	})
	r, err := terms.ReplayLiquidityCalibration(series, spots, money.Int(50), money.Int(0), 2)
	if err != nil {
		t.Fatal(err)
	}
	c := r.Grid[0]
	if c.Unresolved != 1 || c.Rolls[0].Reason != "insufficient_close_cash" || c.Closed != 0 ||
		c.Equity != nil || !c.Realized.IsZero() || !c.Cash.IsZero() || c.OpenRisk != money.Int(50) {
		t.Fatal(c)
	}
}
