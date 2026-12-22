package rules

import (
	"encoding/json"
	"fmt"
	"math/big"
	"slices"
	"strings"
	"testing"
	"time"
)

const example51 = `{"schema":"crypto-rules/v5.1","venue":"alpaca","symbols":["BTC/USD"],"timeframe":"1h","position":"LONG","cash":"zero","feature":"bollinger_reversion","window":5,"band_mult_bps":12000,"top_k":0,"sizing":"rv20","target_vol_bps":25,"stop":"atr_trail","atr_period":4,"atr_mult_bps":15000}`

func TestV51ClosedSchema(t *testing.T) {
	for _, pair := range [][2]string{
		{"BTC", "DOGE"}, {"1h", "5m"}, {"LONG", "SHORT"}, {"rv20", "flat"}, {"atr_trail", "off"},
		{`"window":5`, `"window":null`}, {`"window":5`, `"window":1`}, {`"window":5`, `"window":366`},
		{`"window":5`, `"window":5,"window":5`}, {`"window":5`, `"Window":5`}, {`"top_k":0,`, ""},
		{`"top_k":0`, `"top_k":-0`}, {`"top_k":0`, `"top_k":1`}, {"12000", "0"}, {"15000", "-1"},
		{":25", ":NaN"}, {":25", ":Infinity"}, {":25", ":0"}, {":25", ":1e3"}, {":25", ":true"},
		{"{", `{"unknown":0,`}, {"}", "}{}"}, {"bollinger_reversion", "momentum_rotation"},
	} {
		raw := strings.Replace(example51, pair[0], pair[1], 1)
		if _, err := CompileV51([]byte(raw)); err == nil {
			t.Errorf("accepted %s", raw)
		}
	}
}

func fixture51(i, j int, at time.Time, interval time.Duration) HourV5 {
	phase := (i + 3*j) % 16
	c := 1000 + 10*min(phase, 16-phase)
	if phase == 11 {
		c -= 100
	}
	if phase == 12 {
		c -= 180
	}
	if i == 38 {
		c = 700
	}
	price := func(v int) *big.Rat { return big.NewRat(int64(v), 10) }
	return HourV5{TS: at.Add(-interval), Known: at, Open: price(c), High: price(c + 3), Low: price(c - 3), Close: price(c)}
}

func TestV51Parity(t *testing.T) {
	for _, tf := range []string{"1h", "1d"} {
		for _, feature := range []string{"bollinger_reversion", "keltner_reversion", "momentum_rotation"} {
			var p packet51
			if err := json.Unmarshal([]byte(example51), &p); err != nil {
				t.Fatal(err)
			}
			p.Frame, p.Feature = tf, feature
			if tf == "1d" {
				// ATR warmup can exceed the number of retained closes.
				p.ATR = 27
			}
			if feature == "momentum_rotation" {
				p.Symbols = []string{"AVAX/USD", "BTC/USD", "ETH/USD", "LINK/USD", "LTC/USD", "SOL/USD"}
				p.Band, p.Top = 0, 2
			}
			raw, _ := json.Marshal(p)
			r, err := CompileV51(raw)
			if err != nil {
				t.Fatal(err)
			}
			s := r.NewState()
			var trace [][]AllocationV51
			var active, scaled, stops int
			for i := range 64 {
				at := time.Date(2020, 1, 1, 0, 0, 0, 0, time.UTC).Add(time.Duration(i+1) * r.Interval())
				var frame []HourV5
				for j, symbol := range r.Symbols() {
					b := fixture51(i, j, at, r.Interval())
					b.Symbol = symbol
					frame = append(frame, b)
				}
				slices.Reverse(frame)
				rows, err := s.Observe(frame, at)
				if err != nil {
					t.Fatal(err)
				}
				sum := 0
				for _, row := range rows {
					if row.Weight < 0 || row.Stopped && row.Weight != 0 {
						t.Fatal(row)
					}
					if row.Weight > 0 {
						active++
						if row.Weight < 10000/max(1, p.Top) {
							scaled++
						}
					}
					if row.Stopped {
						stops++
					}
					sum += row.Weight
				}
				if sum > 10000 || i < 20 && sum != 0 {
					t.Fatal(i, sum)
				}
				trace = append(trace, rows)
			}
			if active == 0 || scaled == 0 || stops == 0 {
				t.Fatalf("%s active=%d scaled=%d stops=%d", feature, active, scaled, stops)
			}
			canonical, err := json.Marshal(r)
			if err != nil {
				t.Fatal(err)
			}
			out, err := json.Marshal(trace)
			if err != nil {
				t.Fatal(err)
			}
			fmt.Printf("V51TRACE %s %s\n", canonical, out)
		}
	}
}

func TestV51InvalidFrameDoesNotAdvance(t *testing.T) {
	r, err := CompileV51([]byte(example51))
	if err != nil {
		t.Fatal(err)
	}
	s := r.NewState()
	at := time.Date(2020, 1, 1, 0, 0, 0, 0, time.UTC)
	b := fixture51(0, 0, at, time.Hour)
	b.Symbol = "BTC/USD"
	for _, mutate := range []func(*HourV5){
		func(b *HourV5) { b.Known = at.Add(time.Nanosecond) },
		func(b *HourV5) { b.Known = at.Add(-time.Second) },
		func(b *HourV5) { b.TS = at },
		func(b *HourV5) { b.Low = nil },
		func(b *HourV5) { b.High = big.NewRat(1, 1) },
		func(b *HourV5) { b.Symbol = "LINK/USD" },
	} {
		bad := b
		mutate(&bad)
		if _, err = s.Observe([]HourV5{bad}, at); err == nil {
			t.Fatal("accepted invalid candle")
		}
	}
	if _, err = s.Observe([]HourV5{b}, at); err != nil {
		t.Fatal(err)
	}
	b.Close.SetInt64(0)
	if s.assets[b.Symbol].closes[0].Sign() <= 0 {
		t.Fatal("retained mutable caller input")
	}
	if _, err = s.Observe([]HourV5{b}, at); err == nil {
		t.Fatal("duplicate frame")
	}
	gap := fixture51(2, 0, at.Add(2*time.Hour), time.Hour)
	gap.Symbol = b.Symbol
	if _, err = s.Observe([]HourV5{gap}, gap.Known); err == nil {
		t.Fatal("gap")
	}
}

func TestV51ExactSizing(t *testing.T) {
	h := []*big.Rat{big.NewRat(1, 1)}
	for i := range 20 {
		h = append(h, new(big.Rat).Mul(h[i], big.NewRat(int64(99+2*(i%2)), 100)))
	}
	if got := size51(h, 25); got != 2500 {
		t.Fatal(got)
	}
	for i := range h {
		h[i] = big.NewRat(1, 1)
	}
	if size51(h, 25) != 0 {
		t.Fatal("flat tape received risk")
	}
}

func TestV51RotationTieAndPartialFrame(t *testing.T) {
	var p packet51
	if err := json.Unmarshal([]byte(example51), &p); err != nil {
		t.Fatal(err)
	}
	p.Symbols = []string{"SOL/USD", "LINK/USD", "ETH/USD", "LTC/USD", "BTC/USD", "AVAX/USD"}
	p.Feature, p.Top, p.Band = "momentum_rotation", 2, 0
	raw, _ := json.Marshal(p)
	r, err := CompileV51(raw)
	if err != nil {
		t.Fatal(err)
	}
	if r.Interval() != time.Hour {
		t.Fatalf("hourly fixture compiled with interval %s", r.Interval())
	}
	s := r.NewState()
	start := time.Date(2020, 1, 1, 0, 0, 0, 0, time.UTC)
	for i := range 21 {
		at := start.Add(time.Duration(i+1) * r.Interval())
		price := big.NewRat(int64(100+i), 1)
		var bars []HourV5
		for _, symbol := range p.Symbols {
			bars = append(bars, HourV5{TS: at.Add(-r.Interval()), Known: at, Symbol: symbol, Open: price, High: price, Low: price, Close: price})
		}
		if _, err := s.Observe(bars[:5], at); err == nil {
			t.Fatal("accepted partial universe")
		}
		rows, err := s.Observe(bars, at)
		if err != nil {
			t.Fatal(err)
		}
		if i == 20 {
			if rows[0].Symbol != "AVAX/USD" || rows[1].Symbol != "BTC/USD" || rows[0].Weight != 5000 || rows[1].Weight != 5000 {
				t.Fatal(rows)
			}
			for _, row := range rows[2:] {
				if row.Weight != 0 {
					t.Fatal(rows)
				}
			}
		}
	}
}
