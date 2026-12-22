package lifecycle

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"math/big"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"gelt/internal/money"
	"gelt/pkg/notify"
)

func read(t *testing.T, path string) []byte {
	t.Helper()
	raw, err := os.ReadFile(path) // #nosec G304 -- test fixture
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

func example(t *testing.T) []byte { return read(t, "../../cmd/gelt-lifecycle/policy.example.json") }

var start = time.Date(2025, 1, 1, 0, 0, 0, 0, time.UTC)

func inputs(day int, dd, fresh, slip string) ([]byte, []byte, time.Time) {
	at := start.AddDate(0, 0, day)
	common := fmt.Sprintf(`"strategy_id":"alpha","mode":"replay","bar_ts":"%s"`, at.Format(time.RFC3339))
	digest := strings.Repeat("a", 64)
	f := fmt.Sprintf(`{"Schema":"gelt.synthetic.replay.v1","Source":{"Mode":"replay","SHA256":"%s"},"Fleet":[{%s,"Config":"%s","trade_from":"2024-01-01T00:00:00Z","Initial":"100","Peak":"100","Equity":"50/3","Drawdown":"%s","Bars":%d,"Legs":[{"Symbol":"BTC/USD","Fees":"50/3"}],"Freshness":"%s"}]}`, digest, common, digest, dd, 365+day, fresh)
	e := fmt.Sprintf(`[{%s,"rule_digest":"%s","oos_days":90,"closed_trades":12,"net_expectancy_bps_2x":"120","max_pairwise_corr":"0.19","realized_slippage_bps":"%s","modeled_slippage_bps":"5","volatility":"0"}]`, common, digest, slip)
	return []byte(f), []byte(e), at
}

func tick(t *testing.T, dir string, day int, dd, fresh, slip string, age time.Duration, want int) Snapshot {
	t.Helper()
	f, e, at := inputs(day, dd, fresh, slip)
	n, err := Run(dir, example(t), f, e, at.Add(age))
	if err != nil || n != want {
		t.Fatalf("got %d, want %d, error %v", n, want, err)
	}
	var snap Snapshot
	if err = json.Unmarshal(read(t, filepath.Join(dir, "snapshot.json")), &snap); err != nil {
		t.Fatal(err)
	}
	return snap
}

func TestSafetyAndRestart(t *testing.T) {
	for _, tc := range []struct {
		dd, slip, reason string
		day              int
	}{
		{"0.26", "5", "DRAWDOWN_BREACH", 1}, {"0.18", "15.0000000000000000001", "SLIPPAGE_DRIFT", 1}, {"13/50", "5", "DRAWDOWN_BREACH", 0},
	} {
		dir := t.TempDir()
		s := tick(t, dir, 0, "0.18", "current", "15", 0, 1)
		if !s.Locked || s.Stages["alpha"] != paper || s.Recent[0].Metrics["drawdown_bps"] != "1800" || s.Allocations["alpha"].String() != "0.45" {
			t.Fatal(s)
		}
		tick(t, dir, 0, "0.18", "current", "15", 0, 0)
		s = tick(t, dir, tc.day, tc.dd, "current", tc.slip, 25*time.Hour, 1)
		if len(s.Recent) != 2 || s.Recent[1].Reason != tc.reason || s.Stages["alpha"] != demoted || s.Cash != one {
			t.Fatal(s)
		}
		tick(t, dir, tc.day, tc.dd, "current", tc.slip, 25*time.Hour, 0)
		audit := string(read(t, filepath.Join(dir, "alerts.jsonl")))
		for _, kind := range []notify.EventType{notify.StrategyPromoted, notify.StrategyDemoted, notify.FeedGap} {
			if strings.Count(audit, string(kind)) != 1 || strings.Contains(audit, "[redacted]") {
				t.Fatal(audit)
			}
		}
	}
}

func TestFreezeCooldownAndPause(t *testing.T) {
	for _, fresh := range []string{"gap", "halted", "", "current"} {
		age := time.Duration(0)
		if fresh == "current" {
			age = 25 * time.Hour
		}
		s := tick(t, t.TempDir(), 0, "0", fresh, "5", age, 1)
		if s.Recent[0].Reason != frozen || s.Stages["alpha"] != shadow || s.Cash != one {
			t.Fatal(s)
		}
	}
	dir := t.TempDir()
	for day, want := range []string{paper, demoted, demoted, demoted, demoted, shadow, paper, demoted, paused} {
		dd, fresh := "0", "current"
		if day == 1 || day == 7 {
			dd = "0.26"
		}
		if day == 3 {
			fresh = "gap"
		}
		if day == 8 {
			fresh = "halted"
		}
		s := tick(t, dir, day, dd, fresh, "5", 0, 1)
		if s.Stages["alpha"] != want {
			t.Fatal(day, s)
		}
		tick(t, dir, day, dd, fresh, "5", 0, 0)
	}
	if !bytes.Contains(read(t, filepath.Join(dir, "alerts.jsonl")), []byte(notify.CircuitBreakerTripped)) {
		t.Fatal("no breaker")
	}
}

func TestIsolation(t *testing.T) {
	f, e, at := inputs(0, "0", "current", "5")
	p := example(t)
	dir := t.TempDir()
	for _, tc := range []struct {
		p, f, e []byte
		gate    bool
	}{
		{bytes.ReplaceAll(p, []byte("true"), []byte("false")), f, e, true},
		{p, f, []byte(`[{"target_stage":"live_allocated"}]`), true},
		{p, bytes.ReplaceAll(f, []byte(`"mode":"replay"`), []byte(`"mode":"live-forward"`)), e, false},
		{p, f, bytes.ReplaceAll(e, []byte("replay"), []byte("live-forward")), false},
		{append([]byte(`{"tier3_locked":false,`), p[1:]...), f, e, false},
		{bytes.ReplaceAll(p, []byte(`"min_closed_trades": 12,`), nil), f, e, false},
		{p, f, []byte(`[{"target_stage":"paper_allocated"}]`), false},
	} {
		if _, err := Run(dir, tc.p, tc.f, tc.e, at); err == nil || tc.gate && !errors.Is(err, ErrTier3) {
			t.Fatal(err)
		}
	}
	forward := read(t, "../shadowfleet/testdata/forward-gap.json")
	if _, err := Run(dir, p, forward, nil, at); err != nil {
		t.Fatal(err)
	}
	if _, err := Run(dir, p, f, e, at); err == nil {
		t.Fatal("mixed journal")
	}
}

func TestAllocation(t *testing.T) {
	for _, mode := range []string{"equal_weight", "inverse_vol", "risk_parity"} {
		p := policy{Allocator: mode, Reserve: money.MustParse("0.1"), Cap: money.MustParse("0.45")}
		rows := map[string]Receipt{}
		for i, v := range []string{"0", "0.2", "0.3", "0.1"} {
			w, c, err := allocate(p, rows)
			if err != nil || c.Cmp(p.Reserve) < 0 || len(w) != i || i == 1 && w["0"] != p.Cap {
				t.Fatal(mode, w, c, err)
			}
			total := c
			for _, weight := range w {
				if weight.Sign() < 0 || weight.Cmp(p.Cap) > 0 {
					t.Fatal(weight)
				}
				total = total.Add(weight)
			}
			if total != one {
				t.Fatal(total)
			}
			rows[fmt.Sprint(i)] = Receipt{To: paper, Metrics: map[string]string{"volatility": v}}
		}
	}
}

func TestRecurringJournal(t *testing.T) {
	d, err := exact(big.NewRat(50, 3))
	if err != nil || d.Mul(money.Int(3)) != money.Int(50) || d.Fixed(8) != "16.66666667" {
		t.Fatal(d, err)
	}
	dir := t.TempDir()
	s := tick(t, dir, 0, "1/600", "current", "5", 0, 1)
	display, err := s.Recent[0].DisplayMetric("drawdown_bps")
	if err != nil || display != "16.66666667" || s.Recent[0].Metrics["drawdown_bps"] != "50/3" {
		t.Fatal(s)
	}
	tick(t, dir, 0, "1/600", "current", "5", 0, 0)
}

func TestJournalIntegrityAndNoStageSkipping(t *testing.T) {
	dir := t.TempDir()
	for day, want := range []string{"compiled", "qualified", shadow, paper, demoted, paused, retired, retired} {
		f, e, at := inputs(day, "0.18", "current", "5")
		if day == 0 {
			e = bytes.Replace(e, []byte("{"), []byte(`{"initial_stage":"proposed",`), 1)
		}
		if day >= 4 && day <= 6 {
			e = bytes.Replace(e, []byte("{"), []byte(`{"target_stage":"`+want+`",`), 1)
		}
		for _, count := range []int{1, 0} {
			n, err := Run(dir, example(t), f, e, at)
			if err != nil || n != count {
				t.Fatal(day, n, err)
			}
		}
		var s Snapshot
		if err := json.Unmarshal(read(t, filepath.Join(dir, "snapshot.json")), &s); err != nil || s.Stages["alpha"] != want {
			t.Fatal(day, s, err)
		}
	}
	path := filepath.Join(dir, "receipts.jsonl")
	raw := read(t, path)
	f, e, at := inputs(8, "0", "current", "5")
	for _, bad := range [][]byte{nil, append(bytes.Clone(raw), raw...), append(bytes.Clone(raw), '{'), bytes.Replace(raw, []byte("1800"), []byte("1801"), 1)} {
		if err := os.WriteFile(path, bad, 0600); err != nil {
			t.Fatal(err)
		}
		if _, err := Run(dir, example(t), f, e, at); err == nil {
			t.Fatal("accepted damaged journal")
		}
	}
}

func TestMissingVolDoesNotBlockPeerDemotion(t *testing.T) {
	dir := t.TempDir()
	p := bytes.ReplaceAll(example(t), []byte("equal_weight"), []byte("inverse_vol"))
	for day := range 2 {
		f, e, at := inputs(day, "0.18", "current", "5")
		var fleet export
		var rows []evidence
		if err := json.Unmarshal(f, &fleet); err != nil {
			t.Fatal(err)
		}
		if err := json.Unmarshal(e, &rows); err != nil {
			t.Fatal(err)
		}
		b := fleet.Fleet[0]
		b.ID = "beta"
		other := rows[0]
		other.ID = b.ID
		if day == 1 {
			b.Drawdown = big.NewRat(13, 50)
			b.Freshness = "gap"
			rows = nil
		} else {
			rows = append(rows, other)
		}
		fleet.Fleet = append(fleet.Fleet, b)
		f, err := json.Marshal(fleet)
		if err != nil {
			t.Fatal(err)
		}
		e, err = json.Marshal(rows)
		if err != nil {
			t.Fatal(err)
		}
		if n, err := Run(dir, p, f, e, at); err != nil || n != 2 {
			t.Fatal(n, err)
		}
	}
	var snap Snapshot
	if err := json.Unmarshal(read(t, filepath.Join(dir, "snapshot.json")), &snap); err != nil || snap.Stages["beta"] != demoted || snap.Cash != one {
		t.Fatal(snap, err)
	}
}

func TestSameBarHalt(t *testing.T) {
	dir := t.TempDir()
	tick(t, dir, 0, "0", "current", "5", 0, 1)
	tick(t, dir, 1, "0.26", "gap", "5", 0, 1)
	s := tick(t, dir, 1, "0.26", "halted", "5", 0, 1)
	if s.Stages["alpha"] != paused {
		t.Fatal(s)
	}
	tick(t, dir, 1, "0.26", "halted", "5", 0, 0)
}

func TestStaleFleetFreezesAndDemotesTogether(t *testing.T) {
	dir := t.TempDir()
	tick(t, dir, 0, "0.18", "current", "5", 0, 1)
	f, e, at := inputs(1, "0.26", "current", "5")
	var fleet export
	var rows []evidence
	if err := json.Unmarshal(f, &fleet); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(e, &rows); err != nil {
		t.Fatal(err)
	}
	b := fleet.Fleet[0]
	b.ID = "beta"
	b.Drawdown = big.NewRat(18, 100)
	other := rows[0]
	other.ID = b.ID
	fleet.Fleet = append(fleet.Fleet, b)
	f, err := json.Marshal(fleet)
	if err != nil {
		t.Fatal(err)
	}
	e, err = json.Marshal(append(rows, other))
	if err != nil {
		t.Fatal(err)
	}
	if n, err := Run(dir, example(t), f, e, at.Add(24*time.Hour+time.Nanosecond)); err != nil || n != 2 {
		t.Fatal(n, err)
	}
	var snap Snapshot
	if err := json.Unmarshal(read(t, filepath.Join(dir, "snapshot.json")), &snap); err != nil || snap.Stages["alpha"] != demoted || snap.Stages["beta"] != shadow || snap.Recent[2].Reason != frozen {
		t.Fatal(snap, err)
	}
}

func TestSameBarInvalidationResetsCooldown(t *testing.T) {
	for _, tc := range []struct{ fresh, dd string }{{"gap", "0"}, {"current", "0.26"}} {
		dir := t.TempDir()
		tick(t, dir, 0, "0", "current", "5", 0, 1)
		tick(t, dir, 1, "0.26", "current", "5", 0, 1)
		tick(t, dir, 2, "0", "current", "5", 0, 1)
		tick(t, dir, 2, tc.dd, tc.fresh, "5", 0, 0)
		tick(t, dir, 2, "0", "current", "5", 0, 0)
		s := tick(t, dir, 3, "0", "current", "5", 0, 1)
		if s.Stages["alpha"] != demoted || s.Recent[3].Metrics["clean_bars"] != "1" {
			t.Errorf("after %v got %s, clean bars %s", tc, s.Stages["alpha"], s.Recent[3].Metrics["clean_bars"])
		}
		s = tick(t, dir, 4, "0", "current", "5", 0, 1)
		if s.Stages["alpha"] != shadow {
			t.Errorf("after second clean bar got %s", s.Stages["alpha"])
		}
	}
}

func TestDuplicateUnlockSentinel(t *testing.T) {
	for _, fields := range []string{`"tier3_locked":true,"tier3_locked":false`, `"tier3_locked":false,"tier3_locked":true`} {
		raw := bytes.Replace(example(t), []byte(`"tier3_locked": true`), []byte(fields), 1)
		if _, err := parsePolicy(raw); !errors.Is(err, ErrTier3) {
			t.Errorf("unlock error %v", err)
		}
	}
}

func TestAsymmetricForwardGates(t *testing.T) {
	raw := bytes.Replace(example(t), []byte("policy.v1"), []byte("policy.v2"), 1)
	p, err := parsePolicy(raw)
	if err != nil || p.MinShadowForwardDays != 7 || p.MinShadowTrades != 15 || p.MinPaperDays != 90 || !p.Locked {
		t.Fatal(p, err)
	}
	unlock := bytes.Replace(raw, []byte(`"tier3_locked": true`), []byte(`"tier3_locked":false,"owner_grant_digest":"`+strings.Repeat("a", 64)+`"`), 1)
	if _, err := parsePolicy(unlock); !errors.Is(err, ErrTier3) {
		t.Fatal("grant cannot unlock Tier 3", err)
	}
	for _, patch := range []string{`"min_paper_days":89`, `"min_shadow_forward_days":0`, `"min_shadow_trades":null`, `"owner_grant_digest":"abc"`} {
		if _, err := parsePolicy(bytes.Replace(raw, []byte("{"), []byte("{"+patch+","), 1)); err == nil {
			t.Fatal(patch)
		}
	}
	f, b, at := inputs(0, "0", "current", "5")
	fleet, rows, err := parseInputs(f, b)
	if err != nil {
		t.Fatal(err)
	}
	s := fleet.Fleet[0]
	e := rows[s.ID]
	for _, tc := range []struct {
		days, trades, oos int
		want              string
	}{
		{6, 15, 90, shadow}, {7, 14, 90, shadow}, {7, 15, 89, shadow}, {7, 15, 90, paper},
	} {
		e.ShadowDays, e.ShadowTrades, e.Days = &tc.days, &tc.trades, &tc.oos
		r, err := decide(s, e, Receipt{}, at, time.Time{}, p)
		if err != nil || r.To != tc.want {
			t.Fatal(tc, r, err)
		}
	}
	s.TradeFrom = at.AddDate(0, 0, -5)
	if r, err := decide(s, e, Receipt{}, at, time.Time{}, p); err != nil || r.To != shadow {
		t.Fatal("inflated forward tenure", r, err)
	}
	s = fleet.Fleet[0]
	prior, err := decide(s, e, Receipt{}, at, time.Time{}, p)
	if err != nil || prior.To != paper {
		t.Fatal(prior, err)
	}
	for day := 1; day <= 90; day++ {
		s.Last = at.AddDate(0, 0, day)
		e.Bar = s.Last
		r, err := decide(s, e, prior, s.Last, time.Time{}, p)
		if err != nil || r.To != paper || r.Metrics["paper_days"] != fmt.Sprint(day) || (r.Metrics["paper_age_met"] == "1") != (day >= 90) || r.Metrics["owner_gate_required"] != "1" {
			t.Fatal(day, r, err)
		}
		e.Target = live
		if _, err := decide(s, e, prior, s.Last, time.Time{}, p); !errors.Is(err, ErrTier3) {
			t.Fatal(day, err)
		}
		e.Target = ""
		prior = r
	}
	s.Last = s.Last.AddDate(0, 0, 2)
	if r, err := decide(s, e, prior, s.Last, time.Time{}, p); err != nil || r.Metrics["paper_days"] != "0" {
		t.Fatal("gap credited", r, err)
	}
}

func TestV2ImmediateDemotionAndReentry(t *testing.T) {
	policyJSON := read(t, "../../cmd/gelt-lifecycle/policy.simulated.json")
	for _, cause := range []string{"DRAWDOWN_BREACH", "SLIPPAGE_DRIFT", "ALPHA_DECAY", "FAST_BREAK"} {
		t.Run(cause, func(t *testing.T) {
			dir := t.TempDir()
			for i := 0; i < 2; i++ {
				day := 9
				dd, slip := "0", "5"
				if i == 1 && cause == "DRAWDOWN_BREACH" {
					dd = "0.26"
				}
				if i == 1 && cause == "SLIPPAGE_DRIFT" {
					slip = "16"
				}
				f, e, at := inputs(day, dd, "current", slip)
				var rows []evidence
				if err := json.Unmarshal(e, &rows); err != nil {
					t.Fatal(err)
				}
				if i == 0 {
					days, trades := 10, 17
					rows[0].ShadowDays, rows[0].ShadowTrades = &days, &trades
				} else if cause == "ALPHA_DECAY" || cause == "FAST_BREAK" {
					ret := "-0.0175"
					if cause == "FAST_BREAK" {
						ret = "0.037"
					}
					rows[0].Decay = pathEvidence(10, ret, "5").Decay
				}
				raw, err := json.Marshal(rows)
				if err != nil {
					t.Fatal(err)
				}
				if n, err := Run(dir, policyJSON, f, raw, at); err != nil || n != 1 {
					t.Fatal(n, err)
				}
			}
			var snap Snapshot
			if err := json.Unmarshal(read(t, filepath.Join(dir, "snapshot.json")), &snap); err != nil {
				t.Fatal(err)
			}
			r := snap.Recent[1]
			if r.From != paper || r.To != demoted || r.Reason != cause || !snap.Locked || r.Metrics["shadow_trades"] != "17" || snap.Cash != one {
				t.Fatal(snap)
			}
			if cause != "SLIPPAGE_DRIFT" {
				return
			}
			for i, stage := range []string{demoted, shadow, paper} {
				f, e, at := inputs(10+i, "0", "current", "5")
				e = bytes.Replace(e, []byte(`[{`), []byte(`[{"shadow_forward_days":10,"shadow_trades":17,`), 1)
				if _, err := Run(dir, policyJSON, f, e, at); err != nil {
					t.Fatal(err)
				}
				if err := json.Unmarshal(read(t, filepath.Join(dir, "snapshot.json")), &snap); err != nil || snap.Stages["alpha"] != stage || snap.Recent[i+2].Metrics["shadow_forward_days"] != "10" {
					t.Fatal(i, snap, err)
				}
			}
		})
	}
}

func TestSuppressedPaperAgeReset(t *testing.T) {
	policyJSON := read(t, "../../cmd/gelt-lifecycle/policy.simulated.json")
	observe := func(t *testing.T, dir string, day int, kind string, want int) {
		t.Helper()
		f, e, at := inputs(day, "0", "current", "5")
		switch kind {
		case "stale":
			f, e, at = inputs(day, "0", "gap", "5")
		case "missing":
			e = nil
		}
		if day == 0 {
			e = bytes.Replace(e, []byte(`[{`), []byte(`[{"shadow_forward_days":7,"shadow_trades":15,`), 1)
		}
		if n, err := Run(dir, policyJSON, f, e, at); err != nil || n != want {
			t.Fatal(day, kind, n, err)
		}
	}
	base := t.TempDir()
	for day := 0; day <= 89; day++ {
		observe(t, base, day, "clean", 1)
	}
	journal := read(t, filepath.Join(base, "receipts.jsonl"))
	binding := read(t, filepath.Join(base, "binding.json"))
	var snap Snapshot
	if err := json.Unmarshal(read(t, filepath.Join(base, "snapshot.json")), &snap); err != nil {
		t.Fatal(err)
	}
	prior := snap.Recent[len(snap.Recent)-1]
	if prior.To != paper || prior.Metrics["paper_days"] != "89" || prior.Metrics["paper_age_met"] != "" {
		t.Fatal(prior)
	}
	for _, kind := range []string{"stale", "missing", "clean"} {
		t.Run(kind, func(t *testing.T) {
			dir := t.TempDir()
			for name, data := range map[string][]byte{"receipts.jsonl": journal, "binding.json": binding} {
				if err := os.WriteFile(filepath.Join(dir, name), data, 0600); err != nil {
					t.Fatal(err)
				}
			}
			// Every call reopens the checkpoint. Healthy retries must neither
			// revoke a qualifying bar nor restore credit after invalidation.
			observe(t, dir, 89, kind, 0)
			observe(t, dir, 89, "clean", 0)
			if !bytes.Equal(read(t, filepath.Join(dir, "receipts.jsonl")), journal) {
				t.Fatal("suppressed observation changed receipt history")
			}
			var retry Snapshot
			if err := json.Unmarshal(read(t, filepath.Join(dir, "snapshot.json")), &retry); err != nil || retry.Recent[len(retry.Recent)-1].Metrics["paper_days"] != "89" {
				t.Fatal("historical snapshot credit was rewritten", err)
			}
			wantAge, met := 1, ""
			if kind == "clean" {
				wantAge, met = 90, "1"
			}
			for day := 90; day <= 91; day++ {
				f, e, at := inputs(day, "0", "current", "5")
				preview, err := Preview(dir, policyJSON, f, e, at)
				if err != nil {
					t.Fatal(err)
				}
				observe(t, dir, day, "clean", 1)
				var current Snapshot
				if err := json.Unmarshal(read(t, filepath.Join(dir, "snapshot.json")), &current); err != nil {
					t.Fatal(err)
				}
				for _, r := range []Receipt{preview.Latest["alpha"], current.Recent[len(current.Recent)-1]} {
					if r.To != paper || r.Metrics["paper_days"] != fmt.Sprint(wantAge) || r.Metrics["paper_age_met"] != met || r.Metrics["owner_gate_required"] != "1" {
						t.Fatal(day, r)
					}
				}
				wantAge++
			}
			if !bytes.HasPrefix(read(t, filepath.Join(dir, "receipts.jsonl")), journal) || bytes.Contains(read(t, filepath.Join(dir, "binding.json")), []byte(`"PaperAgeResets"`)) {
				t.Fatal("changed historical bytes or retained a consumed reset")
			}
		})
	}
}
