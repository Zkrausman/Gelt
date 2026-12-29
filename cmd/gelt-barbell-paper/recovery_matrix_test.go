package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"gelt/internal/barbellpaper"
	"golang.org/x/sys/unix"
)

const recoveryJSON = `{"schema":"gelt.synthetic.recovery_matrix.v1","tier3_locked":true,"mock_lookup_prefix":"https://paper-api.alpaca.markets/v2/orders:by_client_order_id?client_order_id="}`

func TestRecoveryMatrixCLI(t *testing.T) {
	path := fixture(t, t.TempDir(), "fixture.json", recoveryJSON)
	parent := t.TempDir()
	t.Setenv("TMPDIR", parent)
	call := func(out io.Writer, args ...string) error {
		return runWith(t.Context(), args, out, roundTrip(func(*http.Request) (*http.Response, error) {
			t.Fatal("unexpected external transport")
			return nil, errArgs
		}), func() time.Time { panic("unexpected snapshot clock") })
	}
	var first, again bytes.Buffer
	if err := call(&first, "-verify-recovery-matrix", path); err != nil {
		t.Fatal(err)
	}
	if err := call(&again, "--verify-recovery-matrix", path); err != nil || !bytes.Equal(first.Bytes(), again.Bytes()) {
		t.Fatal("unstable output", err)
	}
	var r barbellpaper.RecoveryReport
	if err := json.Unmarshal(first.Bytes(), &r); err != nil || r.Schema != "gelt.synthetic.recovery.v1" ||
		!r.Locked || r.Route != "ROUTE_SHADOW_ONLY" || r.Qualification != "NOT_QUALIFIED" || r.Drift != "0.00" ||
		len(r.Cycles) != 8 || len(r.Refused) != 8 || r.DustDeferred != 2 || strings.Contains(first.String(), parent) {
		t.Fatal(err, first.String())
	}
	reader, writer := io.Pipe()
	if err := reader.Close(); err != nil {
		t.Fatal(err)
	}
	if err := call(writer, "-verify-recovery-matrix", path); err != io.ErrClosedPipe {
		t.Fatal("lost output error", err)
	}
	for _, text := range []string{
		"--verify-recovery-matrix", "--verify-recovery-matrix=false", "-verify-recovery-matrix extra",
		"-verify-recovery-matrix --verify-recovery-matrix", "--fetch-snapshot --verify-recovery-matrix",
		"-verify-recovery-matrix --state-dir /private", "--reconcile-fills -verify-recovery-matrix",
		"--dry-run=false --verify-recovery-matrix", "-verify-recovery-matrix --mock-journal /private",
		"--forward input.json -verify-recovery-matrix", "-verify-recovery-matrix --audit-paper-drift x y",
	} {
		var out bytes.Buffer
		if err := call(&out, strings.Fields(text)...); err != errArgs || out.Len() != 0 {
			t.Fatal(text, err, out.String())
		}
	}
	if entries, err := os.ReadDir(parent); err != nil || len(entries) != 0 {
		t.Fatal(entries, err)
	}
	t.Setenv("TMPDIR", filepath.Join(parent, "missing"))
	var out bytes.Buffer
	if err := call(&out, "--verify-recovery-matrix", path); err == nil || out.Len() != 0 || strings.Contains(err.Error(), parent) {
		t.Fatal("reported success or leaked path", out.String(), err)
	}
}

func TestRecoveryMatrixFilename(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)
	name := "-verify-recovery-matrix=forward.json"
	fixture(t, dir, name, paperForward(t))
	fixture(t, dir, "account.json", largeSnapshot)
	fixture(t, dir, "budget.json", openBudget)
	args := []string{"--forward", name, "--snapshot", "account.json", "--sleeve-budget", "budget.json"}
	var out bytes.Buffer
	var plan barbellpaper.Plan
	if err := run(t.Context(), args, &out); err != nil || json.Unmarshal(out.Bytes(), &plan) != nil || len(plan.Intents) != 1 || plan.Intents[0].Order == nil {
		t.Fatal(err)
	}
	// Forward files require a JSON extension. A journal directory can
	// legitimately have the exact spelling of the new mode.
	const mode = "-verify-recovery-matrix"
	fixture(t, dir, mode, paperForward(t))
	if _, _, err := read(mode, ".json"); err != errArgs {
		t.Fatal("accepted extensionless forward file", err)
	}
	if err := os.Remove(mode); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(mode, 0700); err != nil {
		t.Fatal(err)
	}
	id := plan.Intents[0].Order.ID
	lookup := fmt.Sprintf(`[{"url":"%s/v2/orders:by_client_order_id?client_order_id=%s","status":200,"body":{"client_order_id":"%s","symbol":"ETH/USD","side":"buy","status":"accepted"}}]`, plan.Origin, id, id)
	fixture(t, dir, "lookup.json", lookup)
	out.Reset()
	args = append(args, "--dry-run=false", "--mock-replies", "lookup.json", "--mock-journal", mode)
	if err := run(t.Context(), args, &out); err != nil || !strings.Contains(out.String(), `"existing"`) {
		t.Fatal("legacy mock journal value was intercepted", err, out.String())
	}
}

func TestRecoveryMatrixUnsafeFile(t *testing.T) {
	dir := t.TempDir()
	path := fixture(t, dir, "fixture.json", recoveryJSON)
	link := filepath.Join(dir, "linked.json")
	parent := filepath.Join(dir, "alias")
	pipe := filepath.Join(dir, "pipe.json")
	if os.Symlink(path, link) != nil || os.Symlink(dir, parent) != nil || unix.Mkfifo(pipe, 0600) != nil {
		t.Fatal("create unsafe file fixtures")
	}
	refuse := func(path string) {
		t.Helper()
		var out bytes.Buffer
		if err := run(t.Context(), []string{"-verify-recovery-matrix", path}, &out); err == nil || out.Len() != 0 || strings.Contains(err.Error(), dir) {
			t.Fatal("unsafe file", path, err, out.String())
		}
	}
	for _, bad := range []string{link, filepath.Join(parent, "fixture.json"), pipe, dir + "/./fixture.json",
		fixture(t, dir, ".private.json", recoveryJSON), fixture(t, dir, "empty.json", ""), fixture(t, dir, "large.json", strings.Repeat(" ", 4097)),
		fixture(t, dir, "invalid.json", "{}")} {
		refuse(bad)
	}
	if err := os.Link(path, filepath.Join(dir, "hard.json")); err != nil {
		t.Fatal(err)
	}
	refuse(path)
}
