package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"
	"syscall"

	"gelt/internal/money"
	"gelt/internal/observer"
)

const soakUsage = "-paper-soak-kpi SHADOW PAPER --min-fills N [--evidence FILE] [--markdown]"

var errSoakUsage = errors.New("usage: gelt-execsim " + soakUsage)
var errSoakInput = errors.New("expected distinct regular soak fixtures up to 4 MiB each")

type soakOptions struct {
	paths    []string
	minFills int
	markdown bool
}

func parseSoakArgs(args []string) (soakOptions, error) {
	var opts soakOptions
	var evidence string
	for len(args) > 0 {
		arg := args[0]
		args = args[1:]
		switch arg {
		case "--min-fills":
			if opts.minFills != 0 || len(args) == 0 {
				return opts, errSoakUsage
			}
			n, err := strconv.Atoi(args[0])
			if err != nil || n < 1 || strconv.Itoa(n) != args[0] {
				return opts, errSoakUsage
			}
			opts.minFills, args = n, args[1:]
		case "--evidence":
			if evidence != "" || len(args) == 0 || args[0] == "" || strings.HasPrefix(args[0], "-") {
				return opts, errSoakUsage
			}
			evidence, args = args[0], args[1:]
		case "--markdown":
			if opts.markdown {
				return opts, errSoakUsage
			}
			opts.markdown = true
		default:
			if arg == "" || strings.HasPrefix(arg, "-") || len(opts.paths) == 2 {
				return opts, errSoakUsage
			}
			opts.paths = append(opts.paths, arg)
		}
	}
	if opts.minFills == 0 || len(opts.paths) != 2 {
		return opts, errSoakUsage
	}
	if evidence != "" {
		opts.paths = append(opts.paths, evidence)
	}
	return opts, nil
}

// Compare the open files, including aliases and hard links. Nonblocking
// opens allow a FIFO to be rejected without waiting for a writer.
func readSoakFiles(paths []string) ([3][]byte, error) {
	var data [3][]byte
	var seen []os.FileInfo
	for i, path := range paths {
		f, err := os.OpenFile(path, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0) // #nosec G304 G703 -- explicit read-only fixture.
		if err != nil {
			return data, errSoakInput
		}
		defer func() { _ = f.Close() }()
		info, err := f.Stat()
		if err != nil || !info.Mode().IsRegular() || info.Size() <= 0 || info.Size() > floorReportLimit {
			return data, errSoakInput
		}
		for _, prior := range seen {
			if os.SameFile(prior, info) {
				return data, errSoakInput
			}
		}
		seen = append(seen, info)
		data[i], err = io.ReadAll(io.LimitReader(f, floorReportLimit+1))
		if err != nil || int64(len(data[i])) != info.Size() {
			return data, errSoakInput
		}
	}
	return data, nil
}

func soakValue(v *money.WireDecimal) string {
	if v == nil {
		return "n/a"
	}
	return v.String()
}

func writeSoakMarkdown(out io.Writer, v observer.SoakKPIVerdict) error {
	var b strings.Builder
	fmt.Fprintf(&b, "# Paper soak — %s\n\n", v.Verdict)
	if v.Reason != "" {
		fmt.Fprintf(&b, "Reason: %s\n\n", v.Reason)
	}
	b.WriteString("| Group | Fills | Median bps | p95 bps | Max bps | Fee delta bps |\n|---|---:|---:|---:|---:|---:|\n")
	row := func(name string, s observer.SoakStats) {
		fmt.Fprintf(&b, "| %s | %d | %s | %s | %s | %s |\n", name, s.Matched, soakValue(s.Median), soakValue(s.P95), soakValue(s.Max), s.FeeDelta.String())
	}
	row("All", v.SoakStats)
	row("ETF", v.BySleeve["etf"])
	row("Crypto", v.BySleeve["crypto"])
	row("Buy", v.BySide["buy"])
	row("Sell", v.BySide["sell"])
	fmt.Fprintf(&b, "\nMinimum fills %d · unmatched shadow %d · unmatched Paper %d · partial %d · rejected %d\n\nTier 3 lock proven %t · BTC floor proven %t\n",
		v.MinFills, v.UnmatchedShadow, v.UnmatchedPaper, v.Partial, v.Rejected, v.Locked, v.FloorHeld)
	_, err := io.WriteString(out, b.String())
	return err
}

func runSoak(args []string, out io.Writer) error {
	opts, err := parseSoakArgs(args)
	if err != nil {
		return err
	}
	data, err := readSoakFiles(opts.paths)
	v := observer.SoakKPIVerdict{Verdict: "FAIL", Reason: "invalid_fixture", MinFills: opts.minFills}
	if err == nil {
		v, err = observer.EvaluateSoakKPI(data[0], data[1], data[2], opts.minFills)
	}
	var writeErr error
	if opts.markdown {
		writeErr = writeSoakMarkdown(out, v)
	} else {
		writeErr = json.NewEncoder(out).Encode(v)
	}
	if writeErr != nil {
		return writeErr
	}
	if err != nil {
		return err
	}
	if v.Verdict != "PASS" {
		return errors.New("paper soak: " + v.Reason)
	}
	return nil
}
