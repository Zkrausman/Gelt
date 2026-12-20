//go:build gelt_btc_paper

package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"gelt/pkg/broker"
)

type windowReplay struct {
	w                               *window
	mode                            string
	posts, gets, deletes, positions int
	payload                         []byte
}

func (*windowReplay) offlinePaperReplay() {}
func (h *windowReplay) RoundTrip(req *http.Request) (*http.Response, error) {
	if req.URL.Scheme != "https" || req.URL.Host != "paper-api.alpaca.markets" {
		panic("wrong route")
	}
	status := 200
	brokerID := orderID
	if h.mode == "exit" {
		brokerID = "11111111-1111-1111-1111-111111111111"
	}
	body := "[]"
	switch req.Method + " " + req.URL.Path {
	case "GET /v2/account":
		body = `{"id":"` + accountID + `","currency":"USD","status":"ACTIVE","trading_blocked":false,"account_blocked":false,"extra":1}`
	case "GET /v2/assets/BTCUSD":
		body = `{"symbol":"BTC/USD","tradable":true,"min_order_size":"0.000001"}`
	case "GET /v2/orders":
	case "GET /v2/positions":
		h.positions++
		q := ownerBTC
		if h.mode == "floor" {
			q = "0.000207246"
		}
		if h.mode == "stop" && h.positions == 2 {
			s, err := openPrivateDir(h.w.s.dir.Name())
			if err != nil || s.stop() != nil {
				panic("stop")
			}
			_ = s.dir.Close()
		}
		if ((h.mode == "fill" || h.mode == "ambiguous") && h.gets > 0) || (h.mode == "exit" && h.gets == 0) {
			q = "0.000414628"
		}
		body = fmt.Sprintf(`[{"symbol":"BTCUSD","side":"long","qty":%q,"qty_available":%q,"unknown":false}]`, q, q)
	case "GET /v2/account/activities":
		if h.mode == "fill" || h.mode == "ambiguous" {
			body = `[{"activity_type":"CSD","id":"cash1","net_amount":"100.00"},{"activity_type":"CSW","id":"cash2","net_amount":"-20.00"},{"activity_type":"FILL","order_id":"` + brokerID + `","symbol":"BTCUSD","id":"event1","side":"buy","qty":"0.000207901"}]`
			if h.mode == "ambiguous" {
				body = strings.Replace(body, "CSD", "FILL", 1)
			}
		}
		if h.mode == "exit" {
			body = `[{"activity_type":"FILL","order_id":"` + brokerID + `","symbol":"BTCUSD","id":"event2","side":"sell","qty":"0.000207381"}]`
		}
	case "POST /v2/orders":
		h.posts++
		h.payload, _ = io.ReadAll(req.Body)
		st, err := h.w.j.Read(1)
		if err != nil || len(st.Orders) == 0 || st.Orders[len(st.Orders)-1].Settled || st.Orders[len(st.Orders)-1].Intent.ClientID != selectFields(h.payload, "client_order_id").str("client_order_id") {
			panic("missing reservation")
		}
		if h.mode == "crash" {
			os.Exit(73)
		}
		if h.mode == "lost" {
			return nil, io.ErrUnexpectedEOF
		}
		body = `{"id":"` + brokerID + `","status":"new","filled_qty":"0",` + string(h.payload[1:])
	case "GET /v2/orders:by_client_order_id":
		h.gets++
		var i marketIntent
		if json.Unmarshal(h.w.s.read("intent"), &i) != nil || req.URL.Query().Get("client_order_id") != h.w.j.ClientID(h.w.slot) {
			panic("wrong lookup")
		}
		body = `{"id":"` + brokerID + `","status":"new","filled_qty":"0",` + string(i.Payload[1:])
		if h.mode == "fill" || h.mode == "ambiguous" {
			body = `{"id":"` + brokerID + `","status":"filled","filled_qty":"0.000207901",` + string(i.Payload[1:])
		}
		if h.mode == "exit" {
			body = `{"id":"` + brokerID + `","status":"filled","filled_qty":"0.000207381",` + string(i.Payload[1:])
		}
		if h.mode == "lost" {
			status = 404
			body = "{}"
		}
	case "DELETE /v2/orders/" + orderID:
		h.deletes++
		status = 422
		body = `{"code":42210000,"message":"invalid order secret-value","extra":true}`
	default:
		panic(req.URL.Path)
	}
	return &http.Response{Request: req, StatusCode: status, Header: http.Header{"Content-Type": {"application/json"}}, ContentLength: int64(len(body)), Body: io.NopCloser(strings.NewReader(body))}, nil
}

var syntheticStart = time.Date(2026, 12, 20, 23, 50, 30, 0, time.UTC)

func replayWindow(home, mode string, offset time.Duration) (*window, *windowReplay) {
	var elapsed atomic.Int64
	elapsed.Store(int64(offset))
	w := &window{home: home, release: strings.Repeat("a", 64), log: slog.New(slog.NewJSONHandler(io.Discard, nil))}
	h := &windowReplay{w: w, mode: mode}
	w.api = paperAPI{"test-key", "secret-value", h}
	w.now = func() instant {
		n := elapsed.Load()
		return instant{syntheticStart.Add(time.Duration(n)), n + 1, "test-epoch"}
	}
	w.wait = func(context.Context) {
		elapsed.Add(int64(5 * time.Second))
		w.check(true)
	}
	w.bars = func(g broker.CryptoShadowGuard, _ context.Context, symbol string) (broker.CryptoWindow, error) {
		if err := g.Check(); err != nil {
			return broker.CryptoWindow{}, err
		}
		t := g.Now()
		if symbol == "ETH/USD" && t.Equal(syntheticStart.Add(5*time.Minute)) {
			return broker.CryptoWindow{}, context.DeadlineExceeded
		}
		return broker.CryptoWindow{MarketRead: broker.MarketRead{Started: t, AsOf: t, Receipts: []time.Time{t}}, Pair: symbol, Bars: []broker.CryptoBar{{Page: 1, Start: t.Truncate(5 * time.Minute).Add(-5 * time.Minute), Open: "100", High: "110", Low: "90", Close: "101", Volume: "1"}}}, nil
	}
	w.daily = func(g broker.CryptoShadowGuard, _ context.Context, end time.Time, n int) (broker.BTCDaily, error) {
		if g.Check() != nil || mode == "gap" && n == 1 {
			return broker.BTCDaily{}, errHold
		}
		at := g.Now()
		prices := make([]string, n)
		for k := range prices {
			prices[k] = "100"
		}
		if n == 1 && mode != "exit" {
			prices[0] = "101"
		}
		return broker.BTCDaily{MarketRead: broker.MarketRead{Started: at, AsOf: at, Receipts: []time.Time{at}}, End: end, Closes: prices}, nil
	}
	return w, h
}
func prepareWindow(t *testing.T, home string) []string {
	t.Helper()
	w, _ := replayWindow(home, "", 0)
	if w.invoke(t.Context(), []string{"--window-init", accountID}) != nil || w.invoke(t.Context(), []string{"--window-prepare", accountID, w.release}) != nil {
		t.Fatal("prepare")
	}
	if w.invoke(t.Context(), []string{"--window-prepare", accountID, w.release}) == nil {
		t.Fatal("reopened")
	}
	// #nosec G304 -- fixed run name in the test-owned temporary home.
	data, err := os.ReadFile(filepath.Join(home, ".gelt-brk150-paper", "2026-12-21", "market-run"))
	if err != nil {
		t.Fatal(err)
	}
	return []string{"--window-run", "2026-12-21", digest(data)}
}
func finalWindow(t *testing.T, w *window) summary {
	t.Helper()
	var out summary
	data, err := os.ReadFile(filepath.Join(w.s.dir.Name(), "terminal"))
	if err != nil || json.Unmarshal(data, &out) != nil || out.Expires != syntheticStart.Add(windowDay) {
		t.Fatal(err, out)
	}
	return out
}
func TestIntegratedWindow(t *testing.T) {
	for _, mode := range []string{"fill", "stop", "gap", "floor", "lost", "ambiguous"} {
		t.Run(mode, func(t *testing.T) {
			home := t.TempDir()
			args := prepareWindow(t, home)
			w, h := replayWindow(home, mode, 0)
			if err := w.invoke(t.Context(), args); err != nil {
				t.Fatal(err)
			}
			out := finalWindow(t, w)
			if mode != "stop" && (out.Pairs != 287 || out.Gaps != 1 || out.BTC != 288 || out.ETH != 287 || out.LastSample.IsZero() || out.State != "expired") {
				t.Fatal(out)
			}
			switch mode {
			case "fill":
				st, err := w.j.Read(1)
				if h.posts != 1 || h.gets != 1 || err != nil || st.Managed != 207381 || out.Unresolved || out.Phase != "settled" || out.PostHash == "" {
					t.Fatal(out, st, h.posts, h.gets)
				}
			case "ambiguous":
				st, err := w.j.Read(1)
				if err != nil || h.posts != 1 || !out.Unresolved || st.Managed != 0 || len(st.Orders) != 1 || st.Orders[0].Settled {
					t.Fatal(out, st)
				}
			case "lost":
				if h.posts != 1 || h.gets == 0 || !out.Unresolved || out.BrokerStatus != "unknown" {
					t.Fatal(out)
				}
			case "gap", "floor", "stop":
				if h.posts != 0 || mode == "gap" && out.Decision != "NO_DECISION" || mode == "stop" && out.State != "stopped" {
					t.Fatal(out)
				}
			}
			cold, ch := replayWindow(home, mode, windowDay)
			if cold.invoke(t.Context(), args) == nil || ch.posts != 0 || ch.gets != 0 {
				t.Fatal("terminal replay")
			}
		})
	}
}
func TestWindowProcessLoss(t *testing.T) {
	if home := os.Getenv("GELT_TEST_WINDOW_HOME"); home != "" {
		w, _ := replayWindow(home, "crash", 0)
		if err := w.invoke(t.Context(), []string{"--window-run", "2026-12-21", os.Getenv("GELT_TEST_WINDOW_PIN")}); err != nil {
			t.Fatal(err)
		}
		return
	}
	home := t.TempDir()
	args := prepareWindow(t, home)
	cmd := exec.CommandContext(t.Context(), "/proc/self/exe", "-test.run=^TestWindowProcessLoss$")
	cmd.Env = append(os.Environ(), "GELT_TEST_WINDOW_HOME="+home, "GELT_TEST_WINDOW_PIN="+args[2])
	if b, e := cmd.CombinedOutput(); e == nil || cmd.ProcessState.ExitCode() != 73 {
		t.Fatalf("%s %v", b, e)
	}
	w, h := replayWindow(home, "pending", windowDay)
	if w.invoke(t.Context(), args) != nil || h.posts != 0 || h.gets != 1 {
		t.Fatal("recovery", h)
	}
	out := finalWindow(t, w)
	if out.Decision != "LONG" || out.Decisions != 1 || !out.Unresolved || out.State != "expired" || out.Signal == "" || out.Started != syntheticStart {
		t.Fatal(out)
	}
	inspect, ih := replayWindow(home, "pending", windowDay)
	if inspect.invoke(t.Context(), []string{"--window-cancel", args[1], args[2], orderID}) == nil || ih.deletes != 1 || ih.posts != 0 {
		t.Fatal("cancel")
	}
	raw, err := os.ReadFile(filepath.Join(w.s.dir.Name(), "cancel-outcome"))
	var c marketOutcome
	if err != nil || json.Unmarshal(raw, &c) != nil || c.HTTPStatus != 422 || c.ProviderCode != "42210000" || c.Message != "invalid order" || strings.Contains(string(raw), "secret-value") {
		t.Fatal(string(raw), err)
	}
}

func TestWindowRenewalExit(t *testing.T) {
	home := t.TempDir()
	args := prepareWindow(t, home)
	buy, _ := replayWindow(home, "fill", 0)
	if buy.invoke(t.Context(), args) != nil {
		t.Fatal("buy")
	}
	sell, h := replayWindow(home, "exit", windowDay)
	if sell.invoke(t.Context(), []string{"--window-prepare", accountID, sell.release}) != nil {
		t.Fatal("renew")
	}
	// #nosec G304 -- fixed run name in the test-owned temporary home.
	raw, err := os.ReadFile(filepath.Join(home, ".gelt-brk150-paper", "2026-12-22", "market-run"))
	if err != nil || sell.invoke(t.Context(), []string{"--window-run", "2026-12-22", digest(raw)}) != nil {
		t.Fatal("exit")
	}
	st, err := sell.j.Read(1)
	if err != nil || h.posts != 1 || len(st.Orders) != 2 || st.Managed != 0 || st.Orders[1].After.Total != 207247 || selectFields(h.payload, "qty").str("qty") != "0.000207381" {
		t.Fatal(st, h.posts)
	}
}
func TestWindowSupervisionAndExclusion(t *testing.T) {
	home := t.TempDir()
	args := prepareWindow(t, home)
	w, h := replayWindow(home, "", 0)
	w.wait = func(context.Context) {
		other, _ := replayWindow(home, "", 0)
		if other.invoke(t.Context(), args) == nil {
			panic("second worker")
		}
		now := w.now()
		now.Boot += int64(11 * time.Second)
		now.UTC = now.UTC.Add(11 * time.Second)
		w.mu.Lock()
		w.now = func() instant { return now }
		w.mu.Unlock()
	}
	if w.invoke(t.Context(), args) == nil || h.posts != 0 || finalWindow(t, w).State != "supervision lost" {
		t.Fatal("watchdog")
	}
}

// Use the installed command dispatch with a disposable owner root and
// injected clock and transport in place of OS and network dependencies.
func (w *window) invoke(ctx context.Context, args []string) error {
	return dispatch(args, func(a []string) error { return w.command(ctx, a) })
}

func TestWindowGapRecovery(t *testing.T) {
	home := t.TempDir()
	args := prepareWindow(t, home)
	w, h := replayWindow(home, "gap", 0)
	wait := w.wait
	w.wait = func(ctx context.Context) {
		if !w.now().UTC.Before(syntheticStart.Add(10 * time.Minute)) {
			stop, _ := replayWindow(home, "", 0)
			if stop.invoke(ctx, []string{"--window-stop", args[1]}) != nil {
				panic("stop")
			}
		}
		wait(ctx)
	}
	if err := w.invoke(t.Context(), args); err != nil {
		t.Fatal(err)
	}
	out := finalWindow(t, w)
	if out.BTC != 3 || out.ETH != 2 || out.ETHGaps != 1 || out.BTCGaps != 0 || out.Pairs != 2 || out.Gaps != 1 || out.Streak != 0 || out.State != "stopped" || h.posts != 0 {
		t.Fatal(out)
	}
}
