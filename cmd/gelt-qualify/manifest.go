package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"gelt/internal/barbell500"
)

type manifestPaths struct {
	candidate, etf, crypto, out string
}

func parseManifestPaths(args []string) (manifestPaths, bool) {
	var paths manifestPaths
	flags := map[string]*string{
		"-barbell-manifest": &paths.candidate,
		"-etf-tape":         &paths.etf,
		"-crypto-tape":      &paths.crypto,
		"-out":              &paths.out,
	}
	for len(args) > 0 {
		dst := flags[args[0]]
		if dst == nil || *dst != "" || len(args) < 2 || strings.TrimSpace(args[1]) == "" || strings.HasPrefix(args[1], "-") {
			return manifestPaths{}, false
		}
		*dst = args[1]
		args = args[2:]
	}
	return paths, paths.candidate != "" && paths.etf != "" && paths.crypto != ""
}

func barbellManifest(args []string) int {
	paths, ok := parseManifestPaths(args)
	if !ok {
		fmt.Fprintln(os.Stderr, "usage: gelt-qualify -barbell-manifest candidate.json -etf-tape ETF -crypto-tape CRYPTO [-out REPORT]")
		return 2
	}
	raw, err := os.ReadFile(paths.candidate) // #nosec G304 -- explicit operator input.
	if err != nil {
		fmt.Fprintln(os.Stderr, "cannot read candidate")
		return 2
	}
	report, err := barbell500.EvaluateManifest(raw, paths.etf, paths.crypto)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 2
	}
	data, err := json.Marshal(report)
	if err != nil {
		return 2
	}
	data = append(data, '\n')
	if paths.out != "" {
		if err := paths.publish(data); err != nil {
			fmt.Fprintln(os.Stderr, "cannot publish report")
			return 2
		}
	}
	if _, err := os.Stdout.Write(data); err != nil {
		return 2
	}
	if !report.Gates.Passed {
		return 1
	}
	return 0
}

// Stage beside the destination so rename publishes one complete report.
// Refuse to replace any input, including aliases through a symlinked parent.
func (p manifestPaths) publish(data []byte) error {
	if out, err := os.Stat(p.out); err == nil {
		for _, input := range []string{p.candidate, p.etf, p.crypto} {
			info, err := os.Stat(input)
			if err != nil || os.SameFile(out, info) {
				return errors.New("output aliases an input")
			}
		}
	} else if !os.IsNotExist(err) {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(p.out), ".barbell-*")
	if err != nil {
		return err
	}
	defer func() { _ = os.Remove(tmp.Name()) }()
	_, err = tmp.Write(data)
	if closeErr := tmp.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return err
	}
	return os.Rename(tmp.Name(), p.out) // #nosec G703 -- caller-selected report destination.
}
