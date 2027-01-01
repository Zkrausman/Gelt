package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"os"
	"os/exec"
	"strings"
	"testing"

	"gelt/pkg/data"
)

func TestVintageCSVCLI(t *testing.T) {
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	run := func(input string, want int, args ...string) []byte {
		t.Helper()
		cmd := exec.CommandContext(t.Context(), exe, append([]string{"-test.run=^TestQualifyMain$", "--"}, args...)...) // #nosec G204 -- current test binary and invented arguments.
		cmd.Env = []string{"GELT_TEST_QUALIFY_MAIN=1", "GOMAXPROCS=2"}
		cmd.Stdin = strings.NewReader(input)
		var stderr bytes.Buffer
		cmd.Stderr = &stderr
		out, err := cmd.Output()
		if cmd.ProcessState == nil || cmd.ProcessState.ExitCode() != want || stderr.Len() != 0 ||
			bytes.Contains(out, []byte("private")) || bytes.Contains(out, []byte("秘密")) {
			t.Fatalf("want exit %d with redacted stdout and no stderr, got %v (%d/%d bytes)", want, err, len(out), stderr.Len())
		}
		return out
	}
	const accepted = "private_header,name\r\n秘密,\"one\r\ntwo\"\r\n"
	first := run(accepted, 0, vintageCSVFlag)
	var got data.VintageCSVReceipt
	if !bytes.Equal(first, run(accepted, 0, vintageCSVFlag)) || json.Unmarshal(first, &got) != nil ||
		!got.Accepted || !got.Tier3Locked || len(got.Records) != 2 || got.Records[1].ByteStart != 21 ||
		got.Records[1].ByteEnd != int64(len(accepted)) || got.Records[1].Fields[1] != (data.VintageCSVPosition{Line: 2, Column: 8}) {
		t.Fatal("unstable receipt or wrong original coordinates")
	}
	bad := run("a,b\nα,秘密\"private\n", 1, vintageCSVFlag)
	var refusal data.VintageCSVReceipt
	if json.Unmarshal(bad, &refusal) != nil || refusal.Accepted || refusal.Refusal != "INVALID_QUOTE" || !refusal.Tier3Locked ||
		len(refusal.Records) != 2 || refusal.Records[1].ErrorAt == nil || *refusal.Records[1].ErrorAt != (data.VintageCSVPosition{Line: 2, Column: 10}) {
		t.Fatal("missing refusal location")
	}
	if len(run(accepted, 2, vintageCSVFlag, "private-path")) != 0 {
		t.Fatal("accepted path override")
	}
}

type vintageIOFailure struct{}

func (vintageIOFailure) Read([]byte) (int, error)  { return 0, errors.New("private read failure") }
func (vintageIOFailure) Write([]byte) (int, error) { return 0, errors.New("private write failure") }

func TestVintageCSVIOFailures(t *testing.T) {
	args := []string{vintageCSVFlag}
	for _, r := range []io.Reader{io.MultiReader(strings.NewReader("a,b\n"), vintageIOFailure{}), strings.NewReader(strings.Repeat("x", (8<<20)+1))} {
		var out bytes.Buffer
		if vintageCSV(args, r, &out) != 2 || out.Len() != 0 {
			t.Fatal("partial input accepted")
		}
	}
	if vintageCSV(args, strings.NewReader("a,b\n"), vintageIOFailure{}) != 2 {
		t.Fatal("lost write failure")
	}
}
