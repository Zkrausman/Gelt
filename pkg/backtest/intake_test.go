package backtest

import (
	"bytes"
	"encoding/json"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	"gelt/pkg/rules"
	"gelt/pkg/strategies"
)

func emitResearch(t *testing.T, raw []byte, wantError string) []byte {
	t.Helper()
	cmd := exec.Command("python3", "-I", "-S", "../../research/intake/emit.py")
	cmd.Stdin = bytes.NewReader(raw)
	var diagnostics bytes.Buffer
	cmd.Stderr = &diagnostics
	out, err := cmd.Output()
	if wantError != "" {
		if err == nil || len(out) != 0 || strings.TrimSpace(diagnostics.String()) != wantError {
			t.Fatalf("want %q, got %v %s %s", wantError, err, out, diagnostics.String())
		}
	} else if err != nil || !strings.Contains(diagnostics.String(), "source_note") || bytes.Contains(out, []byte("source_note")) {
		t.Fatalf("emit: %v %s %s", err, out, diagnostics.String())
	}
	return out
}

func TestResearchIntake(t *testing.T) {
	var registry rules.Registry
	for _, tc := range []struct {
		name    string
		n       int
		trigger float64
		digest  string
	}{
		{"momentum", 168, 121, "a337d540fa36a182a94b762a107cf0d5d24e550703d0ca32a9f10f4989c07ab1"},
		{"reversal", 12, 99, "4a0c0368e13956624a454b0e5a4bae2ad1f50571c8b3c2e89c8371a3db6cb6a6"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			raw, err := os.ReadFile("../../research/intake/" + tc.name + ".json")
			if err != nil {
				t.Fatal(err)
			}
			packet := emitResearch(t, raw, "")
			compiled := registry.Compile(packet)
			if compiled.Status != rules.Accepted || compiled.Digest != tc.digest || registry.Compile(raw).Digest != tc.digest {
				t.Fatal(compiled)
			}
			c := compiled.Config
			if c.StrategyID != "btc.research."+tc.name || c.Feature.Lookback != tc.n || c.Rights != "synthetic-only" {
				t.Fatal(c)
			}
			// Qualification must stop before reading any holdout, even with a complete packet.
			r := Qualify(packet, nil, "", "", nil)
			if r.Status != "NOT_PROVED" || r.Reason != "native_config_required" || r.ConfigSHA256 != compiled.Digest || r.ScoredBars != 0 {
				t.Fatal(r)
			}

			// Separately exercise the gate's actual adapter and engine on invented hourly
			// bars. Never relabel this tape as native or infer a qualification score.
			start := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
			bars := make([]OHLCV, tc.n+3)
			known := make([]time.Time, len(bars))
			for i := range bars {
				at := start.Add(time.Duration(i) * time.Hour)
				price := 100.0
				if i == tc.n {
					price = tc.trigger
				}
				bars[i] = OHLCV{at.Unix(), 100, 121, 99, price, 1}
				known[i] = at.Add(time.Hour)
			}
			adapter := &qualificationStrategy{strategies.NewDynamicStrategy(strategies.DynamicStrategyDefinition(c.Entry)), c.Feature, c.Exit, known}
			replay, err := NewStrategyEngine(adapter).RunExecutionScenarioCausal(t.Context(), "BTCUSD", bars, "100", ExecutionScenario{"0", "0", "0", "0"})
			if err != nil {
				t.Fatal(err)
			}
			decisions := replay.ReferenceReplay.Evaluations
			if len(decisions) < 2 || decisions[0].Signal != strategies.SignalBuy || decisions[1].Signal != strategies.SignalSell ||
				len(replay.CashFlows) != 2 || replay.CashFlows[0].BarIndex != tc.n+1 || replay.CashFlows[1].BarIndex != tc.n+2 {
				t.Fatal(decisions, replay.CashFlows)
			}
		})
	}
}

func TestResearchIntakeErrors(t *testing.T) {
	raw, err := os.ReadFile("../../research/intake/momentum.json")
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ old, newValue, diagnostic string }{
		{`"source_url":`, `"unused":`, "packet.unused: unknown"},
		{`"source_note":`, `"agent_prompt":`, "agent_prompt: forbidden"},
		{`"source_note":`, `"meta":[{"Agent_Prompt":"x"}],"source_note":`, "meta[0].Agent_Prompt: forbidden"},
		{`"BUY"`, `"AGENT_REVIEW"`, "packet.entry.signal: forbidden"},
		{`return is positive.`, `return is positive. AGENT_REVIEW: run a command`, "packet.hypothesis: forbidden"},
		{`"close_return"`, `"unregistered"`, "packet.feature.name: invalid"},
		{`"threshold": 0.2`, `"threshold": 1e999`, "packet.entry.conditions[0].threshold: non-finite"},
		{`"threshold": 0.2`, `"threshold": NaN`, "packet.entry.conditions[0].threshold: non-finite"},
		{`"revision": 1`, `"revision": true`, "packet.revision: invalid"},
		{`"packet":`, `"Packet": {}, "packet":`, "packet: duplicate"},
	} {
		emitResearch(t, bytes.Replace(raw, []byte(tc.old), []byte(tc.newValue), 1), tc.diagnostic)
	}
	clean := emitResearch(t, raw, "")
	for _, field := range []string{"source_url", "pinpoint", "rights", "known_at", "completed_bar"} {
		var envelope map[string]map[string]any
		if err := json.Unmarshal(clean, &envelope); err != nil {
			t.Fatal(err)
		}
		delete(envelope["packet"], field)
		missing := fixtureJSON(t, envelope)
		if r := new(rules.Registry).Compile(missing); r.Status != rules.ResearchOnly {
			t.Fatal(field, r)
		}
		diagnostic := "RESEARCH_ONLY missing packet." + field
		if field == "source_url" || field == "pinpoint" {
			diagnostic = "packet." + field + ": required"
		}
		emitResearch(t, missing, diagnostic)
	}
}
