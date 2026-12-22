//go:build linux

package bench

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"sync"
	"testing"
	"time"

	"gelt/internal/money"
	"gelt/internal/shadowfleet"
	"gelt/pkg/rules"
)

const strategies = 50

var origin = time.Date(2016, 1, 1, 0, 0, 0, 0, time.UTC)
var lot = money.MustParse("0.01")
var fee = money.MustParse("0.0025")

type account struct {
	Cash, Quantity, Equity money.Decimal
}

func (a *account) update(long bool, price money.Decimal) {
	if long == a.Quantity.IsZero() {
		cost := lot.Mul(price)
		a.Cash = a.Cash.Sub(cost.Mul(fee))
		if long {
			a.Cash = a.Cash.Sub(cost)
			a.Quantity = lot
		} else {
			a.Cash = a.Cash.Add(cost)
			a.Quantity = money.Int(0)
		}
	}
	a.Equity = a.Cash.Add(a.Quantity.Mul(price))
}

func hourlyPrice(i int) int { return 1000 + (i+100)%100 }

func hourly(id, hours int, trace *samples) error {
	f := rules.Feature{Name: "close_return", Lookback: id + 1}
	window := make([]rules.Bar, f.Lookback+1)
	a := account{Cash: money.Int(10000)}
	for i := -f.Lookback; i < hours; i++ {
		at := origin.Add(time.Duration(i) * time.Hour)
		price := hourlyPrice(i)
		copy(window, window[1:])
		window[f.Lookback] = rules.Bar{End: at, KnownAt: at, Close: float64(price)}
		if i < 0 {
			continue
		}
		start := time.Now()
		change, ok := f.AsOf(window, at)
		if !ok {
			return fmt.Errorf("unavailable feature at %d", i)
		}
		a.update(change > 0, money.Int(int64(price)))
		trace.record(start)
	}
	if a.Equity.Sign() <= 0 {
		return fmt.Errorf("invalid equity for %d", id)
	}
	return nil
}

func concurrent(b *testing.B, traces []samples, work func(int, *samples) error) {
	b.Helper()
	var wg sync.WaitGroup
	errs := make([]error, len(traces))
	for i := range traces {
		wg.Go(func() { errs[i] = work(i, &traces[i]) })
	}
	wg.Wait()
	for _, err := range errs {
		if err != nil {
			b.Fatal(err)
		}
	}
}

func replayHours() int {
	hours := 168
	if full {
		hours = int(origin.AddDate(10, 0, 0).Sub(origin) / time.Hour)
	}
	return hours
}

func BenchmarkHourly50(b *testing.B) {
	hours := replayHours()
	measure(b, hours*strategies, "bars", "one hourly feature and account update", strategies, func(traces []samples) {
		concurrent(b, traces, func(id int, s *samples) error { return hourly(id, hours, s) })
	})
}

func must(tb testing.TB, err error) {
	tb.Helper()
	if err != nil {
		tb.Fatal(err)
	}
}

func dailyFixture(tb testing.TB, days int) shadowfleet.Options {
	bars := make([]shadowfleet.Bar, days)
	for i := range bars {
		p := strconv.Itoa(100 + i%160)
		bars[i] = shadowfleet.Bar{Symbol: "BTC/USD", T: origin.AddDate(0, 0, i), O: p, H: p, L: p, C: p, V: "1"}
	}
	return replayFixture(tb, bars, 10)
}

func replayFixture(tb testing.TB, bars []shadowfleet.Bar, books int) shadowfleet.Options {
	tb.Helper()
	dir := tb.TempDir()
	o := shadowfleet.Options{Mode: "replay", Manifests: filepath.Join(dir, "manifests"), Tape: filepath.Join(dir, "bars.json")}
	must(tb, os.Mkdir(o.Manifests, 0700))
	raw, err := os.ReadFile("../../cmd/gelt-shadow-fleet/manifests/btc-brk150.json")
	must(tb, err)
	for i := range books {
		id := fmt.Sprintf("book-%02d", i)
		manifest := bytes.Replace(raw, []byte("btc-brk150"), []byte(id), 1)
		must(tb, os.WriteFile(filepath.Join(o.Manifests, id+".json"), manifest, 0600)) // #nosec G703 -- private tb.TempDir() and integer-only filename suffix.
	}
	data, err := json.Marshal(bars)
	must(tb, err)
	must(tb, os.WriteFile(o.Tape, data, 0600))
	return o
}

func daily(ctx context.Context, o shadowfleet.Options, days int, s *samples) error {
	return replayDaily(ctx, o, days, 10, s)
}

func replayDaily(ctx context.Context, o shadowfleet.Options, days, books int, s *samples) error {
	start := time.Now()
	states, err := shadowfleet.Run(ctx, o)
	s.record(start)
	if err != nil {
		return err
	}
	if len(states) != books {
		return fmt.Errorf("missing books: %d", len(states))
	}
	for _, state := range states {
		if state.Freshness != "current" || state.Bars != days {
			return fmt.Errorf("incomplete replay %s: %s %d", state.ID, state.Freshness, state.Bars)
		}
	}
	return os.RemoveAll(o.Dir)
}

func BenchmarkDaily50(b *testing.B) {
	const days = 165
	fixture := dailyFixture(b, days)
	root := b.TempDir()
	ctx := b.Context()
	measure(b, days*strategies, "bars", "one 10-book daily replay", 5, func(traces []samples) {
		concurrent(b, traces, func(id int, s *samples) error {
			o := fixture
			o.Dir = filepath.Join(root, strconv.Itoa(id))
			return daily(ctx, o, days, s)
		})
	})
}

// rollup groups UTC price samples 00:00 through 23:00, each with unit
// volume, and emits only complete days. The production tape is day-start stamped.
func rollup(hours int) []shadowfleet.Bar {
	days := make([]shadowfleet.Bar, hours/24)
	for i := range days {
		first := i * 24
		open := hourlyPrice(first)
		high, low := open, open
		for h := first + 1; h < first+24; h++ {
			p := hourlyPrice(h)
			high, low = max(high, p), min(low, p)
		}
		days[i] = shadowfleet.Bar{Symbol: "BTC/USD", T: origin.AddDate(0, 0, i), O: strconv.Itoa(open), H: strconv.Itoa(high), L: strconv.Itoa(low), C: strconv.Itoa(hourlyPrice(first + 23)), V: "24"}
	}
	return days
}

func BenchmarkHourlyRollup50(b *testing.B) {
	const books = 5
	root := b.TempDir()
	ctx := b.Context()
	replay := func(hours int) func([]samples) {
		bars := rollup(hours)
		fixture := replayFixture(b, bars, books)
		days := len(bars)
		return func(traces []samples) {
			concurrent(b, traces, func(id int, s *samples) error {
				o := fixture
				o.Dir = filepath.Join(root, strconv.Itoa(id))
				return replayDaily(ctx, o, days, books, s)
			})
		}
	}
	hours := replayHours()
	measureWarm(b, hours/24*strategies, "daily-bars", "one 5-book shadowfleet replay of hourly data aggregated to UTC days", strategies/books, replay(24), replay(hours))
}

func TestHourlyRollup(t *testing.T) {
	bars := rollup(5*24 + 23)
	if len(bars) != 5 || bars[0] != (shadowfleet.Bar{Symbol: "BTC/USD", T: origin, O: "1000", H: "1023", L: "1000", C: "1023", V: "24"}) ||
		bars[4] != (shadowfleet.Bar{Symbol: "BTC/USD", T: origin.AddDate(0, 0, 4), O: "1096", H: "1099", L: "1000", C: "1019", V: "24"}) {
		t.Fatalf("incorrect UTC rollup: %+v", bars)
	}
	fixture := replayFixture(t, bars[:1], 5)
	fixture.Dir = t.TempDir()
	must(t, replayDaily(t.Context(), fixture, 1, 5, &samples{}))
	bars[0].T = origin.Add(time.Hour)
	native := replayFixture(t, bars[:1], 5)
	native.Dir = t.TempDir()
	if _, err := shadowfleet.Run(t.Context(), native); err == nil || err.Error() != "invalid OHLCV" {
		t.Fatalf("expected non-midnight rejection, got %v", err)
	}
}
