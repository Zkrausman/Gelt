package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"gelt/internal/router"
)

func TestSequenceCLI(t *testing.T) {
	var first, again bytes.Buffer
	n, err := execute([]string{"-sequence-audit", "--seed", "007", "--count=4"}, &first)
	if err != nil || n != 0 {
		t.Fatal(n, err)
	}
	_, err = execute([]string{"-count", "4", "--sequence-audit", "-seed=7"}, &again)
	if err != nil || first.String() != again.String() {
		t.Fatal(err, first.String(), again.String())
	}
	var got router.SequenceReport
	if err := json.Unmarshal(first.Bytes(), &got); err != nil || got.Schema != "gelt.synthetic.sequence.v1" ||
		got.Seed != 7 || got.Count != 4 || got.Flattened != 8 || got.Recoveries != 8 || got.CapitalBars != 24 ||
		got.Rotations != 4 || got.Breakers != 4 || got.Violations != 0 || !got.Locked ||
		got.LiveAllocated != "0.00" || got.OptionsUnlock != "2500.00" || got.Floor != "0.000207247" ||
		got.Reserve != "50.00" || got.Route != "ROUTE_SHADOW_ONLY" || got.Qualification != "NOT_QUALIFIED" {
		t.Fatal(err, first.String())
	}
}

func TestSequenceCLIInvalid(t *testing.T) {
	for _, args := range []string{
		"--count 1", "--seed 1", "-sequence-audit=false", "-sequence-audit -sequence-audit",
		"-sequence-audit --seed=0x10", "-sequence-audit --seed -1", "-sequence-audit --seed=",
		"-sequence-audit --seed=18446744073709551615 --count=2", "-sequence-audit --count=18446744073709551616",
		"-sequence-audit --count 0", "-sequence-audit --count 10001", "-sequence-audit --count 1 --count 2",
		"-sequence-audit --seed=1 -seed=2", "-sequence-audit --state=private", "--digest -sequence-audit",
		"-sequence-audit -route-plan", "-verify-multi-sleeve -sequence-audit", "-sequence-audit --",
		"--route-multi-sleeve private -sequence-audit", "-sequence-audit extra", "-sequence-audit --bad=private",
	} {
		var out bytes.Buffer
		if _, err := execute(strings.Fields(args), &out); err == nil || out.Len() != 0 || strings.Contains(err.Error(), "private") {
			t.Fatal(args, out.String(), err)
		}
	}
}

type brokenSequenceWriter struct{}

func (brokenSequenceWriter) Write([]byte) (int, error) { return 0, errors.New("output unavailable") }

func TestSequenceCLIWriteFailure(t *testing.T) {
	if _, err := execute([]string{"-sequence-audit", "--count=1"}, brokenSequenceWriter{}); err == nil || err.Error() != "output unavailable" {
		t.Fatal(err)
	}
}
