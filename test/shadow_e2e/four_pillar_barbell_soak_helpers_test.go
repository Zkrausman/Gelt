//go:build linux

package shadow_e2e

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"gelt/internal/barbellpaper"
	"gelt/internal/money"
)

type soakCommands struct {
	chaosCLI
	dir   string
	july3 []byte
}

func buildSoakCommands(t *testing.T, dir string, race bool) {
	t.Helper()
	args := []string{"build", "-p", "2", "-mod=readonly", "-buildvcs=false", "-o", dir}
	if race {
		args = append(args, "-race")
	}
	args = append(args, "./cmd/gelt-lifecycle", "./cmd/gelt-barbell-paper")
	build := exec.CommandContext(t.Context(), "go", args...) // #nosec G204 -- fixed local Go packages
	build.Dir = "../.."
	build.Env = []string{"GOTOOLCHAIN=local", "GOENV=off", "GOWORK=off", "GOPROXY=off", "GOMAXPROCS=2", "GOTMPDIR=" + dir, "TMPDIR=" + dir}
	for _, key := range []string{"PATH", "HOME", "GOPATH", "GOMODCACHE", "GOCACHE", "CGO_ENABLED"} {
		if value, ok := os.LookupEnv(key); ok {
			build.Env = append(build.Env, key+"="+value)
		}
	}
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build offline commands: %v\n%s", err, out)
	}
}

func (c soakCommands) invoke(t *testing.T, name string, exit int, diagnostic string, args ...string) []byte {
	t.Helper()
	cmd := exec.CommandContext(c.ctx, filepath.Join(c.dir, name), args...) // #nosec G204 -- private builds, synthetic inputs
	cmd.Dir = c.scratch
	cmd.Env = []string{"TZ=UTC", "GOMAXPROCS=2", "GORACE=atexit_sleep_ms=0", "TMPDIR=" + c.scratch}
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	raw, err := cmd.Output()
	check(t, c.ctx.Err())
	if diagnostic != "" {
		diagnostic += "\n"
	}
	if cmd.ProcessState == nil || cmd.ProcessState.ExitCode() != exit || stderr.String() != diagnostic ||
		(exit == 0 && err != nil) || len(raw) > 0 && !json.Valid(raw) {
		t.Fatalf("%s %v: %v stderr=%q stdout=%s", name, args, err, stderr.String(), raw)
	}
	return raw
}

func soakFile(t *testing.T, name string, data []byte) string {
	t.Helper()
	path := matrixWrite(t, matrixDir(t), name, data)
	chaosFile(t, path, data)
	return path
}

type soakRow map[string]any

func soakPositions(t *testing.T) string {
	sleeves := soakRow{}
	for _, id := range []string{"a", "b"} {
		sleeves[id] = soakRow{"rule_digest": strings.Repeat(id, 64), "units": soakRow{"BTC": "0.0025"}}
	}
	return soakFile(t, "positions.json", matrixJSON(t, soakRow{"inventory": soakRow{"BTC": "0.005207247"}, "sleeves": sleeves}))
}

// The fifth -3.2 sigma loss crosses slow CUSUM 14 without reaching
// fast 11. For the fast case the first five days are flat and a single
// +13 sigma surprise crosses the two-sided detector on the next bar.
func soakDecay(at time.Time, day int, reason string) soakRow {
	n := 5 + day
	var path []soakRow
	for j := range n {
		ret := "0"
		if reason == "ALPHA_DECAY" && j > 0 {
			ret = "-0.032"
		}
		if reason == "FAST_BREAK" && j == 5 {
			ret = "0.13"
		}
		path = append(path, soakRow{"bar_ts": at.AddDate(0, 0, j+1-n), "return": ret, "slippage_bps": "5"})
	}
	return soakRow{"backtest_days": 160, "backtest_end": at.AddDate(0, 0, -n), "backtest_mean": "0", "backtest_sigma": "0.01", "forward": path}
}

func soakBar(t *testing.T, reason string, day int, slip string, live bool) []string {
	t.Helper()
	at := time.Date(2025, 1, 7+day, 0, 0, 0, 0, time.UTC)
	var fleet, evidence []soakRow
	for _, id := range []string{"a", "b"} {
		digest := strings.Repeat(id, 64)
		s := soakRow{"strategy_id": id, "mode": "replay", "bar_ts": at, "Config": digest, "trade_from": "2024-12-01T00:00:00Z",
			"Initial": "100", "Peak": "100", "Equity": "100", "Drawdown": "0", "Bars": 38 + day, "Freshness": "current", "Legs": []soakRow{{"Symbol": "BTC/USD", "Fees": "0"}}}
		e := soakRow{"strategy_id": id, "mode": "replay", "bar_ts": at, "rule_digest": digest, "shadow_forward_days": 14, "shadow_trades": 15,
			"oos_days": 90, "closed_trades": 12, "net_expectancy_bps_2x": "120", "max_pairwise_corr": "0.19", "realized_slippage_bps": "5", "modeled_slippage_bps": "5"}
		if id == "a" {
			if reason == "ALPHA_DECAY" || reason == "FAST_BREAK" {
				e["decay"] = soakDecay(at, day, reason)
			}
			if day == 1 {
				if reason == "DRAWDOWN_BREACH" {
					s["Drawdown"], s["Equity"] = "0.30", "70"
				}
				e["realized_slippage_bps"] = slip
			}
			if live {
				e["target_stage"] = "live_allocated"
			}
		}
		fleet = append(fleet, s)
		evidence = append(evidence, e)
	}
	export := soakRow{"Schema": "gelt.synthetic.replay.v1", "Source": soakRow{"Mode": "replay", "SHA256": strings.Repeat("f", 64)}, "Fleet": fleet}
	const policy = `{"schema":"lifecycle.policy.v2","tier3_locked":true,"min_oos_days":90,"min_closed_trades":12,
 "min_net_expectancy_bps_2x":"100","max_drawdown_bps":"2500","max_pairwise_corr":"0.60","max_feed_age_seconds":86400,
 "max_slippage_drift_bps":"10","allocator_mode":"equal_weight","max_strategy_weight":"0.45","min_cash_reserve":"0.10","cooldown_bars":2}`
	return []string{"-policy", soakFile(t, "policy.json", []byte(policy)),
		"-fleet", soakFile(t, "fleet.json", matrixJSON(t, export)), "-evidence", soakFile(t, "evidence.json", matrixJSON(t, evidence)), "-as-of", at.Format(time.RFC3339)}
}

func (c soakCommands) paperReceipt(t *testing.T, day int) string {
	t.Helper()
	raw := c.july3
	if day != 3 {
		raw = c.paperBytes(t, day)
	}
	return soakFile(t, "barbell.invvol.forward.json", raw)
}

func (c soakCommands) paperBytes(t *testing.T, day int) []byte {
	t.Helper()
	at := time.Date(2025, 7, day, 0, 0, 0, 0, time.UTC)
	etf, frames := chaosTapes(t, at, 60+day)
	for i := range etf.Bars["GLD"] {
		etf.Bars["GLD"][i].Close = money.Int(int64(100 + i))
	}
	p := c.pair(t, chaosBooks[0], etf, frames)
	r, raw := p.publish(t, true)
	require(t, r.State == "active" && r.Held == "BTC/USD" && r.Fund == "GLD", string(raw))
	return raw
}

type soakAccount struct {
	at, equity, cash, btc string
	extra                 string
}

func (a soakAccount) args(t *testing.T, receipt string) []string {
	t.Helper()
	snapshot := fmt.Sprintf(`{"at":"%s","equity":"%s","free_cash":"%s","positions":[{"symbol":"BTC/USD","qty":"%s","available":"%s","price":"90000.000000000"}%s]}`, a.at, a.equity, a.cash, a.btc, a.btc, a.extra)
	return []string{"--forward", receipt, "--snapshot", soakFile(t, "snapshot.json", []byte(snapshot))}
}

type soakCycle struct {
	soakCommands
	args    []string
	plan    barbellpaper.Plan
	journal string
}

func (c soakCommands) cycle(t *testing.T, receipt string, a soakAccount) soakCycle {
	t.Helper()
	x := soakCycle{soakCommands: c, args: a.args(t, receipt), journal: matrixDir(t)}
	raw := c.invoke(t, "gelt-barbell-paper", 0, "", x.args...)
	check(t, json.Unmarshal(raw, &x.plan))
	p := x.plan
	require(t, p.Locked && p.Origin == soakOrigin && p.At.Format(time.RFC3339) == a.at && p.Bar.Location() == time.UTC && p.Bar.Equal(p.At.Truncate(24*time.Hour)), string(raw))
	// Independently debit buys only. Expected sales, including forced
	// exits, cannot finance another sleeve's entry on this bar.
	cash, btc := money.MustParse(a.cash), money.MustParse(a.btc)
	for _, i := range p.Intents {
		o := i.Order
		require(t, (o == nil) == (i.Deferred != ""), i)
		if o == nil {
			continue
		}
		require(t, len(o.ID) == 43 && strings.HasPrefix(o.ID, "bb-") && filepath.IsLocal(o.ID) && filepath.Base(o.ID) == o.ID && o.Symbol == i.Symbol && o.Type == "market", o)
		switch o.Side {
		case "buy":
			require(t, o.Notional != nil && o.Qty == nil, o)
			amount := money.MustParse(o.Notional.String())
			require(t, amount.Sign() > 0 && (i.Sleeve != "crypto" || amount.Cmp(money.Int(10)) >= 0), o)
			cash = cash.Sub(amount)
			require(t, cash.Cmp(money.Int(50)) >= 0, "reserve encroached", cash)
		case "sell":
			require(t, o.Qty != nil && o.Notional == nil, o)
			qty := money.MustParse(o.Qty.String())
			require(t, qty.Sign() > 0, o)
			if o.Symbol == "BTC/USD" {
				btc = btc.Sub(qty)
				require(t, btc.Cmp(money.MustParse(soakFloor)) >= 0 && qty.Mul(money.Int(90000)).Cmp(money.Int(10)) >= 0, o, btc)
				if i.Priority {
					require(t, btc.String() == soakFloor, "flatten residual", btc)
				}
			}
		default:
			t.Fatal("unexpected order", o)
		}
	}
	require(t, cash.Fixed(2) == p.Remaining.String() && cash.Cmp(money.Int(50)) >= 0, string(raw))
	return x
}

func (x soakCycle) intent(t *testing.T, symbol string) barbellpaper.Intent {
	t.Helper()
	for _, i := range x.plan.Intents {
		if i.Symbol == symbol {
			return i
		}
	}
	t.Fatal("missing intent", symbol, x.plan)
	return barbellpaper.Intent{}
}

func (x soakCycle) onlyOrder(t *testing.T) barbellpaper.Order {
	t.Helper()
	var orders []barbellpaper.Order
	for _, i := range x.plan.Intents {
		if i.Order != nil {
			orders = append(orders, *i.Order)
		}
	}
	require(t, len(orders) == 1 && orders[0].Symbol == "BTC/USD", x.plan)
	return orders[0]
}

// The CLI binds each scripted response to the method, URL and order ID.
// A successful run must consume the entire transcript.
type soakReply struct {
	URL    string          `json:"url"`
	Status int             `json:"status"`
	After  string          `json:"retry_after,omitempty"`
	Body   json.RawMessage `json:"body"`
}

func soakLookup(o barbellpaper.Order, code int) soakReply {
	r := soakReply{URL: soakOrigin + "/v2/orders:by_client_order_id?client_order_id=" + o.ID, Status: code, Body: json.RawMessage("{}")}
	switch code {
	case 429:
		r.After = "1"
	case 404:
		r.Body = json.RawMessage(`{"code":40410000,"message":"order not found"}`)
	case 200:
		r.Body = fmt.Appendf(nil, `{"client_order_id":"%s","symbol":"%s","side":"%s","status":"accepted"}`, o.ID, o.Symbol, o.Side)
	}
	return r
}

func soakSubmission(o barbellpaper.Order) soakReply {
	r := soakLookup(o, 200)
	r.URL = soakOrigin + "/v2/orders"
	return r
}

func (x soakCycle) mock(t *testing.T, want, diagnostic string, replies ...soakReply) {
	t.Helper()
	o := x.onlyOrder(t)
	exit := 0
	if diagnostic != "" {
		exit = 1
	}
	args := append(x.args, "--dry-run=false", "--mock-journal", x.journal, "--mock-replies", soakFile(t, "script.json", matrixJSON(t, replies)))
	raw := x.invoke(t, "gelt-barbell-paper", exit, diagnostic, args...)
	var result struct {
		Plan barbellpaper.Plan
		Mock map[string]string `json:"mock_results"`
	}
	check(t, json.Unmarshal(raw, &result))
	require(t, reflect.DeepEqual(result.Plan, x.plan) && len(result.Mock) == 1 && result.Mock[o.ID] == want, string(raw))
}

func (c soakCommands) sell(t *testing.T) soakCycle {
	t.Helper()
	x := c.cycle(t, c.paperReceipt(t, 3), soakAccount{"2025-07-03T16:59:59Z", "425.00", "200.00", "0.002707247", ""})
	o := x.onlyOrder(t)
	require(t, x.plan.Breaker && len(x.plan.Intents) == 1 && x.plan.Intents[0].Priority && o.Side == "sell" && o.Qty.String() == "0.002500000", x.plan)
	return x
}
