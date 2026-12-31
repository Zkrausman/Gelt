package main

import (
	"bytes"
	"encoding/json"
	"os"
	"os/exec"
	"strings"
	"testing"

	"gelt/pkg/macro"
)

func TestVintageCausalityCLI(t *testing.T) {
	t.Chdir(t.TempDir())
	args := []string{"-op", "audit-vintage-causality"}
	var first, again bytes.Buffer
	check(t, vintageCausalityCLI(args, &first))
	check(t, vintageCausalityCLI(args, &again))
	if !bytes.Equal(first.Bytes(), again.Bytes()) || strings.Count(first.String(), "\n") != 1 ||
		!strings.HasSuffix(first.String(), "\n") {
		t.Fatal("expected one deterministic receipt")
	}
	var got macro.VintageCausalityAudit
	check(t, json.Unmarshal(first.Bytes(), &got))
	if got.Schema != "gelt.vintage.causality.v1" || !got.Locked || got.Holdout || got.Cutoff != macro.VintageCutoff ||
		got.Evidence != "SYNTHETIC" || got.Status != "NOT_QUALIFIED" || got.Route != "ROUTE_SHADOW_ONLY" ||
		got.Mutations != 21 || got.Rejected != 21 || got.RejectionPercent != 100 ||
		len(got.Controls) != 3 || len(got.Excluded) != 5 || len(got.Refused) != 16 {
		t.Fatal(first.String())
	}
	for _, bad := range [][]string{nil, {"-op"}, {"-op", "wrong"}, {"--op", args[1]},
		{"-op", args[1], "input.json"}, {"-op", args[1], "--out", "receipt"}} {
		var out bytes.Buffer
		if vintageCausalityCLI(bad, &out) == nil || out.Len() != 0 {
			t.Fatalf("accepted invalid arguments %q", bad)
		}
	}
	entries, err := os.ReadDir(".")
	check(t, err)
	if len(entries) != 0 {
		t.Fatal("unexpected filesystem output", entries)
	}
}

func TestVintageCausalityEntryPoint(t *testing.T) {
	dir := t.TempDir()
	var want bytes.Buffer
	check(t, vintageCausalityCLI([]string{"-op", "audit-vintage-causality"}, &want))
	for _, code := range []int{0, 1} {
		cmd := exec.CommandContext(t.Context(), "/proc/self/exe", "-test.run=^TestManifestEntryPoint$", "--",
			"-op", "audit-vintage-causality")
		if code == 1 {
			cmd.Args = append(cmd.Args, "unrequested.json")
			want.Reset()
		}
		cmd.Dir = dir
		cmd.Env = []string{"GELT_TEST_REPLAY=1"}
		var diag bytes.Buffer
		cmd.Stderr = &diag
		out, err := cmd.Output()
		if cmd.ProcessState == nil || cmd.ProcessState.ExitCode() != code || !bytes.Equal(out, want.Bytes()) ||
			(diag.Len() == 0) != (code == 0) {
			t.Fatalf("%v stdout=%q stderr=%q", err, out, diag.String())
		}
	}
}
