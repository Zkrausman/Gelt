package server

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"gelt/internal/lifecycle"
	"gelt/internal/money"
)

func loopFixture() lifecycle.Snapshot {
	at := time.Date(2026, 5, 12, 16, 0, 0, 0, time.UTC)
	s := lifecycle.Snapshot{Schema: "gelt.lifecycle.snapshot.v1", Mode: "replay", Policy: "lifecycle.policy.v2", Locked: true, Generated: at, Stages: map[string]string{}, Allocations: map[string]money.Decimal{"rotation": money.MustParse("0.45")}, Cash: money.MustParse("0.55")}
	for i, id := range []string{"breakout", "rotation", "reversal", "reversal"} {
		r := lifecycle.Receipt{Schema: "gelt.lifecycle.receipt.v1", At: at, Seq: i + 1, ID: id, Mode: s.Mode, Policy: s.Policy, Digest: strings.Repeat("a", 64), Key: fmt.Sprintf("%064x", i+1), Reason: "HOLD"}
		switch i {
		case 0:
			r.From, r.To = "shadow_active", "shadow_active"
			r.Metrics = map[string]string{"shadow_forward_days": "6", "shadow_trades": "13"}
		case 1:
			r.From, r.To = "paper_allocated", "paper_allocated"
			r.Metrics = map[string]string{"paper_days": "9", "slippage_drift_bps": "-5/3", "slow_loss": "1/3", "fast_up": "0", "fast_down": "2.75"}
		case 2:
			r.From, r.To, r.Reason = "paper_allocated", "demoted", "ALPHA_DECAY"
			r.At = at.Add(-24 * time.Hour)
		case 3:
			r.From, r.To, r.Reason = "demoted", "demoted", "COOLDOWN"
			r.Metrics = map[string]string{"clean_bars": "1"}
		}
		s.Stages[id] = r.To
		s.Recent = append(s.Recent, r)
	}
	return s
}

func loopRaw(t *testing.T, s lifecycle.Snapshot) string {
	t.Helper()
	raw, err := json.Marshal(s)
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}

func TestCobaltLoop(t *testing.T) {
	s := loopFixture()
	h := NewCobaltConsole(CobaltFiles{Lifecycle: terminalFixture(t, loopRaw(t, s))})
	for _, method := range []string{"POST", "PUT", "PATCH", "DELETE", "OPTIONS"} {
		opsRequest(t, h, method, "/api/state", http.StatusMethodNotAllowed)
	}
	body := opsRequest(t, h, "GET", "/api/state", 200)
	for _, want := range []string{`"Shadow":1`, `"Paper":1`, `"Demoted":1`, `"Days":6`, `"Trades":13`, `"PaperDays":9`, `"Clean":1`, `"Trigger":"ALPHA_DECAY"`, `"Drift":"-1.6667"`, `"Slow":"0.3333"`, `"Up":"0.0000"`, `"Down":"2.7500"`} {
		if !strings.Contains(body, want) {
			t.Fatalf("missing %s in %s", want, body)
		}
	}
	for _, bad := range []string{"5/3", "1/3", "rule_digest", "idempotency_key", "owner_grant"} {
		if strings.Contains(body, bad) {
			t.Fatal(bad)
		}
	}
	for _, reason := range []string{"FAST_BREAK", "DRAWDOWN_BREACH", "SLIPPAGE_DRIFT", "SAFETY_REQUEST"} {
		s.Recent[2].Reason = reason
		if reason == "SAFETY_REQUEST" {
			reason = ""
		}
		if v := decodeLoop([]byte(loopRaw(t, s))); v == nil || v.Rows[1].Trigger != reason {
			t.Fatal(reason, v)
		}
	}
}

func TestCobaltLoopUnavailable(t *testing.T) {
	s := loopFixture()
	s.Recent[1].Metrics = map[string]string{"slippage_drift_bps": "bad", "slow_loss": "-1"}
	s.Recent = s.Recent[:2]
	v := decodeLoop([]byte(loopRaw(t, s)))
	if v == nil || v.Rows[1].Trigger != "" || v.Rows[2].Drift != nil || v.Rows[2].Slow != nil || v.Rows[2].PaperDays != nil {
		t.Fatal(v)
	}
	raw := loopRaw(t, s)
	for _, bad := range []string{"{}", strings.Replace(raw, "policy.v2", "policy.v1", 1), strings.Replace(raw, `"tier3_locked":true`, `"tier3_locked":false`, 1), strings.Replace(raw, `"tier3_locked":true`, `"tier3_locked":false,"tier3_locked":true`, 1), strings.Replace(raw, `"shadow_active"`, `"paused"`, 1)} {
		if decodeLoop([]byte(bad)) != nil {
			t.Fatal("accepted invalid snapshot")
		}
	}
}

func TestCobaltLoopSameBarRefresh(t *testing.T) {
	s := loopFixture()
	s.Generated = s.Generated.Add(time.Second)
	v := decodeLoop([]byte(loopRaw(t, s)))
	if v == nil || v.Rows[1].ReceiptAt == nil || !v.Rows[1].ReceiptAt.Equal(s.Recent[3].At) || v.Rows[1].Trigger != "ALPHA_DECAY" || v.Rows[1].Clean == nil || *v.Rows[1].Clean != 1 || v.Rows[2].Drift == nil {
		t.Fatal("same-bar refresh lost committed evidence")
	}
}
