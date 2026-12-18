package main

import (
	"context"
	"gelt/pkg/broker"
	"runtime"
	"sync/atomic"
	"testing"
	"time"
)

func synthetic(_ context.Context, g broker.CryptoShadowGuard, symbol string) (broker.CryptoWindow, error) {
	if err := g.Check(); err != nil {
		return broker.CryptoWindow{}, err
	}
	t := g.Now()
	return broker.CryptoWindow{MarketRead: broker.MarketRead{Started: t, Receipts: []time.Time{t}, AsOf: t}, Pair: symbol, Bars: []broker.CryptoBar{{Page: 1, Start: t.Truncate(period).Add(-period), Open: "100", Low: "90", High: "120", Close: "101.25", Volume: "3"}}}, nil
}
func fixture() (*session, func(time.Duration)) {
	var delta atomic.Int64
	base := time.Date(2030, 1, 1, 0, 0, 50, 123, time.UTC)
	return &session{v: view{State: "ready"}, now: func() instant { d := time.Duration(delta.Load()); return instant{base.Add(d), time.Hour + d} }, read: synthetic, claim: func() error { return nil }}, func(d time.Duration) { delta.Store(int64(d)) }
}
func drained(t *testing.T, s *session) view {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for {
		v := s.status()
		if !v.Busy {
			return v
		}
		if time.Now().After(deadline) {
			t.Fatal("not drained")
		}
		runtime.Gosched()
	}
}
func TestWholeDay(t *testing.T) {
	s, set := fixture()
	s.poll()
	if v := s.status(); v.State != "ready" || v.GETs != 0 || v.Busy {
		t.Fatal(v)
	}
	start := s.now()
	if !s.start(start) || s.start(start) {
		t.Fatal("one start required")
	}
	for d := time.Duration(0); d < day; d += 5 * time.Second {
		set(d)
		s.poll()
		v := drained(t, s)
		if v.State != "running" || !v.Start.Equal(start.wall) || !v.End.Equal(start.wall.Add(day)) || v.GETs != 2*v.Samples {
			t.Fatal(d, v)
		}
	}
	set(day - 1)
	s.poll()
	if v := s.status(); v.State != "running" || v.Samples != 288 || !v.Next.IsZero() {
		t.Fatal(v)
	}
	set(day)
	s.poll()
	if v := s.status(); v.State != "expired" || v.GETs != 576 || s.start(s.now()) {
		t.Fatal(v)
	}
}
func TestBurnAndStopVeto(t *testing.T) {
	home := t.TempDir()
	s, _ := fixture()
	entered, release := make(chan struct{}), make(chan struct{})
	s.claim = func() error { close(entered); <-release; return burn(home) }
	result := make(chan bool)
	go func() { result <- s.start(s.now()) }()
	<-entered
	if s.start(s.now()) {
		t.Fatal("parallel start")
	}
	s.stop()
	close(release)
	if <-result || s.status().State != "stopped" || burn(home) == nil {
		t.Fatal("stop or marker failed")
	}
	retry, _ := fixture()
	retry.claim = func() error { return burn(home) }
	if retry.start(retry.now()) {
		t.Fatal("restart")
	}
}
func TestFaults(t *testing.T) {
	s, set := fixture()
	issued := s.now()
	set(5 * time.Second)
	if s.start(issued) {
		t.Fatal("stale")
	}
	for _, d := range []time.Duration{-1, 10*time.Second + 1} {
		s, set = fixture()
		s.start(s.now())
		set(d)
		s.poll()
		if v := s.status(); v.State == "running" || v.GETs != 0 {
			t.Fatal(v)
		}
	}
	s, set = fixture()
	s.start(s.now())
	set(6 * time.Second)
	s.status()
	set(11 * time.Second)
	if s.status().State != "supervision lost" {
		t.Fatal("status masked stall")
	}
	s, _ = fixture()
	now := s.now()
	s.start(now)
	now.boot += 2 * time.Second
	s.now = func() instant { return now }
	if s.status().State != "clock fault" {
		t.Fatal("clock skew")
	}
}
func TestDiscardPending(t *testing.T) {
	for _, symbol := range []string{"BTC/USD", "ETH/USD"} {
		for _, expiry := range []bool{false, true} {
			s, set := fixture()
			entered, release := make(chan struct{}), make(chan struct{})
			s.read = func(ctx context.Context, g broker.CryptoShadowGuard, p string) (broker.CryptoWindow, error) {
				w, err := synthetic(ctx, g, p)
				if p == symbol {
					close(entered)
					<-release
					if ctx.Err() == nil {
						t.Error("not canceled")
					}
				}
				return w, err
			}
			s.start(s.now())
			s.poll()
			<-entered
			want := "stopped"
			if expiry {
				set(day)
				s.poll()
				want = "supervision lost"
			} else {
				s.stop()
			}
			if s.status().State != "stopping" {
				t.Fatal("premature confirmation")
			}
			close(release)
			v := drained(t, s)
			if v.State != want || v.Latest != nil || v.Samples != 0 || symbol == "BTC/USD" && v.GETs != 1 {
				t.Fatal(v)
			}
		}
	}
}
func TestInvalidSecondBar(t *testing.T) {
	for _, bad := range []func(*broker.CryptoWindow){
		func(w *broker.CryptoWindow) { w.Bars = nil },
		func(w *broker.CryptoWindow) { w.Bars[0].Close = "0" },
		func(w *broker.CryptoWindow) { w.Pair = "BTC/USD" },
		func(w *broker.CryptoWindow) { w.Receipts[0] = w.AsOf.Add(1) },
		func(w *broker.CryptoWindow) { w.Bars[0].Start = w.Bars[0].Start.Add(-period) },
	} {
		s, _ := fixture()
		s.read = func(ctx context.Context, g broker.CryptoShadowGuard, p string) (broker.CryptoWindow, error) {
			w, err := synthetic(ctx, g, p)
			if g.Check() == nil {
				t.Error("extra GET")
			}
			if p == "ETH/USD" {
				bad(&w)
			}
			return w, err
		}
		s.start(s.now())
		s.poll()
		v := drained(t, s)
		if v.State != "sample failed" || v.Latest != nil || v.GETs != 2 {
			t.Fatal(v)
		}
	}
}

func TestPublicPathRejectsBeforeTransport(t *testing.T) {
	s, _ := fixture()
	denied := 0
	guard := broker.CryptoShadowGuard{Now: func() time.Time { return s.now().wall }, Check: func() error { denied++; return errClosed }}
	for _, symbol := range []string{"BTC/USD", "ETH/USD", "SOL/USD"} {
		if _, err := publicBars(t.Context(), guard, symbol); err == nil {
			t.Fatal(symbol)
		}
	}
	if denied != 2 {
		t.Fatal(denied)
	}
}
