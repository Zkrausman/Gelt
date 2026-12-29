package barbell500

import (
	"slices"
	"testing"
	"time"

	"gelt/internal/money"
)

func synthetic(spot bool) Tape {
	t := Tape{Tier3Locked: true, Route: Route, Source: "synthetic", Bars: map[string][][]string{}}
	first, symbols := int64(1609718400), funds
	if spot {
		first, symbols = start, pair
	}
	for ts := first; ts < end; ts += day {
		wd := time.Unix(ts, 0).UTC().Weekday()
		if !spot && (wd == time.Saturday || wd == time.Sunday) {
			continue
		}
		t.Sessions = append(t.Sessions, ts)
		for _, s := range symbols {
			t.Bars[s] = append(t.Bars[s], []string{"100", "100"})
		}
	}
	if spot {
		t.Bars["BTC/USD"][55][1] = "105"
		t.Bars["ETH/USD"][55][1] = "105"
		t.Bars["BTC/USD"][56][1] = "99"
		t.Bars["BTC/USD"][57][0] = "70"
		n := len(t.Sessions)
		t.Bars["ETH/USD"][n-3][1] = "120"
		t.Bars["ETH/USD"][n-1][0] = "125"
	} else {
		i := slices.Index(t.Sessions, int64(start+day))
		t.Bars["GLD"][i-1][1] = "110"
		t.Bars["QQQ"][i-1][1] = "110"
		t.Bars["SPY"][i-1][1] = "900"
		t.Bars["GLD"][i+1][0] = "50"
		t.Bars["QQQ"][i+4][1] = "120"
		t.Bars["QQQ"][i+10][0] = "117.125"
	}
	return t
}

func TestBatch9Parity(t *testing.T) {
	t.Parallel()
	// Fraction outputs from frozen.sleeve and frozen.audit on fixture().
	want := [][4]string{
		{"29033031212739533/57116757504032", "3003/13340", "6673863/14236448", "46686825/32096072"},
		{"16329188323451797/32256704768288", "4509/20020", "30031767/32064032", "23331825/8048072"},
		{"37319599865869651/74024197927904", "9027/40060", "180186903/128384288", "19988775/4612664"},
	}
	r, err := Replay(synthetic(false), synthetic(true))
	if err != nil || !r.Tier3Locked || r.Route != Route || r.MinHoldSessions != 1 || len(r.Runs) != 3 {
		t.Fatal(err)
	}
	for i, v := range r.Runs {
		got := [4]string{v.Final.String(), v.MaxDD.String(), v.Fees[0].String(), v.Fees[1].String()}
		if got != want[i] || v.Stress != int64(i+1) || v.Sides != [2]int{4, 4} || v.Switches != [2]int{3, 4} ||
			!slices.Equal(v.Hard, []string{"2023-03-07"}) || !slices.Equal(v.Peak, v.Hard) || v.Dust != 0 {
			t.Fatalf("tier %d: %+v", i+1, v)
		}
	}
}

func TestAuditEpisodes(t *testing.T) {
	t.Parallel()
	var a audit
	for i, n := range []int64{500, 425, 420, 600, 510, 425, 500} {
		if err := a.record(start+int64(i)*day, money.Int(n)); err != nil {
			t.Fatal(err)
		}
	}
	if !slices.Equal(a.Hard, []string{"2023-03-06", "2023-03-10"}) ||
		!slices.Equal(a.Peak, []string{"2023-03-06", "2023-03-09"}) || a.MaxDD.String() != "7/24" {
		t.Fatal(a)
	}
}

func TestEntryAndExitBoundaries(t *testing.T) {
	t.Parallel()
	p, err := parse(synthetic(true), true)
	if err != nil {
		t.Fatal(err)
	}
	for _, delta := range []int64{-1, 0} {
		b := book(p, 1)
		b.cash = b.floor.Mul(one.Add(b.buy)).Add(money.Int(delta))
		if b.step(start+56*day, false) != nil || (b.held == "BTC/USD") != (delta == 0) {
			t.Fatal("entry floor after fees")
		}
	}
	for _, gross := range []int64{9, 10} {
		b := book(p, 1)
		b.held = "BTC/USD"
		b.units = money.Int(gross).Quo(money.Int(70))
		b.entered = 57
		if b.step(start+57*day, false) == nil {
			t.Fatal("same-session exit")
		}
		b.entered = 56
		if (b.step(start+57*day, false) == nil) != (gross == 10) {
			t.Fatal("exit floor")
		}
	}
	e, c := synthetic(false), synthetic(true)
	c.Bars["BTC/USD"][57][0] = "1"
	if r, err := Replay(e, c); err == nil || len(r.Runs) != 0 {
		t.Fatal("published stranded exit")
	}
}

func TestRejectInvalidPanels(t *testing.T) {
	t.Parallel()
	for _, mutate := range []func(*Tape){
		func(c *Tape) { c.Tier3Locked = false },
		func(c *Tape) { c.Route = "other" },
		func(c *Tape) { c.Source = "coinbase" },
		func(c *Tape) { c.Sessions[1] = c.Sessions[0] },
		func(c *Tape) { c.Sessions[len(c.Sessions)-1] = end },
		func(c *Tape) { delete(c.Bars, "ETH/USD") },
		func(c *Tape) { c.Bars["BTC/USD"] = c.Bars["BTC/USD"][1:] },
		func(c *Tape) { c.Bars["BTC/USD"][1] = []string{"1", "2", "3"} },
		func(c *Tape) { c.Bars["BTC/USD"][1][0] = "0" },
		func(c *Tape) { c.Bars["BTC/USD"][1][1] = "1e9" },
	} {
		c := synthetic(true)
		mutate(&c)
		if _, err := parse(c, true); err == nil && c.Source == "synthetic" {
			t.Fatal("accepted invalid panel")
		}
		if c.Source != "synthetic" {
			if _, err := Replay(synthetic(false), c); err == nil {
				t.Fatal("mixed sources")
			}
		}
	}
}
