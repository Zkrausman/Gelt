package main

import (
	"encoding/json"
	"errors"
	"io"

	"gelt/internal/execsim"
)

const unlockUsage = "-op unlock-sensitivity"

func runUnlockSensitivity(args []string, out io.Writer) error {
	if len(args) != 1 || args[0] != "unlock-sensitivity" {
		return errors.New("usage: gelt-execsim " + unlockUsage)
	}
	return json.NewEncoder(out).Encode(execsim.SimulateUnlockSensitivity())
}
