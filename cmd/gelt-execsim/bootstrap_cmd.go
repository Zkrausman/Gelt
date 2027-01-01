package main

import (
	"encoding/json"
	"errors"
	"io"
	"path/filepath"
	"strings"
	"syscall"

	"gelt/internal/simulation"
)

const bootstrapUsage = "bootstrap-audit FIXTURE.json"

var errBootstrapFixture = errors.New("expected one local pre-cutoff bootstrap fixture")

func readBootstrapFixture(path string) (simulation.BootstrapInput, error) {
	var in simulation.BootstrapInput
	if filepath.Clean(path) != path || strings.HasPrefix(path, "../") || !strings.HasSuffix(path, ".json") ||
		strings.ContainsAny(path, ":\\") || strings.Contains(strings.ToLower(path), "sealed-holdout-") {
		return in, errBootstrapFixture
	}
	// A logical PWD alias may hide a sealed physical working directory.
	if !filepath.IsAbs(path) {
		cwd, err := syscall.Getwd()
		if err != nil || strings.Contains(strings.ToLower(cwd), "sealed-holdout-") {
			return in, errBootstrapFixture
		}
	}
	absolute, err := filepath.Abs(path)
	if err != nil {
		return in, errBootstrapFixture
	}
	// Pin the parent without symlinks and open only a bounded, single-link file.
	dir, err := parityDirectory(filepath.Dir(absolute))
	if err != nil {
		return in, errBootstrapFixture
	}
	defer func() { _ = dir.Close() }()
	raw, err := parityRead(dir, "", filepath.Base(absolute))
	var rows []json.RawMessage
	if err != nil || !driftObject(raw, map[string]any{
		"tier3_locked": &in.Tier3Locked, "seed": &in.Seed, "block_len": &in.BlockLen,
		"trials": &in.Trials, "returns": &rows,
	}, map[string]any{"fee_drag_bps_per_session": &in.FeeDragBPSPerSession}) {
		return simulation.BootstrapInput{}, errBootstrapFixture
	}
	in.Returns = make([]simulation.SessionReturn, len(rows))
	for i, row := range rows {
		r := &in.Returns[i]
		if !driftObject(row, map[string]any{"timestamp": &r.Timestamp, "return": &r.Return}, nil) {
			return simulation.BootstrapInput{}, errBootstrapFixture
		}
	}
	return in, nil
}

func runBootstrapAudit(args []string, out io.Writer) error {
	if len(args) != 1 {
		return errors.New("usage: gelt-execsim " + bootstrapUsage)
	}
	in, err := readBootstrapFixture(args[0])
	if err != nil {
		return err
	}
	report, err := simulation.EvaluateBootstrap(in)
	if err != nil {
		return err
	}
	return json.NewEncoder(out).Encode(report)
}
