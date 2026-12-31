package main

import (
	"encoding/json"
	"errors"
	"flag"
	"io"
	"strings"

	"gelt/pkg/risk"
)

const venueFeeOp = "eval-venue-fee-regression"

var (
	errVenueUsage = errors.New("expected standalone -op eval-venue-fee-regression -input synthetic.json")
	errVenueHold  = errors.New("venue fee checklist held")
)

func mentionsOp(args []string) bool {
	for _, arg := range args {
		if name, _, _ := strings.Cut(arg, "="); name == "-op" || name == "--op" {
			return true
		}
	}
	return false
}

func evalVenueFees(args []string, out io.Writer) error {
	flags := flag.NewFlagSet("venue-fee", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	var op, path string
	once := func(dst *string) func(string) error {
		return func(value string) error {
			if *dst != "" || value == "" || strings.HasPrefix(value, "-") {
				return errVenueUsage
			}
			*dst = value
			return nil
		}
	}
	flags.Func("op", "", once(&op))
	flags.Func("input", "", once(&path))
	if flags.Parse(args) != nil || flags.NArg() != 0 || op != venueFeeOp || path == "" || args[len(args)-1] == "--" {
		return errVenueUsage
	}
	report := risk.EvaluateVenueFeeRegression(tier3Fixture(path))
	if err := json.NewEncoder(out).Encode(report); err != nil {
		return err
	}
	if report.Status != "PASS" {
		return errVenueHold
	}
	return nil
}
