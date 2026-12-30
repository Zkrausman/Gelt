package options

import (
	"testing"

	"gelt/internal/money"
)

func calibrationLeg(strike int64, bid, ask string) CalibrationQuote {
	return CalibrationQuote{money.Int(strike), money.MustParse(bid), money.MustParse(ask)}
}

func TestCalibrationWidths(t *testing.T) {
	var s SpreadCalibration
	observe := func(dte, closeDTE int, quotes ...CalibrationQuote) {
		s.ObserveChain(quotes, false, dte, closeDTE, money.Int(25), money.MustParse("0.50"))
	}
	zero := calibrationLeg(10, "0", "1")
	for _, dte := range []int{1, 13, 46} {
		observe(dte, 2, zero)
	}
	observe(14, 14, zero)
	observe(14, 2, zero, calibrationLeg(11, "1", "0"), calibrationLeg(12, "2", "1"),
		calibrationLeg(13, "1.50", "2"), calibrationLeg(14, "0.7499999999999999", "1"),
		calibrationLeg(15, "9.4999999999999999", "10"))
	observe(45, 2, calibrationLeg(10, "2.9", "3"))
	s.Summarize()
	if s.Samples != 4 || s.RejectedZeroBid != 1 || s.RejectedWide != 2 || s.MinimumMove != nil ||
		*s.Median != money.MustParse("1500.00000000000005") || *s.P90 != money.MustParse("2500.000000000001") {
		t.Fatalf("wrong distribution %+v", s)
	}
	var tail SpreadCalibration
	for i := range 10 {
		tail.ObserveChain([]CalibrationQuote{{money.Int(10), money.Int(int64(i + 1)), money.Int(10)}}, false, 15, 2, money.Int(25), money.Int(1))
	}
	tail.Summarize()
	if *tail.Median != money.Int(4500) || *tail.P90 != money.Int(8000) {
		t.Fatal("p90 must use nearest rank")
	}
}

func TestCalibrationNaturalMinimum(t *testing.T) {
	for _, put := range []bool{false, true} {
		var s SpreadCalibration
		chain := []CalibrationQuote{
			calibrationLeg(100, "2.9", "3"), calibrationLeg(101, "2.50", "2.80"), calibrationLeg(105, "0.5", "0.5000000000000001"),
		}
		if put {
			chain[0], chain[2] = chain[2], chain[0]
			chain[0].Strike, chain[2].Strike = money.Int(100), money.Int(105)
		}
		s.ObserveChain(chain, put, 14, 2, money.Int(25), money.MustParse("0.50"))
		s.Summarize()
		if s.MinimumMove == nil || *s.MinimumMove != money.MustParse("0.1000000000000001") ||
			*s.EntryDebit != money.MustParse("2.5") || *s.ExitCredit != money.MustParse("2.3999999999999999") {
			t.Fatalf("put=%t wrong natural prices %+v", put, s)
		}
	}
}

func TestCalibrationNoVertical(t *testing.T) {
	var s SpreadCalibration
	add := func(q ...CalibrationQuote) { s.ObserveChain(q, false, 45, 2, money.Int(25), money.MustParse("0.50")) }
	s.Summarize()
	if s.Median != nil || s.P90 != nil || s.MinimumMove != nil {
		t.Fatal("fabricated empty sample")
	}
	long := calibrationLeg(100, "3", "3")
	add(long)
	add(calibrationLeg(105, "2", "2"))
	for _, q := range []CalibrationQuote{
		calibrationLeg(101, "2", "2"), calibrationLeg(105, "0.4999999999999999", "0.5"),
		calibrationLeg(105, "3", "3"), calibrationLeg(105, "1", "1.4"),
	} {
		add(long, q)
	}
	if s.MinimumMove != nil {
		t.Fatal("accepted wrong width, cap, debit, spread, or capture")
	}
	add(long, calibrationLeg(105, "2", "2"))
	if s.MinimumMove == nil || !s.MinimumMove.IsZero() {
		t.Fatal("lost genuine zero drag")
	}
}
