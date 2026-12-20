package backtest

import (
	"bytes"
	"encoding/json"
	"os"
	"testing"
	"time"

	"gelt/pkg/rules"
)

func fixtureJSON(t *testing.T, v any) []byte {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// Invented values exercise the native input contract only.
func qualificationFixture(t *testing.T) ([]byte, QualificationPlan, []map[string]any) {
	t.Helper()
	packet, err := os.ReadFile("../rules/testdata/btc-native.json")
	if err != nil {
		t.Fatal(err)
	}
	c := new(rules.Registry).Compile(packet)
	start := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	at := func(i int) time.Time { return start.Add(time.Duration(i) * time.Hour) }
	minNet, maxDD := int64(50), int64(10000)
	p := QualificationPlan{ConfigSHA256: c.Digest, Source: "fixture", Alias: "BTCUSD", Controls: "CASH+PASSIVE", FrozenAt: start, Folds: []QualificationWindow{{at(25), at(27)}}, InitialCash: "10", Costs: ExecutionScenario{"0", "0", "0", "0"}, MinSamples: 2, MinNetReturnBps: &minNet, MaxDrawdownBps: &maxDD}
	var rows []map[string]any
	for i := 0; i < 28; i++ {
		closePrice := 100
		if i == 24 {
			closePrice = 105
		}
		if i >= 25 {
			closePrice = 101
		}
		rows = append(rows, map[string]any{"Start": at(i), "End": at(i + 1), "known_at": at(i + 1), "Open": 100, "High": 106, "Low": 99, "Close": closePrice, "Volume": 1})
	}
	return packet, p, rows
}

func TestQualification(t *testing.T) {
	packet, p, rows := qualificationFixture(t)
	run := func(n int) QualificationReceipt {
		plan := fixtureJSON(t, p)
		tape := fixtureJSON(t, map[string]any{"Source": "fixture", "Origin": "native", "Pair": "BTC/USD", "Rows": rows[:n]})
		return Qualify(packet, plan, qualificationDigest(plan), qualificationDigest(tape), bytes.NewReader(tape))
	}
	r := run(27)
	if r.Status != "PASS" || r.ScoredBars != 2 || len(r.Folds) != 1 {
		t.Fatal(r.Status, r.Reason)
	}
	f := r.Folds[0]
	if len(f.Fills) != 1 || f.Fills[0].BarIndex != 25 || f.Fills[0].EvaluationBarIndex != 24 || !f.Fills[0].Timestamp.Equal(p.Folds[0].Start) || !f.Decisions[0].Timestamp.Equal(f.Fills[0].Timestamp) || f.Decisions[0].Name != "btc.momentum" || f.Cash.NetAccountingPnLUnits != "0" || f.Passive.NetAccountingPnLUnits != "10000000" || f.Strategy.NetAccountingPnLUnits != "10000000" {
		t.Fatal(f)
	}
	if !bytes.Equal(fixtureJSON(t, r), fixtureJSON(t, run(27))) {
		t.Fatal("receipt drift")
	}
	rows[0]["comment"] = "extra"
	if !bytes.Equal(fixtureJSON(t, r.Folds), fixtureJSON(t, run(28).Folds)) {
		t.Fatal("future leakage")
	}
	check := func(status, reason string) {
		t.Helper()
		got := run(27)
		if got.Status != status || got.Reason != reason {
			t.Fatal(got.Status, got.Reason, reason)
		}
	}
	p.Costs.FixedFee = "0.10"
	check("FAIL", "net_return_below_minimum")
	p.Costs.FixedFee = "0"
	p.Costs.BuyAdverseBps = "100"
	check("FAIL", "net_return_below_minimum")
	p.Costs.BuyAdverseBps = "0"
	*p.MaxDrawdownBps = 50
	rows[25]["Close"] = 99
	rows[26]["Open"] = 101
	check("FAIL", "max_drawdown_exceeded")
	p.MinSamples = 3
	check("NOT_PROVED", "insufficient_oos_samples")
	p.MinSamples = 2
	rows[24]["Synthetic"] = true
	check("NOT_PROVED", "required_feature_unavailable")
	delete(rows[24], "Synthetic")
	rows[24]["known_at"] = p.Folds[0].Start.Add(time.Second)
	check("NOT_PROVED", "required_feature_unavailable")
	delete(rows[24], "known_at")
	check("NOT_PROVED", "required_feature_unavailable")
	p.Folds = append(p.Folds, p.Folds[0])
	check("NOT_PROVED", "invalid_or_changed_plan")
}

func TestQualificationPins(t *testing.T) {
	packet, p, _ := qualificationFixture(t)
	plan := fixtureJSON(t, p)
	pin := qualificationDigest(plan)
	*p.MinNetReturnBps = 0
	holdout := bytes.NewBufferString("{}")
	if r := Qualify(packet, fixtureJSON(t, p), pin, "", holdout); r.Status != "NOT_PROVED" || holdout.Len() != 2 {
		t.Fatal(r)
	}
	if r := Qualify(packet, plan, pin, qualificationDigest([]byte("other")), holdout); r.Reason != "changed_dataset" {
		t.Fatal(r)
	}
}

func TestQualificationUTCOffsets(t *testing.T) {
	packet, p, rows := qualificationFixture(t)
	plan := fixtureJSON(t, p)
	tape := fixtureJSON(t, map[string]any{"Source": "fixture", "Origin": "native", "Pair": "BTC/USD", "Rows": rows})
	for _, tc := range []struct{ offset, want string }{{"+00:00", "PASS"}, {"+01:00", "NOT_PROVED"}} {
		replace := func(b []byte) []byte { return bytes.ReplaceAll(b, []byte(`Z"`), []byte(tc.offset+`"`)) }
		a, b := replace(plan), replace(tape)
		r := Qualify(packet, a, qualificationDigest(a), qualificationDigest(b), bytes.NewReader(b))
		if r.Status != tc.want {
			t.Fatalf("%s: %s %s", tc.offset, r.Status, r.Reason)
		}
	}
}
