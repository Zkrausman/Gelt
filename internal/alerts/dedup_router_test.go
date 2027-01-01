package alerts_test

import (
	"math"
	"reflect"
	"testing"
	"time"

	"gelt/internal/alerts"
)

func batch(rows ...alerts.Observation) alerts.AuditFixture {
	return alerts.AuditFixture{Synthetic: true, Tier3Locked: true, CooldownSeconds: 10, Alerts: rows}
}

func TestAuditAlertsWindow(t *testing.T) {
	start := time.Date(2025, 1, 1, 0, 0, 0, 0, time.UTC)
	f := batch(
		alerts.Observation{Timestamp: start, Code: "LAG", Message: "feed A"},
		alerts.Observation{Timestamp: start, Code: "LAG", Message: "feed A"},
		alerts.Observation{Timestamp: start.Add(time.Second), Code: "LAG", Message: "feed B"},
		alerts.Observation{Timestamp: start.Add(2 * time.Second), Code: "OTHER", Message: "feed A"},
		alerts.Observation{Timestamp: start.Add(10*time.Second - time.Nanosecond), Code: "LAG", Message: "feed A"},
		alerts.Observation{Timestamp: start.Add(10 * time.Second), Code: "LAG", Message: "feed A"},
		alerts.Observation{Timestamp: start.Add(11 * time.Second), Code: "LAG", Message: "feed A"},
		alerts.Observation{Timestamp: start.Add(21 * time.Second), Code: "LAG", Message: "feed A"},
	)
	for range 2 {
		r, err := alerts.AuditAlerts(f)
		if err != nil || !r.Synthetic || !r.Tier3Locked || r.CooldownSeconds != 10 || r.Suppressed != 3 || len(r.Emitted) != 5 {
			t.Fatalf("window: %+v, %v", r, err)
		}
		for i, row := range []int{0, 2, 3, 5, 7} {
			a := f.Alerts[row]
			if r.Emitted[i] != (alerts.Emission{Timestamp: a.Timestamp, Code: a.Code, Message: a.Message}) {
				t.Errorf("emission %d differs from row %d", i, row)
			}
		}
	}
	f.CooldownSeconds = 0
	if r, err := alerts.AuditAlerts(f); err != nil || r.Suppressed != 0 || len(r.Emitted) != len(f.Alerts) {
		t.Fatalf("zero cooldown: %+v, %v", r, err)
	}
}

func TestAuditAlertsCritical(t *testing.T) {
	for _, code := range []string{"BREAKER_LATCHED", "OWNER_BTC_FLOOR_SHORTFALL", "SETTLED_CASH_NEGATIVE", "CORP_ACTION_UNRECONCILED"} {
		a := alerts.Observation{Timestamp: time.Unix(1, 0).UTC(), Code: code, Message: "Bearer invented-example"}
		r, err := alerts.AuditAlerts(batch(a, a))
		want := alerts.Emission{Timestamp: a.Timestamp, Code: code, Message: "[REDACTED]", Critical: true}
		if err != nil || r.Suppressed != 0 || !reflect.DeepEqual(r.Emitted, []alerts.Emission{want, want}) {
			t.Errorf("%s bypass/redaction: %+v, %v", code, r, err)
		}
	}
}

func TestAuditAlertsRedaction(t *testing.T) {
	f := batch()
	for _, text := range []string{
		"bEaReR invented-a", "bEaReR invented-b", "bEaReR invented-a",
		"github_pat_invented_example",
		"client_SECRET = 'invented value'", "x-api-key: invented-c", "key=invented-d",
		"{\"token\":\"invented-e\"}", "Authorization:\n invented-f",
	} {
		f.Alerts = append(f.Alerts, alerts.Observation{Timestamp: time.Unix(1, 0), Code: "WARN", Message: text})
	}
	f.Alerts = append(f.Alerts, alerts.Observation{Timestamp: time.Unix(1, 0), Code: "API_KEY", Message: "invented-g"})
	r, err := alerts.AuditAlerts(f)
	if err != nil || r.Suppressed != 1 || len(r.Emitted) != len(f.Alerts)-1 || r.Emitted[len(r.Emitted)-1].Code != "[REDACTED]" {
		t.Fatalf("wrong redaction counts or label: %v", err)
	}
	for _, e := range r.Emitted {
		if e.Message != "[REDACTED]" {
			t.Error("unmasked diagnostic")
		}
	}
	if f.Alerts[0].Message != "bEaReR invented-a" {
		t.Error("modified input")
	}
}

func TestAuditAlertsRefusals(t *testing.T) {
	a := alerts.Observation{Timestamp: time.Unix(10, 0), Code: "WARN", Message: "delay"}
	for name, change := range map[string]func(*alerts.AuditFixture){
		"empty":     func(f *alerts.AuditFixture) { f.Alerts = nil },
		"unlocked":  func(f *alerts.AuditFixture) { f.Tier3Locked = false },
		"real":      func(f *alerts.AuditFixture) { f.Synthetic = false },
		"negative":  func(f *alerts.AuditFixture) { f.CooldownSeconds = -1 },
		"overflow":  func(f *alerts.AuditFixture) { f.CooldownSeconds = math.MaxInt64/int64(time.Second) + 1 },
		"zero time": func(f *alerts.AuditFixture) { f.Alerts[1].Timestamp = time.Time{} },
		"blank":     func(f *alerts.AuditFixture) { f.Alerts[1].Message = " " },
		"code":      func(f *alerts.AuditFixture) { f.Alerts[1].Code = "WARN: invalid" },
		"backward after suppressed": func(f *alerts.AuditFixture) {
			f.Alerts[1].Timestamp = time.Unix(11, 0)
			f.Alerts[2].Code = "BREAKER_LATCHED"
		},
	} {
		f := batch(a, a, a)
		change(&f)
		if r, err := alerts.AuditAlerts(f); err == nil || !reflect.DeepEqual(r, alerts.AuditReport{}) {
			t.Errorf("%s returned partial evidence", name)
		}
	}
}
