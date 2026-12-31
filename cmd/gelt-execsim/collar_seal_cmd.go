package main

import (
	"errors"
	"io"

	"gelt/internal/execsim"
)

const collarSealUsage = "-seal-collar-calibration FIXTURE.json [--verify collar-calibration.seal.json]"

func runCollarSeal(args []string, out io.Writer) error {
	if len(args) != 1 && (len(args) != 3 || args[1] != "--verify") {
		return errors.New("usage: gelt-execsim " + collarSealUsage)
	}
	raw, err := makerFixture(args[0])
	if err != nil {
		return errors.New("expected a local synthetic collar calibration fixture")
	}
	if len(args) == 3 {
		seal, err := makerFixture(args[2])
		if err != nil {
			return errors.New("expected a local collar calibration seal")
		}
		return execsim.VerifyCollarCalibration(raw, seal)
	}
	seal, err := execsim.SealCollarCalibration(raw)
	if err != nil {
		return err
	}
	_, err = out.Write(append(seal, '\n'))
	return err
}
