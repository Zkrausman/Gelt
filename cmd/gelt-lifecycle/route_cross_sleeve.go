package main

import (
	"encoding/json"
	"errors"
	"io"
	"strings"

	"gelt/pkg/portfolio"
)

var errCarryUsage = errors.New("expected standalone -cross-sleeve-carry with a local synthetic JSON file")

func carryArgs(args []string) bool {
	for _, arg := range args {
		name, _, _ := strings.Cut(arg, "=")
		if name == "-cross-sleeve-carry" || name == "--cross-sleeve-carry" {
			return true
		}
	}
	return false
}

func routeCrossSleeve(args []string, out io.Writer) error {
	_, path, inline := strings.Cut(args[0], "=")
	if !inline && len(args) == 2 {
		path = args[1]
	} else if !inline || len(args) != 1 {
		return errCarryUsage
	}
	if path == "" || strings.HasPrefix(path, "-") {
		return errCarryUsage
	}
	// Reuse the bounded, nonblocking regular-file reader. A missing or
	// replaced file yields nil and is rejected by the synthetic decoder.
	report, err := portfolio.RouteCrossSleeveCarry(tier3Fixture(path))
	if err != nil {
		return err
	}
	return json.NewEncoder(out).Encode(report)
}
