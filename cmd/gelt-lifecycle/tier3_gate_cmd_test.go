package main

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"gelt/pkg/risk"
)

const (
	tier3Flag    = "--audit-tier3-readiness"
	eligibleJSON = `{"status":"ELIGIBLE_FOR_OWNER_UNLOCK_REVIEW","tier3_locked":true,"sessions":20,"median_abs_drift_bps":"10","headroom_usd_2x":"0.01"}` + "\n"
	invalidJSON  = `{"status":"HOLD","tier3_locked":true,"reason":"invalid_evidence"}` + "\n"
)

func tier3Sample() string {
	rows := make([]string, 20)
	for i := range rows {
		rows[i] = fmt.Sprintf(`{"session":%d,"drift_bps":"-10","min_equity_usd":"500","min_owner_btc":"0.000207247"}`, i+1)
	}
	return `{"schema":"gelt.synthetic.tier3_readiness.v1","tier3_locked":true,
	"breaker_trips":0,"owner_btc_floor_breaches":0,
	"account_equity_usd":"2500.00","pre_fee_edge_usd":"0.51","round_trip_fees_usd":"0.25",
	"completed_stage2_paper_sessions":[` + strings.Join(rows, ",") + `]}`
}

func TestTier3ReadinessCLI(t *testing.T) {
	check := func(want string, args ...string) {
		t.Helper()
		var out bytes.Buffer
		n, err := execute(args, &out)
		if err != nil || n != 0 || out.String() != want {
			t.Fatalf("got %d, %v, %q, want %q", n, err, out.String(), want)
		}
	}
	sample := tier3Sample()
	path := multiFile(t, sample)
	check(eligibleJSON, tier3Flag, path)
	check(eligibleJSON, "-audit-tier3-readiness="+path)
	check(`{"status":"HOLD","tier3_locked":true,"reason":"insufficient_equity","sessions":20,"median_abs_drift_bps":"10","headroom_usd_2x":"0.01"}`+"\n",
		tier3Flag, multiFile(t, strings.Replace(sample, "2500.00", "2499.99", 1)))
	link := filepath.Join(t.TempDir(), "link.json")
	if err := os.Symlink(path, link); err != nil {
		t.Fatal(err)
	}
	check(invalidJSON, tier3Flag)
	check(invalidJSON, tier3Flag+"=")
	for _, bad := range []string{
		filepath.Join(t.TempDir(), "missing.json"), filepath.Dir(path), link,
		multiFile(t, ""), multiFile(t, sample+strings.Repeat(" ", risk.Tier3FixtureLimit)),
		multiFile(t, strings.Replace(sample, "true", "false", 1)),
		multiFile(t, sample+"private-value"), multiFile(t, multiJSON),
	} {
		check(invalidJSON, tier3Flag, bad)
	}
	if _, err := execute([]string{tier3Flag, path}, brokenSequenceWriter{}); err == nil {
		t.Fatal("lost write error")
	}
}

func TestTier3ReadinessStandalone(t *testing.T) {
	path := multiFile(t, tier3Sample())
	state := filepath.Join(t.TempDir(), "private-value")
	for _, args := range [][]string{
		{tier3Flag, path, "--state", state}, {"--state", state, tier3Flag, path},
		{tier3Flag, path, "--route-plan"}, {"--digest", tier3Flag, path},
		{tier3Flag, "--verify-multi-sleeve"}, {"--sequence-audit", tier3Flag, path},
		{tier3Flag, path, tier3Flag, path}, {tier3Flag + "=" + path, "private-value"},
		{"--", tier3Flag, path}, {"--route-multi-sleeve", path, tier3Flag, path},
	} {
		var out bytes.Buffer
		if _, err := execute(args, &out); !errors.Is(err, errTier3Usage) || out.Len() != 0 || strings.Contains(err.Error(), "private-value") {
			t.Fatal(args, out.String(), err)
		}
	}
	if _, err := os.Stat(state); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("unexpected lifecycle state", err)
	}
}

// Re-enter the actual main with only synthetic input and an isolated environment.
func TestTier3ReadinessMain(t *testing.T) {
	if os.Getenv("GELT_TIER3_TEST_MAIN") == "1" {
		os.Args = append([]string{"gelt-lifecycle"}, os.Args[3:]...)
		main()
		os.Exit(0)
	}
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.CommandContext(t.Context(), exe, "-test.run=^TestTier3ReadinessMain$", "--", tier3Flag, multiFile(t, tier3Sample())) // #nosec G204 -- own test binary and synthetic fixture.
	cmd.Env = []string{"GELT_TIER3_TEST_MAIN=1"}
	raw, err := cmd.CombinedOutput()
	if err != nil || string(raw) != eligibleJSON {
		t.Fatal(err, string(raw))
	}
}
