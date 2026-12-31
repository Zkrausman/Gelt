package main

import (
	"errors"
	"io"
	"strings"

	"gelt/pkg/risk"
)

var errFeeSealUsage = errors.New("expected standalone -seal-tier3-fee-audit or -verify-tier3-fee-audit FILE")

func feeSealArgs(args []string) bool {
	for _, arg := range args {
		name, _, _ := strings.Cut(arg, "=")
		switch name {
		case "-seal-tier3-fee-audit", "--seal-tier3-fee-audit", "-verify-tier3-fee-audit", "--verify-tier3-fee-audit":
			return true
		}
	}
	return false
}

func runFeeSeal(args []string, out io.Writer) error {
	name, path, inline := strings.Cut(args[0], "=")
	switch name {
	case "-seal-tier3-fee-audit", "--seal-tier3-fee-audit":
		if inline || len(args) != 1 {
			return errFeeSealUsage
		}
		raw, err := risk.GenerateTier3FeeSeal()
		if err != nil {
			return err
		}
		_, err = out.Write(append(raw, '\n'))
		return err
	case "-verify-tier3-fee-audit", "--verify-tier3-fee-audit":
		if !inline && len(args) == 2 {
			path = args[1]
		} else if !inline || len(args) != 1 {
			return errFeeSealUsage
		}
		if path == "" || strings.HasPrefix(path, "-") {
			return errFeeSealUsage
		}
		return risk.VerifyTier3FeeSeal(tier3Fixture(path))
	default:
		return errFeeSealUsage
	}
}
