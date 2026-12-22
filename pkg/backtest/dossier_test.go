package backtest

import (
	"bytes"
	"encoding/json"
	"maps"
	"os"
	"strings"
	"testing"
	"time"
)

// Invented numbers exercise the native wire contract in a temporary directory.
// No test result or manifest is a strategy qualification.
func dossierInputs(t *testing.T) (dossierManifest, map[string][]byte) {
	t.Helper()
	packet, p, rows := qualificationFixture(t)
	p.Source = "latest-bars"
	tape := fixtureJSON(t, map[string]any{"Source": p.Source, "Origin": "native", "Pair": "BTC/USD", "Rows": rows[:27]})
	monitor, err := os.ReadFile("../../cmd/gelt-qualify/testdata/invented-monitor.json")
	if err != nil {
		t.Fatal(err)
	}
	m := dossierManifest{
		Schema:       "gelt.dossier.v1",
		StrategyID:   "btc.momentum",
		ConfigSHA256: p.ConfigSHA256,
		Source:       p.Source,
		Origin:       "authorized_local",
		AsOf: time.Date(2026,
			1,
			7,
			0,
			0,
			0,
			0,
			time.UTC),
	}
	files := map[string][]byte{"packet": packet, "tape": tape, "decay": monitor}
	receipt := func(name string) []byte {
		plan := fixtureJSON(t, p)
		files[name] = plan
		r := Qualify(packet, plan, qualificationDigest(plan), qualificationDigest(tape), bytes.NewReader(tape))
		if r.Status != "PASS" {
			t.Fatal(name, r.Reason)
		}
		return fixtureJSON(t, r)
	}
	files["qualification"] = receipt("plan")
	files["replay"] = receipt("plan")
	p.Costs.BuyAdverseBps, p.Costs.SellAdverseBps = "1", "1"
	files["stress"] = receipt("stress-plan")
	return m, files
}

func dossierRoot(t *testing.T, m dossierManifest, files map[string][]byte) (*os.Root, string) {
	t.Helper()
	root, err := os.OpenRoot(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = root.Close() })
	m.Pins = map[string]string{}
	for key, data := range files {
		name := key + ".json"
		if err := root.WriteFile(name, data, 0600); err != nil {
			t.Fatal(err)
		}
		m.Pins[name] = qualificationDigest(data)
	}
	raw := fixtureJSON(t, m)
	if err := root.WriteFile("manifest.json", raw, 0600); err != nil {
		t.Fatal(err)
	}
	return root, qualificationDigest(raw)
}

func TestDossier(t *testing.T) {
	m, files := dossierInputs(t)
	root, pin := dossierRoot(t, m, files)
	d := ReadDossier(root, pin)
	data := fixtureJSON(t, d)
	if d.Status != "PASS" || len(d.Checks) != 4 || len(d.Folds) != 1 || d.Folds[0].Bars != 2 ||
		!bytes.Contains(data, []byte(`"net_usd":"0.10000000"`)) || !strings.Contains(d.Markdown, "0.10000000 USD") ||
		bytes.Contains(data, []byte("/")) || !bytes.Equal(data, fixtureJSON(t, ReadDossier(root, pin))) {
		t.Fatal(string(data))
	}
	t.Log(d.Markdown)
	if ReadDossier(root, strings.Repeat("a", 64)).Status != "FAIL" {
		t.Fatal("wrong manifest pin")
	}
	if err := root.WriteFile("tape.json", append(bytes.Clone(files["tape"]), ' '), 0600); err != nil {
		t.Fatal(err)
	}
	if ReadDossier(root, pin).Status != "FAIL" {
		t.Fatal("changed tape bytes")
	}
	for key := range files {
		t.Run("missing "+key, func(t *testing.T) {
			f := maps.Clone(files)
			delete(f, key)
			root, pin := dossierRoot(t, m, f)
			if got := ReadDossier(root, pin); got.Status != "MISSING_EVIDENCE" {
				t.Fatal(got.Markdown)
			}
		})
	}
}

func TestDossierRepinnedMismatches(t *testing.T) {
	m, files := dossierInputs(t)
	for _, tc := range []struct{ key, old, new string }{
		{"packet", "btc.momentum", "btc.other"},
		{"packet", `"packet":`, `"synthetic":true,"packet":`},
		{"plan", m.ConfigSHA256, strings.Repeat("0", 64)},
		{"tape", "native", "synthetic"},
		{"tape", `"Volume":1`, `"Synthetic":true,"Volume":1`},
		{"qualification", m.Source, "unrelated"},
		{"qualification", `"ScoredBars":2`, `"ScoredBars":1`},
		{"replay", "01:00:00Z", "02:00:00Z"},
		{"replay", qualificationDigest(files["tape"]), strings.Repeat("1", 64)},
		{"stress-plan", `"BuyAdverseBps":"1"`, `"BuyAdverseBps":"0"`},
		{"stress-plan", `"MinSamples":2`, `"MinSamples":1`},
		{"stress", qualificationDigest(files["stress-plan"]), strings.Repeat("2", 64)},
		{"stress", m.ConfigSHA256, strings.Repeat("3", 64)},
		{"decay", "btc.momentum", "btc.other"},
		{"decay", m.ConfigSHA256, strings.Repeat("4", 64)},
		{"decay", "live-forward", "replay"},
		{"decay", "2026-01-07", "2026-01-08"},
		{"decay", "2026-01-02", "2026-01-01"},
		{"decay", `"forward_days": 5`, `"forward_days": 4`},
		{"decay", `"return_z": 0.0`, `"return_z": 1.0`},
		{"decay", `"slow_loss": 0.0`, `"slow_loss": 12`},
		{"decay", `"fast_up": 0.0`, `"fast_up": null`},
		{"decay", `"modeled_slippage_bps": "5.0"`, `"modeled_slippage_bps": "9.0"`},
		{"decay", "HEALTHY", "WATCH"},
	} {
		t.Run(tc.key+" "+tc.old, func(t *testing.T) {
			f := maps.Clone(files)
			f[tc.key] = bytes.Replace(f[tc.key], []byte(tc.old), []byte(tc.new), 1)
			if bytes.Equal(f[tc.key], files[tc.key]) {
				t.Fatal("mutation missed")
			}
			root, pin := dossierRoot(t, m, f)
			if d := ReadDossier(root, pin); d.Status != "FAIL" {
				t.Fatal(d.Markdown)
			}
		})
	}
	for _, source := range []string{"invented-fixture", "synthetic", "mock", "test-bars"} {
		m.Source = source
		root, pin := dossierRoot(t, m, files)
		if d := ReadDossier(root, pin); d.Status != "FAIL" || d.Checks[0].Name != "manifest" {
			t.Fatal(d.Markdown)
		}
	}
}

func TestDossierNoTradeStress(t *testing.T) {
	// A plan with loose thresholds can pass Qualify without exercising costs.
	q := QualificationReceipt{Status: "PASS", Folds: []QualificationFold{{ScoredBars: 2}}}
	d := Dossier{Status: dossierPass}
	d.receipt("stress", fixtureJSON(t, q), q)
	if d.Status != dossierMissing {
		t.Fatal(d.Checks)
	}
}

// Extend the invented monitor fixture with flat forward returns. These are
// the rolling summaries emitted by research.monitor.evaluate at days 159/160.
func TestDossierForwardConfidence(t *testing.T) {
	m, files := dossierInputs(t)
	var r map[string]any
	if err := json.Unmarshal(files["decay"], &r); err != nil {
		t.Fatal(err)
	}
	r["rolling"].(map[string]any)["days"] = 20
	r["rolling_reference"] = map[string]any{"days": 20, "expectancy": 0, "hit_rate": .5, "slippage_bps": 5, "max_drawdown_days": 19}
	r["delta"] = map[string]any{"expectancy": 0, "hit_rate": -.5, "slippage_bps": 0, "max_drawdown_days": -19}
	detector := r["detector"].(map[string]any)
	row := r["lifecycle_evidence"].([]any)[0].(map[string]any)
	check := func(days int, bounds string, want string) {
		t.Helper()
		m.AsOf = time.Date(2026, 1, 3, 0, 0, 0, 0, time.UTC).AddDate(0, 0, days-1)
		r["bar_ts"], row["bar_ts"] = m.AsOf, m.AsOf
		r["forward_days"], detector["day"] = days, days
		r["confidence"].(map[string]any)["forward"] = json.RawMessage(bounds)
		files["decay"] = fixtureJSON(t, r)
		root, pin := dossierRoot(t, m, files)
		got := ReadDossier(root, pin)
		if want == "FAIL" {
			if got.Status != "FAIL" {
				t.Fatal(got.Markdown)
			}
		} else if got.Status != "PASS" || !strings.Contains(got.Markdown, want) {
			t.Fatal(got.Markdown)
		}
	}
	const short = `{"limitation":"INSUFFICIENT_SAMPLES","lower":null,"upper":null}`
	const flat = `{"limitation":"ZERO_VARIANCE","lower":null,"upper":null}`
	check(159, short, "INSUFFICIENT_SAMPLES")
	check(160, flat, "ZERO_VARIANCE")
	check(160, `{"limitation":null,"lower":-0.001,"upper":0.001}`, "healthy monitor")
	check(159, flat, "FAIL")
	check(160, short, "FAIL")
	check(159, `{"limitation":"INSUFFICIENT_SAMPLES","upper":null}`, "FAIL")
	check(160, `{"limitation":"ZERO_VARIANCE","lower":null}`, "FAIL")
	check(160, `{"limitation":"ZERO_VARIANCE","lower":0,"upper":0}`, "FAIL")
	check(160, `{"limitation":"UNKNOWN","lower":null,"upper":null}`, "FAIL")
	check(160, `{"lower":0,"upper":1}`, "FAIL")
	check(160, `{"limitation":null,"lower":null,"upper":null}`, "FAIL")
	detector["return_z"] = -0.1
	check(160, flat, "FAIL")
	detector["return_z"] = 0
	r["rolling"].(map[string]any)["hit_rate"] = .5
	r["delta"].(map[string]any)["hit_rate"] = 0
	check(160, flat, "FAIL")
	r["rolling"].(map[string]any)["hit_rate"] = 0
	r["delta"].(map[string]any)["hit_rate"] = -.5
	detector["triggers"] = []string{"LOSS_CUSUM"}
	check(160, flat, "FAIL")
	detector["triggers"] = []string{}
	row["mode"] = "replay"
	check(160, flat, "FAIL")
	row["mode"] = "live-forward"
	row["strategy_id"] = "unrelated"
	check(160, flat, "FAIL")
}
