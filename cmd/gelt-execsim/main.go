// Command gelt-execsim transforms offline JSON and JSONL. It never opens a socket.
package main

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"

	"gelt/internal/buildinfo"
	"gelt/internal/execsim"
	"gelt/internal/money"
)

func number(raw json.RawMessage) (money.Decimal, error) {
	var s string
	if len(raw) > 0 && raw[0] == '"' {
		if err := json.Unmarshal(raw, &s); err != nil {
			return money.Decimal{}, err
		}
	} else {
		s = string(raw)
	}
	return execsim.Parse(s)
}

func simulate(line []byte) (execsim.Report, error) {
	var in struct {
		execsim.Decision
		Qty   json.RawMessage `json:"qty"`
		Ideal json.RawMessage `json:"ideal_bps"`
	}
	dec := json.NewDecoder(bytes.NewReader(line))
	dec.DisallowUnknownFields()
	if !json.Valid(line) || dec.Decode(&in) != nil {
		return execsim.Report{}, errors.New("invalid decision JSON")
	}
	d := in.Decision
	var err error
	if d.Qty, err = number(in.Qty); err != nil {
		return execsim.Report{}, err
	}
	if d.Ideal, err = number(in.Ideal); err != nil {
		return execsim.Report{}, err
	}
	return execsim.Simulate(d)
}

func mode(args []string) (string, error) {
	switch len(args) {
	case 1:
		if args[0] == "simulate" {
			return "", nil
		}
	case 2:
		if args[0] == "quotes" && args[1] != "" {
			return args[1], nil
		}
	}
	return "", errors.New("usage: gelt-execsim quotes SYMBOL | simulate | calibrate | --recalibrate-floors DRIFT_JSON [--current-floor-bps SYMBOL=N ...] | collar -max-spread-bps N -collar-bps M | " + soakUsage + " | " + dragUsage + " | " + parityUsage + " | " + paperParityUsage + " | " + makerUsage + " | " + feeAuditUsage + " | " + matrixUsage + " | " + spreadUsage + " | " + unlockUsage + " | " + quoteUnitsUsage + " | " + collarSealUsage + " | " + carryUsage + " | " + bootstrapUsage + " | " + fillCorrectionUsage + " | " + lateFeeUsage)
}

func run(args []string, input io.Reader, out, diag io.Writer) error {
	if len(args) > 0 && args[0] == "late-crypto-fee-audit" {
		return runLateCryptoFeeAudit(args[1:], out)
	}
	if len(args) > 0 && args[0] == "fill-correction-audit" {
		return runFillCorrectionAudit(args[1:], out)
	}
	if len(args) > 0 && args[0] == "bootstrap-audit" {
		return runBootstrapAudit(args[1:], out)
	}
	if len(args) > 0 && args[0] == "t1-gfv-audit" {
		return runT1Audit(args[1:], out)
	}
	if len(args) > 0 && args[0] == "carry-drift" {
		return runCarryDrift(args[1:], out)
	}
	if len(args) > 0 && args[0] == "-seal-collar-calibration" {
		return runCollarSeal(args[1:], out)
	}
	if len(args) > 0 && args[0] == "-normalize-equity-quotes" {
		return runQuoteUnits(args[1:], out)
	}
	if len(args) > 0 && args[0] == "-op" {
		return runUnlockSensitivity(args[1:], out)
	}
	if len(args) > 0 && args[0] == "options-spread-sim" {
		return runOptionsSpread(args[1:], out)
	}
	if len(args) > 0 && args[0] == "tier3-breakeven-matrix" {
		return runTier3BreakevenMatrix(args[1:], out)
	}
	if len(args) > 0 && args[0] == "tier3-fee-audit" {
		return runTier3FeeAudit(args[1:], out)
	}
	if len(args) > 0 && args[0] == "-maker-fill-model" {
		return runMakerFill(args[1:], out)
	}
	if len(args) > 0 && args[0] == "-barbell-paper-parity" {
		return runPaperParity(args[1:], out)
	}
	if len(args) > 0 && args[0] == "-shadow-parity-audit" {
		return runShadowParity(args[1:], out)
	}
	if len(args) > 0 && args[0] == "-barbell-drag-sim" {
		return runBarbellDrag(args[1:], out)
	}
	if len(args) > 0 && args[0] == "-paper-soak-kpi" {
		return runSoak(args[1:], out)
	}
	if len(args) > 0 && args[0] == "--recalibrate-floors" {
		return runRecalibrate(args[1:], out)
	}
	if len(args) > 0 && args[0] == "collar" {
		return runCollar(args[1:], input, out)
	}
	if len(args) == 1 && args[0] == "calibrate" {
		report, err := execsim.Calibrate(input)
		if err != nil {
			return err
		}
		return json.NewEncoder(out).Encode(report)
	}
	symbol, err := mode(args)
	if err != nil {
		return err
	}
	scan := bufio.NewScanner(input)
	scan.Buffer(nil, 4<<20)
	enc := json.NewEncoder(out)
	var invalid, gaps, n int
	for scan.Scan() {
		n++
		var result any
		var err error
		if symbol != "" {
			result, err = execsim.Decode(scan.Bytes(), symbol)
		} else {
			result, err = simulate(scan.Bytes())
		}
		switch {
		case errors.Is(err, execsim.ErrInvalidQuote):
			invalid++
			continue
		case errors.Is(err, execsim.ErrGap):
			gaps++
			continue
		case err != nil:
			return fmt.Errorf("line %d: %w", n, err)
		}
		if err = enc.Encode(result); err != nil {
			return err
		}
	}
	if err := scan.Err(); err != nil {
		return err
	}
	return json.NewEncoder(diag).Encode(map[string]int{"INVALID_QUOTE": invalid, "quote_gap": gaps, "records": n})
}
func main() {
	if buildinfo.PrintVersion("gelt-execsim") {
		return
	}
	if err := run(os.Args[1:], os.Stdin, os.Stdout, os.Stderr); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
