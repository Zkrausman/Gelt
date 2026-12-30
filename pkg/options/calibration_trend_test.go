package options

import (
	"testing"
	"time"

	"gelt/internal/money"
)

func trendDay(day int, chains ...TrendChain) TrendCapture {
	return TrendCapture{At: time.Date(2025, 2, day, 15, 0, 0, 0, time.UTC), Chains: chains}
}

func testTrend(t *testing.T, closeDTE int, captures ...TrendCapture) []TrendSession {
	t.Helper()
	got, err := CalibrationTrend(captures, closeDTE, money.Int(25), money.MustParse("0.50"))
	if err != nil {
		t.Fatal(err)
	}
	return got
}

func TestCalibrationTrendPool(t *testing.T) {
	first := TrendChain{"IBIT", 14, false, []CalibrationQuote{
		calibrationLeg(100, "1.9", "2"), calibrationLeg(105, "0.5", "0.6"),
		calibrationLeg(110, "0", "0.5"), calibrationLeg(115, "0.5", "1"),
	}}
	locked := TrendChain{"IBIT", 21, false, []CalibrationQuote{calibrationLeg(100, "2", "2")}}
	captures := []TrendCapture{trendDay(3, first)}
	for _, day := range []int{4, 5, 6, 7, 10} {
		captures = append(captures, trendDay(day, locked))
	}
	sessions := testTrend(t, 2, captures...)
	s := sessions[0].Rows[0].Session
	if s.Samples != 3 || s.RejectedZeroBid != 1 || s.RejectedWide != 1 || s.ZeroBidRate.String() != "0.25" ||
		s.WideRate.String() != "0.25" || s.Median.String() != "5000/3" || s.P90.String() != "5000" ||
		!s.ShadowViable || s.EntryDebit.String() != "1.5" || s.ExitCredit.String() != "1.3" ||
		s.MinimumMove.String() != "0.2" || s.MovePctDebit.String() != "40/3" {
		t.Fatalf("first %+v", s)
	}
	r := sessions[1].Rows[0].Rolling
	if r.Samples != 4 || r.Median.String() != "3250/3" || r.ZeroBidRate.String() != "0.2" ||
		r.WideRate.String() != "0.2" || r.MovePctDebit.String() != "40/3" {
		t.Fatalf("pooled %+v", r)
	}
	last := sessions[5].Rows[0].Rolling
	if sessions[5].WindowStart != "2025-02-04" || last.Samples != 5 || !last.Median.IsZero() ||
		last.ShadowViable || last.MinimumMove != nil || last.MovePctDebit != nil || !last.WideRate.IsZero() {
		t.Fatalf("expired observation %+v", last)
	}
}

func TestCalibrationTrendBuckets(t *testing.T) {
	var chains []TrendChain
	for _, dte := range []int{2, 13, 14, 21, 22, 35, 36, 45} {
		chains = append(chains, TrendChain{"SPY", dte, false, []CalibrationQuote{calibrationLeg(100, "1", "1")}})
	}
	put := TrendChain{"QQQ", 35, true, []CalibrationQuote{calibrationLeg(90, "1", "1"), calibrationLeg(95, "2", "2")}}
	chains = append(chains, put)
	late := trendDay(3, TrendChain{"SPY", 14, false, []CalibrationQuote{calibrationLeg(105, "0.5", "0.5")}})
	late.At = late.At.Add(time.Hour)
	days := testTrend(t, 2, trendDay(3, chains...), late, trendDay(4, put))
	rows := days[0].Rows
	if len(days) != 2 || days[0].Captures != 2 || len(rows) != 9 || rows[0].Session.ZeroBidRate != nil ||
		rows[4].Root != "QQQ" || !rows[4].Session.ShadowViable || !rows[4].Session.MovePctDebit.IsZero() {
		t.Fatal(days[0])
	}
	for i, bucket := range []string{"14-21", "22-35", "36-45"} {
		row := rows[6+i]
		if row.Root != "SPY" || row.Bucket != bucket || row.Session.Samples != []int{3, 2, 2}[i] || row.Session.ShadowViable {
			t.Fatal(row)
		}
	}
	filtered := testTrend(t, 35, trendDay(3, chains...), trendDay(4, put))[0].Rows
	if filtered[4].Session.ShadowViable || filtered[6].Session.Samples != 0 || filtered[7].Session.Samples != 0 || filtered[8].Session.Samples != 2 {
		t.Fatal(filtered)
	}
}

func TestCalibrationTrendOrdering(t *testing.T) {
	q := calibrationLeg(100, "1", "1")
	a := trendDay(3, TrendChain{"QQQ", 14, false, []CalibrationQuote{q}})
	b := trendDay(4, a.Chains...)
	for _, captures := range [][]TrendCapture{{a}, {a, a}, {b, a}, {a, trendDay(4, TrendChain{"SPY", 2, false, []CalibrationQuote{q, q}})}} {
		if got, err := CalibrationTrend(captures, 2, money.Int(25), money.Int(1)); err == nil || got != nil {
			t.Fatal(captures)
		}
	}
}
