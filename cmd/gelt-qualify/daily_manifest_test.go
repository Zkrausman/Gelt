//go:build legacy_batches

package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"os/exec"
	"testing"
)

// Pinned from the pre-consolidation writers, including escaping and final LF.
// No market tapes or screen runs are needed to check the wire format.
func TestDailyReceiptBytes(t *testing.T) {
	checkDailyJSON(t, writeBatch45, "45", "045d5630362f4878e91e02402f7afe48ff765c2c5d8be043d945fe05fb1fdddf")
	checkDailyJSON(t, writeBatch46, "46", "2f4de6add2f0b5499ba45cb77c3779e5c8f0c766549c75761eb5c9921ed48b1d")
	checkDailyJSON(t, writePlateau, "47", "aa75efc5c57b149cca867eb80f9f13b6889ef325dd2e75fb895fbf05463ea3ed")
	checkDailyJSON(t, writeBatch48, "48", "0c215cde40c5e6e9c628d7493e79ce98a83a24a6b7163905e0039977eefbab83")
	checkDailyJSON(t, writeBatch49, "49", "5e8f1f31db3b66bd9792e04e07bcc33fc1bc08938bff9d5551aedfc9b21d6217")
	checkDailyJSON(t, writeBatch50, "50", "76fe49b2dd40026d488bd13702f1d81a7861c305f2f578ff429585b50429d399")
}

func checkDailyJSON[T any](t *testing.T, write func(io.Writer, T, bool) error, batch, want string) {
	t.Helper()
	var report T
	data := fmt.Sprintf(`{"schema":"fixture<%s>&","synthetic":true,"tier3_locked":true,"tape_sha256":{"z":"2","a":"1"},"rows":[],"trainval":[],"cells":[]}`, batch)
	if err := json.Unmarshal([]byte(data), &report); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	if err := write(&out, report, false); err != nil {
		t.Fatal(err)
	}
	if got := fmt.Sprintf("%x", sha256.Sum256(out.Bytes())); got != want {
		t.Errorf("Batch %s receipt %s: %q", batch, got, out.Bytes())
	}
}

func TestDailyDispatch(t *testing.T) {
	exe, err := manifestBinary()
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		flag   string
		reason string
	}{
		{"-batch45-efficiency-veto", "Batch 45 refused input or replay"},
		{"-batch46-dd-scale", "Batch 46 refused input or replay"},
		{"-batch48-rank-buffer", "Batch 48 refused input or replay"},
		{"-batch49-crypto-deadband", "Batch 49 refused input or replay"},
		{"-batch50-washout", "Batch 50 refused input or replay"},
	} {
		args := []string{tc.flag, "-alpaca-crypto-tape", "a", "-etf-tape", "e", "-coinbase-crypto-tape", "c", "-markdown"}
		check := func(reason string, args ...string) {
			t.Helper()
			cmd := exec.CommandContext(t.Context(), exe, args...) // #nosec G204 -- test-built CLI, missing fixture paths.
			cmd.Dir, cmd.Env = t.TempDir(), []string{"GOMAXPROCS=1"}
			var stderr bytes.Buffer
			cmd.Stderr = &stderr
			out, err := cmd.Output()
			if cmd.ProcessState == nil || cmd.ProcessState.ExitCode() != 2 || len(out) != 0 || stderr.String() != reason {
				t.Errorf("%q: %v stdout=%q stderr=%q", args, err, out, stderr.String())
			}
		}
		check(tc.reason+"\n", args...)
		check("", "ignored", "-"+tc.flag+"=true")
		if tc.flag == "-batch45-efficiency-veto" {
			check("Batch 47 refused input, replay or output\n", append([]string{tc.flag, "-plateau"}, args[1:]...)...)
			check("", append(args, "-plateau")...)
		}
	}
}

func TestDailyManifestRouting(t *testing.T) {
	args := []string{batch46Flag, "-alpaca-crypto-tape", "a", "-etf-tape", "e", "-coinbase-crypto-tape", "c"}
	screen := func(etf, cb, ap string) (string, error) {
		return etf + cb + ap, nil
	}
	for _, markdown := range []bool{false, true} {
		if markdown {
			args = append(args, "-markdown")
		}
		write := func(_ io.Writer, report string, md bool) error {
			if report != "eca" || md != markdown {
				t.Fatalf("got %q markdown=%t", report, md)
			}
			return nil
		}
		if code := runDailyManifest(args, batch46Flag, 46, screen, write); code != 0 {
			t.Fatalf("valid manifest: exit %d", code)
		}
	}
	fail := func(io.Writer, string, bool) error { return io.ErrShortWrite }
	if code := runDailyManifest(args, batch46Flag, 46, screen, fail); code != 2 {
		t.Fatalf("output failure: exit %d", code)
	}
}
