package rules

import (
	"encoding/json"
	"math/big"
	"strings"
	"testing"
	"time"
)

const hourlyV5 = `{"schema":"crypto-rules/v5","venue":"alpaca","symbol":"BTC/USD","timeframe":"1h","position":"LONG","cash":"zero","min_hold_hours":3,"cooldown_hours":6,"session_utc_start":0,"session_utc_end":0,"atr_period":14,"atr_trail_mult_bps":25000,"signals":[{"kind":"sma_cross","n":3,"m":8},{"kind":"ema_cross","n":4,"m":10},{"kind":"donchian_channel","n":5,"m":3},{"kind":"atr_breakout","n":5,"m":2500},{"kind":"rsi14","n":30,"m":70}]}`

func TestV5Closed(t *testing.T) {
	for _, pair := range [][2]string{
		{"1h", "1d"}, {"LONG", "SHORT"}, {"v5", "v4"}, {"BTC", "DOGE"}, {"alpaca", "other"}, {"zero", "other"},
		{`"cash"`, `"extra":1,"cash"`}, {`"cash":"zero",`, ""}, {`"cash"`, `"cash":"zero","cash"`},
		{`hours":3`, `hours":-1`}, {`hours":6`, `hours":-1`}, {`start":0`, `start":null`}, {`end":0`, `end":24`},
		{`period":14`, `period":5`}, {`period":14`, `period":0`}, {"25000", "4999"}, {"25000", "100001"},
		{"sma_cross", "sma"}, {`"n":3`, `"n":null`}, {`"n":3`, `"n":3,"x":0`},
	} {
		if _, err := CompileV5([]byte(strings.Replace(hourlyV5, pair[0], pair[1], 1))); err == nil {
			t.Errorf("accepted %v", pair)
		}
	}
}

func hourTapeV5() ([]HourV5, time.Time) {
	ts := time.Date(2025, 1, 1, 0, 0, 0, 0, time.UTC)
	bars := make([]HourV5, 200)
	for i := range bars {
		phase := int64(i % 32)
		c := 1000 + 10*min(phase, 32-phase)
		if phase == 17 {
			c -= 50
		}
		o := c - 3 + int64(i%7)
		bars[i] = HourV5{"BTC/USD", ts, ts.Add(time.Hour), big.NewRat(o, 1), big.NewRat(c+4, 1), big.NewRat(c-4, 1), big.NewRat(c, 1)}
		ts = ts.Add(time.Hour)
	}
	return bars, ts
}

func TestV5Fixture(t *testing.T) {
	r, err := CompileV5([]byte(hourlyV5))
	if err != nil {
		t.Fatal(err)
	}
	bars, now := hourTapeV5()
	for _, bp := range []int{5, 10, 15} {
		steps, err := r.Replay(bars, 16, bp, nil, now)
		if err != nil {
			t.Fatal(err)
		}
		stops := 0
		for i, s := range steps {
			if s.Stopped {
				stops++
			}
			if s.Fill != nil {
				side := bp
				if !s.Long {
					side = -bp
				}
				want := new(big.Rat).Mul(bars[i+16].Open, big.NewRat(int64(10000+side), 10000))
				if s.Fill.Cmp(want) != 0 || s.Fee.Cmp(new(big.Rat).Quo(want, big.NewRat(400, 1))) != 0 {
					t.Fatal(i, s)
				}
			}
		}
		if stops == 0 {
			t.Fatal("no stop")
		}
		// Python reads the complete trace from this focused verbose test.
		raw, err := json.Marshal(steps)
		if err != nil {
			t.Fatal(err)
		}
		t.Logf("V5TRACE %d %s", bp, raw)
	}
}

func TestV5Cooldown(t *testing.T) {
	r, err := CompileV5([]byte(`{"schema":"crypto-rules/v5","venue":"alpaca","symbol":"ETH/USD","timeframe":"1h","position":"LONG","cash":"zero","min_hold_hours":0,"cooldown_hours":6,"session_utc_start":0,"session_utc_end":0,"atr_period":0,"atr_trail_mult_bps":0,"signals":[{"kind":"donchian_channel","n":1,"m":1}]}`))
	if err != nil {
		t.Fatal(err)
	}
	bars, now := hourTapeV5()
	for i, c := range []int64{10, 12, 10, 12, 13, 14, 15, 16, 17, 18} {
		p := big.NewRat(c, 1)
		bars[i].Symbol = "ETH/USD"
		bars[i].Open, bars[i].High, bars[i].Low, bars[i].Close = p, p, p, p
	}
	steps, err := r.Replay(bars[:10], 2, 5, nil, now)
	if err != nil {
		t.Fatal(err)
	}
	for i, s := range steps {
		if s.Signal != (i != 1) || s.Long != (i == 0 || i == 7) || (s.Fill != nil) != (i == 0 || i == 1 || i == 7) {
			t.Fatal(i, s)
		}
	}
}

func TestV5Clock(t *testing.T) {
	r, err := CompileV5([]byte(hourlyV5))
	if err != nil {
		t.Fatal(err)
	}
	bars, now := hourTapeV5()
	bars[20].TS = bars[20].TS.In(time.FixedZone("UTC", 0))
	if _, err = r.Replay(bars, 16, 5, nil, now); err != nil {
		t.Fatal("fixed zero offset", err)
	}
	if _, err = r.Replay(bars, 16, 5, nil, now.Add(-1)); err == nil {
		t.Fatal("unfinished")
	}
	if _, err = r.Replay(bars, 14, 5, nil, now); err == nil {
		t.Fatal("short warmup")
	}
	if _, err = r.Replay(bars, 16, 6, nil, now); err == nil {
		t.Fatal("slip")
	}
	for _, modify := range []func(*HourV5){
		func(b *HourV5) { b.TS = b.TS.In(time.FixedZone("UTC+1", 3600)) },
		func(b *HourV5) { b.Known = b.Known.Add(1) },
		func(b *HourV5) { b.Known = b.Known.Add(-1) },
		func(b *HourV5) { b.TS = b.TS.Add(time.Hour) },
		func(b *HourV5) { b.High = b.Low },
		func(b *HourV5) { b.Symbol = "ETH/USD" },
	} {
		bad := append([]HourV5(nil), bars...)
		modify(&bad[20])
		if _, err = r.Replay(bad, 16, 5, nil, now); err == nil {
			t.Fatal("invalid tape")
		}
	}
}

func TestV5Policies(t *testing.T) {
	p := hourlyPacket{Start: 22, End: 2, Hold: 3}
	for h := 0; h < 24; h++ {
		if p.inSession(h) != (h >= 22 || h < 2) {
			t.Fatal(h)
		}
	}
	bars, now := hourTapeV5()
	var book hourlyBook
	for i := 1; i <= 4; i++ {
		step := book.trade(p, i, bars[i], DayV4{}, nil, i == 1, 5)
		if step.Long != (i < 4) {
			t.Fatal(i, step)
		}
	}
	r, err := CompileV5([]byte(strings.Replace(hourlyV5, "zero", "dated", 1)))
	if err != nil {
		t.Fatal(err)
	}
	rates := make([]CarryV5, len(bars)-16)
	for i, b := range bars[16:] {
		rates[i] = CarryV5{b.TS, b.TS, big.NewRat(1, 10000)}
	}
	steps, err := r.Replay(bars, 16, 10, rates, now)
	if err != nil {
		t.Fatal(err)
	}
	for i, s := range steps {
		if (s.Carry.Sign() == 0) != s.Long {
			t.Fatal(i, s)
		}
	}
	rates[0].Known = rates[0].Known.Add(1)
	if _, err = r.Replay(bars, 16, 10, rates, now); err == nil {
		t.Fatal("late carry")
	}
}

func TestV5PriorATR(t *testing.T) {
	// Seven ranges of 2. Entry strictly above 101 + 1 ATR, even though
	// the breakout bar itself has an unusually wide range.
	r, err := CompileV5([]byte(`{"schema":"crypto-rules/v5","venue":"alpaca","symbol":"BTC/USD","timeframe":"1h","position":"LONG","cash":"zero","min_hold_hours":0,"cooldown_hours":0,"session_utc_start":0,"session_utc_end":0,"atr_period":7,"atr_trail_mult_bps":0,"signals":[{"kind":"atr_breakout","n":2,"m":10000}]}`))
	if err != nil {
		t.Fatal(err)
	}
	bars, now := hourTapeV5()
	for i := range bars[:8] {
		bars[i].Open, bars[i].Close = big.NewRat(100, 1), big.NewRat(100, 1)
		bars[i].Low, bars[i].High = big.NewRat(99, 1), big.NewRat(101, 1)
	}
	bars[7].High = big.NewRat(150, 1)
	for _, closePrice := range []int64{103, 104} {
		bars[7].Close = big.NewRat(closePrice, 1)
		steps, err := r.Replay(bars[:9], 8, 5, nil, now)
		if err != nil || steps[0].Signal != (closePrice > 103) {
			t.Fatal(closePrice, steps, err)
		}
	}
}

func TestShadowSignalMatchesHourlyReplay(t *testing.T) {
	bars, now := hourTapeV5()
	for _, asset := range []string{"BTC", "ETH", "SOL", "AVAX", "LTC", "LINK"} {
		for i := range bars {
			bars[i].Symbol = asset + "/USD"
		}
		raw := strings.Replace(hourlyV5, "BTC", asset, 1)
		r, err := CompileV5([]byte(raw))
		if err != nil {
			t.Fatal(err)
		}
		next, err := r.ShadowSignal()
		if err != nil {
			t.Fatal(err)
		}
		// RSI needs 15 completed bars. Match the first fully warmed open.
		steps, err := r.Replay(bars, 15, 5, nil, now)
		if err != nil {
			t.Fatal(err)
		}
		for i := 1; i < len(bars); i++ {
			b := bars[i-1]
			long := next(DayV4{High: b.High, Low: b.Low, Close: b.Close}, bars[i].TS, bars[i].Open)
			if i < 15 && long || i >= 15 && long != steps[i-15].Long {
				t.Fatalf("%s hour %d position mismatch", asset, i)
			}
		}
	}
}
