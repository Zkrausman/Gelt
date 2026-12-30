//go:build linux

package shadow_e2e

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
)

func TestOptionsCalibrationCLI(t *testing.T) {
	scratch, series, dest := matrixDir(t), matrixDir(t), matrixDir(t)
	bin := optionsDriver(t, scratch)
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	const at = "2025-02-07T15:00:00Z"
	type quote struct {
		Symbol    string `json:"symbol"`
		Bid       string `json:"bid"`
		Ask       string `json:"ask"`
		Timestamp string `json:"timestamp"`
	}
	tape := matrixJSON(t, struct {
		Date   string  `json:"utc_date"`
		Feed   string  `json:"feed"`
		Quotes []quote `json:"quotes"`
	}{"2025-02-07", "indicative", []quote{
		{"IBIT250221C00050000", "0", "1", at},
		{"IBIT250221P00051000", "1", "2", at},
		{"QQQ250324P00100000", "1", "1.05", at},
		{"QQQ250324P00105000", "1.4", "1.5", at},
		{"SPY250220C00100000", "1", "1", at},
		{"SPY250221C00100000", "1.9", "2", at},
		{"SPY250221C00101000", "1.5", "1.5", "2025-02-07T14:59:59.999999999Z"},
		{"SPY250221C00105000", "1", "1.1", at},
		{"SPY250221P00110000", "0", "0", at},
	}})
	name := fmt.Sprintf("%x.json", sha256.Sum256(tape))
	matrixWrite(t, series, name, tape)
	clock := []byte(name + "=2025-02-07T15:15:00Z\n")
	clocks := matrixWrite(t, dest, "observed-at.txt", clock)
	run := func(flag, file string) []byte {
		t.Helper()
		path := filepath.Join(dest, file)
		args := []string{"-test.run=^TestClosedLoopDigestDriver$", "--", "-op", "audit-options-corpus",
			"-dir", series, "-observed-at-file", clocks, flag, path}
		cmd := exec.CommandContext(ctx, bin, args...) // #nosec G204 -- local fixture driver
		cmd.Env = []string{"GELT_DIGEST_TEST_CHILD=1", "GOMAXPROCS=2", "TMPDIR=" + scratch, "TZ=UTC"}
		cmd.Dir = scratch
		raw, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("%s: %v %s", flag, err, raw)
		}
		saved, err := os.ReadFile(filepath.Clean(path))
		check(t, err)
		info, err := os.Stat(path)
		check(t, err)
		require(t, info.Mode() == 0600 && bytes.Equal(saved, raw), "mismatched publication")
		return raw
	}
	audit := run("-out", "options.audit.json")
	raw := run("-calibration-out", "options.calibration.json")
	var doc struct {
		Locked                                         bool   `json:"tier3_locked"`
		Unlock                                         string `json:"options_live_unlock_usd"`
		Feed, Route, Disclaimer, Qualification, Schema string
		Audit                                          string `json:"audit_sha256"`
		Input                                          string `json:"input_sha256"`
		Roots                                          map[string]json.RawMessage
	}
	check(t, json.Unmarshal(raw, &doc))
	require(t, doc.Locked && doc.Unlock == "2500.00" && doc.Route == "ROUTE_SHADOW_ONLY" &&
		doc.Feed == "indicative" && doc.Disclaimer == "Indicative != OPRA" && doc.Qualification == "NOT_QUALIFIED" &&
		doc.Schema == "gelt.options.calibration.v1" && doc.Audit == fmt.Sprintf("%x", sha256.Sum256(audit)) &&
		doc.Input == fmt.Sprintf("%x", sha256.Sum256(clock)) && len(doc.Roots) == 3, "bad header", string(raw))
	for root, want := range map[string]string{
		"IBIT": `{"samples":1,"rejected_zero_bid":1,"rejected_wide_spread":1,"median_spread_drag_bps":5000,"p90_spread_drag_bps":5000,"min_underlying_move_usd":null,"natural_debit_usd":null,"natural_close_usd":null}`,
		"QQQ":  `{"samples":2,"rejected_zero_bid":0,"rejected_wide_spread":0,"median_spread_drag_bps":"4000/7","p90_spread_drag_bps":"2000/3","min_underlying_move_usd":0.15,"natural_debit_usd":0.5,"natural_close_usd":0.35}`,
		"SPY":  `{"samples":2,"rejected_zero_bid":1,"rejected_wide_spread":0,"median_spread_drag_bps":"7750/11","p90_spread_drag_bps":"10000/11","min_underlying_move_usd":0.2,"natural_debit_usd":1,"natural_close_usd":0.8}`,
	} {
		require(t, string(doc.Roots[root]) == want, root, string(doc.Roots[root]))
	}
	require(t, ctx.Err() == nil, "calibration exceeded execution budget")
}
