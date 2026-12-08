package main

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"gelt/pkg/broker"
)

func TestPaperOrderCLIGate(t *testing.T) {
	path := filepath.Join(t.TempDir(), "request.json")
	if err := os.WriteFile(path, []byte(`{"client_order_id":"test-id","quantity":1,"limit_price":1.25,"legs":[{"symbol":"DEMO270115C00100000","side":"buy","ratio":1,"position_intent":"buy_to_open"}]}`), 0600); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		args          []string
		want          int
		expectedCalls int
	}{
		{[]string{path}, 0, 0},
		{[]string{"--dry-run", path}, 0, 0},
		{[]string{"--submit-paper", path}, 1, 0},
		{[]string{"--confirm-paper", path}, 1, 0},
		{[]string{"--submit-paper", "--confirm-paper", path}, 1, 0},
		{[]string{"--submit-paper", "--confirm-paper", path, "journal.json"}, 0, 1},
		{[]string{"--dry-run", "--submit-paper", "--confirm-paper", path, "journal.json"}, 1, 0},
	} {
		var out, diag bytes.Buffer
		calls, envReads := 0, 0
		code := runPaperOrderCommand(context.Background(), tc.args, &out, &diag, func(string) string { envReads++; return "fake" }, func(_ context.Context, _, _, _, j string, r broker.PaperOrderRequest) (broker.PaperOrderReceipt, error) {
			calls++
			if j != "journal.json" || r.ClientOrderID != "test-id" {
				t.Error("wrong request")
			}
			return broker.PaperOrderReceipt{}, nil
		})
		if code != tc.want || calls != tc.expectedCalls || envReads != tc.expectedCalls*3 {
			t.Fatalf("%v: code=%d calls=%d env reads=%d", tc.args, code, calls, envReads)
		}
		if code == 0 && calls == 0 && !strings.Contains(out.String(), "DRY-RUN-NOT-SUBMITTED") {
			t.Fatal("dry-run not labeled")
		}
	}
	for _, args := range [][]string{{"help", "paper-order"}, {"paper-order", "--help"}} {
		var out, diag bytes.Buffer
		if ok, code := runOfflineHelp(args, &out, &diag); !ok || code != 0 || !strings.Contains(out.String(), "--confirm-paper") {
			t.Fatal("help missing")
		}
	}
}
