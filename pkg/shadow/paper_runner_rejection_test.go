package shadow

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestLegacyFlagRejection(t *testing.T) {
	reject := func(t *testing.T, raw string) {
		t.Helper()
		got, err := decodePaperRunnerControl([]byte(raw))
		if !errors.Is(err, ErrPaperRunnerControl) || got != (ExactPaperRunnerControl{}) {
			t.Error("expected fixed refusal and no state")
		}
	}
	for name, baseline := range map[string]string{"omitted": legacyBaseline, "empty": legacyEmpty, "uninitialized": legacyUninitialized} {
		t.Run(name, func(t *testing.T) {
			allNull := baseline
			for _, field := range []string{"breaker_tripped", "lockout_latched", "reconciliation_pending"} {
				key := `"` + field + `":`
				allNull = strings.Replace(allNull, key+"false,", key+"null,", 1)
				for form, replacement := range map[string]string{
					"absent": "", "null": key + "null,", "string": key + `"false",`, "number": key + "0,", "object": key + "{},", "array": key + "[],",
					"duplicate": key + "false," + key + "false,", "false-null": key + "false," + key + "null,", "null-false": key + "null," + key + "false,",
					"alias-after":       key + "false," + strings.ToUpper(key) + "null,",
					"alias-before":      strings.ToUpper(key) + "false," + key + "false,",
					"alias-clear":       key + "true," + strings.ToUpper(key) + "false,",
					"escaped-duplicate": key + "false," + strings.Replace(key, "_", `\u005f`, 1) + "false,",
					"malformed":         key + "False,", "missing-dependency": key + "true,",
				} {
					t.Run(field+"/"+form, func(t *testing.T) {
						raw := strings.Replace(baseline, key+"false,", replacement, 1)
						if raw == baseline {
							t.Fatal("fixture mutation failed")
						}
						reject(t, raw)
					})
				}
			}
			reject(t, allNull)
		})
	}
	reject(t, legacyBaseline+" {}")
	reject(t, strings.Replace(legacyEmpty, `"pending_client_order_id":""`, `"pending_client_order_id":"fixture-1"`, 1))
	reject(t, strings.Replace(legacyEmpty, `"lockout_reason":""`, `"lockout_reason":"breaker_tripped"`, 1))
}

func TestLegacyFlagNoRepair(t *testing.T) {
	path := filepath.Join(t.TempDir(), "fixture.json")
	s := NewStore(path, "")
	bad := strings.Replace(legacyBaseline, `"lockout_latched":false`, `"lockout_latched":null`, 1)
	control := paperRunnerControlPath(path)
	if err := os.WriteFile(control, []byte(bad), 0600); err != nil {
		t.Fatal(err)
	}
	valid, err := decodePaperRunnerControl([]byte(legacyBaseline))
	if err != nil {
		t.Fatal(err)
	}
	at := valid.UpdatedAt.Add(time.Minute)
	for _, call := range []func() error{
		func() error { return s.LatchPaperRunnerLockout(at, "operator_kill_switch") },
		func() error { return s.ClearPaperRunnerLockout(at, true) },
		func() error { return s.SaveExactPaperRunnerControl(valid) },
	} {
		if !errors.Is(call(), ErrPaperRunnerControl) {
			t.Fatal("mutation did not refuse invalid history")
		}
		if got, err := os.ReadFile(filepath.Clean(control)); err != nil || string(got) != bad {
			t.Fatal("invalid source was rewritten")
		}
	}
}
