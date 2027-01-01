package main

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// Golden links computed independently with Python hashlib over compact JSON.
const auditFixture = `{"seq":1,"event_type":"decision","timestamp":"2024-01-02T03:04:01Z","idempotency_key":"k1","tier3_locked":true,"prev_hash":"0000000000000000000000000000000000000000000000000000000000000000","payload":{"units":1},"entry_hash":"9dc5bd244fe7d18f7a9cb98ec4c38e23d2182f6243d41cd166d9125f339f09b5"}
{"seq":2,"event_type":"fill","timestamp":"2024-01-02T03:04:02Z","idempotency_key":"k2","tier3_locked":true,"prev_hash":"9dc5bd244fe7d18f7a9cb98ec4c38e23d2182f6243d41cd166d9125f339f09b5","payload":{"units":2},"entry_hash":"78ff27c7db1e73691080a3c448c097ddcd32474837ca3ab8d716536c9dd0a20d"}
{"seq":3,"event_type":"settlement","timestamp":"2024-01-02T03:04:03Z","idempotency_key":"k3","tier3_locked":true,"prev_hash":"78ff27c7db1e73691080a3c448c097ddcd32474837ca3ab8d716536c9dd0a20d","payload":{"units":3},"entry_hash":"2b2895cc9420bdc4941fdaabf1fe2db95a90f00e1c1c9300b444a503760bcd04"}
`

const auditOutput = `{"entries":3,"head_hash":"2b2895cc9420bdc4941fdaabf1fe2db95a90f00e1c1c9300b444a503760bcd04","tier3_locked":true}` + "\n"

func TestAuditChainEntryPoint(t *testing.T) {
	path := vintageFile(t)
	run := func(data string, code int, want string) {
		t.Helper()
		check(t, os.WriteFile(path, []byte(data), 0600))
		cmd := exec.CommandContext(t.Context(), "/proc/self/exe", "-test.run=^TestManifestEntryPoint$", "--",
			"-audit-chain", filepath.Base(path))
		cmd.Dir = filepath.Dir(path)
		cmd.Env = []string{"GELT_TEST_REPLAY=1"}
		var diag bytes.Buffer
		cmd.Stderr = &diag
		out, err := cmd.Output()
		if cmd.ProcessState == nil || cmd.ProcessState.ExitCode() != code || string(out) != want ||
			(diag.Len() == 0) != (code == 0) || strings.Contains(diag.String(), "k3") {
			t.Fatalf("%v stdout=%q stderr=%q", err, out, diag.String())
		}
	}
	run(auditFixture, 0, auditOutput)
	run(strings.Replace(auditFixture, `"units":3`, `"units":4`, 1), 1, "")
}

func TestAuditChainCLIRefusal(t *testing.T) {
	path := vintageFile(t)
	reject := func(args ...string) {
		t.Helper()
		var out bytes.Buffer
		if auditChainCLI(args, &out) == nil || out.Len() != 0 {
			t.Fatal("expected silent refusal on stdout", args)
		}
	}
	for _, edit := range [][2]string{
		{`"seq":2`, `"seq":4`}, {`"seq":2,`, ""}, {"k3", "k1"},
		{"03:04:02", "03:04:00"}, {"true", "false"},
	} {
		check(t, os.WriteFile(path, []byte(strings.Replace(auditFixture, edit[0], edit[1], 1)), 0600))
		reject("-audit-chain", path)
	}
	check(t, os.WriteFile(path, []byte(auditFixture), 0600))
	reject("-audit-chain")
	reject("-audit-chain", "-")
	reject("-audit-chain", path, "--smoke")
	dir := filepath.Dir(path)
	alias := filepath.Join(dir, "alias")
	check(t, os.Symlink(path, alias))
	reject("-audit-chain", alias)
	sealed := filepath.Join(dir, "SeAlEd-HoLdOuT-synthetic")
	check(t, os.Mkdir(sealed, 0700))
	check(t, os.Rename(path, filepath.Join(sealed, "chain.jsonl")))
	reject("-audit-chain", filepath.Join(sealed, "chain.jsonl"))
	t.Chdir(sealed)
	reject("-audit-chain", "chain.jsonl")
}
