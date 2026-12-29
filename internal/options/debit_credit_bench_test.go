package options

import (
	"bytes"
	"encoding/json"
	"slices"
	"strings"
	"testing"
	"time"

	"gelt/internal/money"
)

func matchedFixture(t *testing.T, roots ...string) rollFixture {
	t.Helper()
	f := benchFixture(t, roots...)
	for _, root := range roots {
		f.Spots[root] = "100.25"
	}
	for _, o := range f.Observations {
		for i := 1; i < len(o.Quotes); i += 2 {
			o.Quotes[i].Symbol = strings.Replace(o.Quotes[i].Symbol, "105000", "102000", 1)
		}
	}
	benchTerms(t, &f)
	return f
}

func matchedReport(t *testing.T, f rollFixture, dte int) DebitCreditReport {
	t.Helper()
	r, err := ReplayDebitCreditBench(benchJSON(t, f), dte)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func TestDebitCreditBenchNaturalCrossings(t *testing.T) {
	t.Parallel()
	f := matchedFixture(t, "SPY")
	r := matchedReport(t, f, 2)
	d := money.MustParse
	if !bytes.Equal(benchJSON(t, r), benchJSON(t, matchedReport(t, f, 2))) || r.StressLocks != f.StressLocks ||
		!r.Synthetic || r.Evidence != "INDICATIVE_QUOTE_AVAILABILITY_ONLY" || r.Fee != d("0.655") ||
		r.Sessions != 9 || r.DebitFree != d("522.38") || r.CreditFree != d("432.38") {
		t.Fatal(r)
	}
	for _, row := range []VerticalComparisonRow{r.Roots[0], r.Aggregate} {
		for _, m := range []VerticalMetrics{row.Debit, row.Credit} {
			if m.StressLocks != f.StressLocks || m.Open != 0 || m.Closed != 1 || m.Due != 1 || m.Opportunities != 1 ||
				*m.Compliance != d("1") || *m.Availability != d("1") || m.Fees != d("2.62") || m.Drag != d("20") ||
				!m.Collateral.IsZero() || !m.MaxLoss.IsZero() || m.Realized != m.Net || *m.Efficiency != m.Net.Quo(m.Peak) {
				t.Fatal(m)
			}
		}
		if row.Debit.Net != d("22.38") || row.Credit.Net != d("-67.62") || row.Debit.MaxDD != d("3.262") ||
			row.Credit.MaxDD != d("13.524") || row.Debit.Peak != d("52.62") || row.Credit.Peak != d("202.62") {
			t.Fatal(row)
		}
	}
	a, b := r.Roots[0].Debit.Rolls[0], r.Roots[0].Credit.Rolls[0]
	if a.Long != b.Short || a.Short != b.Long || a.Entry != b.Entry || !a.Close.Equal(*b.Close) ||
		a.EntryDTE != 14 || *a.CloseDTE != 2 || *b.CloseDTE != 2 || b.Deadline != "2025-02-19" ||
		a.EntryAsk != d("1.5") || a.EntryBid != d("1") || *a.ExitBid != d("1.8") || *a.ExitAsk != d("1.05") ||
		b.EntryAsk != d("1.05") || b.EntryBid != d("1.4") || *b.ExitBid != d("1") || *b.ExitAsk != d("2") ||
		a.MaxLoss != d("52.62") || b.MaxLoss != d("167.62") || b.Width != d("200") {
		t.Fatal(a, b)
	}
	// Sunday deadline rolls back to Friday, before the holiday.
	r = matchedReport(t, f, 5)
	for _, m := range []VerticalMetrics{r.Roots[0].Debit, r.Roots[0].Credit} {
		if *m.Rolls[0].CloseDTE != 7 || m.Rolls[0].Deadline != "2025-02-14" || m.Net != d("-17.62") {
			t.Fatal(m)
		}
	}
}

func TestDebitCreditBenchCollateral(t *testing.T) {
	t.Parallel()
	d := money.MustParse
	f := matchedFixture(t, "IBIT", "QQQ", "SPY")
	f.Observations = f.Observations[:2]
	f.Cash = "202.62"
	r := matchedReport(t, f, 2)
	a, b := r.Aggregate.Debit, r.Aggregate.Credit
	if !r.CreditFree.IsZero() || r.DebitFree != d("44.76") || b.Skipped != 2 || b.Open != 1 || a.Open != 3 ||
		a.MaxLoss != d("157.86") || a.Collateral != a.MaxLoss || b.Collateral != d("202.62") || b.MaxLoss != d("167.62") ||
		b.Net != d("-16.31") || b.Fees != d("1.31") || b.Drag != d("7.5") || b.Compliance != nil ||
		r.Roots[0].Root != "IBIT" || r.Roots[0].Credit.Rolls[0].Close != nil || r.Roots[1].Credit.Efficiency != nil {
		t.Fatal(r)
	}
	f.Cash = "202.6199999999999999"
	if r = matchedReport(t, f, 2); r.Aggregate.Credit.Open != 0 || r.CreditFree != r.Cash {
		t.Fatal(r)
	}
	// The $250 cap binds even with ample idle cash. Open premiums are segregated.
	f.Cash = "500"
	for _, o := range f.Observations {
		for i := 1; i < len(o.Quotes); i += 2 {
			o.Quotes[i].Symbol = strings.Replace(o.Quotes[i].Symbol, "102000", "101000", 1)
		}
	}
	benchTerms(t, &f)
	r = matchedReport(t, f, 2)
	if r.Aggregate.Credit.Open != 2 || r.Aggregate.Credit.Skipped != 1 || r.CreditFree != d("294.76") ||
		r.Aggregate.Credit.MaxLoss != d("135.24") || r.Aggregate.Credit.Peak != d("205.24") {
		t.Fatal(r)
	}
}

func TestDebitCreditBenchAvailability(t *testing.T) {
	t.Parallel()
	f := matchedFixture(t, "IBIT", "QQQ", "SPY")
	f.Cash = "1"
	q := f.Observations[0].Quotes
	q[0].Timestamp = "2025-02-07T15:14:59Z"
	q[2].Bid = "1.05" // no positive credit
	r := matchedReport(t, f, 2)
	for _, m := range []VerticalMetrics{r.Aggregate.Debit, r.Aggregate.Credit} {
		if m.Opportunities != 3 || m.Available != 1 || m.Availability.String() != "1/3" ||
			m.Skipped != 1 || m.Efficiency != nil || m.Compliance != nil || !m.Fees.IsZero() {
			t.Fatal(m)
		}
	}
	f = matchedFixture(t, "SPY")
	f.Observations = f.Observations[1:] // only sub-14 DTE observations remain
	r = matchedReport(t, f, 2)
	if r.Aggregate.Credit.Availability != nil || r.Roots[0].Debit.Availability != nil ||
		!bytes.Contains(benchJSON(t, r), []byte(`"fill_availability_ratio":null`)) {
		t.Fatal(r)
	}
}

func TestDebitCreditBenchPutsAndReentry(t *testing.T) {
	t.Parallel()
	f := matchedFixture(t, "SPY")
	for i := 7; i < 9; i++ {
		o := &f.Observations[i]
		o.Quotes = append(o.Quotes, chainQuote{"SPY250307P00099000", "1", "1.05", o.At},
			chainQuote{"SPY250307P00100000", "1.3", "1.4000000000000001", o.At})
	}
	benchTerms(t, &f)
	r := matchedReport(t, f, 2)
	a, b := r.Roots[0].Debit, r.Roots[0].Credit
	if a.Open != 1 || b.Open != 1 || a.Closed != 1 || b.Closed != 1 || a.Rolls[1].Long != "SPY250307P00100000" ||
		b.Rolls[1].Long != a.Rolls[1].Short || b.Rolls[1].Entry.Format(time.DateOnly) != "2025-02-20" ||
		a.MaxLoss != money.MustParse("42.62000000000001") || b.MaxLoss != money.MustParse("77.62") ||
		a.Fees != money.MustParse("3.93") || a.Net != money.MustParse("6.06999999999999") {
		t.Fatal(r)
	}
}

func TestDebitCreditBenchRefusals(t *testing.T) {
	t.Parallel()
	reject := func(raw []byte, dte int) {
		t.Helper()
		if r, err := ReplayDebitCreditBench(raw, dte); err == nil || r.Schema != "" || len(r.Roots) > 0 {
			t.Fatal("accepted or partially returned invalid evidence")
		}
	}
	for _, mutate := range []func(*rollFixture){
		func(f *rollFixture) { f.Synthetic = false }, func(f *rollFixture) { f.Status = "QUALIFIED" },
		func(f *rollFixture) { f.Tier3Locked = false }, func(f *rollFixture) { f.LiveAllocated = "1.00" },
		func(f *rollFixture) { f.Route = "other" }, func(f *rollFixture) { f.OptionsLiveUnlockUSD = "0" },
		func(f *rollFixture) { f.Terms = json.RawMessage("{}") }, func(f *rollFixture) { f.Cash = "0" },
		func(f *rollFixture) { f.Spots = map[string]string{"BAD": "1"} },
		func(f *rollFixture) { f.Observations[0].At = "2025-02-07T10:30:00-05:00" },
		func(f *rollFixture) { f.Observations[0].At = "2025-02-07T21:00:01Z" },
		func(f *rollFixture) { f.Observations = slices.Delete(f.Observations, 4, 5) },
		func(f *rollFixture) { f.Observations[0].Quotes[0].Timestamp = "2025-02-07T15:30:01Z" },
		func(f *rollFixture) { f.Observations[1].Quotes[1].Bid = "0" },
		func(f *rollFixture) { f.Observations[7].Quotes[0].Ask = "3.0000000000000001" },
		func(f *rollFixture) { f.Observations[7].Quotes[0].Bid = "1" },
		func(f *rollFixture) { f.Observations[7].Quotes[1].Timestamp = "2025-02-19T15:14:59Z" },
		func(f *rollFixture) { f.Observations[7].Quotes[1].Symbol = "SPY250221C00103000"; benchTerms(t, f) },
		func(f *rollFixture) { f.Observations[8].Quotes[1].Symbol = "SPY250221C00103000" },
	} {
		f := matchedFixture(t, "SPY")
		mutate(&f)
		reject(benchJSON(t, f), 2)
	}
	raw := benchJSON(t, matchedFixture(t, "SPY"))
	reject(raw, 1)
	reject(raw, 45)
	reject(bytes.Replace(raw, []byte("{"), []byte(`{"synthetic":true,`), 1), 2)
	reject(bytes.Replace(raw, []byte(`"adjusted":false`), []byte(`"adjusted":true`), 1), 2)
}

func TestDebitCreditBenchWindowAndAdjacency(t *testing.T) {
	t.Parallel()
	f := matchedFixture(t, "QQQ")
	f.Observations = f.Observations[:2]
	for _, o := range f.Observations {
		for j := range o.Quotes {
			o.Quotes[j].Symbol = strings.Replace(o.Quotes[j].Symbol, "250221", "250324", 1)
		}
	}
	benchTerms(t, &f)
	r := matchedReport(t, f, 2)
	if r.Roots[0].Credit.Rolls[0].EntryDTE != 45 || r.Roots[0].Debit.Rolls[0].EntryDTE != 45 {
		t.Fatal(r)
	}
	for i := range f.Observations {
		o := &f.Observations[i]
		o.Quotes = slices.Insert(o.Quotes, 1, chainQuote{"QQQ250324C00101000", "0", "1.2", o.At})
	}
	benchTerms(t, &f)
	r = matchedReport(t, f, 2)
	if r.Aggregate.Debit.Opportunities != 2 || !r.Aggregate.Debit.Availability.IsZero() || r.Aggregate.Credit.Open != 0 {
		t.Fatal("bridged an unusable strike", r)
	}
}

func TestDebitCreditBenchSessionDrawdown(t *testing.T) {
	t.Parallel()
	f := matchedFixture(t, "IBIT", "SPY")
	f.Observations = f.Observations[:3]
	// Opposing moves leave the portfolio unchanged while each root moves.
	for i, j := range []int{0, 2} {
		q := f.Observations[i+1].Quotes
		q[j].Bid, q[j].Ask = "1.70", "1.80"
		q[2-j].Bid, q[2-j].Ask = "1.10", "1.20"
	}
	r := matchedReport(t, f, 2)
	d := money.MustParse
	if r.Aggregate.Debit.MaxDD != d("6.524") || r.Roots[0].Debit.MaxDD != d("6000").Quo(d("513.69")) ||
		r.Roots[1].Debit.MaxDD != d("9.262") || r.Aggregate.Debit.Net != d("-32.62") {
		t.Fatal(r)
	}
}
