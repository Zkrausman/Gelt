//go:build linux

package chaos_soak

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"gelt/internal/lifecycle"
	"gelt/internal/money"
	"gelt/internal/shadowfleet"
	"gelt/internal/wiring"
	"gelt/pkg/risk"
	"gelt/pkg/store"
)

func fixtureBytes(t *testing.T, dir, name string) []byte {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(dir, name)) // #nosec G304 -- synthetic files under t.TempDir
	check(t, err)
	return data
}

func lockedSnapshot(t *testing.T, dir string) lifecycle.Snapshot {
	t.Helper()
	var s lifecycle.Snapshot
	check(t, json.Unmarshal(fixtureBytes(t, dir, "snapshot.json"), &s))
	if !s.Locked || s.Mode != "replay" {
		t.Fatalf("unsafe snapshot: %+v", s)
	}
	return s
}

func TestLifecycleOscillation(t *testing.T) {
	t.Parallel()
	const policy = `{"schema":"lifecycle.policy.v1","min_oos_days":90,"min_closed_trades":12,
		"min_net_expectancy_bps_2x":"100","max_drawdown_bps":"2500","max_pairwise_corr":"0.6",
		"max_feed_age_seconds":86400,"max_slippage_drift_bps":"10","allocator_mode":"equal_weight",
		"max_strategy_weight":"0.45","min_cash_reserve":"0.1","tier3_locked":true,"cooldown_bars":2}`
	dir := t.TempDir()
	run := func(day int, breach bool, p string) (int, error) {
		at := time.Date(2025, 1, 1+day, 0, 0, 0, 0, time.UTC)
		id := fmt.Sprintf(`"strategy_id":"alpha","mode":"replay","bar_ts":"%s"`, at.Format(time.RFC3339))
		digest := strings.Repeat("a", 64)
		equity, dd := "100", "0"
		if breach {
			equity, dd = "74", "0.26"
		}
		fleet := fmt.Sprintf(`{"Schema":"gelt.synthetic.replay.v1","Source":{"Mode":"replay","SHA256":"%s"},
			"Fleet":[{%s,"Config":"%s","trade_from":"2024-01-01T00:00:00Z","Initial":"100","Peak":"100",
			"Equity":"%s","Drawdown":"%s","Bars":%d,"Legs":[{"Symbol":"BTC/USD"}],"Freshness":"current"}]}`, digest, id, digest, equity, dd, 366+day)
		evidence := fmt.Sprintf(`[{%s,"rule_digest":"%s","oos_days":90,"closed_trades":12,"net_expectancy_bps_2x":"120",
			"max_pairwise_corr":"0.19","realized_slippage_bps":"5","modeled_slippage_bps":"5"}]`, id, digest)
		return lifecycle.Run(dir, []byte(p), []byte(fleet), []byte(evidence), at)
	}
	const paper, down, shadow = "paper_allocated", "demoted", "shadow_active"
	for day, want := range []struct {
		breach        bool
		stage, reason string
	}{
		{false, paper, "POLICY_PASSED"},
		{true, down, "DRAWDOWN_BREACH"},
		{false, down, "COOLDOWN"},
		{true, down, "DRAWDOWN_BREACH"},
		{false, down, "COOLDOWN"},
		{false, shadow, "COOLDOWN_COMPLETE"},
		{false, paper, "POLICY_PASSED"},
		{true, down, "DRAWDOWN_BREACH"},
		{false, down, "COOLDOWN"},
		{false, shadow, "COOLDOWN_COMPLETE"},
		{false, paper, "POLICY_PASSED"},
	} {
		if day == 6 {
			// This clean bar would promote. A failed attempt must leave even the
			// damaged input untouched until the fixture explicitly restores it.
			for _, file := range []string{"binding.json", "receipts.jsonl", "policy"} {
				p := policy
				var good []byte
				if file == "policy" {
					p = strings.Replace(policy, "true", "false", 1)
				} else {
					good = fixtureBytes(t, dir, file)
					check(t, os.WriteFile(filepath.Join(dir, file), good[:len(good)/2], 0600))
				}
				before := map[string][]byte{}
				for _, name := range []string{"binding.json", "receipts.jsonl", "snapshot.json", "alerts.jsonl"} {
					before[name] = fixtureBytes(t, dir, name)
				}
				n, err := run(day, false, p)
				if n != 0 || err == nil || file == "policy" && !errors.Is(err, lifecycle.ErrTier3) {
					t.Fatalf("%s returned %d, %v", file, n, err)
				}
				for name, data := range before {
					if !bytes.Equal(data, fixtureBytes(t, dir, name)) {
						t.Fatalf("%s changed after %s fault", name, file)
					}
				}
				if lockedSnapshot(t, dir).Stages["alpha"] != shadow {
					t.Fatal("promoted on fault")
				}
				if good != nil {
					check(t, os.WriteFile(filepath.Join(dir, file), good, 0600))
				}
			}
		}
		// Re-observing a clean bar cannot earn another credit or promote
		// directly from a freshly completed cooldown.
		counts := []int{1}
		if want.reason == "COOLDOWN" || want.stage == shadow {
			counts = append(counts, 0)
		}
		for _, count := range counts {
			n, err := run(day, want.breach, policy)
			check(t, err)
			s := lockedSnapshot(t, dir)
			if n != count || len(s.Recent) != day+1 || s.Stages["alpha"] != want.stage || s.Recent[day].Reason != want.reason {
				t.Fatalf("day %d appended %d, stages %v, receipts %v", day, n, s.Stages, s.Recent)
			}
		}
	}
}

func TestLifecycleManifest(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	tape := filepath.Join(t.TempDir(), "bars.json")
	check(t, os.WriteFile(tape, []byte(`[
		{"Symbol":"BTC/USD","T":"2025-01-01T00:00:00Z","O":"10000","H":"10000","L":"10000","C":"10000","V":"500"},
		{"Symbol":"ETH/USD","T":"2025-01-01T00:00:00Z","O":"100","H":"100","L":"100","C":"100","V":"500"}]`), 0600))
	for _, symbol := range []string{"BTC", "ETH"} {
		manifest := fmt.Sprintf(`{"version":1,"strategy_id":"%s-window","fee_bps":25,"slippage_bps":5,"starting_cash":"10000",
			"rules":[{"schema":"crypto-rules/v3","venue":"alpaca","symbol":"%s/USD","timeframe":"1d","position":"LONG",
			"target_weight":1,"feature":"donchian_channel","kind":"close","warmup":3,"sizing":"fixed","entry_n":2}]}`, strings.ToLower(symbol), symbol)
		check(t, os.WriteFile(filepath.Join(dir, symbol+".json"), []byte(manifest), 0600))
	}
	opts := shadowfleet.Options{Mode: "replay", Dir: t.TempDir(), Manifests: dir, Tape: tape}
	_, err := wiring.Replay(t.Context(), opts)
	check(t, err)
	lockedSnapshot(t, filepath.Join(opts.Dir, "spine", "lifecycle"))
	check(t, os.WriteFile(filepath.Join(dir, "BTC.json"), []byte(`{"version":`), 0600))
	opts.Dir = t.TempDir()
	result, err := wiring.Replay(t.Context(), opts)
	if err == nil || !strings.Contains(err.Error(), "expected two compiled strategies") || result.Console != nil {
		t.Fatalf("corrupt manifest: %v", err)
	}
	if _, err = os.Stat(filepath.Join(opts.Dir, "spine", "lifecycle")); !os.IsNotExist(err) {
		t.Fatalf("unexpected lifecycle output: %v", err)
	}
}

// Hold a WAL read snapshot across both strategies' writes. Each simulated
// client uses one connection, as in the production FleetStore.
func TestLifecycleContendedBooks(t *testing.T) {
	ctx := t.Context()
	path := filepath.Join(t.TempDir(), "fleet.db")
	reader, writer := open(t, path), open(t, path)
	at := time.Date(2025, 1, 1, 0, 0, 0, 0, time.UTC)
	one, floor, unit := money.Int(1), money.MustParse("0.000207247"), money.MustParse("0.000000001")
	held := floor.Add(unit)
	bar := store.MarketBar{Symbol: "BTC/USD", Timeframe: "1d", Timestamp: at, Open: one, High: one, Low: one, Close: one, Volume: one, Source: "synthetic"}
	steps := make([]store.BarStep, 0, 2)
	for _, id := range []string{"alpha", "beta"} {
		check(t, writer.RegisterStrategy(ctx, store.Strategy{ID: id, Symbol: bar.Symbol, RuleDigest: id, SchemaName: "fixture", Stage: "shadow", ConfigJSON: "{}", CreatedUTC: at}))
		book := store.VirtualBook{StrategyID: id, Mode: "replay", Cash: one.Sub(held), Qty: held, Basis: held, Equity: one, PeakEquity: one, LastBar: at, Freshness: "current"}
		step := store.BarStep{Bar: bar, Book: book, Initial: &one, Regime: "stress", Fills: []store.FleetFill{{ID: "buy", Side: "buy", Qty: held, Price: one}}}
		check(t, writer.ApplyBarStep(ctx, step))
		stored, err := reader.Book(ctx, id)
		check(t, err)
		if stored != book {
			t.Fatalf("initial %s: %+v", id, stored)
		}
		g, err := risk.NewGovernor(risk.GovernorPolicy{MaxGrossExposure: one, MaxAssetWeight: one, MaxClusterWeight: one, MaxDailyLossBPS: money.Int(500), MaxRollingDrawdownBPS: money.Int(1500), CooldownBars: 2, MaxSnapshotAgeSeconds: 300, OwnerBTCFloor: floor})
		check(t, err)
		s := risk.GovernorSnapshot{Bar: 1, AsOf: at, Equity: one, DayOpenEquity: one, RollingPeakEquity: one, Cash: stored.Cash, Positions: map[string]risk.SpotMark{bar.Symbol: {Qty: stored.Qty, Price: one}}}
		sell := func(q money.Decimal) risk.GovernorDecision {
			return g.PreTrade(at, s, risk.SpotProposal{Symbol: bar.Symbol, Side: "SELL", Qty: q})
		}
		if d := sell(unit.Add(unit)); d.Action != risk.Block || !d.ApprovedQty.IsZero() || len(d.ReasonCodes) != 1 || d.ReasonCodes[0] != "OWNER_BTC_FLOOR_PROTECTED" {
			t.Fatal(d)
		}
		d := sell(unit)
		if d.Action != risk.Allow || d.ApprovedQty != unit {
			t.Fatal(d)
		}
		step.Bar.Timestamp = at.AddDate(0, 0, 1)
		step.Book.LastBar = step.Bar.Timestamp
		step.Book.Qty = stored.Qty.Sub(d.ApprovedQty)
		step.Book.Basis = step.Book.Qty
		step.Book.Cash = stored.Cash.Add(d.ApprovedQty)
		step.Fills = []store.FleetFill{{ID: "sell", Side: "sell", Qty: d.ApprovedQty, Price: one}}
		steps = append(steps, step)
	}

	var before bytes.Buffer
	check(t, reader.ExportJSONL(ctx, &before))
	// Duplicate fill IDs fail after the bar, point and first fill are staged.
	for _, step := range steps {
		step.Fills = append(step.Fills, step.Fills[0])
		if err := writer.ApplyBarStep(ctx, step); !errors.Is(err, store.ErrConflict) {
			t.Fatalf("fault: %v", err)
		}
		var after bytes.Buffer
		check(t, reader.ExportJSONL(ctx, &after))
		if !bytes.Equal(before.Bytes(), after.Bytes()) {
			t.Fatal("partial transaction persisted")
		}
	}

	r, w := io.Pipe()
	defer func() { _ = r.Close() }()
	go func() { _ = w.CloseWithError(reader.ExportJSONL(ctx, w)) }()
	var snapshot bytes.Buffer
	_, err := io.CopyN(&snapshot, r, 1) // The first row pins the read transaction.
	check(t, err)
	done := make(chan error, len(steps))
	start := make(chan struct{})
	for _, step := range steps {
		go func() {
			<-start
			done <- writer.ApplyBarStep(ctx, step)
		}()
	}
	close(start)
	for range steps {
		check(t, <-done)
	}
	_, err = io.Copy(&snapshot, r)
	check(t, err)
	if !bytes.Equal(snapshot.Bytes(), before.Bytes()) {
		t.Fatal("torn read during writes")
	}
	for _, step := range steps {
		if err := writer.ApplyBarStep(ctx, step); !errors.Is(err, store.ErrDuplicate) {
			t.Fatalf("retry: %v", err)
		}
		got, err := reader.Book(ctx, step.Book.StrategyID)
		check(t, err)
		if got != step.Book || got.Qty != floor || got.Cash.Add(got.Basis) != one {
			t.Fatalf("post-retry book: %+v", got)
		}
	}
	check(t, reader.VerifyIntegrity(ctx))
}
