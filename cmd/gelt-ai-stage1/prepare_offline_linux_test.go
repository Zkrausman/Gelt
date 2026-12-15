//go:build linux && gelt_stage1_offline_prepare && !gelt_stage1_persistent_prepare

package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"fmt"
	"os"
	"syscall"
	"testing"
)

// Exercise the actual command on a fresh disposable mount. The test never
// creates, replaces or cleans up the mount or a pre-existing ledger.
func TestStage1OfflinePreparation(t *testing.T) {
	const dir = "/run/gelt-fleet-474-offline"
	const child = dir + "/stage1"
	const file = child + "/usage.sqlite"
	const denied = `{"status":"denied","provider_hard_cap_verified":false,"transport_attempts":0}` + "\n"
	invoke := func(ctx context.Context, arg string, want int) string {
		t.Helper()
		var out, diag bytes.Buffer
		var diagnostic string
		if want == 2 {
			diagnostic = disabledDiagnostic
		}
		if code := run(ctx, &out, &diag, []string{arg}); code != want || diag.String() != diagnostic {
			t.Fatalf("%s exit %d, want %d", arg, code, want)
		}
		return out.String()
	}
	cancelled, cancel := context.WithCancel(t.Context())
	cancel()
	if invoke(cancelled, "--prepare-ledger", 1) != denied {
		t.Fatal("cancelled command emitted a receipt")
	}
	if _, err := os.Lstat(dir); os.IsNotExist(err) {
		t.Skip("requires a fresh private tmpfs at the reviewed offline path")
	}
	// Success requires the mount to be empty even after the cancelled call.
	raw := invoke(t.Context(), "--prepare-ledger", 0)
	stat := func(path string, mode os.FileMode) *syscall.Stat_t {
		t.Helper()
		info, err := os.Lstat(path)
		if err != nil || info.Mode() != mode {
			t.Fatal("unexpected ledger entry or permissions")
		}
		return info.Sys().(*syscall.Stat_t)
	}
	sub, dbFile := stat(child, os.ModeDir|0700), stat(file, 0600)
	db, err := sql.Open("sqlite", "file:"+file+"?mode=ro")
	if err != nil {
		t.Fatal(err)
	}
	db.SetMaxOpenConns(1)
	defer func() { _ = db.Close() }()
	var nonce string
	err = db.QueryRowContext(t.Context(), `SELECT ledger_nonce FROM stage1_control
		WHERE singleton=1 AND scope IS NULL AND generation=0 AND operator_paused=0 AND liability_paused=0
		AND NOT EXISTS (SELECT 1 FROM stage1_reservations) AND NOT EXISTS (SELECT 1 FROM stage1_receipts)`).Scan(&nonce)
	if err != nil || nonce == "" {
		t.Fatal("invalid initial control state")
	}
	want := sha256.Sum256(fmt.Appendf(nil, "%s|%d:%d|%d:%d|%s", dir, sub.Dev, sub.Ino, dbFile.Dev, dbFile.Ino, nonce))
	const prepared = `{"status":"prepared","provider_hard_cap_verified":false,"transport_attempts":0,"ledger_id":"%x"}` + "\n"
	if raw != fmt.Sprintf(prepared, want) {
		t.Fatal("preparation receipt did not bind the exact fresh ledger")
	}
	before, err := os.ReadFile(file)
	if err != nil || invoke(t.Context(), "--prepare-ledger", 1) != denied ||
		invoke(t.Context(), "--provider-smoke", 2) != disabledReceipt {
		t.Fatal("repeat preparation or dispatch was not refused")
	}
	after, err := os.ReadFile(file)
	if err != nil || !bytes.Equal(before, after) || stat(child, os.ModeDir|0700).Ino != sub.Ino ||
		stat(file, 0600).Ino != dbFile.Ino {
		t.Fatal("repeat invocation changed the ledger")
	}
}
