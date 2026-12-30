package lifecycle

import (
	"bytes"
	"testing"
)

func TestExecutionInputBinding(t *testing.T) {
	f, raw, _ := inputs(0, "0", "current", "5")
	for _, bad := range []string{
		`null`, `{}`, `{"wide_spread_deferred":false}`,
		`{"wide_spread_deferred":true,"wide_spread_deferred":true}`,
		`{"wide_spread_deferred":true,"streak":2}`,
		`{"wide_spread_deferred":true,"unfinished_notional_usd":null}`,
		`{"wide_spread_deferred":true,"unfinished_notional_usd":""}`,
		`{"intended_notional_usd":"225","unfinished_notional_usd":"0","exposure_completion_bps":10000}`,
	} {
		row := bytes.Replace(raw, []byte(`[{`), []byte(`[{"execution":`+bad+`,`), 1)
		if _, _, err := parseInputs(f, row); err == nil {
			t.Fatal(bad)
		}
	}
}
