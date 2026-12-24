package barbell500

import (
	"testing"
	"time"

	"gelt/internal/etfshadow"
	"gelt/internal/money"
)

// Synthetic Friday close. Rising closes select GLD and BTC while flat
// opens isolate the two entry charges from market P&L.
func forwardFixture734(t *testing.T, end time.Time, n int) (ForwardETF, Tape) {
	t.Helper()
	dates, err := etfshadow.Sessions(end)
	if err != nil {
		t.Fatal(err)
	}
	e := ForwardETF{Sessions: dates, AsOf: end, Route: Route, Tier3Locked: true, Bars: map[string][]ForwardBar{}}
	for _, s := range funds {
		for i, at := range dates {
			closePrice := money.Int(100)
			if s == "GLD" {
				closePrice = money.Int(int64(100 + i))
			}
			e.Bars[s] = append(e.Bars[s], ForwardBar{At: at, Open: money.Int(100), Close: closePrice})
		}
	}
	c := Tape{Source: "synthetic", Tier3Locked: true, Route: Route, Bars: map[string][][]string{}}
	for i := range n {
		c.Sessions = append(c.Sessions, end.Unix()-int64(n-i)*day)
		c.Bars[pair[0]] = append(c.Bars[pair[0]], []string{"100", money.Int(int64(100 + i)).String()})
		c.Bars[pair[1]] = append(c.Bars[pair[1]], []string{"100", "100"})
	}
	return e, c
}

func TestBarbellForwardCapital(t *testing.T) {
	end := time.Date(2025, 7, 12, 0, 0, 0, 0, time.UTC)
	for _, inverse := range []bool{false, true} {
		e, c := forwardFixture734(t, end, 90)
		f, err := SimulateForward(e, c, inverse)
		bps := int64(15)
		if inverse {
			bps = 25
		}
		etf := capUSD.Quo(money.MustParse("1.0005"))
		spot := capUSD.Mul(money.Int(10000)).Quo(money.Int(10000 + bps))
		want := money.Int(50).Add(etf).Add(spot)
		if err != nil || f.Equity != want || f.MaxDDPct != money.Int(500).Sub(want).Quo(money.Int(5)) ||
			f.Reserve != money.Int(50) || f.ETFCap != capUSD || f.CryptoCap != capUSD || f.AsOf != end ||
			f.State != "active" || f.BreakerTrips != 0 || f.ETFHeld != "GLD" || f.CryptoHeld != pair[0] {
			t.Fatalf("inverse=%t got %+v %v want %s", inverse, f, err, want)
		}
		// A revised last close cannot affect today's open or its signal.
		e.Bars["GLD"][len(e.Bars["GLD"])-1].Close = one
		c.Bars[pair[0]][89][1] = "1"
		if got, err := SimulateForward(e, c, inverse); err != nil || got != f {
			t.Fatalf("lookahead: %+v %v", got, err)
		}
	}
}

func TestBarbellForwardLatchAcrossClosure(t *testing.T) {
	// A Saturday crypto gap latches the combined breaker. A recovered
	// Sunday open can sell crypto only. Monday finally unwinds the ETF.
	for _, inverse := range []bool{false, true} {
		for extra := 1; extra <= 4; extra++ {
			end := time.Date(2025, 7, 12+extra, 0, 0, 0, 0, time.UTC)
			e, c := forwardFixture734(t, end, 90+extra)
			c.Bars[pair[0]][90][0] = "60"
			got, err := SimulateForward(e, c, inverse)
			if err != nil || got.State != "breaker_halted" || got.BreakerTrips != 1 || got.MaxDDPct.Cmp(money.Int(15)) < 0 ||
				(got.CryptoHeld != "") != (extra == 1) || (got.ETFHeld != "") != (extra < 3) || got.Reserve != money.Int(50) {
				t.Fatalf("day %d inverse=%t: %+v %v", extra, inverse, got, err)
			}
		}
	}
}

func TestBarbellForwardWarmupAndRefusals(t *testing.T) {
	end := time.Date(2025, 7, 12, 0, 0, 0, 0, time.UTC)
	for _, counts := range [][2]int{{1, 1}, {59, 90}, {120, 54}, {60, 55}} {
		e, c := forwardFixture734(t, end, counts[1])
		for s, rows := range e.Bars {
			e.Bars[s] = rows[len(rows)-counts[0]:]
		}
		got, err := SimulateForward(e, c, true)
		want := "warmup"
		if counts[0] >= 60 && counts[1] >= 55 {
			want = "active"
		}
		if err != nil || got.State != want || got.Equity != money.Int(500) || got.BarsProcessed != counts[1] || got.ETFHeld != "" || got.CryptoHeld != "" {
			t.Fatalf("counts %v: %+v %v", counts, got, err)
		}
	}
	for name, mutate := range map[string]func(*ForwardETF, *Tape){
		"crypto missing":   func(_ *ForwardETF, c *Tape) { c.Sessions = nil },
		"crypto duplicate": func(_ *ForwardETF, c *Tape) { c.Sessions[5] = c.Sessions[4] },
		"crypto reversed":  func(_ *ForwardETF, c *Tape) { c.Sessions[4], c.Sessions[5] = c.Sessions[5], c.Sessions[4] },
		"crypto gap":       func(_ *ForwardETF, c *Tape) { c.Sessions[0] -= day },
		"crypto invalid":   func(_ *ForwardETF, c *Tape) { c.Bars[pair[1]][5][1] = "0" },
		"ETF invalid":      func(e *ForwardETF, _ *Tape) { e.Bars["GLD"][1].Open = money.Int(-1) },
		"ETF duplicate":    func(e *ForwardETF, _ *Tape) { e.Bars["SPY"][4].At = e.Bars["SPY"][3].At },
		"ETF missing":      func(e *ForwardETF, _ *Tape) { delete(e.Bars, "TLT") },
		"ETF gap": func(e *ForwardETF, _ *Tape) {
			for s, r := range e.Bars {
				e.Bars[s] = append(r[:60], r[61:]...)
			}
		},
		"ETF stale": func(e *ForwardETF, _ *Tape) {
			e.AsOf = e.AsOf.AddDate(0, 0, -1)
			for s, r := range e.Bars {
				e.Bars[s] = r[:len(r)-1]
			}
		},
		"unlock": func(e *ForwardETF, _ *Tape) { e.Tier3Locked = false },
	} {
		t.Run(name, func(t *testing.T) {
			e, c := forwardFixture734(t, end, 90)
			mutate(&e, &c)
			if f, err := SimulateForward(e, c, false); err == nil || f != (Forward{}) {
				t.Fatalf("accepted invalid input %+v", f)
			}
		})
	}
}

func TestBarbellForwardBelowMinimum(t *testing.T) {
	for _, inverse := range []bool{false, true} {
		// On Saturday BTC gaps below the sale minimum. It stays below
		// through Monday, when the ETF can liquidate independently.
		for extra := 3; extra <= 4; extra++ {
			end := time.Date(2025, 7, 12+extra, 0, 0, 0, 0, time.UTC)
			e, c := forwardFixture734(t, end, 90+extra)
			for i := 90; i < 93; i++ {
				c.Bars[pair[0]][i] = []string{"1", "1"}
			}
			got, err := SimulateForward(e, c, inverse)
			if err != nil || got.State != "breaker_halted" || got.BreakerTrips != 1 || got.ETFHeld != "" {
				t.Fatalf("day %d inverse=%t: %+v %v", extra, inverse, got, err)
			}
			cryptoRate := money.MustParse("1.0015")
			if inverse {
				cryptoRate = money.MustParse("1.0025")
			}
			units := capUSD.Quo(cryptoRate).Quo(money.Int(100))
			etfProceeds := capUSD.Quo(money.MustParse("1.0005")).Mul(money.MustParse("0.9995"))
			expected := money.Int(50).Add(etfProceeds)
			held := pair[0]
			if extra == 3 {
				expected = expected.Add(units)
			} else {
				// Tuesday's recovered open permits the deferred sale.
				expected = expected.Add(units.Mul(money.Int(100)).Mul(money.MustParse("0.9975")))
				held = ""
			}
			if got.CryptoHeld != held || got.Equity != expected {
				t.Fatalf("day %d inverse=%t held=%q equity=%s want %q %s", extra, inverse, got.CryptoHeld, got.Equity, held, expected)
			}
		}
	}
}
