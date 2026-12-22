//go:build linux

package shadow_e2e

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"math/big"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"gelt/internal/lifecycle"
	"gelt/internal/money"
	"gelt/internal/router"
	"gelt/internal/shadowfleet"
	"gelt/internal/wiring"
	"gelt/pkg/backtest"
	"gelt/pkg/rules"
)

// Invented mechanics only. No native strategy qualification or allocation.
const syntheticCandidate = `{"schema":"crypto-rules/v5","venue":"alpaca","symbol":"BTC/USD","timeframe":"1Hour","position":"LONG","cash":"zero","min_hold_hours":0,"cooldown_hours":0,"session_utc_start":0,"session_utc_end":0,"atr_period":0,"atr_trail_mult_bps":0,"signals":[{"kind":"donchian_channel","n":1,"m":1}]}`

func handoffJSON(t *testing.T, v any) []byte {
	t.Helper()
	raw, err := json.Marshal(v)
	check(t, err)
	return raw
}
func handoffPin(raw []byte) string { return fmt.Sprintf("%x", sha256.Sum256(raw)) }

func TestResearchHandoff(t *testing.T) {
	started := time.Now()
	// Match options(t): Go 1.26 otherwise puts even tiny fixture journals
	// on the compiler scratch volume. Keep every write under t.TempDir.
	t.Setenv("GOTMPDIR", os.TempDir())
	old := http.DefaultTransport
	http.DefaultTransport = noNetwork{t}
	defer func() { http.DefaultTransport = old }()
	t.Run("native_rejection", func(t *testing.T) {
		// Use the repository's unchanged native config solely to reach the tape guard.
		packet, err := os.ReadFile("../../pkg/rules/testdata/btc-native.json")
		check(t, err)
		c := new(rules.Registry).Compile(packet)
		require(t, c.Status == rules.Accepted, c.Reason)
		start := time.Date(2025, 1, 1, 0, 0, 0, 0, time.UTC)
		lo, hi := int64(0), int64(10000)
		plan := handoffJSON(t, backtest.QualificationPlan{ConfigSHA256: c.Digest, Source: "synthetic", Alias: "BTCUSD", Controls: "CASH+PASSIVE", FrozenAt: start, Folds: []backtest.QualificationWindow{{Start: start.Add(25 * time.Hour), End: start.Add(27 * time.Hour)}}, InitialCash: "10", Costs: backtest.ExecutionScenario{FixedFee: "0", FeeBps: "0", BuyAdverseBps: "0", SellAdverseBps: "0"}, MinSamples: 2, MinNetReturnBps: &lo, MaxDrawdownBps: &hi})
		var rows []any
		for i := range 27 {
			at := start.Add(time.Duration(i) * time.Hour)
			rows = append(rows, map[string]any{"Start": at, "End": at.Add(time.Hour), "known_at": at.Add(time.Hour), "Open": 100, "High": 100, "Low": 100, "Close": 100, "Volume": 1})
		}
		tape := handoffJSON(t, map[string]any{"Source": "synthetic", "Origin": "synthetic", "Pair": "BTC/USD", "Synthetic": true, "Rows": rows})
		qualify := func(p []byte) backtest.QualificationReceipt {
			return backtest.Qualify(p, plan, handoffPin(plan), handoffPin(tape), bytes.NewReader(tape))
		}
		q := qualify(packet)
		require(t, q.Status == "NOT_PROVED" && q.Reason == "invalid_native_tape" && q.DatasetSHA256 == handoffPin(tape), q)
		q = qualify([]byte(syntheticCandidate))
		require(t, q.Status == "NOT_PROVED" && q.Reason == "native_config_required", q)
		dir := t.TempDir()
		manifest := handoffJSON(t, map[string]any{"Schema": "gelt.dossier.v1", "Source": "synthetic", "Origin": "synthetic", "AsOf": start, "StrategyID": c.Config.StrategyID, "ConfigSHA256": c.Digest, "Pins": map[string]string{"tape.json": handoffPin(tape)}})
		check(t, os.WriteFile(filepath.Join(dir, "manifest.json"), manifest, 0600))
		check(t, os.WriteFile(filepath.Join(dir, "tape.json"), tape, 0600))
		root, err := os.OpenRoot(dir)
		check(t, err)
		d := backtest.ReadDossier(root, handoffPin(manifest))
		check(t, root.Close())
		require(t, d.Status == "FAIL" && len(d.Checks) == 1 && d.Checks[0].Name == "manifest" && d.Checks[0].Reason == "invalid or non-native provenance", d)
	})
	t.Run("synthetic_loop", func(t *testing.T) {
		a, b := syntheticLoop(t), syntheticLoop(t)
		require(t, bytes.Equal(a, b) && handoffPin(a) == handoffPin(b), "independent traces differ")
		t.Logf("simulation only, native NOT_PROVED, SHA-256 %s / %s", handoffPin(a), handoffPin(b))
	})
	if elapsed := time.Since(started); elapsed >= 5*time.Second {
		t.Fatalf("synthetic handoff took %s", elapsed)
	}
}

// Score a separate invented 160-day hourly holdout with the same compiled
// candidate. Average round-trip returns after 10 bp slip and twice the 25 bp fee.
func syntheticHistory(t *testing.T, rule rules.V5, end time.Time) (int, int, money.Decimal) {
	const n = 160*24 + 2
	bars := make([]rules.HourV5, n)
	for i := range bars {
		at := end.Add(time.Duration(i-n) * time.Hour)
		v := big.NewRat(100, 1)
		if i < 24 && i%2 == 1 {
			v = big.NewRat(104, 1)
		}
		bars[i] = rules.HourV5{Symbol: "BTC/USD", TS: at, Known: at.Add(time.Hour), Open: v, High: v, Low: v, Close: v}
	}
	steps, err := rule.Replay(bars, 2, 10, nil, end)
	check(t, err)
	var entry *big.Rat
	var total big.Rat
	closed := 0
	for _, s := range steps {
		if s.Fill == nil {
			continue
		}
		fee := new(big.Rat).Mul(s.Fee, big.NewRat(2, 1))
		if s.Long {
			require(t, entry == nil, "duplicate buy")
			entry = new(big.Rat).Add(s.Fill, fee)
			continue
		}
		require(t, entry != nil, "unmatched sale")
		net := new(big.Rat).Sub(s.Fill, fee)
		total.Add(&total, net.Quo(net.Sub(net, entry), entry))
		closed++
		entry = nil
	}
	require(t, entry == nil && closed == 12 && len(steps) == 160*24, closed, len(steps))
	total.Mul(&total, big.NewRat(10000, int64(closed)))
	require(t, total.Num().IsInt64() && total.Denom().IsInt64(), total.String())
	return len(steps) / 24, closed, money.Int(total.Num().Int64()).Quo(money.Int(total.Denom().Int64()))
}

func syntheticLoop(t *testing.T) []byte {
	t.Helper()
	dir := t.TempDir()
	policy, err := os.ReadFile("../../cmd/gelt-lifecycle/policy.simulated.json")
	check(t, err)
	rule, err := rules.CompileV5([]byte(syntheticCandidate))
	check(t, err)
	start := time.Date(2025, 1, 1, 0, 0, 0, 0, time.UTC)
	days, closed, expectancy := syntheticHistory(t, rule, start)
	manifest := []byte(`{"version":1,"strategy_id":"synthetic","fee_bps":25,"slippage_bps":5,"starting_cash":"1024","rules":[` + syntheticCandidate + `]}`)
	rulesDir := filepath.Join(dir, "rules")
	check(t, os.Mkdir(rulesDir, 0700))
	check(t, os.WriteFile(filepath.Join(rulesDir, "synthetic.json"), manifest, 0600))
	const burn = 7 * 24
	bars := make([]shadowfleet.Bar, burn+1+2*24)
	for i := range bars {
		price := "100.1"
		if i < 16 && i%2 == 0 {
			price = "100"
		}
		bars[i] = shadowfleet.Bar{Symbol: "BTC/USD", T: start.Add(time.Duration(i) * time.Hour), O: price, H: price, L: price, C: price, V: "1"}
	}
	// The wiring runner commits its own v1 policy without evidence. Compare
	// every fill of its prefix to the public streaming seam used for v2.
	o := shadowfleet.Options{Mode: "replay", Dir: filepath.Join(dir, "wired"), Manifests: rulesDir, Tape: filepath.Join(dir, "synthetic.json")}
	check(t, os.WriteFile(o.Tape, tapeBytes(t, bars[:17]), 0600))
	wired, err := wiring.Replay(t.Context(), o)
	check(t, err)
	require(t, len(wired.States) == 1 && wired.States[0].Bars == 17, "wiring prefix")
	prefix, err := os.ReadFile(filepath.Join(o.Dir, "spine", "fleet", "synthetic.jsonl")) // #nosec G304 -- temporary fixture
	check(t, err)
	spine, err := shadowfleet.NewSpine(rulesDir)
	check(t, err)
	pin := handoffPin(tapeBytes(t, bars))
	state := filepath.Join(dir, "history")
	var trace bytes.Buffer
	var journal bytes.Buffer
	sides := 0
	qty := money.Int(0)
	floor := money.MustParse("0.000207247")
	states, err := spine.Walk(t.Context(), filepath.Join(dir, "stream"), pin, bars, func(ss []shadowfleet.State, lines [][]byte) error {
		s := ss[0]
		journal.Write(lines[0])
		trace.Write(lines[0])
		if s.Bars == 17 {
			require(t, bytes.Equal(prefix, trace.Bytes()), "wiring diverged")
		}
		var row struct {
			Fills []struct {
				Side             string
				Qty, SlippageUSD *big.Rat
			}
		}
		check(t, json.Unmarshal(lines[0], &row))
		for _, f := range row.Fills {
			require(t, f.Side == []string{"buy", "sell"}[sides%2], s.Bars, f.Side)
			open, ok := new(big.Rat).SetString(bars[s.Bars-1].O)
			require(t, ok && f.Qty.Sign() > 0 && f.SlippageUSD.Cmp(new(big.Rat).Mul(f.Qty, open.Quo(open, big.NewRat(2000, 1)))) == 0, "expected five bp fill cost")
			sides++
		}
		if s.Bars < burn-1 || (s.Bars > burn+3 && (s.Bars-burn-1)%24 != 0) {
			return nil
		}
		require(t, s.Config == handoffPin(manifest) && sides == 15 && s.Legs[0].Qty.Sign() > 0, s.Bars, sides)
		fleet := handoffJSON(t, map[string]any{"Schema": "gelt.synthetic.replay.v1", "Source": map[string]string{"Mode": "replay", "SHA256": pin}, "Fleet": ss})
		// Single sleeve has no peer correlation. Inject a one-bar adverse
		// slippage observation on the first hour after graduation.
		slip := 5
		if s.Bars == burn+1 {
			slip = 16
		}
		evidence := map[string]any{"strategy_id": s.ID, "mode": s.Mode, "rule_digest": s.Config, "bar_ts": s.Last, "oos_days": days, "closed_trades": closed, "net_expectancy_bps_2x": expectancy, "max_pairwise_corr": 0, "shadow_forward_days": s.Bars / 24, "shadow_trades": sides, "realized_slippage_bps": slip, "modeled_slippage_bps": 5}
		at := s.Last.Add(time.Hour)
		if s.Bars > burn && (s.Bars-burn-1)%24 == 0 {
			for _, shock := range []string{"ALPHA_DECAY", "FAST_BREAK"} {
				trace.Write(returnShock(t, dir, shock, (s.Bars-burn-1)/24, policy, fleet, evidence, s, at))
			}
		}
		if s.Bars > burn+3 {
			return nil
		}
		raw := handoffJSON(t, []any{evidence})
		positions := handoffJSON(t, map[string]any{"inventory": map[string]any{"BTC": floor.Add(qty)}, "sleeves": map[string]any{s.ID: map[string]any{"rule_digest": s.Config, "units": map[string]any{"BTC": qty}}}})
		prior := state
		if s.Bars == burn-1 {
			prior = ""
		}
		plan, err := router.Simulate(prior, policy, fleet, raw, at, positions)
		check(t, err)
		a := plan.Sleeves[s.ID]
		require(t, plan.Locked && plan.Floor == floor && (s.Bars == burn+2 || a.ReceiptKey != ""), plan)
		if s.Bars == burn {
			require(t, at.Sub(s.TradeFrom) == 7*24*time.Hour && sides >= 15, at, sides)
			require(t, a.Action == "PROMOTE" && a.Route == router.Paper && !a.Halt && a.Weight.Sign() > 0, a)
			// Copy the observed virtual quantity into the independent test ledger.
			qty, err = money.Parse(s.Legs[0].Qty.FloatString(9))
			check(t, err)
		} else {
			require(t, a.Route == router.ShadowOnly && a.Halt && a.Weight.IsZero() && plan.Inventory["BTC"] == floor, a)
			if s.Bars == burn+1 {
				require(t, a.Action == "DEMOTE" && a.Reason == "SLIPPAGE_DRIFT" && a.Flattened["BTC"] == qty && qty.Sign() > 0 && len(a.Positions) == 0, a)
				evidence["target_stage"] = "live_allocated"
				_, err = router.Simulate(prior, policy, fleet, handoffJSON(t, []any{evidence}), at, positions)
				require(t, errors.Is(err, lifecycle.ErrTier3), err)
				delete(evidence, "target_stage")
				evidence["initial_stage"] = "live_allocated"
				inert, err := router.Simulate("", policy, fleet, handoffJSON(t, []any{evidence}), at, positions)
				check(t, err)
				require(t, inert.Locked && inert.Sleeves[s.ID].Action == "DEMOTE" && inert.Inventory["BTC"] == floor, inert)
				qty = a.Positions["BTC"]
			} else {
				require(t, a.Action == "HOLD", a)
			}
		}
		trace.Write(handoffJSON(t, plan))
		for _, want := range []int{1, 0} {
			n, err := lifecycle.Run(state, policy, fleet, raw, at)
			check(t, err)
			require(t, n == want, n)
		}
		if s.Bars == burn {
			evidence["target_stage"] = "live_allocated"
			request := handoffJSON(t, []any{evidence})
			_, err = router.Simulate(state, policy, fleet, request, at, positions)
			require(t, errors.Is(err, lifecycle.ErrTier3), err)
			var grant map[string]json.RawMessage
			check(t, json.Unmarshal(policy, &grant))
			grant["tier3_locked"] = json.RawMessage("false")
			grant["owner_grant_digest"] = handoffJSON(t, pin)
			_, err = router.Simulate(state, handoffJSON(t, grant), fleet, request, at, positions)
			require(t, errors.Is(err, lifecycle.ErrTier3), err)
		}
		retry, err := router.Simulate(state, policy, fleet, raw, at, positions)
		check(t, err)
		require(t, retry.Sleeves[s.ID].Halt && retry.Sleeves[s.ID].Action != "PROMOTE", retry)
		return nil
	})
	check(t, err)
	require(t, states[0].Bars == len(bars) && states[0].Last.Equal(bars[len(bars)-1].T) && states[0].Legs[0].Qty.Sign() > 0, states)
	stored, err := os.ReadFile(filepath.Join(dir, "stream", "synthetic.jsonl")) // #nosec G304 -- temporary fixture
	check(t, err)
	require(t, bytes.Equal(journal.Bytes(), stored) && bytes.Count(stored, []byte("\n")) == len(bars), "dropped or changed shadow observations")
	receipts, err := os.ReadFile(filepath.Join(state, "receipts.jsonl")) // #nosec G304 -- temporary fixture
	check(t, err)
	rows := bytes.Split(bytes.TrimSpace(receipts), []byte("\n"))
	require(t, len(rows) == 5, len(rows))
	for i, want := range []string{"shadow_active", "paper_allocated", "demoted", "demoted", "shadow_active"} {
		var r lifecycle.Receipt
		check(t, json.Unmarshal(rows[i], &r))
		reason := []string{"SHADOW_BURN_IN", "POLICY_PASSED", "SLIPPAGE_DRIFT", "COOLDOWN", "COOLDOWN_COMPLETE"}[i]
		require(t, r.Reason == reason && r.To == want && r.Metrics["bar_unix"] == strconv.FormatInt(bars[burn-2+i].T.Unix(), 10), r)
	}
	trace.Write(receipts)
	return trace.Bytes()
}

// Fork the committed promotion before any shock. These deliberately injected
// stress paths are never inputs to qualification. Decay accepts UTC daily
// observations only, while the shadow book keeps processing every hour.
func returnShock(t *testing.T, dir, reason string, day int, policy, fleet []byte, observed map[string]any, s shadowfleet.State, at time.Time) []byte {
	t.Helper()
	branch := filepath.Join(dir, reason)
	if day == 0 {
		check(t, os.Mkdir(branch, 0700))
		root, err := os.OpenRoot(branch)
		check(t, err)
		for _, name := range []string{"binding.json", "receipts.jsonl"} {
			raw, err := os.ReadFile(filepath.Join(dir, "history", name)) // #nosec G304 -- test-only checkpoint
			check(t, err)
			check(t, root.WriteFile(name, raw, 0600))
		}
		check(t, root.Close())
	}
	// At eight observations slow loss reaches 14 or fast upside reaches
	// 11.2. Neither crosses its threshold at the preceding observation.
	shock, recovery := "-0.021", "0.04"
	if reason == "FAST_BREAK" {
		shock, recovery = "0.029", "0"
	}
	var path []any
	for i := 0; i < 8+day; i++ {
		value := shock
		if i >= 8 {
			value = recovery
		}
		path = append(path, map[string]any{"bar_ts": s.TradeFrom.AddDate(0, 0, i), "return": value, "slippage_bps": 5})
	}
	e := maps.Clone(observed)
	e["realized_slippage_bps"] = 5
	e["decay"] = map[string]any{"backtest_days": e["oos_days"], "backtest_end": s.TradeFrom.AddDate(0, 0, -1), "backtest_mean": "0", "backtest_sigma": "0.01", "forward": path}
	raw := handoffJSON(t, []any{e})
	qty := money.Int(0)
	if day == 0 {
		var err error
		qty, err = money.Parse(s.Legs[0].Qty.FloatString(9))
		check(t, err)
	}
	floor := money.MustParse("0.000207247")
	positions := handoffJSON(t, map[string]any{"inventory": map[string]any{"BTC": floor.Add(qty)}, "sleeves": map[string]any{s.ID: map[string]any{"rule_digest": s.Config, "units": map[string]any{"BTC": qty}}}})
	plan, err := router.Simulate(branch, policy, fleet, raw, at, positions)
	check(t, err)
	a := plan.Sleeves[s.ID]
	require(t, plan.Locked && plan.Inventory["BTC"] == floor && a.Halt && a.Route == router.ShadowOnly && a.Weight.IsZero(), plan)
	if day == 0 {
		require(t, a.Action == "DEMOTE" && a.Reason == reason && a.Flattened["BTC"] == qty && qty.Sign() > 0 && len(a.Positions) == 0, plan)
	} else {
		require(t, a.Action == "HOLD" && len(a.Flattened) == 0, a)
	}
	n, err := lifecycle.Run(branch, policy, fleet, raw, at)
	check(t, err)
	require(t, n == 1, n)
	data, err := os.ReadFile(filepath.Join(branch, "snapshot.json")) // #nosec G304 -- private simulation
	check(t, err)
	var snap lifecycle.Snapshot
	check(t, json.Unmarshal(data, &snap))
	r := snap.Recent[len(snap.Recent)-1]
	require(t, snap.Locked && r.Reason == []string{reason, "COOLDOWN", "COOLDOWN_COMPLETE"}[day] && r.To == []string{"demoted", "demoted", "shadow_active"}[day], r)
	return handoffJSON(t, []any{plan, r})
}
