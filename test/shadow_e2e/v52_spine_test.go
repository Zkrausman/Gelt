//go:build linux

package shadow_e2e

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"testing"
	"time"

	"gelt/internal/lifecycle"
	"gelt/internal/money"
	"gelt/internal/router"
	"gelt/internal/wiring"
	"gelt/pkg/store"
)

const pair654 = `{"schema":"crypto-rules/v5.2","symbols":["SOL/USD","BTC/USD"],"feature":"pairs_spread_reversion","vol_cap_bps":0,"venue":"alpaca","timeframe":"1d","position":"LONG","cash":"zero","window":2,"sizing":"rv20","target_vol_bps":10000,"stop":"atr_trail","atr_period":4,"atr_mult_bps":100000,"band_mult_bps":5000,"top_k":0}`
const peer654 = `{"schema":"crypto-rules/v5.1","symbols":["ETH/USD"],"feature":"bollinger_reversion","venue":"alpaca","timeframe":"1d","position":"LONG","cash":"zero","window":2,"sizing":"rv20","target_vol_bps":10000,"stop":"atr_trail","atr_period":4,"atr_mult_bps":100000,"band_mult_bps":5000,"top_k":0}`

func day654(i int) time.Time { return time.Date(2024, 1, 1+i, 0, 0, 0, 0, time.UTC) }

// Synthetic daily closes. Day -1 precedes enrollment of the ordered pair.
// No stage requests, forward trade counts or allocation grants enter the tape.
func frame654(i int, digest string) map[string]any {
	btc, sol := 99, 101
	if i%2 != 0 {
		btc, sol = 101, 99
	}
	slip := 5
	if i == 29 {
		// Break the daily loss limit while long BTC. The ratio now calls for
		// SOL at the next open. The halted book may only sell its BTC.
		btc, sol, slip = 90, 80, 16
	}
	bar := func(symbol string, price int) map[string]any {
		return map[string]any{"Symbol": symbol, "T": day654(i), "Timeframe": "1d", "Closed": true,
			"O": "100", "H": strconv.Itoa(max(price, 100)), "L": strconv.Itoa(min(price, 100)), "C": strconv.Itoa(price), "V": "1"}
	}
	f := map[string]any{"as_of": day654(i + 1), "bars": []any{bar("BTC/USD", btc), bar("ETH/USD", 100), bar("SOL/USD", sol)}}
	if i >= 0 {
		f["evidence"] = []any{map[string]any{"strategy_id": "pair", "rule_digest": digest, "bar_ts": day654(i),
			"oos_days": 90, "closed_trades": 12, "net_expectancy_bps_2x": "101", "max_pairwise_corr": "0.1",
			"modeled_slippage_bps": 5, "realized_slippage_bps": slip}}
	}
	return f
}

func TestV52ForwardSpine(t *testing.T) {
	start := time.Now()
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	old := http.DefaultTransport
	http.DefaultTransport = noNetwork{t}
	defer func() { http.DefaultTransport = old }()
	t.Setenv("GELT_COBALT_FACTORY_DIR", "")
	o := options(t)
	o.Mode, o.Manifests, o.Tape = "live-forward", filepath.Join(o.Dir, "manifests"), filepath.Join(o.Dir, "tape.json")
	check(t, os.Mkdir(o.Manifests, 0700))
	add := func(id, rule string) string {
		raw := fmt.Appendf(nil, `{"version":1,"strategy_id":"%s","fee_bps":25,"slippage_bps":5,"starting_cash":"10000","rules":[%s]}`, id, rule)
		check(t, os.WriteFile(filepath.Join(o.Manifests, id+".json"), raw, 0600))
		return handoffPin(raw)
	}
	run := func(frames []map[string]any) wiring.Result {
		t.Helper()
		check(t, os.WriteFile(o.Tape, handoffJSON(t, frames), 0600))
		result, err := wiring.Forward(ctx, o)
		check(t, err)
		return result
	}
	add("peer", peer654)
	frames := []map[string]any{frame654(-1, "")}
	first := run(frames)
	require(t, len(first.States) == 1 && first.States[0].ID == "peer", first.States)
	key := add("pair", pair654)
	for i := range 31 {
		frames = append(frames, frame654(i, key))
	}
	result := run(frames) // Overlap the durable first tick while enrolling the pair.
	require(t, len(result.States) == 2, result.States)
	pair, peer := result.States[0], result.States[1]
	require(t, pair.ID == "pair" && pair.Config == key && pair.Bars == 31 && pair.TradeFrom.Equal(day654(0)) &&
		pair.Freshness == "halted" && pair.Equity.Cmp(pair.Initial) < 0 && len(pair.Legs) == 2, pair)
	require(t, peer.ID == "peer" && peer.Bars == 32 && peer.Freshness == "current" &&
		peer.Equity.Cmp(peer.Initial) == 0 && len(peer.Legs) == 1 && peer.Legs[0].Turnover.Sign() == 0, peer)
	root := filepath.Join(o.Dir, "forward")
	verifyRoutes654(t, root, key)
	journal := func() []byte {
		t.Helper()
		db, err := store.OpenFleetStore((&url.URL{Scheme: "file", Path: filepath.Join(root, "fleet.db"), RawQuery: "mode=ro"}).String())
		check(t, err)
		var buf bytes.Buffer
		check(t, errors.Join(db.ExportJSONL(ctx, &buf), db.Close()))
		return buf.Bytes()
	}
	before := journal()
	verifyFills654(t, before)
	view := cobalt654(t, result.Console)
	// Restore solely from committed inputs and retry the final observation.
	check(t, os.Remove(filepath.Join(o.Manifests, "pair.json")))
	retry := run(frames[len(frames)-1:])
	require(t, bytes.Equal(before, journal()) && bytes.Equal(view, cobalt654(t, retry.Console)), "retry changed durable rows or Cobalt")
	_, err := wiring.ForwardPaper(ctx, o, nil)
	require(t, errors.Is(err, wiring.ErrPaperDisabled), err)
	check(t, ctx.Err())
	elapsed := time.Since(start)
	t.Logf("offline v5.2 forward spine including restart: %s", elapsed)
	require(t, elapsed < 5*time.Second, elapsed)
}

func verifyRoutes654(t *testing.T, root, digest string) {
	t.Helper()
	floor := money.MustParse("0.000207247")
	for _, want := range []struct {
		i                             int
		stage, reason, trades, action string
	}{
		{27, "shadow_active", "SHADOW_BURN_IN", "13", "HOLD"},
		{28, "paper_allocated", "POLICY_PASSED", "15", "PROMOTE"},
		{29, "demoted", "SLIPPAGE_DRIFT", "15", "DEMOTE"},
		{30, "paused", "HALTED", "15", "HOLD"},
	} {
		at := day654(want.i + 1)
		dir := filepath.Join(root, fmt.Sprintf("close-%d", at.Unix()))
		var snap lifecycle.Snapshot
		var plan router.Plan
		for file, dst := range map[string]any{"snapshot.json": &snap, "routes.json": &plan} {
			raw, err := os.ReadFile(filepath.Clean(filepath.Join(dir, file)))
			check(t, err)
			check(t, json.Unmarshal(raw, dst))
		}
		require(t, plan.Locked && snap.Locked && plan.MockPaper == nil && plan.Floor == floor &&
			len(plan.Inventory) == 1 && plan.Inventory["BTC"] == floor && len(plan.Sleeves) == 2, plan)
		require(t, snap.Stages["pair"] == want.stage && snap.Stages["peer"] == "shadow_active" && len(snap.Recent) >= 2, snap.Stages)
		rec := snap.Recent[len(snap.Recent)-2]
		route := plan.Sleeves["pair"]
		require(t, rec.ID == "pair" && rec.Digest == digest && rec.At.Equal(at) && rec.Reason == want.reason &&
			rec.Metrics["shadow_trades"] == want.trades && route.ReceiptKey == rec.Key && route.Action == want.action, rec, route)
		peer := plan.Sleeves["peer"]
		require(t, len(route.Positions) == 0 && len(peer.Positions) == 0 && peer.Route == router.ShadowOnly &&
			peer.Halt && peer.Weight.IsZero() && snap.Allocations["peer"].IsZero(), plan)
		if want.action == "DEMOTE" {
			require(t, rec.Metrics["halted"] == "1" && rec.Metrics["slippage_drift_bps"] == "11", rec)
		}
		if want.action == "PROMOTE" {
			require(t, route.Route == router.Paper && !route.Halt && route.Weight == money.MustParse("0.45") &&
				rec.Metrics["owner_gate_required"] == "1" && rec.Metrics["paper_days"] == "0", route, rec)
		} else {
			require(t, route.Route == router.ShadowOnly && route.Halt && route.Weight.IsZero(), route)
		}
		require(t, snap.Allocations["pair"] == route.Weight && snap.Cash.Add(route.Weight) == money.Int(1), snap.Cash, route)
	}
}

func verifyFills654(t *testing.T, journal []byte) {
	t.Helper()
	type fill struct {
		Table, Side, Symbol string
		ID                  string    `json:"strategy_id"`
		At                  time.Time `json:"bar_ts"`
		Qty                 money.Decimal
	}
	var fills []fill
	for line := range bytes.Lines(journal) {
		var row fill
		check(t, json.Unmarshal(line, &row))
		if row.Table == "fills" {
			require(t, row.ID == "pair", row)
			fills = append(fills, row)
		}
	}
	require(t, len(fills) == 18, len(fills))
	// Journal order within an open is by fill ID. Compare by symbol and side.
	for i := range 9 {
		symbol := []string{"BTC/USD", "SOL/USD"}[i%2]
		var bought, sold money.Decimal
		for _, f := range fills {
			if f.Symbol == symbol && f.Side == "buy" && f.At.Equal(day654(21+i)) {
				bought = f.Qty
			}
			if f.Symbol == symbol && f.Side == "sell" && f.At.Equal(day654(22+i)) {
				sold = f.Qty
			}
		}
		require(t, bought.Sign() > 0 && bought == sold, i, symbol, bought, sold)
	}
}

func cobalt654(t *testing.T, h http.Handler) []byte {
	t.Helper()
	call := func(method, path string) *httptest.ResponseRecorder {
		out := httptest.NewRecorder()
		h.ServeHTTP(out, httptest.NewRequestWithContext(t.Context(), method, path, nil))
		return out
	}
	require(t, call("POST", "/api/state").Code == 405 && call("GET", "/api/orders").Code == 404, "unexpected control route")
	out := call("GET", "/api/state")
	var v struct {
		Fleet []struct {
			ID, Mode, Freshness string
			Equity              money.WireDecimal
			Legs                []struct {
				Symbol string
				Qty    money.WireDecimal
			}
		}
		Lifecycle struct {
			Locked  bool `json:"tier3_locked"`
			Reserve money.WireDecimal
			Recent  []lifecycle.Receipt
		}
	}
	check(t, json.Unmarshal(out.Body.Bytes(), &v))
	require(t, out.Code == 200 && len(v.Fleet) == 2 && v.Lifecycle.Locked && v.Lifecycle.Reserve.String() == "1.00000000", v)
	a, b := v.Fleet[0], v.Fleet[1]
	require(t, a.ID == "pair" && a.Mode == "REPLAY" && a.Freshness == "halted" && a.Equity.String() == "9474.32" &&
		len(a.Legs) == 2 && b.ID == "peer" && b.Freshness == "current" && b.Equity.String() == "10000.00", v.Fleet)
	require(t, a.Legs[0].Symbol == "SOL/USD" && a.Legs[1].Symbol == "BTC/USD" &&
		len(b.Legs) == 1 && b.Legs[0].Symbol == "ETH/USD", v.Fleet)
	for _, leg := range a.Legs {
		require(t, leg.Qty.String() == "0.000000000", leg)
	}
	var stages []string
	for _, r := range v.Lifecycle.Recent {
		if r.ID == "pair" && r.From != r.To {
			stages = append(stages, r.To)
		}
	}
	require(t, slices.Equal(stages, []string{"paper_allocated", "demoted", "paused"}), stages)
	return out.Body.Bytes()
}
