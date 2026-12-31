package main

import (
	"bytes"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"gelt/pkg/risk"
)

const venueProfileJSON = `{
	"tier3_locked":true,"owner_btc_floor":"0.000207247",
	"account_drawdown_halt_usd":"425.00","cash_reserve_usd":"50.00",
	"crypto":{"fee_bps":"25","spread_bps":"5","min_order_usd":"10","settlement_days":0},
	"etf":{"fee_bps":"0","spread_bps":"2","min_order_usd":"1","settlement_days":1}
}`

const venueInput = `{"schema":"gelt.synthetic.venue_fee_regression.v1","crypto_exit_usd":"10","etf_exit_usd":"1","current":` +
	venueProfileJSON + `,"candidate":` + venueProfileJSON + `}`

const (
	cryptoTerms = `{"drag_bps":"30","drag_usd":"0.03","min_order_usd":"10","settlement_days":0}`
	etfTerms    = `{"drag_bps":"2","drag_usd":"0.0002","min_order_usd":"1","settlement_days":1}`
	venuePass   = `{"status":"PASS","tier3_locked":true,"crypto":{"exit_usd":"10","current":` + cryptoTerms +
		`,"candidate":` + cryptoTerms + `},"etf":{"exit_usd":"1","current":` + etfTerms + `,"candidate":` + etfTerms + "}}\n"
	venueInvalid = `{"status":"HOLD","tier3_locked":true,"reasons":["invalid_evidence"]}` + "\n"
)

func TestVenueFeeCLI(t *testing.T) {
	path := multiFile(t, venueInput)
	for _, args := range [][]string{
		{"-op", "eval-venue-fee-regression", "-input", path},
		{"--op=" + venueFeeOp, "--input=" + path},
	} {
		var out bytes.Buffer
		n, err := execute(args, &out)
		if err != nil || n != 0 || out.String() != venuePass {
			t.Fatalf("unexpected result %d %v %q", n, err, out.String())
		}
		if _, err := execute(args, brokenSequenceWriter{}); err == nil || errors.Is(err, errVenueHold) {
			t.Fatal("lost output error", err)
		}
	}
	link := filepath.Join(t.TempDir(), "private-value")
	if err := os.Symlink(path, link); err != nil {
		t.Fatal(err)
	}
	for _, bad := range []string{
		link, filepath.Dir(path), filepath.Join(t.TempDir(), "missing"),
		multiFile(t, venueInput+"private-value"), multiFile(t, tier3Sample()),
		multiFile(t, venueInput+strings.Repeat(" ", risk.Tier3FixtureLimit)),
	} {
		var out bytes.Buffer
		n, err := execute([]string{"-op", venueFeeOp, "-input", bad}, &out)
		if n != 0 || !errors.Is(err, errVenueHold) || out.String() != venueInvalid {
			t.Fatal(n, err, out.String())
		}
	}
}

func TestVenueFeeStandalone(t *testing.T) {
	path := multiFile(t, venueInput)
	state := filepath.Join(t.TempDir(), "private-value")
	for _, args := range [][]string{
		{"-op"}, {"-op", "private-value", "-input", path}, {"-op", venueFeeOp},
		{"-op", venueFeeOp, "-input", path, "-input", path},
		{"-op", venueFeeOp, "-op", venueFeeOp, "-input", path},
		{"-op", venueFeeOp, "-input", path, "private-value"},
		{"-op", venueFeeOp, "-input", path, "--"},
		{"-op", venueFeeOp, "-input", "--sequence-audit"},
		{"-op", venueFeeOp, "-input", path, "-state", state},
		{"-state", state, "-op", venueFeeOp, "-input", path},
		{"--digest", "--", "-op", venueFeeOp},
		{"--audit-tier3-readiness", path, "-op", venueFeeOp},
		{"-op", venueFeeOp, "-input", path, "--route-plan"},
		{"--cross-sleeve-carry", path, "-op", venueFeeOp},
	} {
		var out bytes.Buffer
		if _, err := execute(args, &out); err == nil || out.Len() != 0 || strings.Contains(err.Error(), "private-value") {
			t.Fatalf("mixed or invalid arguments %q: %v %q", args, err, out.String())
		}
	}
	if _, err := os.Stat(state); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("unexpected state", err)
	}
}

func TestVenueFeeMain(t *testing.T) {
	if os.Getenv("GELT_VENUE_TEST_MAIN") == "1" {
		os.Args = append([]string{"gelt-lifecycle"}, os.Args[3:]...)
		main()
		os.Exit(0)
	}
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	locked := strings.Replace(venuePass, `"PASS","tier3_locked":true`,
		`"HOLD","tier3_locked":true,"reasons":["current_lock_mismatch"]`, 1)
	for _, tc := range []struct {
		raw, want string
		code      int
	}{
		{venueInput, venuePass, 0},
		{strings.Replace(venueInput, "true", "false", 1), locked, 1},
		{"private-value", venueInvalid, 1},
	} {
		cmd := exec.CommandContext(t.Context(), exe, "-test.run=^TestVenueFeeMain$", "--", // #nosec G204 -- own binary with synthetic input only.
			"-op", "eval-venue-fee-regression", "-input", multiFile(t, tc.raw))
		cmd.Env = []string{"GELT_VENUE_TEST_MAIN=1"}
		raw, err := cmd.CombinedOutput()
		if cmd.ProcessState == nil || cmd.ProcessState.ExitCode() != tc.code || string(raw) != tc.want {
			t.Fatalf("unexpected command result %v %q", err, raw)
		}
	}
}
