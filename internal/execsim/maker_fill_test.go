package execsim

import (
	"testing"

	"gelt/internal/money"
)

func flatMaker() MakerScenario {
	return MakerScenario{
		Spread: dec("4"), AdverseSelection: dec("1"),
		MissedChase: dec("6"), TimeoutChase: dec("2"),
		FillProbability: dec("0.75"), TimeoutRatio: dec("0.25"),
	}
}

func TestMakerFillFeeGrid(t *testing.T) {
	s := flatMaker()
	rows, err := CompareMakerFill(s)
	if err != nil || len(rows) != 9 {
		t.Fatal(rows, err)
	}
	// Independent per-side costs. At 1x BTC the passive leg costs 14,
	// a missed rest costs 33 and the timeout remainder costs 29.
	want := []struct {
		asset, maker, taker, cross, rest, timeout, denominator string
	}{
		{"ETF", "5", "5", "7", "6.25", "7.75", "9"},
		{"ETF", "10", "10", "12", "11.25", "12.75", "9"},
		{"ETF", "15", "15", "17", "16.25", "17.75", "9"},
		{"BTC", "15", "25", "27", "18.75", "25.25", "19"},
		{"BTC", "30", "50", "52", "36.25", "47.75", "29"},
		{"BTC", "45", "75", "77", "53.75", "70.25", "39"},
		{"ETH", "15", "25", "27", "18.75", "25.25", "19"},
		{"ETH", "30", "50", "52", "36.25", "47.75", "29"},
		{"ETH", "45", "75", "77", "53.75", "70.25", "39"},
	}
	for i, w := range want {
		r := rows[i]
		if r.Asset != w.asset || r.Stress != i%3+1 || r.MakerFee != dec(w.maker) || r.TakerFee != dec(w.taker) ||
			r.TakerCollar.BPS != dec(w.cross) || r.MakerRest.BPS != dec(w.rest) || r.TimeoutCross.BPS != dec(w.timeout) ||
			!r.RestBeatsTaker || r.Breakeven == nil || r.Breakeven.Numerator != dec("6") ||
			r.Breakeven.Denominator != dec(w.denominator) || r.Breakeven.Probability.Mul(dec(w.denominator)) != dec("6") {
			t.Fatalf("row %d: %+v, threshold %+v", i, r, r.Breakeven)
		}
		for _, c := range []MakerCost{r.TakerCollar, r.MakerRest, r.TimeoutCross} {
			if c.USD != c.BPS.Mul(dec("0.0225")) {
				t.Fatal(i, c)
			}
		}
	}
	btc := rows[3]
	if btc.TakerCollar.USD != dec("0.6075") || btc.MakerRest.USD != dec("0.421875") ||
		btc.TimeoutCross.USD != dec("0.568125") || btc.Breakeven.Probability.String() != "6/19" {
		t.Fatal(btc)
	}
}

func TestMakerFillStrictBreakeven(t *testing.T) {
	s := flatMaker()
	s.MissedChase = dec("13")
	s.TimeoutRatio = money.Decimal{}
	for _, tc := range []struct {
		p, rest string
		beats   bool
	}{
		{"0", "40", false},
		{"0.499999", "27.000026", false},
		{"0.5", "27", false},
		{"0.500001", "26.999974", true},
		{"1", "14", true},
	} {
		s.FillProbability = dec(tc.p)
		rows, err := CompareMakerFill(s)
		if err != nil {
			t.Fatal(err)
		}
		r := rows[3]
		if r.Breakeven == nil || r.Breakeven.Probability != dec("0.5") ||
			r.RestBeatsTaker != tc.beats || r.MakerRest.BPS != dec(tc.rest) || r.TimeoutCross.BPS != dec("29") {
			t.Fatal(tc, r)
		}
	}
}

func TestMakerFillImpossibleAndFreeChase(t *testing.T) {
	for _, tc := range []struct {
		adverse, chase, fill string
		possible, beats      bool
	}{
		{"14", "0", "0", false, false},   // all outcomes tie, including 0/0
		{"14", "8", "1", false, false},   // a certain fill only ties
		{"15", "8", "1", false, false},   // adverse loss exceeds savings
		{"30", "1", "0.5", false, false}, // negative slope denominator
		{"1", "0", "0", true, false},
		{"1", "0", "0.000001", true, true},
	} {
		s := flatMaker()
		s.AdverseSelection, s.MissedChase = dec(tc.adverse), dec(tc.chase)
		s.FillProbability, s.TimeoutRatio = dec(tc.fill), dec(tc.fill)
		rows, err := CompareMakerFill(s)
		if err != nil {
			t.Fatal(err)
		}
		r := rows[3]
		if (r.Breakeven != nil) != tc.possible || r.RestBeatsTaker != tc.beats ||
			tc.possible && !r.Breakeven.Probability.IsZero() {
			t.Fatal(tc, r)
		}
	}
}

func TestMakerFillSpreadCaptureAndFractionalPrecision(t *testing.T) {
	s := MakerScenario{Spread: dec("40"), FillProbability: unit, TimeoutRatio: unit}
	rows, err := CompareMakerFill(s)
	if err != nil {
		t.Fatal(err)
	}
	r := rows[0]
	if r.MakerRest.BPS != dec("-15") || r.MakerRest.USD != dec("-0.3375") || r.TimeoutCross != r.MakerRest {
		t.Fatal(r)
	}
	s.Spread = dec("0.000001")
	s.FillProbability = dec("0.000001")
	rows, err = CompareMakerFill(s)
	if err == nil || rows != nil {
		t.Fatal("timeout fill exceeded full-rest probability")
	}
	s.TimeoutRatio = s.FillProbability
	rows, err = CompareMakerFill(s)
	if err != nil || rows[0].MakerRest.BPS != dec("5.000000499999") ||
		rows[0].MakerRest.USD != dec("0.1125000112499775") {
		t.Fatal(rows, err)
	}
}

func TestMakerFillRejectsInvalidDomains(t *testing.T) {
	for _, change := range []func(*MakerScenario){
		func(s *MakerScenario) { s.Spread = dec("-0.1") },
		func(s *MakerScenario) { s.AdverseSelection = dec("10000.01") },
		func(s *MakerScenario) { s.MissedChase = dec("-1") },
		func(s *MakerScenario) { s.TimeoutChase = dec("1e308") },
		func(s *MakerScenario) { s.FillProbability = dec("1.000001") },
		func(s *MakerScenario) { s.TimeoutRatio = dec("-1") },
		func(s *MakerScenario) { s.FillProbability = unit.Quo(dec("3")) },
		func(s *MakerScenario) { s.TimeoutRatio = dec("0.0000001") },
	} {
		s := flatMaker()
		change(&s)
		if rows, err := CompareMakerFill(s); err == nil || rows != nil {
			t.Fatalf("accepted %+v", s)
		}
	}
}
