package barbell500

import (
	"math/big"
	"slices"
	"testing"
	"time"

	"gelt/internal/money"
)

func TestSkew252ExactMoments(t *testing.T) {
	t.Parallel()
	rows := make([]bar, 254)
	for j := range rows {
		rows[j].close = money.Int(100)
	}
	rows[253].close = money.Int(99999)
	if skew252Score(rows, 253) != nil {
		t.Fatal("flat gain or current close made an eligible candidate")
	}
	rows[252].close = money.MustParse("100.000000000000000001")
	// One positive return among 251 zeros has signed squared skew
	// (n-2)^2/(n-1), independent of its magnitude.
	if skew252Score(rows, 252) != nil || skew252Score(rows, 253).Cmp(big.NewRat(62500, 251)) != 0 {
		t.Fatal("wrong warmup, moment normalization or exact gain boundary")
	}
	rows[0].close = money.Int(200)
	if skew252Score(rows, 253).Sign() >= 0 {
		t.Fatal("oldest return or sign lost")
	}
	rows[132].close = rows[252].close
	if skew252Score(rows, 253) != nil {
		t.Fatal("accepted zero 120-session gain")
	}
	// A geometric sequence has positive gain but zero variance.
	for j := 1; j <= 252; j++ {
		rows[j].close = rows[j-1].close.Mul(money.Int(2))
	}
	if skew252Score(rows, 253) != nil {
		t.Fatal("accepted constant returns")
	}
	// 126 equal rises and 126 zeros are symmetric.
	for j := 1; j <= 252; j++ {
		rows[j].close = rows[j-1].close.Mul(money.Int(int64(1 + j%2)))
	}
	if got := skew252Score(rows, 253); got == nil || got.Sign() != 0 {
		t.Fatal("zero skew with positive variance must remain eligible")
	}
}

func TestSkew252LowestAndTies(t *testing.T) {
	t.Parallel()
	p := panel{rows: map[string][]bar{}}
	for _, sym := range funds {
		rows := make([]bar, 253)
		for j := range rows {
			rows[j].close = money.Int(100)
		}
		rows[252].close = money.Int(101)
		p.rows[sym] = rows
	}
	p.rows["SPY"][0].close = money.Int(500)
	if skew252Winner(p, 253) != "GLD" {
		t.Fatal("SPY or lexical tie")
	}
	p.rows["XLE"][0].close = money.Int(150)
	if skew252Winner(p, 253) != "XLE" {
		t.Fatal("negative skew must outrank positive skew")
	}
	p.rows["QQQ"][0].close = money.MustParse("150.000000000000000001")
	if skew252Winner(p, 253) != "QQQ" {
		t.Fatal("more negative skew must win")
	}
	p.rows["XLE"][0].close = money.MustParse("150.000000000000000002")
	if skew252Winner(p, 253) != "XLE" {
		t.Fatal("rounded an exact difference to a lexical tie")
	}
}

func TestSkew252MonthBoundaries(t *testing.T) {
	t.Parallel()
	e := synthetic(false)
	calls := map[int]int{}
	plan := monthlyPlan(panel{}, e.Sessions, start, end-day, func(_ panel, i int) string {
		when := time.Unix(e.Sessions[i], 0).UTC()
		calls[when.Year()]++
		if when.Month() == time.April {
			return "SMH"
		}
		return ""
	})
	if calls[2023] != 9 || calls[2024] != 12 || calls[2025] != 9 || len(calls) != 3 {
		t.Fatalf("scheduled opens %v", calls)
	}
	for i, ts := range e.Sessions {
		when := time.Unix(ts, 0).UTC()
		if (plan[i] == "SMH") != (ts >= start && when.Month() == time.April) {
			t.Fatalf("target not carried through month at %s", when)
		}
	}
}

func skewFixture() (Tape, Tape, int) {
	e, c := synthetic(false), synthetic(true)
	i := slices.Index(e.Sessions, time.Date(2023, 4, 3, 0, 0, 0, 0, time.UTC).Unix())
	e.Bars["GLD"][i-1][1] = "110" // Friday, March 31
	e.Bars["GLD"][i+1][0] = "50"
	c.Bars["BTC/USD"][57][0] = "110"
	return e, c, i
}

func TestSkew252MonthlyBreaker(t *testing.T) {
	t.Parallel()
	e, c, i := skewFixture()
	for _, run := range []replayFunc{ReplayWithSkew252Fixed, ReplayWithSkew252InvVol} {
		res, err := run(e, c, EnforceBreaker)
		if err != nil || len(res.Runs) != 3 || !res.Tier3Locked || res.Route != Route {
			t.Fatal("replay failed", err)
		}
		for _, r := range res.Runs {
			if !r.Halted || !slices.Equal(r.Hard, []string{"2023-04-04"}) || !slices.Equal(r.Peak, r.Hard) ||
				r.Flattened["GLD"] != "2023-04-05" || r.Sides != [2]int{2, 0} || r.Dust != 0 {
				t.Fatalf("expected next-open liquidation before next rebalance: %+v", r)
			}
		}
		if _, err := run(e, c, Mode(2)); err == nil {
			t.Fatal("accepted invalid mode")
		}
		bad := c
		bad.Source = "alpaca"
		if _, err := run(e, bad, Audit); err == nil {
			t.Fatal("accepted mixed data sources")
		}
	}
	// A reversal of the gain immediately after entry cannot change
	// the target. Audit must hold until the first May open.
	may := slices.Index(e.Sessions, time.Date(2023, 5, 1, 0, 0, 0, 0, time.UTC).Unix())
	e.Bars["GLD"][may][0] = "120"
	e.Bars["GLD"][i][1] = "90"
	res, err := ReplayWithSkew252Fixed(e, c, Audit)
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range res.Runs {
		f := money.Int(5 * r.Stress).Quo(money.Int(10000))
		fees := capUSD.Quo(one.Add(f)).Mul(money.MustParse("2.2")).Mul(f)
		if r.Halted || r.Sides[0] != 2 || r.Fees[0] != fees || r.Sides[1] == 0 || len(r.Hard) != 1 {
			t.Fatalf("monthly hold or VolCap mismatch: %+v", r)
		}
	}
}
