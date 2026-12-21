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

func TestHeadlessDecision(t *testing.T) {
	if !headlessArgs([]string{"--headless-brk150"}) || headlessArgs([]string{"--headless-brk150", "--submit"}) || headlessArgs(nil) {
		t.Fatal("scope")
	}
	for _, tc := range []struct{ price, want string }{
		{"100.00000000000000001", "LONG"}, {"100.00", "CASH"}, {"99.99", "CASH"}, {"gap", ""}, {"stop", ""}, {"late", ""},
	} {
		t.Run(tc.price, func(t *testing.T) {
			home := t.TempDir()
			synctest.Test(t, func(t *testing.T) {
				ctx, cancel := context.WithCancel(t.Context())
				defer cancel()
				start := time.Now()
				base := time.Date(2029, 12, 31, 23, 50, 0, 0, time.UTC)
				now := func() instant { d := time.Since(start); return instant{base.Add(d), time.Hour + d} }
				var buf bytes.Buffer
				logger := slog.New(slog.NewJSONHandler(&buf, nil))
				calls := 0
				daily := func(g broker.CryptoShadowGuard, _ context.Context, end time.Time, count int) (broker.BTCDaily, error) {
					if err := g.Check(); err != nil {
						return broker.BTCDaily{}, err
					}
					calls++
					at := g.Now()
					w := broker.BTCDaily{MarketRead: broker.MarketRead{Started: at, Receipts: []time.Time{at}, AsOf: at}, End: end, Closes: make([]string, count)}
					if count == 150 {
						if calls == 1 {
							return broker.BTCDaily{}, errClosed
						}
						for i := range w.Closes {
							w.Closes[i] = "90"
						}
						w.Closes[0] = "100"
					} else {
						switch tc.price {
						case "stop":
							cancel()
						case "gap":
							return broker.BTCDaily{}, errClosed
						case "late":
							w.AsOf = end.Add(ageLimit)
						}
						w.Closes[0] = "100.1"
						if tc.want != "" {
							w.Closes[0] = tc.price
						}
					}
					return w, nil
				}
				time.AfterFunc(16*time.Minute, cancel)
				if headless(ctx, home, now, synthetic, daily, logger) != nil {
					t.Fatal(buf.String())
				}
				logs := buf.String()
				if calls != 3 || !strings.Contains(logs, "sample gap") || !strings.Contains(logs, `"Decision":"SEED"`) || strings.Count(logs, `"SeedDigest":"`) == 0 {
					t.Fatal(calls, logs)
				}
				if tc.want == "" {
					if strings.Contains(logs, `"Decision":"LONG"`) || strings.Contains(logs, `"Decision":"CASH"`) {
						t.Fatal(logs)
					}
				} else if strings.Count(logs, `"Decision":"`+tc.want+`"`) != 1 || !strings.Contains(logs, `"orders_enabled":false`) || !strings.Contains(logs, `"eth_observation_only":true`) {
					t.Fatal(logs)
				}
				if headless(t.Context(), home, now, synthetic, daily, logger) == nil || calls != 3 {
					t.Fatal("restarted")
				}
			})
		})
	}
}
func TestDailyExactCutoff(t *testing.T) {
	slot := time.Date(2030, 1, 1, 0, 0, 0, 0, time.UTC)
	digest := strings.Repeat("a", 64)
	seed := &dailyEvidence{Decision: "SEED", End: slot.Add(-day), KnownAt: slot.Add(-period), Count: 150, Maximum: "100", Digest: digest}
	for _, delta := range []time.Duration{-1, 0, 1} {
		d := dailyRun{target: slot, seed: seed}
		now := slot.Add(ageLimit + delta)
		e := &dailyEvidence{KnownAt: now, End: slot, Count: 1, Decision: "CASH", Close: "100", Maximum: "100", SeedDigest: digest}
		if d.accept(e, slot, now) != (delta < 0) || d.accept(e, slot, now) {
			t.Fatal(delta)
		}
	}
}

func TestInvalidDailyLink(t *testing.T) {
	slot := time.Date(2030, 1, 1, 0, 0, 0, 0, time.UTC)
	digest := strings.Repeat("a", 64)
	seed := &dailyEvidence{Decision: "SEED", End: slot.Add(-day), KnownAt: slot.Add(-period), Count: 150, Maximum: "100", Digest: digest}
	d := dailyRun{target: slot, seed: seed}
	e := &dailyEvidence{KnownAt: slot.Add(lag), End: slot, Count: 1, Decision: "CASH", Close: "100", Maximum: "100", SeedDigest: strings.Repeat("b", 64)}
	if d.accept(e, slot, e.KnownAt) {
		t.Fatal("wrong digest")
	}
	e.SeedDigest = digest
	seed.Count = 149
	if d.accept(e, slot, e.KnownAt) {
		t.Fatal("short seed")
	}
	seed.Count = 150
	if d.accept(e, slot.Add(period), slot.Add(period+lag)) {
		t.Fatal("backfill")
	}
}

func TestHeadlessExpiry(t *testing.T) {
	home := t.TempDir()
	synctest.Test(t, func(t *testing.T) {
		start := time.Now()
		base := time.Date(2030, 1, 1, 17, 0, 0, 0, time.UTC)
		now := func() instant { d := time.Since(start); return instant{base.Add(d), time.Hour + d} }
		var buf bytes.Buffer
		calls := 0
		pairs := func(ctx context.Context, g broker.CryptoShadowGuard, symbol string) (broker.CryptoWindow, error) {
			calls++
			if !g.Now().Before(base.Add(day)) {
				t.Error("late read")
			}
			return synthetic(ctx, g, symbol)
		}
		daily := func(g broker.CryptoShadowGuard, _ context.Context, end time.Time, count int) (broker.BTCDaily, error) {
			if err := g.Check(); err != nil {
				return broker.BTCDaily{}, err
			}
			at := g.Now()
			closes := make([]string, count)
			for i := range closes {
				closes[i] = "100"
			}
			return broker.BTCDaily{MarketRead: broker.MarketRead{Started: at, Receipts: []time.Time{at}, AsOf: at}, End: end, Closes: closes}, nil
		}
		ctx, cancel := context.WithTimeout(t.Context(), day+time.Second)
		defer cancel()
		if err := headless(ctx, home, now, pairs, daily, slog.New(slog.NewJSONHandler(&buf, nil))); err != nil || time.Since(start) != day || calls != 576 || !strings.Contains(buf.String(), `"result":"expired"`) || strings.Count(buf.String(), `"Decision":"CASH"`) != 1 {
			t.Fatal(err, time.Since(start), calls)
		}
	})
}
