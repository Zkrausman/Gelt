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

func hourly(id, hours int, trace *samples) error {
	f := rules.Feature{Name: "close_return", Lookback: id + 1}
	window := make([]rules.Bar, f.Lookback+1)
	a := account{Cash: money.Int(10000)}
	for i := -f.Lookback; i < hours; i++ {
		at := origin.Add(time.Duration(i) * time.Hour)
		price := 1000 + (i+100)%100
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

func BenchmarkHourly50(b *testing.B) {
	hours := 168
	if full {
		hours = int(origin.AddDate(10, 0, 0).Sub(origin) / time.Hour)
	}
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
	tb.Helper()
	dir := tb.TempDir()
	o := shadowfleet.Options{Mode: "replay", Manifests: filepath.Join(dir, "manifests"), Tape: filepath.Join(dir, "bars.json")}
	must(tb, os.Mkdir(o.Manifests, 0700))
	raw, err := os.ReadFile("../../cmd/gelt-shadow-fleet/manifests/btc-brk150.json")
	must(tb, err)
	for i := range 10 {
		id := fmt.Sprintf("book-%02d", i)
		manifest := bytes.Replace(raw, []byte("btc-brk150"), []byte(id), 1)
		must(tb, os.WriteFile(filepath.Join(o.Manifests, id+".json"), manifest, 0600)) // #nosec G703 -- private tb.TempDir() and integer-only filename suffix.
	}
	bars := make([]shadowfleet.Bar, days)
	for i := range bars {
		p := strconv.Itoa(100 + i%160)
		bars[i] = shadowfleet.Bar{Symbol: "BTC/USD", T: origin.AddDate(0, 0, i), O: p, H: p, L: p, C: p, V: "1"}
	}
	data, err := json.Marshal(bars)
	must(tb, err)
	must(tb, os.WriteFile(o.Tape, data, 0600))
	return o
}

func daily(ctx context.Context, o shadowfleet.Options, days int, s *samples) error {
	start := time.Now()
	states, err := shadowfleet.Run(ctx, o)
	s.record(start)
	if err != nil {
		return err
	}
	if len(states) != 10 {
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
