package options

import (
	"bytes"
	"encoding/json"
	"slices"
	"testing"
	"time"

	"gelt/internal/money"
)

func benchFixture(t *testing.T, roots ...string) rollFixture {
	t.Helper()
	f := rollFixture{StressLocks: StressLocks{"NOT_QUALIFIED", "ROUTE_SHADOW_ONLY", true, "2500.00", "0.00"},
		Synthetic: true, Cash: "500", Spots: map[string]string{}}
	series, _ := ledgerSeries(t, roots...)
	for _, root := range roots {
		f.Spots[root] = "101"
	}
	for _, s := range series {
		var r chainRecord
		if err := json.Unmarshal(s.Data, &r); err != nil {
			t.Fatal(err)
		}
		f.Observations = append(f.Observations, rollObservation{s.At.Format(time.RFC3339Nano), r.Quotes})
	}
	benchTerms(t, &f)
	return f
}

func benchTerms(t *testing.T, f *rollFixture) {
	t.Helper()
	terms := map[string]json.RawMessage{}
	for _, o := range f.Observations {
		for _, q := range o.Quotes {
			terms[q.Symbol] = json.RawMessage(standardRow)
		}
	}
	f.Terms = benchJSON(t, terms)
}

func benchJSON(t *testing.T, x any) []byte {
	t.Helper()
	raw, err := json.Marshal(x)
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

func benchReport(t *testing.T, f rollFixture) RollBenchReport {
	t.Helper()
	r, err := ReplayRollBench(benchJSON(t, f))
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func TestRollBenchNaturalGrid(t *testing.T) {
	t.Parallel()
	f := benchFixture(t, "SPY")
	r := benchReport(t, f)
	d := money.MustParse
	if r.StressLocks != f.StressLocks || r.Sessions != 9 || !r.Synthetic || r.Evidence != "INDICATIVE_QUOTE_AVAILABILITY_ONLY" ||
		r.Fee != d("0.655") || r.RiskCap != d("250") || r.Cash != d("500") || len(r.Grid) != 9 ||
		!bytes.Equal(benchJSON(t, r), benchJSON(t, benchReport(t, f))) {
		t.Fatal(r)
	}
	for k, c := range r.Grid {
		if c.StressLocks != f.StressLocks || c.MinDTE != []int{14, 21, 30}[k/3] ||
			c.MaxDTE != []int{21, 35, 45}[k/3] || c.CloseDTE != []int{2, 5, 7}[k%3] {
			t.Fatal(k, c)
		}
		if k >= 3 {
			if len(c.Rolls) != 0 || c.Availability != nil || c.Compliance != nil || !c.Net.IsZero() ||
				!c.Drag.IsZero() || c.Equity != r.Cash || !c.MaxDD.IsZero() {
				t.Fatal("empty band", c)
			}
			continue
		}
		if len(c.Rolls) != 1 || c.Open != 0 || !c.OpenRisk.IsZero() || c.Due != 1 || c.Closed != 1 ||
			c.Opportunities != 1 || c.Available != 1 || *c.Availability != d("1") || *c.Compliance != d("1") ||
			c.Fees != d("2.62") || c.Net != c.Realized || c.Equity != r.Cash.Add(c.Net) || !c.Unrealized.IsZero() {
			t.Fatal(c)
		}
		roll := c.Rolls[0]
		if roll.EntryAsk != d("1.5") || roll.EntryBid != d("1") || roll.EntryDTE != 14 || *roll.ExitAsk != d("1.05") ||
			roll.Close.Format(time.DateOnly) != roll.Deadline {
			t.Fatal(roll)
		}
		// 5 DTE lands on Sunday, so both early rules must use Friday.
		if k == 0 {
			if c.Net != d("22.38") || c.MaxDD != d("3.262") || c.Drag != d("20") ||
				*roll.ExitBid != d("1.8") || *roll.CloseDTE != 2 || roll.Deadline != "2025-02-19" {
				t.Fatal(c)
			}
		} else if c.Net != d("-17.62") || c.MaxDD != d("3.524") || c.Drag != d("15") ||
			*roll.ExitBid != d("1.4") || *roll.CloseDTE != 7 || roll.Deadline != "2025-02-14" {
			t.Fatal(c)
		}
	}
	f.Observations = f.Observations[:2]
	c := benchReport(t, f).Grid[0]
	if c.Open != 1 || c.OpenRisk != d("52.62") || c.Due != 0 || c.Compliance != nil || c.Rolls[0].Close != nil ||
		c.Rolls[0].ExitBid != nil || c.Fees != d("1.31") || c.Drag != d("7.5") || c.Net != d("-16.31") {
		t.Fatal(c)
	}
}

func TestRollBenchOverlappingBandsAndPuts(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		dte   int
		bands []int
	}{
		{13, nil}, {14, []int{0}}, {21, []int{0, 1}}, {22, []int{1}}, {30, []int{1, 2}}, {35, []int{1, 2}}, {36, []int{2}}, {45, []int{2}},
	} {
		f := benchFixture(t, "IBIT")
		f.Observations = f.Observations[:2]
		expiry := time.Date(2025, 2, 7+tc.dte, 0, 0, 0, 0, time.UTC).Format("060102")
		for _, o := range f.Observations {
			q := o.Quotes
			q[0], q[1] = q[1], q[0]
			q[0].Symbol, q[1].Symbol = "IBIT"+expiry+"P00095000", "IBIT"+expiry+"P00100000"
		}
		benchTerms(t, &f)
		for i, c := range benchReport(t, f).Grid {
			first := len(c.Rolls) > 0 && c.Rolls[0].EntryDTE == tc.dte
			if first != slices.Contains(tc.bands, i/3) || first && (c.Rolls[0].Long != f.Observations[0].Quotes[1].Symbol ||
				c.Rolls[0].Short != f.Observations[0].Quotes[0].Symbol) {
				t.Fatal(tc, i, c)
			}
		}
	}
}

func TestRollBenchAvailabilityBeforeFunding(t *testing.T) {
	t.Parallel()
	f := benchFixture(t, "IBIT", "QQQ", "SPY")
	f.Observations = f.Observations[:2]
	q := f.Observations[0].Quotes
	q[0].Bid = "0"
	q[2].Timestamp = "2025-02-07T15:14:59Z"
	f.Cash = "52.61"
	c := benchReport(t, f).Grid[0]
	if c.Opportunities != 3 || c.Available != 1 || c.Availability.String() != "1/3" ||
		c.Skipped != 1 || len(c.Rolls) != 0 || !c.Fees.IsZero() || c.Compliance != nil {
		t.Fatal(c)
	}
	f.Cash = "52.62"
	c = benchReport(t, f).Grid[0]
	if c.Open != 1 || c.Rolls[0].Root != "SPY" || c.OpenRisk != money.MustParse("52.62") {
		t.Fatal(c)
	}
	f = benchFixture(t, "IBIT", "QQQ", "SPY")
	for i := range f.Observations[0].Quotes {
		if i%2 == 0 {
			f.Observations[0].Quotes[i].Ask = "2.20"
		}
	}
	c = benchReport(t, f).Grid[0]
	if c.Skipped != 1 || len(c.Rolls) != 2 || c.Rolls[0].Root != "IBIT" || c.Rolls[1].Root != "QQQ" ||
		c.Fees != money.MustParse("5.24") {
		t.Fatal(c)
	}
}

func TestRollBenchNextSessionAndPeak(t *testing.T) {
	t.Parallel()
	f := benchFixture(t, "SPY")
	for i := 5; i < len(f.Observations); i++ {
		o := &f.Observations[i]
		o.Quotes = append(o.Quotes, chainQuote{"SPY250307C00100000", "1.3", "1.4", o.At},
			chainQuote{"SPY250307C00105000", "1", "1.05", o.At})
	}
	benchTerms(t, &f)
	r := benchReport(t, f)
	c := r.Grid[0]
	if c.Open != 1 || c.Closed != 1 || len(c.Rolls) != 2 || c.Rolls[1].EntryDTE != 15 ||
		c.Rolls[1].Entry.Format(time.DateOnly) != "2025-02-20" || c.Net != money.MustParse("6.07") ||
		c.Fees != money.MustParse("3.93") || c.Drag != money.MustParse("27.5") {
		t.Fatal(c)
	}
	// New high after the first close, then a larger adverse mark.
	f.Observations[8].Quotes[2].Bid = "0.9"
	c = benchReport(t, f).Grid[0]
	if c.MaxDD != money.MustParse("56.31").Mul(money.Int(100)).Quo(money.MustParse("522.38")) {
		t.Fatal(c)
	}
}

func TestRollBenchRefusesBrokenEvidence(t *testing.T) {
	t.Parallel()
	reject := func(raw []byte) {
		t.Helper()
		if r, err := ReplayRollBench(raw); err == nil || r.Schema != "" {
			t.Fatal("accepted bad evidence")
		}
	}
	for _, change := range []func(*rollFixture){
		func(f *rollFixture) { f.Status = "QUALIFIED" }, func(f *rollFixture) { f.Route = "other" },
		func(f *rollFixture) { f.Synthetic = false }, func(f *rollFixture) { f.Tier3Locked = false },
		func(f *rollFixture) { f.OptionsLiveUnlockUSD = "500.00" }, func(f *rollFixture) { f.LiveAllocated = "0.01" },
		func(f *rollFixture) { f.Terms = json.RawMessage("{}") }, func(f *rollFixture) { f.Spots = map[string]string{"XYZ": "101"} },
		func(f *rollFixture) { f.Observations[0].At = "2025-02-07T10:30:00-05:00" },
		func(f *rollFixture) { f.Observations[1].At = f.Observations[0].At },
		func(f *rollFixture) { f.Observations = slices.Delete(f.Observations, 5, 6) },
		func(f *rollFixture) { f.Observations[0].Quotes[0].Timestamp = "2025-02-07T15:30:01Z" },
		func(f *rollFixture) { f.Observations[7].Quotes[0].Bid = "0" },
		func(f *rollFixture) { f.Observations[7].Quotes[1].Timestamp = "2025-02-19T15:14:59Z" },
		func(f *rollFixture) { f.Observations[7].Quotes[1].Symbol = "SPY250221C00110000"; benchTerms(t, f) },
		func(f *rollFixture) { f.Observations[7].Quotes[0].Bid = "7"; f.Observations[7].Quotes[0].Ask = "8" },
		func(f *rollFixture) { f.Observations[8].Quotes[1].Symbol = "SPY250221C00110000" },
	} {
		f := benchFixture(t, "SPY")
		change(&f)
		reject(benchJSON(t, f))
	}
	raw := benchJSON(t, benchFixture(t, "SPY"))
	for _, extra := range []string{`"synthetic":true,`, `"fee":0,`, `"Route":"ROUTE_SHADOW_ONLY",`} {
		reject(bytes.Replace(raw, []byte("{"), []byte("{"+extra), 1))
	}
	reject(bytes.Replace(raw, []byte(`"adjusted":false`), []byte(`"adjusted":true`), 1))
}

func TestRollBenchSessionHours(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		first, second, expiry string
		ok                    bool
	}{
		{"2025-02-07T00:00:00Z", "2025-02-10T00:00:00Z", "250221", false},
		{"2025-02-07T14:29:59Z", "2025-02-10T20:00:00Z", "250221", false},
		{"2025-02-07T14:30:00Z", "2025-02-10T21:00:00Z", "250221", true},
		{"2025-02-07T14:30:00Z", "2025-02-10T21:00:00.000000001Z", "250221", false},
		{"2025-07-02T13:30:00Z", "2025-07-03T17:00:00Z", "250718", true},
		{"2025-07-02T13:30:00Z", "2025-07-03T17:00:01Z", "250718", false},
	} {
		f := benchFixture(t, "SPY")
		f.Observations = f.Observations[:2]
		for i, at := range []string{tc.first, tc.second} {
			o := &f.Observations[i]
			o.At = at
			for j := range o.Quotes {
				q := &o.Quotes[j]
				q.Timestamp, q.Symbol = at, "SPY"+tc.expiry+q.Symbol[9:]
			}
		}
		benchTerms(t, &f)
		if r, err := ReplayRollBench(benchJSON(t, f)); (err == nil) != tc.ok || (r.Schema != "") != tc.ok {
			t.Fatal(tc, err)
		}
	}
}

func TestRollBenchDebitExitAndReserves(t *testing.T) {
	t.Parallel()
	f := benchFixture(t, "IBIT", "SPY")
	f.Cash = "105.24"
	// IBIT's natural close costs $15. The later SPY root returns $75.
	f.Observations[7].Quotes[0].Bid = "0.9"
	c := benchReport(t, f).Grid[0]
	if c.Equity != money.Int(60) || c.Closed != 2 || c.Net != money.MustParse("-45.24") ||
		c.Fees != money.MustParse("5.24") || !c.OpenRisk.IsZero() {
		t.Fatal(c)
	}
	// Neither exit can consume another position's fee reserve.
	f.Observations[7].Quotes[2].Bid = "0.9"
	if _, err := ReplayRollBench(benchJSON(t, f)); err == nil {
		t.Fatal("unfunded debit exits")
	}
}

func TestRollBenchNoBridgeOrEntryRounding(t *testing.T) {
	t.Parallel()
	f := benchFixture(t, "SPY")
	f.Observations = f.Observations[:2]
	for _, o := range f.Observations {
		q := o.Quotes
		q[0].Ask = "1.5000000000000001"
	}
	c := benchReport(t, f).Grid[0]
	if c.OpenRisk != money.MustParse("52.62000000000001") || c.Net != money.MustParse("-16.31000000000001") {
		t.Fatal(c)
	}
	o := &f.Observations[0]
	o.Quotes = slices.Insert(o.Quotes, 1, chainQuote{"SPY250221C00103000", "0", "1.2", o.At})
	benchTerms(t, &f)
	c = benchReport(t, f).Grid[0]
	if c.Opportunities != 1 || c.Availability == nil || !c.Availability.IsZero() || len(c.Rolls) != 0 {
		t.Fatal(c)
	}
}
