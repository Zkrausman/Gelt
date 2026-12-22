package shadowfleet

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"time"
)

type Options struct{ Mode, Manifests, Dir, Tape, SHA256 string }

type source struct {
	Mode, SHA256 string
	Start        time.Time
	Enrolled     map[string]time.Time
}

func pinSource(dir *os.Root, want source, books []*book) (source, error) {
	interval := books[0].interval()
	raw, err := dir.ReadFile("fleet.source.json")
	var got source
	if os.IsNotExist(err) {
		got = want
		got.Enrolled = map[string]time.Time{}
	} else if err != nil || json.Unmarshal(raw, &got) != nil || got.Mode != want.Mode || got.SHA256 != want.SHA256 || got.Start.IsZero() || got.Start != got.Start.UTC().Truncate(interval) || got.Start.After(want.Start) || got.Enrolled == nil {
		return source{}, errors.New("source mismatch, use a separate state directory")
	}
	changed := os.IsNotExist(err)
	for _, b := range books {
		first, ok := got.Enrolled[b.ID]
		if !ok {
			first = want.Start
			if want.Mode == "live-forward" {
				// Only simulate opens strictly after enrollment. Prime with completed
				// history, never credit a pre-enrollment return.
				first = first.Add(2 * day)
			}
			got.Enrolled[b.ID] = first
			changed = true
		}
		if first.IsZero() || first != first.UTC().Truncate(interval) {
			return source{}, errors.New("invalid enrollment")
		}
		b.TradeFrom = first
	}
	if changed {
		return got, atomic(dir, "fleet.source.json", got)
	}
	return got, nil
}

func Run(ctx context.Context, o Options) ([]State, error) {
	books, err := load(o.Manifests, o.Mode)
	if err != nil {
		return nil, err
	}
	interval := books[0].interval()
	for _, b := range books {
		if b.interval() != interval {
			return nil, errors.New("mixed rule intervals")
		}
	}
	var input feed
	var src source
	src.Mode = o.Mode
	var end time.Time
	switch o.Mode {
	case "replay":
		t, err := replayAt(o.Tape, o.SHA256, interval)
		if err != nil {
			return nil, err
		}
		input, src.Start, src.SHA256, end = t, t.start, t.digest, t.end
	case "live-forward":
		if o.Tape != "" || o.SHA256 != "" {
			return nil, errors.New("replay flags in live-forward mode")
		}
		src.Start = time.Now().UTC().Truncate(day).Add(-day)
		input = &alpaca{client: &http.Client{Timeout: 15 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}, wait: sleep}
	default:
		return nil, errors.New("expected replay or live-forward")
	}
	if err = os.MkdirAll(o.Dir, 0700); err != nil {
		return nil, err
	}
	info, err := os.Stat(o.Dir)
	if err != nil {
		return nil, err
	}
	for _, path := range []string{o.Manifests, o.Tape} {
		if path == "" {
			continue
		}
		if path == o.Tape {
			path = filepath.Dir(path)
		}
		other, e := os.Stat(path)
		if e != nil || os.SameFile(info, other) {
			return nil, errors.New("keep the private state directory separate from inputs")
		}
	}
	dir, err := os.OpenRoot(o.Dir)
	if err != nil {
		return nil, err
	}
	defer func() { _ = dir.Close() }()
	lease, err := lock(dir)
	if err != nil {
		return nil, err
	}
	defer func() { _ = lease.Close() }()
	src, err = pinSource(dir, src, books)
	if err != nil {
		return nil, err
	}
	for _, b := range books {
		if err = b.recover(dir); err != nil {
			b.halt(err)
		}
	}
	for {
		if o.Mode == "live-forward" {
			end = time.Now().UTC().Truncate(day).Add(-day)
		}
		states, e := poll(ctx, dir, input, books, src, end)
		if e != nil || o.Mode == "replay" {
			return states, e
		}
		due := end.Add(2 * day)
		for _, s := range states {
			if s.Freshness == "gap" {
				due = minTime(due, time.Now().Add(time.Minute))
			}
		}
		if sleep(ctx, time.Until(due)) != nil {
			return states, nil
		}
	}
}

func minTime(a, b time.Time) time.Time {
	if a.Before(b) {
		return a
	}
	return b
}
func (b *book) halt(err error) {
	b.halted = true
	b.Freshness = "halted"
	slog.Error("book halted", "strategy_id", b.ID, "error", err)
}
func (b *book) next() time.Time {
	if b.Bars == 0 {
		if b.Mode == "live-forward" {
			return b.TradeFrom.Add(-152 * day)
		}
		return b.TradeFrom
	}
	return b.Last.Add(b.interval())
}

type result struct {
	symbol string
	data   series
	err    error
}

// Fan out once per symbol. Commit independent books as soon as their own
// inputs arrive, even when another pair is backing off.
func poll(ctx context.Context, dir *os.Root, input feed, books []*book, src source, end time.Time) ([]State, error) {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	starts := map[string]time.Time{}
	for _, b := range books {
		if b.halted {
			continue
		}
		for _, p := range b.Legs {
			start := b.next()
			if start.After(end) {
				continue
			}
			if prev, ok := starts[p.Symbol]; !ok || start.Before(prev) {
				starts[p.Symbol] = start
			}
		}
	}
	results := make(chan result, len(starts))
	for symbol, start := range starts {
		go func() {
			data, e := input.read(ctx, symbol, start, end)
			results <- result{symbol, data, e}
		}()
	}
	received := map[string]series{}
	for range starts {
		r := <-results
		if errors.Is(r.err, errFatalHTTP) {
			return nil, r.err
		}
		if r.err != nil {
			slog.Warn("daily feed unavailable", "symbol", r.symbol, "error", r.err)
			r.data = nil
		}
		received[r.symbol] = r.data
		for _, b := range books {
			if b.halted || b.next().After(end) {
				continue
			}
			ready, affected := true, false
			for _, p := range b.Legs {
				affected = affected || p.Symbol == r.symbol
				if _, ok := received[p.Symbol]; !ok {
					ready = false
				}
			}
			if ready && affected {
				if err := b.advance(ctx, dir, received, end); err != nil {
					b.halt(err)
				}
			}
		}
	}
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	var states []State
	healthy := 0
	for _, b := range books {
		if !b.halted {
			if err := b.check(); err != nil {
				b.halt(err)
			} else if err = atomic(dir, b.ID+".json", b.State); err != nil {
				b.halt(err)
			} else {
				healthy++
			}
		}
		states = append(states, b.State)
	}
	if err := export(dir, src, states, end); err != nil {
		return states, err
	}
	if healthy == 0 {
		return states, errors.New("all books halted")
	}
	return states, nil
}

func (b *book) advance(ctx context.Context, dir *os.Root, data map[string]series, end time.Time) error {
	for t := b.next(); !t.After(end); t = t.Add(b.interval()) {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		var bars []Bar
		for _, p := range b.Legs {
			bar, ok := data[p.Symbol][t]
			if !ok {
				b.Freshness = "gap"
				slog.Warn("daily gap", "strategy_id", b.ID, "symbol", p.Symbol, "bar_ts", t)
				return nil
			}
			bars = append(bars, bar)
		}
		if err := b.commit(dir, bars); err != nil {
			return fmt.Errorf("commit: %w", err)
		}
	}
	return nil
}
