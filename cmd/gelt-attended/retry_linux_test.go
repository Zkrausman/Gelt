package main

import (
	"bytes"
	"context"
	"log/slog"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"gelt/pkg/broker"
)

func TestObserverRetries(t *testing.T) {
	for _, tc := range []struct {
		name     string
		fault    *broker.ObserverFault
		calls    int
		min, max time.Duration
	}{
		{"timeout then success", nil, 2, 16 * time.Second, 17 * time.Second},
		{"terminal", &broker.ObserverFault{Class: "http", Status: 403}, 1, 0, 0},
		{"exhaust", &broker.ObserverFault{Class: "http", Status: 500, Retry: true}, 3, 3 * time.Second, 4 * time.Second},
		{"retry after", &broker.ObserverFault{Class: "http", Status: 429, Retry: true, RetryAfter: 5 * time.Second}, 3, 10 * time.Second, 10 * time.Second},
		{"too long", &broker.ObserverFault{Class: "http", Status: 503, Retry: true, RetryAfter: 50 * time.Second}, 1, 0, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				start := time.Now()
				calls := 0
				var buf bytes.Buffer
				logger := slog.New(slog.NewJSONHandler(&buf, nil))
				g := broker.CryptoShadowGuard{Check: func() error { calls++; return nil }}
				result, err := observe(t.Context(), logger, "BTC/USD 5Min", false, g, func(ctx context.Context, g broker.CryptoShadowGuard) (int, error) {
					if err := g.Check(); err != nil {
						return 0, err
					}
					if tc.fault != nil {
						return 0, tc.fault
					}
					if calls == 1 {
						<-ctx.Done()
						return 0, ctx.Err()
					}
					return 1, nil
				})
				elapsed := time.Since(start)
				if calls != tc.calls || elapsed < tc.min || elapsed > tc.max || (tc.fault == nil) != (err == nil && result == 1) || !strings.Contains(buf.String(), `"attempt":1`) {
					t.Fatal(result, err, calls, elapsed, buf.String())
				}
			})
		})
	}
}

func TestHeadlessIndependentClose(t *testing.T) {
	home := t.TempDir()
	synctest.Test(t, func(t *testing.T) {
		start := time.Now()
		target := time.Date(2030, 1, 1, 0, 0, 0, 0, time.UTC)
		now := func() instant { d := time.Since(start); return instant{target.Add(d - period), time.Hour + d} }
		var buf bytes.Buffer
		attempts := 0
		pairs := func(ctx context.Context, g broker.CryptoShadowGuard, symbol string) (broker.CryptoWindow, error) {
			if g.Now().Truncate(period) != target {
				return synthetic(ctx, g, symbol)
			}
			if err := g.Check(); err != nil {
				return broker.CryptoWindow{}, err
			}
			attempts++
			<-ctx.Done()
			return broker.CryptoWindow{}, ctx.Err()
		}
		daily := func(g broker.CryptoShadowGuard, ctx context.Context, end time.Time, count int) (broker.BTCDaily, error) {
			if err := g.Check(); err != nil {
				return broker.BTCDaily{}, err
			}
			at := g.Now()
			closes := make([]string, count)
			for i := range closes {
				closes[i] = "100"
			}
			if count == 1 {
				closes[0] = "101"
				time.Sleep(2 * time.Second)
			}
			return broker.BTCDaily{MarketRead: broker.MarketRead{Started: at, Receipts: []time.Time{g.Now()}, AsOf: g.Now()}, End: end, Closes: closes}, nil
		}
		ctx, cancel := context.WithTimeout(t.Context(), 11*time.Minute)
		defer cancel()
		err := headless(ctx, home, now, pairs, daily, slog.New(slog.NewJSONHandler(&buf, nil)))
		logs := buf.String()
		if err != nil || attempts != 3 || strings.Count(logs, `"Decision":"LONG"`) != 1 || !strings.Contains(logs, `"KnownAt":"2030-01-01T00:00:32Z"`) || strings.Count(logs, "pair accepted") != 2 || strings.Count(logs, `"class":"timeout"`) != 3 || !strings.Contains(logs, "sample gap") {
			t.Fatal(err, attempts, logs)
		}
	})
}

func TestObserverFences(t *testing.T) {
	for _, mode := range []string{"stop", "expiry", "clock"} {
		t.Run(mode, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				s, set := fixture()
				s.logger = slog.New(slog.DiscardHandler)
				s.daily = &dailyRun{ctx: t.Context(), target: s.now().wall.Add(-day)}
				calls := 0
				s.read = func(ctx context.Context, g broker.CryptoShadowGuard, _ string) (broker.CryptoWindow, error) {
					if err := g.Check(); err != nil {
						return broker.CryptoWindow{}, err
					}
					calls++
					if calls == 1 {
						return broker.CryptoWindow{}, context.DeadlineExceeded
					}
					<-ctx.Done()
					return broker.CryptoWindow{}, ctx.Err()
				}
				s.start(s.now())
				s.poll()
				synctest.Wait()
				if mode != "stop" {
					time.Sleep(2 * time.Second)
					synctest.Wait()
				}
				switch mode {
				case "stop":
					s.stop()
				case "expiry":
					s.mu.Lock()
					s.v.End = s.now().wall
					s.mu.Unlock()
					s.poll()
				case "clock":
					set(-time.Second)
					s.poll()
				}
				synctest.Wait()
				v := s.status()
				if v.Busy || v.Samples != 0 || v.State == "running" || calls != v.GETs || (mode == "stop" && calls != 1) || (mode != "stop" && calls != 2) {
					t.Fatal(calls, v)
				}
			})
		})
	}
}

func TestPairPublishedDuringDailyRetries(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s, _ := fixture()
		s.logger = slog.New(slog.DiscardHandler)
		slot := s.now().wall.Truncate(period)
		calls := 0
		s.daily = &dailyRun{ctx: t.Context(), target: slot, seed: &dailyEvidence{
			Decision: "SEED", End: slot.Add(-day), KnownAt: slot.Add(-period), Count: 150, Maximum: "100", Digest: strings.Repeat("a", 64),
		}, read: func(g broker.CryptoShadowGuard, ctx context.Context, _ time.Time, _ int) (broker.BTCDaily, error) {
			if err := g.Check(); err != nil {
				return broker.BTCDaily{}, err
			}
			calls++
			<-ctx.Done()
			return broker.BTCDaily{}, ctx.Err()
		}}
		s.start(s.now())
		s.poll()
		synctest.Wait()
		before := s.status()
		time.Sleep(49 * time.Second)
		synctest.Wait()
		after := s.status()
		if before.Samples != 1 || before.Latest == nil || !before.Busy || after.Busy || after.Samples != 1 || calls != 3 || s.daily.published {
			t.Fatal(before, after, calls)
		}
	})
}
