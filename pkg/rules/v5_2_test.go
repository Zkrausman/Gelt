package rules

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"math/big"
	"os"
	"slices"
	"strings"
	"testing"
	"time"
)

var universe52 = []string{"AVAX/USD", "BTC/USD", "ETH/USD", "LINK/USD", "LTC/USD", "SOL/USD"}

type vector52 struct {
	Packet     json.RawMessage
	Index      int
	Allocation []AllocationV52
	Digest     string `json:"trace_sha256"`
}

func vectors52(t *testing.T) []vector52 {
	t.Helper()
	data, err := os.ReadFile("../../testdata/wire_contracts.json")
	if err != nil {
		t.Fatal(err)
	}
	var corpus struct {
		Cases []vector52 `json:"v5_2"`
	}
	if err := json.Unmarshal(data, &corpus); err != nil || len(corpus.Cases) != 12 {
		t.Fatal(err, len(corpus.Cases))
	}
	return corpus.Cases
}

func invented52(r V52, i int) ([]HourV5, time.Time) {
	ts := time.Unix(1577836800, 0).UTC().Add(time.Duration(i) * r.Interval())
	at := ts.Add(r.Interval())
	var bars []HourV5
	for _, s := range r.Symbols() {
		j := slices.Index(universe52, s)
		c := 1000 + (j+1)*i + (7*i+3*j)%11
		switch i {
		case 30, 46:
			c += 40 + 12*j
		case 31, 47:
			c -= 150 + 22*j
		case 37, 53:
			if j%2 != 0 {
				c -= 90
			}
		}
		price := func(x int) *big.Rat { return big.NewRat(int64(x), 1) }
		bars = append(bars, HourV5{Symbol: s, TS: ts, Known: at, Open: price(c), High: price(c + 2), Low: price(c - 2), Close: price(c)})
	}
	slices.Reverse(bars)
	return bars, at
}

func TestV52Parity(t *testing.T) {
	for _, tc := range vectors52(t) {
		r, err := CompileV52(tc.Packet)
		if err != nil {
			t.Fatal(err)
		}
		packet, err := json.Marshal(r)
		if err != nil || !bytes.Equal(packet, tc.Packet) {
			t.Fatal("noncanonical packet", err, string(packet))
		}
		state := r.NewState()
		var trace [][]AllocationV52
		active, stops := 0, 0
		for i := range 64 {
			row, err := state.Observe(invented52(r, i))
			if err != nil {
				t.Fatal(err)
			}
			total, legs := 0, 0
			for j, a := range row {
				if a.Weight < 0 || j > 0 && row[j-1].Symbol >= a.Symbol {
					t.Fatal(row)
				}
				if a.Stopped {
					stops++
				}
				if a.Weight > 0 {
					if a.Stopped || i < max(20, r.p.Window, r.p.ATR-1) {
						t.Fatal("premature or stopped allocation", i, a)
					}
					legs++
					active++
				}
				total += a.Weight
			}
			if total > 10000 || r.p.Feature == pairs52 && legs > 1 || r.p.Feature == regime52 && legs > r.p.Top {
				t.Fatal(row)
			}
			trace = append(trace, row)
		}
		raw, err := json.Marshal(trace)
		if err != nil || active == 0 || stops == 0 || fmt.Sprintf("%x", sha256.Sum256(raw)) != tc.Digest || !slices.Equal(trace[tc.Index], tc.Allocation) {
			t.Fatal("golden mismatch", string(packet), err)
		}
		fmt.Printf("V52TRACE %s %s\n", packet, raw)
	}
}

func TestV52Closed(t *testing.T) {
	for _, tc := range vectors52(t) {
		var p packet52
		if err := json.Unmarshal(tc.Packet, &p); err != nil {
			t.Fatal(err)
		}
		reject := func(bad packet52) {
			t.Helper()
			raw, err := json.Marshal(bad)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := CompileV52(raw); err == nil {
				t.Fatal("accepted", string(raw))
			}
		}
		for _, syms := range [][]string{nil, {}, {"BTC/USD", "BTC/USD"}, {"DOGE/USD"}} {
			q := p
			q.Symbols = syms
			reject(q)
		}
		if p.Feature == pairs52 {
			for _, n := range []int{1, 3} {
				q := p
				q.Symbols = universe52[:n]
				reject(q)
			}
		}
		for _, change := range [][2]string{{p.Frame, "5m"}, {"LONG", "SHORT"}, {`"window":5`, `"window":5.0`}, {`"window":5`, `"window":null`}, {`"window":5`, `"window":5,"window":2`}, {`"window":5`, `"Window":5`}, {`"window":5`, `"window":366`}, {`"window":5`, `"extra":5`}} {
			raw := strings.Replace(string(tc.Packet), change[0], change[1], 1)
			if _, err := CompileV52([]byte(raw)); err == nil {
				t.Fatal("accepted", raw)
			}
		}
		slices.Reverse(p.Symbols)
		reversed, err := json.Marshal(p)
		if err != nil {
			t.Fatal(err)
		}
		r, err := CompileV52(reversed)
		if err != nil {
			t.Fatal(err)
		}
		canonical, err := json.Marshal(r)
		if err != nil || bytes.Equal(tc.Packet, canonical) == (p.Feature == pairs52) {
			t.Fatal("order", string(canonical))
		}
	}
}

func TestV52AtomicFrame(t *testing.T) {
	r, err := CompileV52(vectors52(t)[0].Packet)
	if err != nil {
		t.Fatal(err)
	}
	s, control := r.NewState(), r.NewState()
	for i := range 32 {
		bars, at := invented52(r, i)
		for _, mutate := range []func(*HourV5){
			func(b *HourV5) { b.Known = at.Add(time.Nanosecond) },
			func(b *HourV5) { b.Known = at.Add(-time.Second) },
			func(b *HourV5) { b.Symbol = bars[0].Symbol },
			func(b *HourV5) { b.Low = nil },
			func(b *HourV5) { b.TS = at },
			func(b *HourV5) { b.High = big.NewRat(1, 1) },
		} {
			bad := slices.Clone(bars)
			mutate(&bad[len(bad)-1])
			if _, err := s.Observe(bad, at); err == nil {
				t.Fatal("invalid frame")
			}
		}
		if _, err := s.Observe(bars[1:], at); err == nil {
			t.Fatal("partial frame")
		}
		if i > 0 {
			if _, err := s.Observe(invented52(r, i+1)); err == nil {
				t.Fatal("gap")
			}
		}
		got, err := s.Observe(bars, at)
		want, e := control.Observe(invented52(r, i))
		if err != nil || e != nil || !slices.Equal(got, want) {
			t.Fatal("non-atomic", i, err, e)
		}
		if _, err := s.Observe(bars, at); err == nil {
			t.Fatal("duplicate")
		}
		for _, b := range bars {
			b.Close.SetInt64(0)
			b.High.SetInt64(0)
		}
	}
}

func TestV52RegimeAndTie(t *testing.T) {
	r, err := CompileV52(vectors52(t)[0].Packet)
	if err != nil {
		t.Fatal(err)
	}
	run := func(cap, trend int) []AllocationV52 {
		rule := r
		rule.p.Cap = cap
		state := rule.NewState()
		var result []AllocationV52
		for i := range 21 {
			bars, at := invented52(rule, i)
			for j, b := range bars {
				c := int64(100)
				if i == 20 {
					c = 120
					if b.Symbol == "BTC/USD" || b.Symbol == "ETH/USD" {
						c = int64(100 + trend)
					}
				}
				x := big.NewRat(c, 1)
				bars[j].Open, bars[j].High, bars[j].Low, bars[j].Close = x, x, x, x
			}
			row, err := state.Observe(bars, at)
			if err != nil {
				t.Fatal(err)
			}
			result = row
		}
		return result
	}
	row := run(500, 10)
	if row[0].Weight == 0 || row[3].Weight == 0 || row[4].Weight != 0 || row[5].Weight != 0 {
		t.Fatal("lexical tie", row)
	}
	for _, flat := range [][]AllocationV52{run(1, 10), run(500, -10), run(500, 0)} {
		for _, a := range flat {
			if a.Weight != 0 {
				t.Fatal("gate failed", flat)
			}
		}
	}
}
