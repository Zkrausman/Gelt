package main

import (
	"context"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"gelt/pkg/broker"
	"gelt/pkg/shadow"
)

type legacyFlagClient struct {
	*runnerFakePaperClient
	reads int
}

func (c *legacyFlagClient) ReadAccount(ctx context.Context) (broker.PaperAccountSnapshot, error) {
	c.reads++
	return c.runnerFakePaperClient.ReadAccount(ctx)
}

func TestShadowRunnerLegacyFlagRefusal(t *testing.T) {
	now := time.Date(2026, 12, 7, 15, 0, 30, 0, time.UTC)
	for _, flag := range []string{"breaker_tripped", "lockout_latched", "reconciliation_pending"} {
		for _, mode := range []string{"run", "kill-switch"} {
			t.Run(mode+"/"+flag, func(t *testing.T) {
				home := t.TempDir()
				args := paperRunnerCommandFixture(t, now, validShadowRunnerState(now), home)
				want := "shadow-runner: paper_run_failed_closed\n"
				if mode == "kill-switch" {
					args = []string{"--paper", "--confirm-paper", "--kill-switch"}
					want = "shadow-runner: paper_control_operation_failed\n"
				}
				dir := filepath.Join(home, ".gelt", "journals")
				base := filepath.Join(dir, "shadow_journal.json")
				path := base + ".paper-runner-control.json"
				store := shadow.NewStore(base, "")
				// Pre-create only the synchronization file. The command may lock it.
				if err := store.WithPaperRunnerLock(func() error { return nil }); err != nil {
					t.Fatal(err)
				}
				raw := strings.Replace(`{"schema_version":1,"initialized":true,"account_id":"11111111-2222-4333-8444-555555555555","updated_at":"2026-12-07T15:00:00Z","session_date":"2026-12-07","day_start_equity_usd":10000,"high_water_equity_usd":10000,"breaker_tripped":false,"lockout_latched":false,"reconciliation_pending":false}`, `"`+flag+`":false`, `"`+flag+`":null`, 1)
				if err := os.WriteFile(path, []byte(raw), 0600); err != nil {
					t.Fatal(err)
				}
				before, err := os.Stat(path)
				if err != nil {
					t.Fatal(err)
				}
				client := &legacyFlagClient{runnerFakePaperClient: newRunnerFakePaperClient()}
				code, receipt, diagnostic := runPaperRunnerFixture(t, args, now, home, client, "https://paper-api.alpaca.markets")
				if code != 1 || diagnostic != want || !reflect.DeepEqual(receipt, shadowRunnerReceipt{}) {
					t.Error("expected fixed diagnostic without decision")
				}
				if client.reads != 0 || client.listCalls.Load() != 0 || client.positionReads.Load() != 0 || client.submitCalls.Load() != 0 || client.cancelCalls.Load() != 0 || client.observeCalls.Load() != 0 || client.reconcileCalls.Load() != 0 || client.statusCalls.Load() != 0 {
					t.Error("unexpected downstream call")
				}
				after, err := os.Stat(path)
				if err != nil || !os.SameFile(before, after) || before.ModTime() != after.ModTime() {
					t.Error("control changed")
				}
				if data, err := os.ReadFile(filepath.Clean(path)); err != nil || string(data) != raw {
					t.Error("control rewritten")
				}
				if files, err := os.ReadDir(dir); err != nil || len(files) != 2 {
					t.Error("unexpected journal or state files")
				}
			})
		}
	}
}
