//go:build linux

package shadow_e2e

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"math/big"
	"net/http"
	"path/filepath"
	"testing"
	"testing/synctest"
	"time"

	"gelt/internal/lifecycle"
	"gelt/internal/money"
	"gelt/internal/router"
	"gelt/internal/shadowfleet"
)

const (
	faultID     = "lowvol-capped-core"
	faultDays   = 21
	faultPolicy = `{"schema":"lifecycle.policy.v2","tier3_locked":true,"cooldown_bars":2,
	"min_oos_days":90,"min_closed_trades":12,"min_net_expectancy_bps_2x":"100",
	"max_drawdown_bps":"2500","max_pairwise_corr":"0.60","max_feed_age_seconds":86400,
	"max_slippage_drift_bps":"10","allocator_mode":"equal_weight",
	"max_strategy_weight":"0.45","min_cash_reserve":"0.10"}`
)

func TestFourPillarFaultRecovery(t *testing.T) {
	start := time.Now()
	for _, reason := range []string{"CUSUM", "DRAWDOWN_BREACH", "SLIPPAGE_DRIFT"} {
		t.Run(reason, func(t *testing.T) {
			var pair [2]faultObservation
			synctest.Test(t, func(t *testing.T) {
				end := time.Date(2025, 7, 1, 0, 0, 0, 0, time.UTC)
				bars := faultCandles(t, end, reason)
				pair = faultShadow(t, bars)
			})
			if !t.Failed() {
				faultRebalance(t, pair, reason)
			}
		})
	}
	elapsed := time.Since(start)
	t.Logf("fault recovery including all fixtures: %s", elapsed)
	require(t, elapsed < 5*time.Second, "fault recovery exceeded budget", elapsed)
}

// Fail ETH after BTC has already succeeded. A partial product set must
// never escape as a usable close. Every request stays in this transport.
type faultExchange struct {
	t             *testing.T
	page          []byte
	status, calls int
	attempts      []time.Time
}

func (x *faultExchange) RoundTrip(r *http.Request) (*http.Response, error) {
	x.calls++
	require(x.t, r.Method == http.MethodGet && r.URL.Scheme == "https" && r.URL.Host == "api.exchange.coinbase.com" &&
		r.URL.Query().Get("granularity") == "86400", "unexpected collection request", r.URL)
	body, code := x.page, http.StatusOK
	header := http.Header{}
	if x.status != 0 && x.calls > 1 {
		require(x.t, r.URL.Path == "/products/ETH-USD/candles", "retry changed product", r.URL)
		x.attempts = append(x.attempts, time.Now())
		header.Set("Retry-After", "5") // dominates the bounded jitter on all three waits
		body, code = []byte(`{"message":"fixture"}`), x.status
	} else if x.calls == 1 {
		require(x.t, r.URL.Path == "/products/BTC-USD/candles", r.URL)
	}
	return &http.Response{StatusCode: code, Header: header, Body: io.NopCloser(bytes.NewReader(body)), Request: r}, nil
}

func faultCandles(t *testing.T, end time.Time, reason string) []shadowfleet.Bar {
	t.Helper()
	from := end.AddDate(0, 0, -faultDays)
	var rows [][6]int64
	for day := faultDays - 1; day >= 0; day-- {
		closePrice := int64(100)
		if day%2 == 0 {
			closePrice += int64(day)
		}
		if day == faultDays-1 && reason == "DRAWDOWN_BREACH" {
			closePrice = 70
		}
		rows = append(rows, [6]int64{from.AddDate(0, 0, day).Unix(), 70, 120, 100, closePrice, 1})
	}
	feed := &faultExchange{t: t, page: matrixJSON(t, rows)}
	read := func() ([]shadowfleet.CoinbaseFrame, error) {
		return shadowfleet.ReadCoinbase(t.Context(), "1d", from, end, feed)
	}
	// synctest advances timers on the virtual clock only.
	<-time.After(time.Until(end.Add(-600 * time.Second)))
	frames, err := read()
	require(t, err != nil && frames == nil && feed.calls == 0, "accepted incomplete close", err)
	<-time.After(600*time.Second + shadowfleet.CoinbaseGrace)
	for _, code := range []int{429, 500} {
		feed.status, feed.calls, feed.attempts = code, 0, nil
		frames, err = read()
		want := fmt.Sprintf("coinbase candles stopped: class=http status=%d attempts=4", code)
		require(t, err != nil && err.Error() == want && frames == nil && feed.calls == 5 &&
			len(feed.attempts) == 4, "partial close or wrong exhaustion", code, feed.calls, err)
		for i, at := range feed.attempts {
			require(t, at.Sub(feed.attempts[0]) == time.Duration(i)*5*time.Second, "retry clock", code, i, at)
		}
	}
	feed.status, feed.calls = 0, 0
	frames, err = read()
	check(t, err)
	require(t, feed.calls == 6 && len(frames) == faultDays, "incomplete recovery")
	var bars []shadowfleet.Bar
	for i, frame := range frames {
		require(t, frame.Valid("1d", time.Now()) && frame.At.Equal(from.AddDate(0, 0, i+1)), "invalid recovered close", i)
		bars = append(bars, frame.Bars[0].Bar)
	}
	return bars
}

type faultObservation struct {
	book   shadowfleet.State
	fleet  []byte
	trades int
}

// Use the real daily shadow rule under the capped-core routing ID.
// The last two observations straddle a sell and the next funded buy.
func faultShadow(t *testing.T, bars []shadowfleet.Bar) [2]faultObservation {
	t.Helper()
	manifest := bytes.Replace(read872(t, "testdata/manifests/btc.json"), []byte("btc-short-window"), []byte(faultID), 1)
	rules, inputs := matrixDir(t), matrixDir(t)
	matrixWrite(t, rules, "btc.json", manifest)
	tape := matrixJSON(t, bars)
	pin := chaosSHA(tape)
	spine, err := shadowfleet.NewSpine(rules)
	check(t, err)
	clean := filepath.Join(inputs, "clean")
	var first faultObservation
	trades := 0
	_, err = spine.Walk(t.Context(), clean, pin, bars, func(states []shadowfleet.State, lines [][]byte) error {
		var row struct{ Fills []struct{ Side string } }
		check(t, json.Unmarshal(lines[0], &row))
		for _, f := range row.Fills {
			require(t, f.Side == []string{"buy", "sell"}[trades%2], "out-of-order fill", trades, f)
			trades++
		}
		if states[0].Bars == faultDays-1 {
			fleet := matrixJSON(t, soakRow{"Schema": "gelt.synthetic.replay.v1", "Source": soakRow{"Mode": "replay", "SHA256": pin}, "Fleet": states})
			first = faultObservation{states[0], fleet, trades}
		}
		return nil
	})
	check(t, err)
	require(t, first.trades == 16 && trades == 17 && first.book.Legs[0].Qty.Sign() == 0, "missing rebalance", trades)
	const name = faultID + ".jsonl"
	full := read872(t, filepath.Join(clean, name))
	lines := bytes.SplitAfter(full, []byte("\n"))
	require(t, len(lines) == faultDays+1 && bytes.Contains(lines[faultDays-1], []byte(`"Side":"buy"`)), "missing final buy")
	torn := full[:len(full)-len(lines[faultDays-1])/2]
	o := shadowfleet.Options{Mode: "replay", Manifests: rules, Tape: matrixWrite(t, inputs, "bars.json", tape), SHA256: pin, Dir: matrixDir(t)}
	// A committed hash mismatch is not a disposable tail.
	corrupt := bytes.Clone(full)
	idx := bytes.LastIndex(corrupt, []byte(`"StateHash":"`))
	require(t, idx >= 0, "missing state hash")
	idx += len(`"StateHash":"`)
	if corrupt[idx] == '0' {
		corrupt[idx] = '1'
	} else {
		corrupt[idx] = '0'
	}
	path := matrixWrite(t, o.Dir, name, corrupt)
	states, err := shadowfleet.Run(t.Context(), o)
	require(t, err != nil && len(states) == 1 && states[0].Freshness == "halted" && states[0].Bars == faultDays-1, "committed damage accepted", states, err)
	chaosFile(t, path, corrupt)

	o.Dir = matrixDir(t)
	matrixWrite(t, o.Dir, name, torn)
	matrixWrite(t, o.Dir, faultID+".json.tmp", []byte(`{"Bars":`))
	for range 2 {
		states, err = shadowfleet.Run(t.Context(), o)
		check(t, err)
		require(t, len(states) == 1 && states[0].ID == faultID && states[0].Config == chaosSHA(manifest) &&
			states[0].Freshness == "current" && states[0].Bars == faultDays && states[0].Legs[0].Qty.Sign() > 0, "failed recovery", states)
		for _, file := range []string{name, faultID + ".json", "fleet.source.json", "fleet.export.json"} {
			chaosFile(t, filepath.Join(o.Dir, file), read872(t, filepath.Join(clean, file)))
		}
	}
	return [2]faultObservation{first, {states[0], read872(t, filepath.Join(o.Dir, "fleet.export.json")), trades}}
}

// Synthetic qualification and detector observations are independent of
// the actual shadow book's fill count, drawdown, config and bar clock.
func (o faultObservation) evidence(t *testing.T, day int, reason string) []byte {
	t.Helper()
	slip := "5"
	decay := soakDecay(o.book.Last, day, "")
	if reason == "CUSUM" {
		// Four -2.8 sigma losses, then -4.6 sigma. Slow loss crosses
		// 14 on day six while the fast detector stays below 11.
		for i, row := range decay["forward"].([]soakRow) {
			if i > 0 {
				row["return"] = "-0.028"
			}
			if i == 5 {
				row["return"] = "-0.046"
			}
		}
	}
	if day == 1 && reason == "SLIPPAGE_DRIFT" {
		slip = "16"
	}
	return matrixJSON(t, []soakRow{{
		"strategy_id": o.book.ID, "mode": o.book.Mode, "rule_digest": o.book.Config, "bar_ts": o.book.Last,
		"shadow_forward_days": o.book.Bars, "shadow_trades": o.trades, "oos_days": 90, "closed_trades": 12,
		"net_expectancy_bps_2x": "120", "max_pairwise_corr": "0.19", "modeled_slippage_bps": "5",
		"realized_slippage_bps": slip, "decay": decay,
	}})
}

func faultRebalance(t *testing.T, pair [2]faultObservation, reason string) {
	t.Helper()
	before, after := pair[0], pair[1]
	policy := []byte(faultPolicy)
	first, second := before.evidence(t, 0, reason), after.evidence(t, 1, reason)
	at := before.book.Last.Add(24 * time.Hour)
	next := after.book.Last.Add(24 * time.Hour)
	require(t, next.Sub(at) == 24*time.Hour, "nonconsecutive shadow observations")
	stale, err := lifecycle.Preview("", policy, before.fleet, first, at.Add(600*time.Second))
	check(t, err)
	require(t, stale.Snapshot.Locked && stale.Latest[faultID].Reason == "PROMOTION_FROZEN_STALE_FEED" &&
		stale.Snapshot.Stages[faultID] == "shadow_active" && len(stale.Snapshot.Allocations) == 0, "forward clock promoted", stale)
	dir := matrixDir(t)
	n, err := lifecycle.Run(dir, policy, before.fleet, first, at)
	check(t, err)
	require(t, n == 1, "missing initial decision")
	read := func(name string) []byte { return read872(t, filepath.Join(dir, name)) }
	const journal = "receipts.jsonl"
	oldPin, oldSnap, prefix := read("binding.json"), read("snapshot.json"), read(journal)
	var promoted lifecycle.Snapshot
	check(t, json.Unmarshal(oldSnap, &promoted))
	require(t, promoted.Locked && promoted.Stages[faultID] == "paper_allocated" && len(promoted.Recent) == 1 &&
		promoted.Recent[0].From == "shadow_active" && promoted.Recent[0].Reason == "POLICY_PASSED" &&
		promoted.Allocations[faultID] == money.MustParse("0.45"), "missing healthy control", promoted)
	n, err = lifecycle.Run(dir, policy, before.fleet, first, at.Add(-600*time.Second))
	require(t, err != nil && err.Error() == "strategy revision or time regression" && n == 0 &&
		bytes.Equal(prefix, read(journal)) && bytes.Equal(oldPin, read("binding.json")) && bytes.Equal(oldSnap, read("snapshot.json")), "backward clock changed state", err)

	// Fund the exact recovered BTC quantity plus a synthetic GLD leg.
	floor := money.MustParse("0.000207247")
	units := after.book.Legs[0].Qty
	places, finite := units.FloatPrec()
	require(t, finite && places <= 9, "unexpected BTC precision", units)
	qty, err := money.Parse(units.FloatString(places))
	check(t, err)
	require(t, qty == money.MustParse("95.022822186"), "unexpected recovered BTC", qty)
	positions := func(inventory, held money.Decimal) []byte {
		return matrixJSON(t, soakRow{"inventory": soakRow{"BTC": inventory, "GLD": "1.25"},
			"sleeves": soakRow{faultID: soakRow{"rule_digest": after.book.Config, "units": soakRow{"BTC": held, "GLD": "1.25"}}}})
	}
	route := func(root string, pos []byte) (router.Plan, error) {
		return router.Simulate(root, policy, after.fleet, second, next, pos)
	}
	funded := positions(floor.Add(qty), qty)
	short, err := route(dir, positions(floor.Add(qty).Sub(money.MustParse("0.000000001")), qty))
	require(t, err != nil && err.Error() == "sleeve exceeds unreserved inventory" && len(short.Sleeves) == 0, "accepted claim on owner BTC", short, err)
	plan, err := route(dir, funded)
	check(t, err)
	n, err = lifecycle.Run(dir, policy, after.fleet, second, next)
	check(t, err)
	var snap lifecycle.Snapshot
	check(t, json.Unmarshal(read("snapshot.json"), &snap))
	require(t, n == 1 && snap.Locked && snap.Stages[faultID] == "demoted" && len(snap.Recent) == 2 &&
		len(snap.Allocations) == 0 && snap.Cash == money.Int(1), "failed demotion", snap)
	r := snap.Recent[1]
	want := reason
	switch reason {
	case "CUSUM":
		want = "ALPHA_DECAY"
		require(t, r.Metrics["slow_loss"] == "14.05" && r.Metrics["fast_down"] == "8.3", r)
	case "DRAWDOWN_BREACH":
		require(t, after.book.Drawdown.Cmp(big.NewRat(1, 4)) > 0 && r.Metrics["drawdown_bps"] != "", r)
	case "SLIPPAGE_DRIFT":
		require(t, r.Metrics["slippage_drift_bps"] == "11", r)
	}
	require(t, r.ID == faultID && r.Digest == after.book.Config && r.From == "paper_allocated" && r.To == "demoted" &&
		r.At.Equal(next) && r.Key != "" && r.Reason == want, "wrong demotion", r)
	assertExit := func(p router.Plan, btc money.Decimal) {
		t.Helper()
		s := p.Sleeves[faultID]
		_, hasGLD := p.Inventory["GLD"]
		_, hasBTC := s.Flattened["BTC"]
		require(t, p.Locked && p.MockPaper == nil && p.Floor == floor && p.Inventory["BTC"] == floor &&
			len(p.Inventory) == 2 && hasGLD && p.Inventory["GLD"].IsZero() && len(p.Sleeves) == 1 &&
			s.Route == router.ShadowOnly && s.Halt && s.Weight.IsZero() && s.Action == "FLATTEN_TO_ZERO" &&
			s.Reason == reason && s.ReceiptKey == r.Key && len(s.Positions) == 0 && len(s.Flattened) == 2 &&
			hasBTC && s.Flattened["BTC"] == btc && s.Flattened["GLD"] == money.MustParse("1.25"), "unsafe exit", p)
	}
	assertExit(plan, qty)

	// Model a crash after the demotion append was synced, before the
	// binding and snapshot renames. Preview cannot consume that suffix.
	committed := read(journal)
	require(t, bytes.HasPrefix(committed, prefix) && bytes.Count(committed, []byte{'\n'}) == 2, "unexpected receipt count")
	crash := matrixDir(t)
	matrixWrite(t, crash, "binding.json", oldPin)
	matrixWrite(t, crash, "snapshot.json", oldSnap)
	matrixWrite(t, crash, journal, committed)
	blocked, err := route(crash, funded)
	require(t, err != nil && err.Error() == "incomplete simulation checkpoint" && len(blocked.Sleeves) == 0, "partial plan", err, blocked)
	for range 2 {
		n, err = lifecycle.Run(crash, policy, after.fleet, second, next)
		check(t, err)
		require(t, n == 0, "duplicate demotion", n)
		chaosFile(t, filepath.Join(crash, journal), committed)
		chaosFile(t, filepath.Join(crash, "snapshot.json"), read("snapshot.json"))
		retry, err := route(crash, funded)
		check(t, err)
		assertExit(retry, qty)
		require(t, bytes.Equal(matrixJSON(t, plan), matrixJSON(t, retry)), "restart changed full exit")
	}

	// A second interruption occurs after applying only the BTC part of
	// the plan. Reopen the committed checkpoint with that frozen inventory.
	restart := matrixDir(t)
	for _, file := range []string{"binding.json", "snapshot.json", journal} {
		matrixWrite(t, restart, file, read(file))
	}
	sold := plan.Sleeves[faultID].Flattened["BTC"]
	remaining := positions(floor.Add(qty).Sub(sold), qty.Sub(sold))
	image := matrixWrite(t, matrixDir(t), "positions.json", remaining)
	for range 2 {
		n, err = lifecycle.Run(restart, policy, after.fleet, second, next)
		check(t, err)
		require(t, n == 0, "new receipt between exit legs", n)
		residual, err := route(restart, read872(t, image))
		check(t, err)
		assertExit(residual, money.Int(0))
		chaosFile(t, filepath.Join(restart, journal), committed)
		chaosFile(t, filepath.Join(restart, "snapshot.json"), read("snapshot.json"))
		chaosFile(t, image, remaining)
	}
}
