//go:build linux

package wiring

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"gelt/internal/money"
	"gelt/internal/router"
)

func TestMockPaperCloseAndRestart(t *testing.T) {
	for _, partial := range []bool{false, true} {
		t.Run(fmt.Sprintf("partial=%t", partial), func(t *testing.T) { testPaperRestart(t, partial) })
	}
}

func testPaperRestart(t *testing.T, partial bool) {
	o := forwardFixture(t)
	key := addBook(t, o, "alpha", strings.Replace(forwardDay, "ETH", "BTC", 1))
	day := 24 * time.Hour
	frames := frames633(t, 20, day, "BTC/USD")
	for i := range frames {
		bar := frames[i].At.Add(-day)
		data := row{"strategy_id": "alpha", "bar_ts": bar, "rule_digest": key, "oos_days": 90, "closed_trades": 12, "net_expectancy_bps_2x": "101", "max_pairwise_corr": "0.1", "realized_slippage_bps": 5, "modeled_slippage_bps": 5}
		if i == 18 {
			var path []row
			for j := range 10 {
				path = append(path, row{"bar_ts": bar.AddDate(0, 0, j-9), "return": "-0.0175", "slippage_bps": "5"})
			}
			data["decay"] = row{"backtest_days": 160, "backtest_end": bar.AddDate(0, 0, -10), "backtest_mean": "0", "backtest_sigma": "0.01", "forward": path}
		}
		raw, err := json.Marshal([]row{data})
		if err != nil || json.Unmarshal(raw, &frames[i].Evidence) != nil {
			t.Fatal("bad fixture")
		}
	}
	var calls []router.PaperIntent
	var logs bytes.Buffer
	fixture := &PaperFixture{Log: slog.New(slog.NewJSONHandler(&logs, nil)), Wait: func(context.Context, time.Duration) error { t.Fatal("unexpected retry"); return nil }}
	var net money.Decimal
	fixture.Respond = func(w http.ResponseWriter, r *http.Request, i router.PaperIntent) {
		if r.Method != "GET" || r.URL.Path != "/fixture/settlement" || r.URL.Query().Get("client_order_id") != i.ClientID || len(r.Header) != 0 || i.Symbol != "BTC/USD" {
			t.Fatal("unexpected mock lookup")
		}
		calls = append(calls, i)
		fee, price, available := money.MustParse("0.001"), money.Int(100), ownerFloor
		asset := "BTC"
		switch len(calls) {
		case 1:
			if i.Side != "buy" || i.Qty.String() != "4.455445544" {
				t.Fatal(i)
			}
			net = i.Qty.Sub(fee)
			available = available.Add(net)
		case 2, 3:
			if i.Side != "sell" || i.Qty != net {
				t.Fatal(i)
			}
			asset = "USD"
		default:
			t.Fatal("duplicate lookup")
		}
		fill := router.PaperFill{PaperIntent: i, Status: "filled", Filled: &i.Qty, Price: &price, Fee: &fee, FeeAsset: asset, Account: "synthetic-paper", Available: &available}
		if partial && len(calls) == 2 {
			fill.Status = "partially_filled"
		}
		if err := json.NewEncoder(w).Encode(fill); err != nil {
			t.Fatal(err)
		}
	}
	play := func(input []observation) router.PaperClose {
		t.Helper()
		raw, err := json.Marshal(input)
		if err != nil || os.WriteFile(o.Tape, raw, 0600) != nil {
			t.Fatal("write fixture")
		}
		if _, err = ForwardPaper(t.Context(), o, fixture); err != nil {
			t.Fatal(err)
		}
		var plan router.Plan
		data, err := os.ReadFile(filepath.Join(o.Dir, "forward", "current", "routes.json")) // #nosec G304 -- private synthetic fixture
		if err != nil || json.Unmarshal(data, &plan) != nil || !plan.Locked || plan.MockPaper == nil {
			t.Fatal("missing mock close", err)
		}
		return *plan.MockPaper
	}
	first := play(frames[:18])
	a := first.Sleeves["alpha"]
	if len(calls) != 1 || a.Halt || a.Units != net || first.Inventory["BTC"] != ownerFloor.Add(net) || a.CashDelta.String() != "-445.5445544" {
		t.Fatal(first)
	}
	if _, err := Forward(t.Context(), o); err == nil {
		t.Fatal("silent switch to shadow")
	}
	held := play(frames[17:19])
	a = held.Sleeves["alpha"]
	if len(calls) != 2 || !strings.Contains(journal633(t, o), "ALPHA_DECAY") || !a.Halt {
		t.Fatal(held)
	}
	if !partial {
		if a.Flatten || a.Pending != nil || !a.Units.IsZero() || held.Inventory["BTC"] != ownerFloor {
			t.Fatal(held)
		}
		return
	}
	if !a.Flatten || a.Pending == nil || a.Units != net {
		t.Fatal(held)
	}
	_ = play(frames[18:19])
	if len(calls) != 2 {
		t.Fatal("duplicate close reissued lookup")
	}
	last := play(frames[18:])
	a = last.Sleeves["alpha"]
	if len(calls) != 3 || calls[1] != calls[2] || a.Pending != nil || a.Flatten || !a.Halt || !a.Units.IsZero() || a.CashDelta.String() != "-0.101" || last.Inventory["BTC"] != ownerFloor {
		t.Fatal(last)
	}
}

func TestMockPaperRetry(t *testing.T) {
	i := router.PaperIntent{ClientID: "mock-0123456789", Symbol: "BTC/USD", Side: "buy", Qty: money.Int(1)}
	for _, tc := range []struct {
		status int
		retry  string
		want   int
	}{{429, "2", 3}, {503, "12", 1}, {502, "", 3}, {403, "", 1}, {307, "", 1}, {200, "", 1}} {
		var logs bytes.Buffer
		var waits []time.Duration
		calls := 0
		m := PaperFixture{Log: slog.New(slog.NewJSONHandler(&logs, nil)), Wait: func(_ context.Context, d time.Duration) error { waits = append(waits, d); return nil },
			Respond: func(w http.ResponseWriter, r *http.Request, got router.PaperIntent) {
				calls++
				if _, ok := r.Context().Deadline(); !ok || got != i {
					t.Fatal("unbounded or changed request")
				}
				w.Header().Set("Retry-After", tc.retry)
				w.Header().Set("Location", "private-marker")
				w.WriteHeader(tc.status)
				_, _ = fmt.Fprint(w, "private-marker")
			}}
		if got := m.lookup(t.Context(), i); got.ClientID != "" || calls != tc.want || len(waits) != tc.want-1 || logs.Len() == 0 || strings.Contains(logs.String(), "private-marker") {
			t.Fatal(tc, calls, waits)
		}
		if tc.status == 429 && waits[0] != 2*time.Second || tc.status == 502 && (waits[0] < 100*time.Millisecond || waits[1] < 200*time.Millisecond || waits[1] <= waits[0]) {
			t.Fatal(waits)
		}
	}
	if _, err := ForwardPaper(t.Context(), forwardFixture(t), &PaperFixture{}); !errors.Is(err, ErrPaperDisabled) {
		t.Fatal(err)
	}
}
