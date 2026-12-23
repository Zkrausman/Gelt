package main

import (
	"bytes"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"gelt/internal/money"
	"gelt/internal/router"
	"gelt/internal/shadowfleet"
)

func TestReplayExport(t *testing.T) {
	tape := filepath.Join(t.TempDir(), "bars.csv")
	if err := os.WriteFile(tape, []byte("symbol,t,o,h,l,c,v\nBTC/USD,2024-01-01T00:00:00Z,10,10,10,10,0\nETH/USD,2024-01-01T00:00:00Z,20,20,20,20,0\n"), 0600); err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	states, err := shadowfleet.Run(t.Context(), shadowfleet.Options{Mode: "replay", Dir: dir, Tape: tape, Manifests: "../gelt-shadow-fleet/manifests"})
	if err != nil || len(states) == 0 {
		t.Fatal(err)
	}
	args := []string{"-fleet", filepath.Join(dir, "fleet.export.json"), "-policy", "policy.example.json", "-as-of", "2024-01-02T00:00:00Z", "-state", t.TempDir()}
	for _, want := range []int{len(states), 0} {
		if n, err := run(args); err != nil || n != want {
			t.Fatal(n, err)
		}
	}
}

// Use the producer's mocked forward file, narrowed to a healthy book.
func TestForwardContinuityAndGapEdges(t *testing.T) {
	raw, err := os.ReadFile("../../internal/shadowfleet/testdata/forward-gap.json")
	if err != nil {
		t.Fatal(err)
	}
	var f struct {
		Schema   string
		Mode     string `json:"mode"`
		Expected string `json:"expected_bar_ts"`
		Source   struct {
			Mode, SHA256, Start string
			Enrolled            map[string]string
		}
		Fleet []map[string]any
	}
	if err = json.Unmarshal(raw, &f); err != nil {
		t.Fatal(err)
	}
	f.Fleet = f.Fleet[1:2]
	s := f.Fleet[0]
	id := s["strategy_id"].(string)
	enrolled := s["trade_from"].(string)
	f.Source.Enrolled = map[string]string{id: enrolled}
	input := filepath.Join(t.TempDir(), "fleet.forward.json")
	dir := t.TempDir()
	check := func(want, alerts int) {
		t.Helper()
		data, err := json.Marshal(f)
		if err != nil {
			t.Fatal(err)
		}
		if err = os.WriteFile(input, data, 0600); err != nil {
			t.Fatal(err)
		}
		n, err := run([]string{"-fleet", input, "-policy", "policy.example.json", "-as-of", f.Expected, "-state", dir})
		if want < 0 {
			if err == nil {
				t.Error("accepted changed or unproven forward identity")
			}
		} else if err != nil || n != want {
			t.Fatalf("got %d, want %d: %v", n, want, err)
		}
		audit, err := os.ReadFile(filepath.Join(dir, "alerts.jsonl")) // #nosec G304 -- temporary test directory
		if err != nil || bytes.Count(audit, []byte(`"event_type":"feed_gap"`)) != alerts {
			t.Errorf("want %d gap alerts, got %s %v", alerts, audit, err)
		}
	}
	check(1, 0)
	check(0, 0)
	s["Freshness"] = "gap"
	f.Expected = "2024-06-02T00:00:00Z"
	check(0, 1)
	check(0, 1)
	s["bar_ts"] = f.Expected
	check(1, 1)
	s["Freshness"] = "current"
	check(0, 1)
	s["Freshness"] = "gap"
	check(0, 2)
	s["Freshness"] = "current"
	f.Expected = "2024-06-03T00:00:00Z"
	s["bar_ts"] = f.Expected
	start := f.Source.Start
	f.Source.Start = "2024-05-29T00:00:00Z"
	check(-1, 2)
	f.Source.Start = ""
	check(-1, 2)
	f.Source.Start = start
	delete(f.Source.Enrolled, id)
	check(-1, 2)
	f.Source.Enrolled[id] = "2024-06-02T00:00:00Z"
	s["trade_from"] = f.Source.Enrolled[id]
	check(-1, 2)
	f.Source.Enrolled[id] = enrolled
	check(-1, 2)
	s["trade_from"] = enrolled
	check(1, 2)
	check(0, 2)
	f.Source.Enrolled["later"] = "2024-06-05T00:00:00Z"
	check(0, 2)
	delete(f.Source.Enrolled, "later")
	check(-1, 2)
	f.Source.Enrolled["later"] = "2024-06-05T00:00:00Z"
	path := filepath.Join(dir, "binding.json")
	data, err := os.ReadFile(path) // #nosec G304 -- temporary test directory
	if err != nil {
		t.Fatal(err)
	}
	var pin map[string]any
	if err = json.Unmarshal(data, &pin); err != nil {
		t.Fatal(err)
	}
	pin["Enrolled"] = map[string]string{}
	data, err = json.Marshal(pin)
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(path, data, 0600); err != nil {
		t.Fatal(err)
	}
	check(-1, 2)
}

func TestDigestCommand(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "alerts.jsonl")
	if err := os.WriteFile(file, []byte(`{"table":"alerts","ts_utc":"2025-01-02T00:00:00Z","message":"api_key=do-not-echo"}`), 0600); err != nil {
		t.Fatal(err)
	}
	args := []string{"-digest", "-period", "daily", "-as-of", "2025-01-02T00:00:00Z", "-store", file, "-fleet", filepath.Join(dir, "missing")}
	var first, again, markdown bytes.Buffer
	for _, out := range []*bytes.Buffer{&first, &again} {
		if _, err := execute(args, out); err != nil {
			t.Fatal(err)
		}
	}
	var report struct {
		Markdown string
		Store    struct{ Counts map[string]int }
	}
	if !bytes.Equal(first.Bytes(), again.Bytes()) || json.Unmarshal(first.Bytes(), &report) != nil || report.Store.Counts["redacted_alerts"] != 1 || bytes.Contains(first.Bytes(), []byte("do-not-echo")) {
		t.Fatal("invalid digest output")
	}
	if _, err := execute(append(args, "-format", "markdown"), &markdown); err != nil || report.Markdown != markdown.String() || !bytes.Contains(markdown.Bytes(), []byte("## Shadowfleet snapshot\n\nunavailable")) {
		t.Fatal("inconsistent Markdown", err)
	}
	for _, extra := range [][]string{{"-state", dir}, {"-period", "monthly"}, {"-as-of", "do-not-echo"}, {"-format", "html"}} {
		var out bytes.Buffer
		if _, err := execute(append(args, extra...), &out); err == nil || bytes.Contains([]byte(err.Error()), []byte("do-not-echo")) || out.Len() != 0 {
			t.Fatal("unsafe digest arguments accepted")
		}
	}
	if entries, err := os.ReadDir(dir); err != nil || len(entries) != 1 {
		t.Fatal("unexpected writes", err)
	}
}

func TestDigestParseErrorRedaction(t *testing.T) {
	for _, args := range [][]string{
		{"-digest=api_key=synthetic-secret"},
		{"--digest=synthetic-secret"},
		{"-synthetic-secret", "-digest"},
	} {
		var out bytes.Buffer
		_, err := execute(args, &out)
		if err == nil || err.Error() != "invalid digest options" || out.Len() != 0 {
			t.Fatal("digest parse error was not sanitized")
		}
	}
}

func TestRoutePlan(t *testing.T) {
	dir := t.TempDir()
	write := func(name, data string) string {
		t.Helper()
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
		return path
	}
	const digest = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	const at = "2026-01-07T00:00:00Z"
	const fleet = `{"Schema":"gelt.synthetic.replay.v1","Source":{"Mode":"replay","SHA256":"` + digest + `"},
	"Fleet":[{"strategy_id":"alpha","mode":"replay","bar_ts":"` + at + `","Config":"` + digest + `",
	"trade_from":"2026-01-01T00:00:00Z","Initial":"100","Peak":"100","Equity":"100","Drawdown":"0","Bars":7,
	"Legs":[{"Symbol":"BTC/USD","Fees":"0"}],"Freshness":"current"}]}`
	const evidence = `[{"strategy_id":"alpha","mode":"replay","bar_ts":"` + at + `","rule_digest":"` + digest + `",
	"shadow_forward_days":7,"shadow_trades":15,"oos_days":90,"closed_trades":12,"net_expectancy_bps_2x":"120",
	"max_pairwise_corr":"0.19","realized_slippage_bps":"5","modeled_slippage_bps":"5"}]`
	const pos = `{"inventory":{"BTC":"0.001207247"},"sleeves":{"alpha":{"rule_digest":"` + digest + `","units":{"BTC":"0.001"}}}}`
	f := write("fleet", fleet)
	e := write("evidence", evidence)
	inventory := write("positions", pos)
	base := []string{"-policy", "policy.simulated.json", "-fleet", f, "-evidence", e, "-as-of", at}
	t.Run("Small500", func(t *testing.T) {
		tape := write("capital-closes", `{"calendar":"synthetic-utc-weekdays-v1","closes":[{"at":"`+at+`","marks":{"alpha":{"Symbol":"BTC/USD","Price":"450000"}},"fills":{}}]}`)
		trial := append(slices.Clone(base), "-route-plan", "-positions", tape)
		trial[1] = "capital.small500.json"
		var out bytes.Buffer
		_, err := execute(trial, &out)
		var plan router.Plan
		if err != nil || json.Unmarshal(out.Bytes(), &plan) != nil || plan.MockPaper == nil || !plan.Locked || plan.Sleeves["alpha"].Route != router.ShadowOnly || plan.CloseDigest == "" {
			t.Fatal(err, out.String())
		}
		risk := plan.MockPaper.Risk
		if risk == nil || risk.Cash.String() != "500" || risk.Reserved.String() != "450" || plan.MockPaper.Sleeves["alpha"].Pending.Qty.String() != "0.001" {
			t.Fatal(risk)
		}
		for _, bad := range [][]string{append(slices.Clone(trial), "-paper"), append(slices.Clone(trial[:len(trial)-1]), inventory)} {
			out.Reset()
			if _, err = execute(bad, &out); err == nil || out.Len() != 0 {
				t.Fatal("accepted unsafe capital inputs")
			}
		}
	})
	args := append(slices.Clone(base), "-route-plan", "-positions", inventory)
	runPlan := func(args []string, want string) []byte {
		t.Helper()
		var out bytes.Buffer
		n, err := execute(args, &out)
		if want == "" {
			if err == nil || out.Len() != 0 {
				t.Fatal("unsafe plan", err, out.String())
			}
			return nil
		}
		var plan router.Plan
		if err != nil || n != 0 || json.Unmarshal(out.Bytes(), &plan) != nil || !plan.Locked || plan.Sleeves["alpha"].Action != want {
			t.Fatal(want, err, out.String())
		}
		s := plan.Sleeves["alpha"]
		if want == "PROMOTE" && (s.Halt || s.Weight.String() != "0.45" || s.Route != router.Paper) {
			t.Fatal(s)
		}
		if want != "PROMOTE" && (!s.Halt || s.Route != router.ShadowOnly) {
			t.Fatal(s)
		}
		if want == "DEMOTE" && (len(s.Positions) != 0 || plan.Inventory["BTC"].String() != router.OwnerBTCFloor) {
			t.Fatal(plan)
		}
		return out.Bytes()
	}
	if !bytes.Equal(runPlan(args, "PROMOTE"), runPlan(args, "PROMOTE")) {
		t.Fatal("nondeterministic route plan")
	}
	runPlan(append(slices.Clone(args), "-digest"), "")
	runPlan(append(slices.Clone(base), "-route-plan"), "")
	write("evidence", strings.Replace(evidence, `"shadow_trades":15`, `"shadow_trades":14`, 1))
	runPlan(args, "HOLD")
	write("evidence", strings.Replace(evidence, "[{", `[{"initial_stage":"live_allocated","target_stage":"demoted",`, 1))
	runPlan(args, "DEMOTE")
	write("evidence", evidence)
	state := t.TempDir()
	if n, err := execute(append(slices.Clone(base), "-state", state), io.Discard); err != nil || n != 1 {
		t.Fatal(n, err)
	}
	args = append(args, "-state", state)
	before := make(map[string][]byte)
	for _, name := range []string{"snapshot.json", "receipts.jsonl", "binding.json", "alerts.jsonl"} {
		raw, err := os.ReadFile(filepath.Join(state, name)) // #nosec G304 -- private test fixture
		if err != nil {
			t.Fatal(err)
		}
		before[name] = raw
	}
	runPlan(args, "HOLD")
	write("evidence", strings.Replace(evidence, "[{", `[{"target_stage":"live_allocated",`, 1))
	runPlan(args, "")
	write("evidence", evidence)
	write("fleet", strings.Replace(fleet, `"Drawdown":"0"`, `"Drawdown":"0.30"`, 1))
	runPlan(args, "DEMOTE")
	write("positions", strings.Replace(pos, "0.001207247", "0.001207246999", 1))
	runPlan(args, "")
	write("positions", pos)
	write("fleet", strings.Replace(fleet, digest, strings.Repeat("b", 64), 1))
	runPlan(args, "")
	for name, raw := range before {
		now, err := os.ReadFile(filepath.Join(state, name)) // #nosec G304 -- private test fixture
		if err != nil || !bytes.Equal(raw, now) {
			t.Fatal("route plan changed state", name, err)
		}
	}
	// A normal lifecycle commit records the demotion without touching the
	// synthetic ledger. Reconcile any remaining units even after restart.
	write("fleet", strings.Replace(fleet, `"Drawdown":"0"`, `"Drawdown":"0.30"`, 1))
	if n, err := execute(append(slices.Clone(base), "-state", state), io.Discard); err != nil || n != 1 {
		t.Fatal(n, err)
	}
	runPlan(args, "DEMOTE")
	write("positions", strings.Replace(strings.Replace(pos, "0.001207247", "0.000207247", 1), `"units":{"BTC":"0.001"}`, `"units":{}`, 1))
	runPlan(args, "HOLD")
	write("positions", pos)
	write("fleet", fleet)
	current, err := os.ReadFile(filepath.Join(state, "binding.json")) // #nosec G304 -- private test fixture
	if err != nil {
		t.Fatal(err)
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(current, &fields); err != nil {
		t.Fatal(err)
	}
	delete(fields, "CooldownResets")
	checkpoint, err := json.Marshal(fields)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(state, "binding.json"), checkpoint, 0600); err != nil {
		t.Fatal(err)
	}
	runPlan(args, "")

	// Reopen the committed history at each stage. A lifecycle transition
	// alone cannot clear units or authorize entries on a funded sleeve.
	for _, halt := range []bool{true, false} {
		history := t.TempDir()
		for _, date := range []string{"07", "08", "09", "10", "11"} {
			bar := strings.Replace(at, "-07T", "-"+date+"T", 1)
			export := strings.Replace(fleet, at, bar, 1)
			if date == "08" {
				export = strings.Replace(export, `"Drawdown":"0"`, `"Drawdown":"0.30"`, 1)
			} else if halt && date == "09" {
				export = strings.Replace(export, "current", "halted", 1)
			}
			write("fleet", export)
			write("evidence", strings.Replace(evidence, at, bar, 1))
			commit := append(slices.Clone(base), "-state", history)
			commit[slices.Index(commit, at)] = bar
			preview := append(slices.Clone(commit), "-route-plan", "-positions", inventory)
			if date >= "09" {
				runPlan(preview, "DEMOTE")
			}
			if n, err := execute(commit, io.Discard); err != nil || n != 1 {
				t.Fatal(date, n, err)
			}
			if date >= "08" {
				runPlan(preview, "DEMOTE")
			}
		}
	}
}

func TestSmall500SparseSafety(t *testing.T) {
	const at = "2026-01-07T14:00:00Z"
	const later = "2026-01-07T15:00:00Z"
	dir := t.TempDir()
	write := func(name string, v any) string {
		t.Helper()
		path := filepath.Join(dir, name)
		raw, err := json.Marshal(v)
		if err != nil {
			t.Fatal(err)
		}
		if err = os.WriteFile(path, raw, 0600); err != nil {
			t.Fatal(err)
		}
		return path
	}
	var states, observations []map[string]any
	marks := map[string]router.PaperMark{}
	for _, id := range []string{"a", "b"} {
		digest := strings.Repeat(id, 64)
		states = append(states, map[string]any{"strategy_id": id, "mode": "replay", "Config": digest, "bar_ts": at, "trade_from": "2026-01-01T00:00:00Z", "Initial": "100", "Peak": "100", "Equity": "100", "Drawdown": "0", "Bars": 7, "Legs": []map[string]string{{"Symbol": "BTC/USD", "Fees": "0"}}, "Freshness": "current"})
		observations = append(observations, map[string]any{"strategy_id": id, "mode": "replay", "bar_ts": at, "rule_digest": digest, "shadow_forward_days": 7, "shadow_trades": 15, "oos_days": 90, "closed_trades": 12, "net_expectancy_bps_2x": "120", "max_pairwise_corr": "0.19", "realized_slippage_bps": "5", "modeled_slippage_bps": "5"})
		marks[id] = router.PaperMark{Symbol: "BTC/USD", Price: money.Int(225)}
	}
	fleet := write("fleet", map[string]any{"Schema": "gelt.synthetic.replay.v1", "Source": map[string]string{"Mode": "replay", "SHA256": strings.Repeat("f", 64)}, "Fleet": states})
	fills := map[string]router.PaperFill{}
	frames := []map[string]any{{"at": at, "marks": marks, "fills": fills}}
	state := t.TempDir()
	invoke := func(t *testing.T, clock string, commit, restart bool) router.Plan {
		t.Helper()
		args := []string{"-policy", "capital.small500.json", "-fleet", fleet, "-evidence", write("evidence", observations), "-as-of", clock}
		if commit || restart {
			args = append(args, "-state", state)
		}
		if !commit {
			args = append(args, "-route-plan", "-positions", write("tape", map[string]any{"calendar": router.Calendar, "closes": frames}))
		}
		var buf bytes.Buffer
		_, err := execute(args, &buf)
		if err != nil {
			t.Fatal(err)
		}
		var p router.Plan
		if !commit && (json.Unmarshal(buf.Bytes(), &p) != nil || p.MockPaper == nil) {
			t.Fatal(buf.String())
		}
		return p
	}
	t.Run("fraction", func(t *testing.T) {
		observations[0]["net_expectancy_bps_2x"] = "1000/3"
		defer func() { observations[0]["net_expectancy_bps_2x"] = "120" }()
		invoke(t, at, false, false)
	})
	plan := invoke(t, at, false, false)
	balance := money.MustParse(router.OwnerBTCFloor)
	for _, id := range []string{"a", "b"} {
		intent := *plan.MockPaper.Sleeves[id].Pending
		balance = balance.Add(intent.Qty)
		after, price := balance, money.Int(225)
		fills[intent.ClientID] = router.PaperFill{PaperIntent: intent, Status: "filled", Account: "synthetic-paper", FeeAsset: "BTC", Fee: &money.Decimal{}, Price: &price, Filled: &intent.Qty, Available: &after}
	}
	frames[0]["close_sha256"] = invoke(t, at, false, false).CloseDigest
	invoke(t, at, true, false)
	observations[0]["target_stage"] = "demoted"
	frames = append(frames, map[string]any{"at": later, "marks": marks, "fills": map[string]router.PaperFill{}})
	exit := invoke(t, later, false, true)
	a, b := exit.MockPaper.Sleeves["a"], exit.MockPaper.Sleeves["b"]
	if !a.Flatten || a.Pending == nil || a.Pending.Side != "sell" || b.Units != money.Int(1) || b.Pending != nil {
		t.Fatal(exit)
	}
	frames[1]["close_sha256"] = exit.CloseDigest
	invoke(t, later, true, false)
	if got := invoke(t, later, false, true); got.CloseDigest != exit.CloseDigest {
		t.Fatal("sparse restart changed")
	}
}
