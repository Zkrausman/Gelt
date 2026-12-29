//go:build linux

package shadow_e2e

import (
	"bytes"
	"context"
	"encoding/json"
	"runtime/debug"
	"slices"
	"strings"
	"testing"
	"time"

	"gelt/internal/router"
)

// Every preview and commit starts a new process. Only the private journal
// survives. The generic policy permits 15 bps, so a plain lifecycle pass
// on day four must not be mistaken for capped-core eligibility.
func TestCappedCoreDemoteReentry(t *testing.T) {
	dir := matrixDir(t)
	info, ok := debug.ReadBuildInfo()
	race := ok && slices.Contains(info.Settings, debug.BuildSetting{Key: "-race", Value: "true"})
	buildSoakCommands(t, dir, race)

	const budget = 3 * time.Second
	start := time.Now()
	ctx, cancel := context.WithDeadline(t.Context(), start.Add(budget))
	defer cancel()
	c := soakCommands{dir: dir, chaosCLI: chaosCLI{ctx: ctx, scratch: matrixDir(t)}}
	state := matrixDir(t)
	const id = "barbell500-lowvol-capped-core-invvol"
	const floor = "0.000207247"
	digest := strings.Repeat("a", 64)
	policy := soakFile(t, "policy.json", []byte(`{
		"schema":"lifecycle.policy.v2","tier3_locked":true,"cooldown_bars":2,
		"min_oos_days":90,"min_closed_trades":12,"min_net_expectancy_bps_2x":"100",
		"max_drawdown_bps":"2500","max_pairwise_corr":"0.60","max_feed_age_seconds":86400,
		"max_slippage_drift_bps":"15","allocator_mode":"equal_weight",
		"max_strategy_weight":"0.45","min_cash_reserve":"0.10"}`))
	positions := func(btc, held, shares string) string {
		return soakFile(t, "positions.json", matrixJSON(t, soakRow{
			"inventory": soakRow{"BTC": btc, "GLD": shares},
			"sleeves":   soakRow{id: soakRow{"rule_digest": digest, "units": soakRow{"BTC": held, "GLD": shares}}},
		}))
	}
	funded := positions("0.002707247", "0.0025", "1.25")
	flat := positions(floor, "0", "0")
	for day, step := range []struct {
		action, slip, reason string
		count                int
	}{
		{"PAPER_ELIGIBLE", "5", "POLICY_PASSED", 0},
		{"FLATTEN_TO_ZERO", "5", "DRAWDOWN_BREACH", 0},
		{"COOLDOWN", "15", "COOLDOWN", 1},
		{"FLATTEN_TO_ZERO", "15.00000000000000000001", "SLIPPAGE_DRIFT", 0},
		{"COOLDOWN", "15", "POLICY_PASSED", 1},
		{"PAPER_ELIGIBLE", "15", "HOLD", 2},
	} {
		at := time.Date(2025, 1, 7+day, 0, 0, 0, 0, time.UTC)
		book := soakRow{
			"strategy_id": id, "mode": "replay", "bar_ts": at, "Config": digest,
			"trade_from": "2024-12-01T00:00:00Z", "Bars": 38 + day, "Freshness": "current",
			"Initial": "100", "Peak": "100", "Equity": "100", "Drawdown": "0",
			"Legs": []soakRow{{"Symbol": "GLD/ETF"}, {"Symbol": "BTC/USD"}},
		}
		if day == 1 {
			book["Equity"], book["Drawdown"] = "70", "0.30"
		}
		fleet := soakRow{
			"Schema": "gelt.synthetic.replay.v1", "Fleet": []soakRow{book},
			"Source": soakRow{"Mode": "replay", "SHA256": strings.Repeat("f", 64)},
		}
		evidence := []soakRow{{
			"strategy_id": id, "mode": "replay", "bar_ts": at, "rule_digest": digest,
			"shadow_forward_days": 14, "shadow_trades": 15, "oos_days": 90, "closed_trades": 12,
			"net_expectancy_bps_2x": "120", "max_pairwise_corr": "0.19",
			"realized_slippage_bps": step.slip, "modeled_slippage_bps": "5", "decay": soakDecay(at, day, ""),
		}}
		args := []string{"-policy", policy, "-as-of", at.Format(time.RFC3339),
			"-fleet", soakFile(t, "fleet.json", matrixJSON(t, fleet)),
			"-evidence", soakFile(t, "evidence.json", matrixJSON(t, evidence))}
		if day > 0 {
			args = append(args, "-state", state)
		}
		pos := flat
		if day == 1 {
			pos = funded
		}
		preview := append(slices.Clone(args), "-route-plan", "-positions", pos)
		raw := c.invoke(t, "gelt-lifecycle", 0, "", preview...)
		var plan router.Plan
		check(t, json.Unmarshal(raw, &plan))
		s := plan.Sleeves[id]
		require(t, plan.Locked && plan.Floor.String() == floor && plan.Inventory["BTC"].String() == floor &&
			plan.Inventory["GLD"].IsZero() && len(plan.Sleeves) == 1 && plan.MockPaper == nil, day, string(raw))
		require(t, s.Action == step.action && s.Reason == step.reason && s.CleanBars == step.count &&
			s.Route == router.ShadowOnly && s.Halt && s.Weight.IsZero() && s.ReceiptKey != "", day, string(raw))
		if day == 1 {
			require(t, len(s.Positions) == 0 && s.Flattened["BTC"].String() == "0.0025" &&
				s.Flattened["GLD"].String() == "1.25", string(raw))
		}
		if day == 4 {
			retry := c.invoke(t, "gelt-lifecycle", 0, "", preview...)
			require(t, bytes.Equal(raw, retry), "unstable cooldown preview", string(retry))
		}
		if day == 0 {
			args = append(args, "-state", state)
		}
		c.invoke(t, "gelt-lifecycle", 0, "", args...)
	}
	elapsed := time.Since(start)
	require(t, elapsed < budget && ctx.Err() == nil, "capped-core deadline", elapsed, ctx.Err())
	t.Logf("compiled capped-core sequence excluding builds: %s (race=%t)", elapsed, race)
}
