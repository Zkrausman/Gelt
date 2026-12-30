package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"gelt/internal/lifecycle"
	"gelt/internal/router"
)

const multiJSON = `{
  "schema": "gelt.synthetic.multi_sleeve.v1",
  "tier3_locked": true,
  "route": "ROUTE_SHADOW_ONLY",
  "lead": "barbell500-lowvol-capped-core-invvol",
  "lead_stage": "shadow_active",
  "benches": [{"id":"orthogonal_bench","qualification_status":"QUALIFIED","crisis_dd_corr":"0.3","stage":"shadow_active"}],
  "bars": [{"etf_usd":"100","btc_usd":"56250.00025"},{"etf_usd":"100","btc_usd":"56250"}]
}`

func multiFile(t *testing.T, s string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "fixture.json")
	if err := os.WriteFile(path, []byte(s), 0600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestMultiRouteCommand(t *testing.T) {
	const name = "-route-multi-sleeve"
	path := multiFile(t, multiJSON)
	var first, second bytes.Buffer
	if n, err := execute([]string{name, path}, &first); err != nil || n != 0 {
		t.Fatal(n, err)
	}
	if _, err := execute([]string{"-" + name + "=" + path}, &second); err != nil || !bytes.Equal(first.Bytes(), second.Bytes()) {
		t.Fatal(err, first.String(), second.String())
	}
	var r router.MultiSleeveReport
	if err := json.Unmarshal(first.Bytes(), &r); err != nil || !r.Locked || r.Route != router.ShadowOnly ||
		r.Floor != router.OwnerBTCFloor || r.Reserve != "50.00" || r.Halt != "425.00" ||
		r.Opening.Allocations.Bench != "150.00" || len(r.Bars) != 2 || r.Bars[0].Equity != "425.000001" ||
		r.Bars[0].Halted || !r.Bars[1].Halted || len(r.Bars[1].Exits) != 2 || r.Bars[1].Inventory != router.OwnerBTCFloor {
		t.Fatal(err, first.String())
	}
	rd, wr := io.Pipe()
	_ = rd.Close()
	if _, err := execute([]string{name, path}, wr); err == nil {
		t.Fatal("lost output failure")
	}
}

func TestMultiRouteRefuses(t *testing.T) {
	const name = "-route-multi-sleeve"
	path := multiFile(t, multiJSON)
	symlink := filepath.Join(t.TempDir(), "link")
	if err := os.Symlink(path, symlink); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{
		{name}, {name + "="}, {name, path, "extra"}, {name, path, name, path}, {name, path, "-digest=false"},
		{"-route-plan", name, path}, {name, path, "-verify-multi-sleeve"}, {"-policy", "private-value", name, path},
		{name, "-digest"}, {name, path, "--"}, {"--", name, path}, {name, "private-value"},
		{name, symlink}, {name, filepath.Dir(path)}, {name, multiFile(t, strings.Repeat(" ", router.MultiSleeveLimit+1))},
		{name, multiFile(t, multiJSON+"{}")}, {name, multiFile(t, strings.Replace(multiJSON, "0.3", "0.30", 1))},
		{name, multiFile(t, strings.Replace(multiJSON, "lead_stage", "LEAD_STAGE", 1))},
		{name, multiFile(t, strings.Replace(multiJSON, "QUALIFIED", "private-value", 1))},
	} {
		var out bytes.Buffer
		if _, err := execute(args, &out); err == nil || out.Len() != 0 || strings.Contains(err.Error(), "private-value") {
			t.Fatal(args, err, out.String())
		}
	}
	live := multiFile(t, strings.Replace(multiJSON, "shadow_active", "live_allocated", 1))
	if _, err := execute([]string{name, live}, io.Discard); !errors.Is(err, lifecycle.ErrTier3) {
		t.Fatal(err)
	}
}

// Exercise the compiled main and its actual exit code with an isolated env.
func TestMultiRouteMain(t *testing.T) {
	if os.Getenv("GELT_MULTI_TEST_MAIN") == "1" {
		os.Args = append([]string{"gelt-lifecycle"}, os.Args[3:]...)
		main()
		os.Exit(0)
	}
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	runCLI := func(input string) ([]byte, error) {
		cmd := exec.CommandContext(t.Context(), exe, "-test.run=^TestMultiRouteMain$", "--", "-route-multi-sleeve", multiFile(t, input)) // #nosec G204 -- own test binary and synthetic temporary file.
		cmd.Env = []string{"GELT_MULTI_TEST_MAIN=1"}
		return cmd.Output()
	}
	raw, err := runCLI(multiJSON)
	if err != nil || !json.Valid(raw) || !bytes.Contains(raw, []byte(`"account_halted":true`)) {
		t.Fatal(err, string(raw))
	}
	raw, err = runCLI(strings.Replace(multiJSON, "true", "false", 1))
	var exit *exec.ExitError
	if !errors.As(err, &exit) || exit.ExitCode() != 1 || bytes.Contains(raw, []byte("allocations")) {
		t.Fatal(err, string(raw))
	}
}

func TestExecutionCLI(t *testing.T) {
	const sample = `{"etf_usd":"100","btc_usd":"75000","lead_execution":{"wide_spread_deferred":true}}`
	const completion = `{"etf_usd":"100","btc_usd":"75000","lead_execution":{"intended_notional_usd":"100","unfinished_notional_usd":"21","exposure_completion_bps":"7900"}}`
	input := multiJSON[:strings.Index(multiJSON, `"bars"`)] + `"bars":[` + sample + "," + completion + "]}"
	path := multiFile(t, input)
	var out bytes.Buffer
	if _, err := execute([]string{"-route-multi-sleeve", path}, &out); err != nil {
		t.Fatal(err)
	}
	var report router.MultiSleeveReport
	if err := json.Unmarshal(out.Bytes(), &report); err != nil || len(report.Bars) != 2 || len(report.Bars[1].Exits) != 1 ||
		report.Bars[1].Exits[0].Reason != lifecycle.ExecutionStarvation || strings.Contains(out.String(), "SLIPPAGE_DRIFT") {
		t.Fatal(err, out.String())
	}
	for _, bad := range []string{
		strings.Replace(input, "7900", "8000", 1),
		strings.Replace(input, `"wide_spread_deferred":true`, `"wide_spread_deferred":true,"cooldown":false`, 1),
		strings.Replace(input, `"lead_execution"`, `"lead_reason":"EXECUTION_STARVATION","lead_execution"`, 1),
	} {
		out.Reset()
		if _, err := execute([]string{"-route-multi-sleeve", multiFile(t, bad)}, &out); err == nil || out.Len() != 0 {
			t.Fatal(err, out.String())
		}
	}
}

func TestExecutionAuditCLI(t *testing.T) {
	for _, args := range [][]string{{"-verify-multi-sleeve"}, {"-sequence-audit", "--seed=849", "--count=4"}} {
		var out bytes.Buffer
		if _, err := execute(args, &out); err != nil {
			t.Fatal(err)
		}
		var report struct {
			Audit  router.ExecutionAudit `json:"execution_audit"`
			Locked bool                  `json:"tier3_locked"`
		}
		if err := json.Unmarshal(out.Bytes(), &report); err != nil || !report.Locked || report.Audit != (router.ExecutionAudit{Reason: lifecycle.ExecutionStarvation, Trips: 4, Recoveries: 2, Breakers: 2, Risk: 2}) {
			t.Fatal(err, out.String())
		}
	}
}
