package rules

import (
	"bytes"
	"encoding/json"
	"math"
	"os"
	"strings"
	"testing"
	"time"
)

func fixture(t *testing.T) string {
	t.Helper()
	b, err := os.ReadFile("testdata/btc.json")
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestCompile(t *testing.T) {
	raw := fixture(t)
	var r Registry
	first := r.Compile([]byte(raw))
	if first.Status != Accepted || first.Config == nil || first.Digest != "43ddd30dd6f01f2060a512529de16e31deb2e94e3aa78a95b565a6ade589494d" {
		t.Fatalf("%+v", first)
	}
	original, err := json.Marshal(first)
	if err != nil {
		t.Fatal(err)
	}
	var round Receipt
	if err = json.Unmarshal(original, &round); err != nil {
		t.Fatal(err)
	}
	replay, err := json.Marshal(round)
	if err != nil || !bytes.Equal(original, replay) {
		t.Fatal("legacy defaults changed config")
	}
	first.Config.Entry.Conditions[0].Threshold = 500
	annotated := strings.Replace(raw, `"packet":`, `"name":"renamed","source_note":"extra","packet":`, 1)
	repeat, err := json.Marshal(r.Compile([]byte(annotated)))
	if err != nil || !bytes.Equal(original, repeat) {
		t.Fatal(string(repeat))
	}
	changed := strings.Replace(raw, "0.02", "0.03", 1)
	conflict := r.Compile([]byte(changed))
	if conflict.Status != Rejected || conflict.Config != nil || conflict.Reason != "revision_conflict" || r.Compile([]byte(raw)).Digest != first.Digest {
		t.Fatal(conflict)
	}
	next := strings.Replace(changed, `"revision": 1`, `"revision": 2`, 1)
	if got := r.Compile([]byte(next)); got.Status != Accepted || got.Digest == first.Digest {
		t.Fatal(got)
	}
}

func TestValidation(t *testing.T) {
	raw := fixture(t)
	for _, tc := range []struct{ from, to, status string }{
		{`"rights": "synthetic-only",`, "", ResearchOnly},
		{`"known_at": "observed_at_or_before_decision",`, "", ResearchOnly},
		{`"completed_bar": true,`, "", ResearchOnly},
		{"https://doi.org/10.1016/j.jfineco.2011.11.003", "", ResearchOnly},
		{"synthetic-only", " ", ResearchOnly},
		{"observed_at_or_before_decision", " ", ResearchOnly},
		{"https://doi.org/10.1016/j.jfineco.2011.11.003", " ", ResearchOnly},
		{"synthetic-only", "unknown", Rejected},
		{"synthetic-only", "native-local-offline-only-trading", Rejected},
		{"observed_at_or_before_decision", "next_bar", Rejected},
		{"true", "false", Rejected},
		{"close_return", "unknown", Rejected},
		{`"feature_key":"close_return"`, `"feature_key":"other"`, Rejected},
		{`"operator"`, `"agent_prompt":"","operator"`, Rejected},
		{"BUY", "AGENT_REVIEW", Rejected},
		{"SELL", "BUY", Rejected},
		{"CRYPTO", "EQUITY", Rejected},
		{`"symbol": "BTC/USD"`, `"symbol": "ETH/USD"`, Rejected},
		{"AND", "XOR", Rejected},
		{`">"`, `"~"`, Rejected},
		{"0.02", "1e999", Rejected},
		{"0.02", "null", Rejected},
		{"0.02", `"0.02"`, Rejected},
		{`,"threshold":0.02`, "", Rejected},
		{"0.02", `1,"threshold":0.02`, Rejected},
		{`"lookback_bars":24`, `"lookback_bars":-1`, Rejected},
		{`"lookback_bars":24`, `"lookback_bars":1.5`, Rejected},
		{`"intraday_only":false,`, "", Rejected},
		{`"revision": 1`, `"revision": 1,"Revision":2`, Rejected},
		{`"entry":`, `"script":"run","entry":`, Rejected},
	} {
		var r Registry
		input := strings.Replace(raw, tc.from, tc.to, 1)
		got := r.Compile([]byte(input))
		if input == raw || got.Status != tc.status || got.Config != nil || len(r.pins) != 0 {
			t.Errorf("%s -> %s: %+v", tc.from, tc.to, got)
		}
	}
}

func TestAsOf(t *testing.T) {
	f := Feature{"close_return", 1}
	end := time.Date(2026, 1, 1, 1, 0, 0, 0, time.UTC)
	prior := end.Add(-time.Hour)
	bars := []Bar{{prior, prior, 100}, {end, end, 125}}
	if v, ok := f.AsOf(bars, end); !ok || v != .25 {
		t.Fatal(v, ok)
	}
	for _, b := range []Bar{{end, end.Add(time.Second), 125}, {end, prior, 125}, {prior, prior, 125}, {end, end, math.NaN()}, {end, end, math.Inf(1)}} {
		bars[1] = b
		if _, ok := f.AsOf(bars, end); ok {
			t.Fatal(b)
		}
	}
}

func TestNativePacket(t *testing.T) {
	raw, err := os.ReadFile("testdata/btc-native.json")
	if err != nil {
		t.Fatal(err)
	}
	var r Registry
	synthetic := r.Compile([]byte(fixture(t)))
	got := r.Compile(raw)
	if got.Status != Accepted || got.Config == nil || got.Config.Rights != "native-local-offline-only" || got.Config.Symbol != "BTC/USD" || got.Digest == "" {
		t.Fatalf("native packet: %+v", got)
	}
	if synthetic.Status != Accepted || synthetic.Config.StrategyID != got.Config.StrategyID || synthetic.Config.Revision == got.Config.Revision {
		t.Fatal("expected separate revisions for synthetic and native data")
	}
	annotated := bytes.Replace(raw, []byte(`"packet":`), []byte(`"source_note":"local copy","packet":`), 1)
	if replay := r.Compile(annotated); replay.Status != Accepted || replay.Digest != got.Digest {
		t.Fatal(replay)
	}
	for _, tc := range []struct{ rights, status string }{
		{"", ResearchOnly},
		{`"rights":"native-local-offline-only-trading",`, Rejected},
		{`"rights":"synthetic-only",`, Rejected}, // Cannot change rights on an accepted revision.
	} {
		input := bytes.Replace(raw, []byte(`"rights": "native-local-offline-only",`), []byte(tc.rights), 1)
		if result := r.Compile(input); result.Status != tc.status || result.Config != nil || len(r.pins) != 2 {
			t.Fatal(result)
		}
	}
}
