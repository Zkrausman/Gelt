package barbell500

import (
	"encoding/json"
	"slices"
	"testing"

	"gelt/internal/money"
)

func TestCrisisHoldAndFees(t *testing.T) {
	t.Parallel()
	p := panel{index: map[int64]int{}, rows: map[string][]bar{}}
	dates := []int64{start, start + day, start + 2*day, start + 3*day}
	for j := 1; j < len(dates); j++ {
		p.index[dates[j]] = j - 1
		for _, s := range crisisFunds {
			v := money.Int(100)
			if j > 1 && s == "GLD" {
				v = money.Int(120)
			}
			p.rows[s] = append(p.rows[s], bar{v, v})
		}
	}
	for _, tier := range []int64{1, 2} {
		got, err := crisisHold(p, dates, crisisRules[4], tier)
		rate := money.Int(5 * tier).Quo(money.Int(10000))
		gross := capUSD.Quo(one.Add(rate))
		sell := gross.Mul(money.MustParse("1.1"))
		fees := gross.Add(sell).Mul(rate)
		final := money.Int(275).Add(sell.Mul(one.Sub(rate)))
		if err != nil || got.account.Final != final || got.account.Fees != fees || got.account.Sides != 4 || got.account.Trips != 0 ||
			got.marks[0] != money.Int(500) || got.marks[1] != money.Int(275).Add(gross) || got.marks[2] != money.Int(275).Add(sell) {
			t.Fatal(tier, got, err)
		}
	}
	if _, err := crisisHold(p, append(dates, end), crisisRules[0], 1); err == nil {
		t.Fatal("accepted cutoff")
	}
	if _, err := crisisHold(p, dates[:1], crisisRules[0], 1); err == nil {
		t.Fatal("unfunded window")
	}
}

func TestCrisisHaltAndReset(t *testing.T) {
	t.Parallel()
	p := panel{index: map[int64]int{}, rows: map[string][]bar{}}
	var dates []int64
	for i, v := range []int64{100, 60, 55, 70, 200} {
		ts := int64(bearStart + i*day)
		dates = append(dates, ts)
		p.index[ts] = i
		p.rows["GLD"] = append(p.rows["GLD"], bar{money.Int(v), one})
	}
	got, err := crisisHold(p, dates, crisisRules[0], 2)
	if err != nil || got.account.Trips != 1 || got.account.Sides != 2 || got.marks[1].Cmp(money.Int(425)) > 0 ||
		got.marks[1] == got.marks[2] || got.marks[2] != got.marks[4] {
		t.Fatal(got, err)
	}
	fresh, err := crisisHold(p, dates[2:], crisisRules[0], 2)
	if err != nil || fresh.account.Trips != 0 || fresh.account.Net.Sign() <= 0 {
		t.Fatal(fresh, err)
	}
	p.rows["GLD"][2].open = one
	if _, err = crisisHold(p, dates, crisisRules[0], 2); err == nil {
		t.Fatal("accepted subminimum liquidation")
	}
}

func TestCrisisStrictDates(t *testing.T) {
	t.Parallel()
	ts := []int64{end - day}
	const valid = `{"bars":[{"c":"1","h":"1","l":"1","o":"1","ts":1757462400,"v":"1"}],"symbol":"GLD","venue":"alpaca-etf"}`
	if _, err := crisisSeries([]byte(valid), "GLD", ts); err != nil {
		t.Fatal(err)
	}
	if _, err := crisisSeries([]byte(valid), "GLD", []int64{end - 2*day}); err == nil {
		t.Fatal("accepted a pre-cutoff bar on the wrong session")
	}
	for _, bad := range []string{
		`{"bars":[{"c":"1","h":"1","l":"1","o":"1","ts":1757548800,"v":"1"}],"symbol":"GLD","venue":"alpaca-etf"}`,
		`{"bars":[{"c":"1","h":"1","l":"1","o":"1","ts":1757548800,"ts":1757462400,"v":"1"}],"symbol":"GLD","venue":"alpaca-etf"}`,
		`{"bars":[{"c":"1","h":"1","l":"1","o":"2","ts":1757462400,"v":"1"}],"symbol":"GLD","venue":"alpaca-etf"}`,
		`{"bars":[],"symbol":"GLD","venue":"alpaca-etf"}`,
	} {
		if _, err := crisisSeries([]byte(bad), "GLD", ts); err == nil {
			t.Fatal(bad)
		}
	}
	for _, bad := range [][]int64{nil, {end}, {end - day, end - day}, {end - day - 1, end - day}, {end - day, end - 2*day, end - day}} {
		if crisisCalendar(bad) {
			t.Fatal(bad)
		}
	}
	if !crisisCalendar(ts) {
		t.Fatal("last legal day")
	}
	if _, err := crisisManifest([]byte(`{"manifest":{"holdout_materialized":true}}`)); err == nil {
		t.Fatal("untrusted envelope")
	}
	if _, err := CrisisConvexityScreen("/tmp/unknown", "/tmp/gelt-trainval-123456/macro.json", "bad", "bad"); err == nil {
		t.Fatal("input aliases")
	}
}

func TestCrisisCorrelationAndLocalDSR(t *testing.T) {
	t.Parallel()
	var x, y []money.Decimal
	for i, v := range []int64{7, 18, 5, 1, 1} {
		a := money.Int(0)
		if i == 0 {
			a = one
		}
		x = append(x, a, money.Int(0).Sub(a))
		y = append(y, money.Int(v), money.Int(-v))
	}
	if d, ok := washoutPearson(x, y); d == nil || *d != "0.350000000" || ok {
		t.Fatal(d, ok)
	}
	y[0] = y[0].Sub(money.MustParse("0.000000000000000000001"))
	if _, ok := washoutPearson(x, y); !ok {
		t.Fatal("rounded gate")
	}
	path := crisisStats([]money.Decimal{money.Int(500), money.Int(490), money.Int(480), money.Int(495), money.Int(500)}, Run{})
	if c := crisisCompare(path, path); c.Pass || c.Returns.Days != 3 || c.Depth == nil || *c.Depth != "1.000000000" {
		t.Fatal(c)
	}
	if c := crisisCompare(crisisSeriesStats{}, crisisSeriesStats{}); c.Pass || c.Depth != nil {
		t.Fatal(c)
	}
	a := crisisMoment([]money.Decimal{one, money.Int(2), money.Int(-3), money.Int(4), money.Int(-1), money.Int(2)})
	b := crisisMoment([]money.Decimal{money.Int(0), money.Int(0), one, money.Int(0), money.Int(0), money.Int(-2)})
	flat := crisisMoment([]money.Decimal{one, one, one, one, one, one})
	// Independently evaluated with research.portfolio.orthogonal_gate.
	got := crisisDSR([]*crisisMoments{a, b, flat, a, b, flat}, 6)
	if flat != nil || got[2] != nil || got[0] == nil || *got[0] != "0.305103989" || got[1] == nil || *got[1] != "0.033389204" {
		t.Fatal(got)
	}
}

func TestCrisisBearMatchesFrozenControl(t *testing.T) {
	t.Parallel()
	e, _ := conjunctionFixture()
	i := slices.Index(e.Sessions, int64(bearStart+2*day))
	if i < 200 {
		t.Fatal("need synthetic bear history")
	}
	e.Bars["GLD"][i-1][1] = "110"
	e.Bars["GLD"][i+1][0] = "103"
	p, err := parse(e, false)
	if err != nil {
		t.Fatal(err)
	}
	plan := planDefense(p, e.Sessions, cappedCore)
	want, err := plan.bear(p, e.Sessions)
	if err != nil {
		t.Fatal(err)
	}
	first, _ := slices.BinarySearch(e.Sessions, int64(bearStart))
	until, _ := slices.BinarySearch(e.Sessions, int64(bearEnd))
	for k, tier := range want.Tiers[:2] {
		got, err := crisisBear(coreStudy{e: p, sessions: e.Sessions}, plan, first, until, int64(k+1))
		if err != nil || got.account.Final != tier.Final || got.account.MaxDD != tier.MaxDD || got.account.Sides == 0 || got.account.Fees != tier.Fees[0] {
			t.Fatal(k, got.account, tier, err)
		}
	}
}

func TestCrisisWirePreservesExactAmounts(t *testing.T) {
	t.Parallel()
	a := crisisAccount{Final: money.Int(500), Net: money.Int(-1).Quo(money.Int(3)), Fees: money.Int(3).Quo(money.Int(13340))}
	for _, item := range []any{a, crisisResult{crisisAccount: a}} {
		data, err := json.Marshal(item)
		if err != nil {
			t.Fatal(err)
		}
		var row struct {
			Final money.WireDecimal    `json:"final_equity"`
			Net   money.WireDecimal    `json:"net_return"`
			DD    money.WireDecimal    `json:"max_dd"`
			Fees  money.WireDecimal    `json:"fees_usd"`
			Exact map[string][2]string `json:"exact"`
		}
		if err := json.Unmarshal(data, &row); err != nil {
			t.Fatal(err)
		}
		if row.Final.String() != "500.000000000000000000" || row.Net.String() != "-0.333333333333333333" ||
			row.DD.String() != "0.000000000000000000" || row.Fees.String() != a.Fees.Fixed(18) ||
			row.Exact["net_return"] != [2]string{"-1", "3"} || row.Exact["fees_usd"] != [2]string{"3", "13340"} ||
			row.Exact["final_equity"] != [2]string{"500", "1"} || row.Exact["max_dd"] != [2]string{"0", "1"} {
			t.Fatal(string(data))
		}
	}
}
