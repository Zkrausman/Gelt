package rules

import (
	"math/big"
	"strings"
	"testing"
	"time"
)

const rsiPacket = `{"schema":"crypto-rules/v4","venue":"alpaca","symbol":"BTC/USD","timeframe":"1d","position":"LONG","cash":"zero","stop_bp":3500,"signals":[{"kind":"rsi14","n":30,"m":55}]}`

func TestV4Closed(t *testing.T) {
	for _, pair := range [][2]string{
		{"LONG", "SHORT"}, {"BTC", "XMR"}, {"zero", ""}, {"3500", "null"}, {"3500", "10000"},
		{"30", "55"}, {`"m":55`, `"m":55,"m":60`}, {`"n":30`, `"N":30`},
		{`"signals"`, `"target_weight":2,"signals"`}, {`"cash":"zero",`, ""},
		{"rsi14", "sma"}, {"rsi14", "unsupported"},
	} {
		if _, err := CompileV4([]byte(strings.Replace(rsiPacket, pair[0], pair[1], 1))); err == nil {
			t.Errorf("accepted %v", pair)
		}
	}
}

func testTape(n int) []DayV4 {
	b := make([]DayV4, n)
	for i := range b {
		d := time.Date(2026, 1, i+1, 0, 0, 0, 0, time.UTC)
		p := big.NewRat(int64(100-i), 1)
		b[i] = DayV4{"BTC/USD", d.Format(time.DateOnly), d.AddDate(0, 0, 2).Format(time.DateOnly), p, p, p, p}
	}
	return b
}

func TestV4Stop(t *testing.T) {
	r, err := CompileV4([]byte(rsiPacket))
	if err != nil {
		t.Fatal(err)
	}
	b := testTape(19)
	if _, err = r.Replay(b, 15, 0, nil); err == nil {
		t.Fatal("early RSI")
	}
	b[16].Low = big.NewRat(546, 10) // exactly 65% of 84
	b[17].Low = big.NewRat(30, 1)
	steps, err := r.Replay(b, 16, 0, nil)
	if err != nil || steps[0].StopFill.Cmp(b[16].Low) != 0 || steps[1].StopFill.Cmp(b[17].Low) != 0 || steps[2].StopFill != nil {
		t.Fatal(steps, err)
	}
	for _, i := range []int{0, 1, 16} {
		bad := testTape(19)
		bad[i].Known = "2027-01-01"
		if _, err = r.Replay(bad, 16, 0, nil); err == nil {
			t.Fatal("late close")
		}
	}
}

func TestWalkV4(t *testing.T) {
	folds, err := WalkV4(32, 7, 3, 9, 8)
	if err != nil || len(folds) != 2 || folds[0] != (FoldV4{0, 7, 11, 20, 28}) || folds[1] != (FoldV4{8, 15, 19, 28, 32}) {
		t.Fatal(folds, err)
	}
	if _, err = WalkV4(32, 7, -1, 9, 8); err == nil {
		t.Fatal("negative embargo")
	}
}
