//go:build !linux || !gelt_stage1_offline_prepare || gelt_stage1_persistent_prepare

package main

import (
	"bytes"
	"testing"
)

func TestStage1PreparationDisabled(t *testing.T) {
	var out, diag bytes.Buffer
	code := run(t.Context(), &out, &diag, []string{"--prepare-ledger"})
	if code != 2 || out.String() != disabledReceipt || diag.String() != disabledDiagnostic {
		t.Fatalf("unexpected preparation result, exit %d", code)
	}
}
