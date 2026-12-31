package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"gelt/internal/router"
	"gelt/pkg/portfolio"
)

const carryFlag = "-cross-sleeve-carry"
const carryJSON = `{
  "schema": "gelt.synthetic.cross_sleeve_carry.v1",
  "tier3_locked": true, "owner_btc_floor_segregated": true,
  "mode": "bounded_sector_diversion", "crypto_active": false,
  "uncorrelated_defensive_sector": true, "max_diversion_ratio": "0.50",
  "sweep_apy_pct": "4.25", "tbill_etf": "BIL", "tbill_bps_per_side": 10,
  "min_hold_sessions": 2, "held_sessions": 0,
  "total_equity_usd": "500", "reserve_usd": "50", "core_usd": "225",
  "options_usd": "0", "free_cash_usd": "225", "unsettled_usd": "0",
  "tbill_parked_usd": "0", "diverted_usd": "0"
}`

func TestCrossSleeveCLI(t *testing.T) {
	path := multiFile(t, carryJSON)
	var one, two bytes.Buffer
	if n, err := execute([]string{carryFlag, path}, &one); err != nil || n != 0 {
		t.Fatal(n, err)
	}
	if _, err := execute([]string{"-" + carryFlag + "=" + path}, &two); err != nil || !bytes.Equal(one.Bytes(), two.Bytes()) {
		t.Fatal(err, one.String(), two.String())
	}
	var r portfolio.CarryReceipt
	if err := json.Unmarshal(one.Bytes(), &r); err != nil || !r.Tier3Locked || !r.Segregated ||
		r.OwnerBTCFloor != router.OwnerBTCFloor || !r.Conserved || r.Halted || r.Reserve != "50.00" ||
		r.Selected.Diverted != "112.50" || r.Selected.Sweep != "112.50" || len(r.Comparison) != 3 ||
		r.Comparison[0].Daily != "153/5840" || r.Comparison[1].RoundTrip != "0.45" {
		t.Fatal(err, one.String())
	}
	if _, err := execute([]string{carryFlag, path}, brokenSequenceWriter{}); err == nil {
		t.Fatal("ignored output failure")
	}
}

func TestCrossSleeveGuards(t *testing.T) {
	path := multiFile(t, carryJSON)
	link := filepath.Join(t.TempDir(), "link")
	if err := os.Symlink(path, link); err != nil {
		t.Fatal(err)
	}
	state := filepath.Join(t.TempDir(), "private-value")
	for _, args := range [][]string{
		{carryFlag}, {carryFlag + "="}, {carryFlag, "-"}, {carryFlag, ""}, {carryFlag, path, "private-value"},
		{carryFlag, path, carryFlag, path}, {carryFlag + "=" + path, "--"}, {"--", carryFlag, path},
		{carryFlag, path, "-state", state}, {"-state", state, carryFlag, path}, {"-digest", carryFlag, path},
		{"-sequence-audit", carryFlag, path}, {carryFlag, path, "--audit-tier3-readiness"},
		{"-route-multi-sleeve", path, carryFlag, path}, {carryFlag, "--verify-multi-sleeve"},
		{carryFlag, state}, {carryFlag, link}, {carryFlag, filepath.Dir(path)}, {carryFlag, multiFile(t, "")},
		{carryFlag, multiFile(t, carryJSON+strings.Repeat(" ", 256<<10))},
		{carryFlag, multiFile(t, carryJSON+"private-value")}, {carryFlag, multiFile(t, multiJSON)},
		{carryFlag, multiFile(t, strings.Replace(carryJSON, "true", "false", 1))},
	} {
		var out bytes.Buffer
		if _, err := execute(args, &out); err == nil || out.Len() != 0 || strings.Contains(err.Error(), "private-value") {
			t.Fatal(args, err, out.String())
		}
	}
	if _, err := os.Stat(state); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("unexpected state", err)
	}
}

func TestCrossSleeveExistingFlagValue(t *testing.T) {
	t.Chdir(t.TempDir())
	if err := os.WriteFile(carryFlag, []byte(`{"table":"alerts","ts_utc":"2025-01-02T00:00:00Z","message":"synthetic"}`), 0600); err != nil {
		t.Fatal(err)
	}
	args := []string{"--digest", "--period", "daily", "--as-of", "2025-01-02T00:00:00Z"}
	var inline, separate bytes.Buffer
	if _, err := execute(append(args, "--store="+carryFlag), &inline); err != nil || inline.Len() == 0 {
		t.Fatal(err)
	}
	if _, err := execute(append(args, "--store", carryFlag), &separate); err != nil || !bytes.Equal(inline.Bytes(), separate.Bytes()) {
		t.Fatal("store filename reinterpreted", err)
	}
}

func TestCrossSleeveMain(t *testing.T) {
	if os.Getenv("GELT_CARRY_TEST_MAIN") == "1" {
		os.Args = append([]string{"gelt-lifecycle"}, os.Args[3:]...)
		main()
		os.Exit(0)
	}
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	runCLI := func(input string) ([]byte, error) {
		cmd := exec.CommandContext(t.Context(), exe, "-test.run=^TestCrossSleeveMain$", "--", carryFlag, multiFile(t, input)) // #nosec G204 -- own test binary and synthetic input.
		cmd.Env = []string{"GELT_CARRY_TEST_MAIN=1"}
		return cmd.CombinedOutput()
	}
	raw, err := runCLI(strings.NewReplacer(`"500"`, `"425"`, `"core_usd": "225"`, `"core_usd": "150"`).Replace(carryJSON))
	var r portfolio.CarryReceipt
	if err != nil || json.Unmarshal(raw, &r) != nil || !r.Halted || r.Selected.Action != "FLATTEN_TO_ZERO" ||
		!r.Tier3Locked || !r.Conserved || r.OwnerBTCFloor != router.OwnerBTCFloor {
		t.Fatal(err, string(raw))
	}
	raw, err = runCLI(strings.Replace(carryJSON, "0.50", "0.50001", 1))
	var exit *exec.ExitError
	if !errors.As(err, &exit) || exit.ExitCode() != 1 || bytes.Contains(raw, []byte("mode_comparison")) ||
		bytes.Contains(raw, []byte("0.50001")) {
		t.Fatal(err, string(raw))
	}
}
