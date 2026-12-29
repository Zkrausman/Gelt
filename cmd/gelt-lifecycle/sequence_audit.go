package main

import (
	"encoding/json"
	"errors"
	"flag"
	"io"
	"strconv"
	"strings"

	"gelt/internal/router"
)

var errSequenceArgs = errors.New("expected standalone -sequence-audit with optional unsigned decimal --seed and --count (1 to 10000)")

func sequenceArgs(args []string) bool {
	for _, arg := range args {
		name, _, _ := strings.Cut(arg, "=")
		switch name {
		case "-sequence-audit", "--sequence-audit", "-seed", "--seed", "-count", "--count":
			return true
		}
	}
	return false
}

func sequenceAudit(args []string, out io.Writer) error {
	flags := flag.NewFlagSet("sequence-audit", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	enabled := flags.Bool("sequence-audit", false, "")
	seed, count := uint64(849), uint64(1000)
	decimal := func(name string, dst *uint64) {
		seen := false
		flags.Func(name, "", func(raw string) error {
			value, err := strconv.ParseUint(raw, 10, 64)
			if err != nil || seen {
				return errSequenceArgs
			}
			*dst, seen = value, true
			return nil
		})
	}
	decimal("seed", &seed)
	decimal("count", &count)
	modes := 0
	for _, arg := range args {
		if arg == "-sequence-audit" || arg == "--sequence-audit" {
			modes++
		} else if strings.HasPrefix(arg, "-sequence-audit=") || strings.HasPrefix(arg, "--sequence-audit=") || arg == "--" {
			return errSequenceArgs
		}
	}
	if flags.Parse(args) != nil || !*enabled || modes != 1 || flags.NArg() != 0 || count < 1 || count > router.MaxAuditSequences {
		return errSequenceArgs
	}
	report, err := router.AuditSequences(seed, int(count))
	if err != nil {
		return err
	}
	return json.NewEncoder(out).Encode(report)
}
