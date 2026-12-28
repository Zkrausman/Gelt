package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"gelt/pkg/backtest"
)

func TestQualifyEdges(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	runCLI := func(t *testing.T, code int, diagnostic string, args ...string) []byte {
		t.Helper()
		cmd := exec.CommandContext(t.Context(), exe, append([]string{"-test.run=^TestQualifyMain$", "--"}, args...)...) // #nosec G204 -- current test executable with fixture arguments
		cmd.Dir = dir
		cmd.Env = []string{"GELT_TEST_QUALIFY_MAIN=1"}
		var stderr bytes.Buffer
		cmd.Stderr = &stderr
		out, err := cmd.Output()
		if cmd.ProcessState == nil || cmd.ProcessState.ExitCode() != code || stderr.String() != diagnostic {
			t.Fatalf("%v: exit %v, stderr %q, want %d %q", args, err, stderr.String(), code, diagnostic)
		}
		return out
	}
	write := func(name, raw string) string {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, name), []byte(raw), 0600); err != nil {
			t.Fatal(err)
		}
		return fmt.Sprintf("%x", sha256.Sum256([]byte(raw)))
	}
	pin := write("plan.json", "{}")
	t.Run("missing packet", func(t *testing.T) {
		if out := runCLI(t, 2, "cannot read packet or plan\n", "packet.json", "plan.json", pin, "unused"); len(out) != 0 {
			t.Fatalf("unexpected stdout %q", out)
		}
	})
	t.Run("malformed packet", func(t *testing.T) {
		write("packet.json", "{")
		out := runCLI(t, 1, "", "packet.json", "plan.json", pin, "unused")
		var receipt backtest.QualificationReceipt
		if json.Unmarshal(out, &receipt) != nil || receipt.Status != "NOT_PROVED" || receipt.Reason != "native_config_required" || receipt.PlanSHA256 != pin {
			t.Fatalf("unexpected receipt %s", out)
		}
	})
	t.Run("sealed factory requires independent commitment", func(t *testing.T) {
		// Independently published factory packet, family and split. Empty stdin
		// can never be native evidence. No historical objects are opened.
		write("packet.json", `{"schema":"crypto-rules/v5.1","venue":"alpaca","symbols":["BTC/USD"],"timeframe":"1d","position":"LONG","cash":"zero","feature":"bollinger_reversion","window":20,"band_mult_bps":20000,"top_k":0,"sizing":"rv20","target_vol_bps":100,"stop":"atr_trail","atr_period":14,"atr_mult_bps":30000}`)
		tapePin := fmt.Sprintf("%x", sha256.Sum256(nil))
		planPin := write("sealed.json", `{
 "Schema":"gelt.sealed.v1","InitialCash":"10000","MinSamples":382,"MinNetReturnBps":0,"MaxDrawdownBps":1000,
 "FrozenAt":"2025-12-04T00:00:00Z","Window":{"Start":"2025-12-05T00:00:00Z","End":"2026-12-22T00:00:00Z"},
 "SourceSHA256":"84d6fa5c36614e1998e87ae9d4e3116ad6a889d543f67a90ecc17c321ece4761",
 "HoldoutSHA256":"fcc0fb0cc4c6eebdda92f85d2eb98054a41e443a0e1804dea21bb77bf72c799a",
 "DatasetSHA256":"`+tapePin+`",
 "FamilySHA256":"9e691b67e9d4337340f72208403ecdb0f3864b418069cf8f7a39a7647e847931",
 "Candidates":["5523809f2c3c27998f07d53ace4a006b67f7cd0273a60264319dce41c5865042",
 "6d5ee366c9ec3fff133ff3f9fb25b7eec8493d9e5c69a3eb74cd7e6bd420e3bf",
 "e061d11bd6b934c9877127fada2b8ea429c700a8c7da06041648e0c124b9dbee"],
 "ConfigSHA256":"e061d11bd6b934c9877127fada2b8ea429c700a8c7da06041648e0c124b9dbee"}`)
		for range 2 {
			out := runCLI(t, 1, "", "packet.json", "sealed.json", planPin, tapePin)
			var receipt backtest.QualificationReceipt
			if json.Unmarshal(out, &receipt) != nil || receipt.Status != "NOT_PROVED" || receipt.Reason != "independent_release_required" {
				t.Fatal(string(out))
			}
		}
	})
	t.Run("v5.2 sealed pair stops before reservation", func(t *testing.T) {
		// Invented candidate family and empty stdin. The CLI must bind the
		// ordered pair to the factory digest without granting access.
		write("pair.json", `{"schema":"crypto-rules/v5.2","venue":"alpaca","symbols":["SOL/USD","BTC/USD"],"timeframe":"1d","position":"LONG","cash":"zero","feature":"pairs_spread_reversion","window":20,"band_mult_bps":20000,"vol_cap_bps":0,"top_k":0,"sizing":"rv20","target_vol_bps":10000,"stop":"atr_trail","atr_period":14,"atr_mult_bps":30000}`)
		const candidate = "184426ec3a3fceea3f2791bdbba41150985ed6b6389f57d82dec8b3a8ff1f35d"
		const split = "fcc0fb0cc4c6eebdda92f85d2eb98054a41e443a0e1804dea21bb77bf72c799a"
		tapePin := fmt.Sprintf("%x", sha256.Sum256(nil))
		planPin := write("pair-plan.json", `{
 "Schema":"gelt.sealed.v1","InitialCash":"10000","MinSamples":382,"MinNetReturnBps":0,"MaxDrawdownBps":1000,
 "FrozenAt":"2025-12-04T00:00:00Z","Window":{"Start":"2025-12-05T00:00:00Z","End":"2026-12-22T00:00:00Z"},
 "SourceSHA256":"84d6fa5c36614e1998e87ae9d4e3116ad6a889d543f67a90ecc17c321ece4761",
 "HoldoutSHA256":"`+split+`","DatasetSHA256":"`+tapePin+`",
 "FamilySHA256":"4ae9d56f548aabc874000ef4c840bfdf4e46899c11753a1218c37d951f620f92",
 "Candidates":["`+candidate+`","43f572d8429c1bd0cd7f5852fe65e0d105adff90fdf06fed254b2e8b35f8f0be",
 "cce13a22dc75766fec6d72e89822f7f6017f04c923768ed34c27585613ec3468"],
 "ConfigSHA256":"`+candidate+`"}`)
		out := runCLI(t, 1, "", "pair.json", "pair-plan.json", planPin, tapePin)
		var q backtest.QualificationReceipt
		if json.Unmarshal(out, &q) != nil || q.Status != "NOT_PROVED" || q.Reason != "independent_release_required" || q.ConfigSHA256 != candidate || q.DatasetSHA256 != "" || q.Sealed != nil {
			t.Fatal(string(out))
		}
		if _, err := os.Stat(filepath.Join(dir, "consumed-"+split)); !os.IsNotExist(err) {
			t.Fatal("unexpected reservation", err)
		}
	})
	for _, tc := range []struct{ name, status string }{{"missing manifest", "MISSING_EVIDENCE"}, {"malformed manifest", "FAIL"}} {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			manifestPin := pin
			if tc.status == "FAIL" {
				root = dir
				manifestPin = write("manifest.json", "{")
			}
			args := []string{"-dossier", root, manifestPin}
			out := runCLI(t, 1, "", args...)
			var d backtest.Dossier
			if !bytes.Equal(out, runCLI(t, 1, "", args...)) || json.Unmarshal(out, &d) != nil || d.Status != tc.status {
				t.Fatalf("invalid or unstable dossier: %s", out)
			}
			if d.Markdown == "" || d.Markdown != string(runCLI(t, 1, "", append(args, "markdown")...)) {
				t.Fatalf("unexpected dossier %s", out)
			}
		})
	}
}
