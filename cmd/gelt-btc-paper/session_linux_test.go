//go:build gelt_btc_paper

package main

import (
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"gelt/pkg/broker"
)

type replayHTTP struct {
	f           *fixture
	extra       bool
	beforeGrant func()
}

func (*replayHTTP) offlinePaperReplay() {}
func (h *replayHTTP) RoundTrip(req *http.Request) (*http.Response, error) {
	resp, err := h.f.RoundTrip(req)
	if err != nil {
		return nil, err
	}
	if req.URL.Path == "/v2/positions" && h.beforeGrant != nil {
		h.beforeGrant()
	}
	if h.extra && req.Method == http.MethodPost {
		body, e := io.ReadAll(resp.Body)
		_ = resp.Body.Close()
		if e != nil {
			return nil, e
		}
		raw := strings.Replace(string(body), "{", `{"future":{"key":null},"optional":0,`, 1)
		resp.Body = io.NopCloser(strings.NewReader(raw))
		resp.ContentLength = int64(len(raw))
	}
	return resp, nil
}

func replaySession(t *testing.T) (paperSession, dailyInput, *fixture, *fixture) {
	t.Helper()
	f, m, g, old := successor(t)
	old.perform("--stop")
	f.activityStart = m.Start.UTC.Format(time.RFC3339Nano)
	window := func(end time.Time, at instant, closes []string) broker.BTCDaily {
		return broker.BTCDaily{End: end, Closes: closes, MarketRead: broker.MarketRead{Started: at.UTC, AsOf: at.UTC, Receipts: []time.Time{at.UTC}}}
	}
	d := dailyInput{window(g.seedEnd, g.seedAt, g.priorCloses), window(g.signalEnd, g.knownAt, []string{g.close}), g.seedAt, g.knownAt}
	r := f.runner()
	r.api.rt = &replayHTTP{f: f}
	return paperSession{current: r, approval: m.approval(), previous: g.prior, previousPin: g.priorPin, previousRelease: g.priorRelease}, d, f, old
}
func reopen(s paperSession, f, old *fixture) paperSession {
	s.current = f.runner()
	s.current.api.rt = &replayHTTP{f: f}
	s.previous = old.runner().state
	return s
}

func TestPaperSessionAdvance(t *testing.T) {
	for _, extra := range []bool{false, true} {
		s, d, f, old := replaySession(t)
		s.current.api.rt.(*replayHTTP).extra = extra
		out, err := s.advance(t.Context(), d)
		if err != nil || !out.Hold || out.Status != "submitted" || out.ClientID != f.client || f.posts != 1 {
			t.Fatal("grant", err, out)
		}
		f.status = "canceled"
		f.now.UTC = f.now.UTC.Add(25 * time.Hour)
		cold := reopen(s, f, old)
		got, err := cold.advance(t.Context(), dailyInput{})
		if err != nil || got.Hold || got.Status != "canceled" || got.settlement == nil || f.posts != 1 || f.lookups != 2 || f.deletes != 0 {
			t.Fatal("terminal", err, got)
		}
		if _, err = cold.advance(t.Context(), d); err != nil || f.posts != 1 {
			t.Fatal("duplicate")
		}
	}
}

func TestPaperSessionLostAck(t *testing.T) {
	s, d, f, old := replaySession(t)
	f.lost = true
	if out, err := s.advance(t.Context(), d); err == nil || !out.Hold || f.posts != 1 {
		t.Fatal("ack")
	}
	f.missing = true
	if out, err := reopen(s, f, old).advance(t.Context(), d); err == nil || !out.Hold || f.posts != 1 {
		t.Fatal("404")
	}
	f.missing = false
	f.status, f.filled = "partially_filled", "0.40"
	if out, err := reopen(s, f, old).advance(t.Context(), d); err != nil || !out.Hold || out.FilledBTC != "0.40" {
		t.Fatal("open partial", err, out)
	}
	f.status = "canceled"
	f.cash = "160"
	f.positions = `[{"symbol":"BTCUSD","asset_class":"crypto","side":"long","qty":"0.399"}]`
	f.activities = `[{"id":"one","activity_type":"FILL","symbol":"BTCUSD","order_id":"` + orderID + `","side":"buy","qty":"0.40","price":"100"},{"id":"fee","activity_type":"CFEE","symbol":"BTCUSD","net_amount":"0","qty":"-0.001"}]`
	out, err := reopen(s, f, old).advance(t.Context(), d)
	if err != nil || !out.Hold || out.Status != "canceled" || out.settlement == nil || !same(out.ResidualBTC, num("0.399")) || f.posts != 1 || f.deletes != 0 {
		t.Fatal("residual", err, out)
	}
}

func TestPaperSessionRefuses(t *testing.T) {
	for _, mode := range []string{"unsealed", "missing", "invalid", "tie", "stop", "expiry", "expiry-at-burn", "stop-before-grant", "expire-before-grant", "prior-404"} {
		t.Run(mode, func(t *testing.T) {
			s, d, f, old := replaySession(t)
			h := s.current.api.rt.(*replayHTTP)
			switch mode {
			case "unsealed":
				s.current.api.rt = f
			case "missing":
				d.signal.Closes = nil
			case "invalid":
				d.seed.Receipts = nil
			case "tie":
				d.signal.Closes[0] = "100.0"
			case "stop":
				f.perform("--stop")
			case "expiry":
				f.now.Boot += int64(24 * time.Hour)
			case "expiry-at-burn":
				calls := 0
				s.current.now = func() instant {
					calls++
					if calls == 2 {
						f.now.Boot += int64(24 * time.Hour)
					}
					return f.now
				}
			case "stop-before-grant":
				h.beforeGrant = func() { f.perform("--stop") }
			case "expire-before-grant":
				h.beforeGrant = func() { f.now.Boot += int64(24 * time.Hour) }
			case "prior-404":
				old = setup(t)
				s.previousPin = old.arm()
				old.lost = true
				old.deny("--submit-once", s.previousPin)
				old.missing = true
				old.deny("--inspect", s.previousPin)
				s.previous = old.runner().state
				if old.lookups != 1 || old.posts != 1 {
					t.Fatal("predecessor")
				}
			}
			if out, err := s.advance(t.Context(), d); err == nil || !out.Hold || f.posts != 0 || !s.current.state.absent("intent") {
				t.Fatal("unexpected grant", mode)
			}
			if mode == "invalid" || mode == "missing" || mode == "unsealed" {
				return
			}
			f.now = d.knownAt
			d.signal.Closes[0] = "101"
			if _, err := reopen(s, f, old).advance(t.Context(), d); err == nil || f.posts != 0 {
				t.Fatal("restart")
			}
		})
	}
}
