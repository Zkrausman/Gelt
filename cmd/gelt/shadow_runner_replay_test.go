package main

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"gelt/internal/money"
	"gelt/pkg/broker"
)

func TestShadowRunnerSyntheticMultiSessionReplay(t *testing.T) {
	const paperBase = "https://paper-api.alpaca.markets"
	start := time.Date(2026, 12, 7, 15, 0, 30, 0, time.UTC)
	home := filepath.Join(t.TempDir(), "home")
	store := runnerControlStore(t, home, start, nil)
	client := newRunnerFakePaperClient()

	setAccount := func(equity float64, finalStatus string) {
		t.Helper()
		client.mu.Lock()
		client.account.Equity = strconv.FormatFloat(equity, 'f', -1, 64)
		client.finalStatus = finalStatus
		client.mu.Unlock()
	}
	runOrder := func(at time.Time, quantity int, limitPrice, asOf, quoteAt, crossedSymbol, finalStatus string,
		equity, maxDailyLoss, highWater float64) (int, shadowRunnerReceipt, string) {
		t.Helper()
		state := validShadowRunnerState(at)
		state.EquityUSD, state.HighWaterEquityUSD = money.Ratio(equity), money.Ratio(highWater)
		state.Limits.MaxDailyLossUSD = money.Ratio(maxDailyLoss)
		args := paperRunnerCommandFixture(t, at, state, home)
		args[2] = "--as-of=" + asOf
		for i, arg := range args {
			switch {
			case strings.HasPrefix(arg, "--quantity="):
				args[i] = "--quantity=" + strconv.Itoa(quantity)
			case strings.HasPrefix(arg, "--limit-price="):
				args[i] = "--limit-price=" + limitPrice
			}
		}
		chain := scanSpreadChainFixture(t, crossedSymbol, "")
		chain = bytes.ReplaceAll(chain, []byte("2026-12-07T14:59:00Z"), []byte(quoteAt))
		if crossedSymbol != "" {
			var fixture struct {
				Snapshots map[string]struct {
					LatestQuote struct {
						Bid float64 `json:"bp"`
						Ask float64 `json:"ap"`
					} `json:"latestQuote"`
				} `json:"snapshots"`
			}
			if err := json.Unmarshal(chain, &fixture); err != nil {
				t.Fatalf("decode crossed quote fixture: %v", err)
			}
			quote, ok := fixture.Snapshots[crossedSymbol]
			if !ok || quote.LatestQuote.Bid <= quote.LatestQuote.Ask {
				t.Fatalf("fixture quote for %s is not crossed: %+v", crossedSymbol, quote.LatestQuote)
			}
		}
		if err := os.WriteFile(args[3], chain, 0600); err != nil {
			t.Fatal(err)
		}
		setAccount(equity, finalStatus)
		return runPaperRunnerFixture(t, args, at, home, client, paperBase)
	}
	assertFilled := func(name string, receipt shadowRunnerReceipt, status string, requested, filled int64) {
		t.Helper()
		if !receipt.OrderSubmitted || receipt.PaperOrder == nil || receipt.PaperOrder.Observation == nil ||
			receipt.PaperOrder.Observation.Status != status || receipt.PaperOrder.RequestedQuantity != requested ||
			receipt.PaperOrder.RecordedFillQuantity != filled || !receipt.RoundTripVerified {
			t.Fatalf("%s lifecycle mismatch: %+v", name, receipt)
		}
	}
	assertReason := func(receipt shadowRunnerReceipt, reason string) bool {
		t.Helper()
		for _, candidate := range receipt.Candidates {
			if containsRunnerReason(candidate.Reasons, reason) {
				return true
			}
		}
		return false
	}
	assertCandidateReason := func(receipt shadowRunnerReceipt, candidateID, reason string) bool {
		t.Helper()
		for _, candidate := range receipt.Candidates {
			if candidate.ID == candidateID && containsRunnerReason(candidate.Reasons, reason) {
				return true
			}
		}
		return false
	}
	assertBlocked := func(name string, code int, receipt shadowRunnerReceipt, diagnostic string) {
		t.Helper()
		if code != 0 || diagnostic != "" || receipt.OrderSubmitted || !receipt.RoundTripVerified {
			t.Fatalf("%s was not recorded as a blocked evaluation: code=%d diagnostic=%q receipt=%+v", name, code, diagnostic, receipt)
		}
	}

	code, normal, diagnostic := runOrder(start, 1, "1.00", scanSpreadAsOf, "2026-12-07T14:59:00Z", "", "filled", 10_000, 200, 10_000)
	if code != 0 || diagnostic != "" {
		t.Fatalf("normal fill failed: code=%d diagnostic=%q receipt=%+v", code, diagnostic, normal)
	}
	assertFilled("normal", normal, "filled", 1, 1)

	code, partial, diagnostic := runOrder(start, 2, "1.01", scanSpreadAsOf, "2026-12-07T14:59:00Z", "", "partially_filled", 10_000, 200, 10_000)
	if code != 0 || diagnostic != "" {
		t.Fatalf("partial fill failed: code=%d diagnostic=%q receipt=%+v", code, diagnostic, partial)
	}
	assertFilled("partial", partial, "partially_filled", 2, 1)

	code, rejected, diagnostic := runOrder(start, 1, "1.02", scanSpreadAsOf, "2026-12-07T14:59:00Z", "", "rejected", 10_000, 200, 10_000)
	if code != 0 || diagnostic != "" {
		t.Fatalf("rejection lifecycle failed: code=%d diagnostic=%q receipt=%+v", code, diagnostic, rejected)
	}
	assertFilled("rejected", rejected, "rejected", 1, 0)

	staleAsOf, staleQuote := "2026-12-07T14:44:00Z", "2026-12-07T14:43:00Z"
	submitsBeforeBlocks := client.submitCalls.Load()
	code, stale, diagnostic := runOrder(start, 1, "1.03", staleAsOf, staleQuote, "", "filled", 10_000, 200, 10_000)
	assertBlocked("stale quote", code, stale, diagnostic)
	if !assertReason(stale, "chain_snapshot_stale_or_future") || client.submitCalls.Load() != submitsBeforeBlocks {
		t.Fatalf("stale quote was not specifically blocked without submission: receipt=%+v submits=%d", stale, client.submitCalls.Load())
	}

	code, crossed, diagnostic := runOrder(start, 1, "1.03", scanSpreadAsOf, "2026-12-07T14:59:00Z", "MOCK270115C00100000", "filled", 10_000, 200, 10_000)
	assertBlocked("crossed quote", code, crossed, diagnostic)
	if !assertCandidateReason(crossed, "vertical", "quote_crossed") || client.submitCalls.Load() != submitsBeforeBlocks {
		t.Fatalf("selected vertical was not blocked specifically for its crossed quote: receipt=%+v submits=%d", crossed, client.submitCalls.Load())
	}

	control, err := store.LoadPaperRunnerControl()
	if err != nil {
		t.Fatal(err)
	}
	control.HighWaterEquityUSD = 12_000
	if err := store.SavePaperRunnerControl(control); err != nil {
		t.Fatal(err)
	}
	drainTarget := runnerOpenOrderReceipt("new", 0)
	client.mu.Lock()
	client.open = []broker.PaperOrderReceipt{drainTarget}
	client.mu.Unlock()
	code, drawdown, diagnostic := runOrder(start, 1, "1.04", scanSpreadAsOf, "2026-12-07T14:59:00Z", "", "filled", 9_700, 1_000, 12_000)
	assertBlocked("drawdown breaker", code, drawdown, diagnostic)
	if !assertReason(drawdown, "drawdown_breaker_tripped") || drawdown.BreakerStatus != "halted" || drawdown.LockoutStatus != "halted" ||
		client.submitCalls.Load() != submitsBeforeBlocks || client.cancelCalls.Load() != 1 || client.statusCalls.Load() == 0 {
		t.Fatalf("drawdown breaker did not halt, avoid submission, and drain the open order: receipt=%+v submits=%d cancels=%d polls=%d",
			drawdown, client.submitCalls.Load(), client.cancelCalls.Load(), client.statusCalls.Load())
	}
	remainingOpen, err := client.ListOpen(context.Background())
	if err != nil || len(remainingOpen) != 0 {
		t.Fatalf("drawdown breaker returned before the mocked open-order list drained: open=%+v err=%v", remainingOpen, err)
	}
	drainPath, err := paperOrderJournalPathForStore(drainTarget.Observation.ClientOrderID, store)
	if err != nil {
		t.Fatal(err)
	}
	drained, err := broker.LoadPaperOrderReceipt(drainPath)
	if err != nil || drained.Observation == nil || drained.Observation.Status != "canceled" || !drained.CancelRequestAcknowledged {
		t.Fatalf("drawdown breaker did not persist the terminal cancellation receipt: receipt=%+v err=%v", drained, err)
	}
	control, err = store.LoadPaperRunnerControl()
	if err != nil || !control.BreakerTripped || !control.LockoutLatched || control.LockoutReason != "breaker_tripped" || control.SessionDate != "2026-12-07" {
		t.Fatalf("drawdown breaker did not persist for the current New York session: %+v err=%v", control, err)
	}

	setAccount(10_000, "filled")
	resetArgs := []string{"--paper", "--confirm-paper", "--reset-paper-breaker"}
	utcNextDateSameNYSession := time.Date(2026, 12, 8, 2, 0, 0, 0, time.UTC) // 21:00 on Dec 7 in New York.
	code, _, diagnostic = runPaperRunnerFixture(t, resetArgs, utcNextDateSameNYSession, home, client, paperBase)
	if code == 0 || diagnostic == "" {
		t.Fatal("breaker reset was allowed after UTC midnight but before the next New York session")
	}
	control, err = store.LoadPaperRunnerControl()
	if err != nil || !control.BreakerTripped || !control.LockoutLatched || control.LockoutReason != "breaker_tripped" || control.SessionDate != "2026-12-07" {
		t.Fatalf("rejected pre-session reset changed the drawdown halt: %+v err=%v", control, err)
	}

	nextNYSession := time.Date(2026, 12, 8, 14, 31, 0, 0, time.UTC) // 09:31 on Dec 8 in New York.
	refreshAt := nextNYSession.Add(-time.Minute)
	code, refreshed, diagnostic := runPaperRunnerFixture(t, []string{"--paper", "--confirm-paper", "--kill-switch"}, refreshAt, home, client, paperBase)
	if code != 0 || diagnostic != "" || refreshed.OrderSubmitted || refreshed.LockoutStatus != "halted" {
		t.Fatalf("next-session synthetic control refresh failed: code=%d diagnostic=%q receipt=%+v", code, diagnostic, refreshed)
	}
	nextSessionAsOf := nextNYSession.Format(time.RFC3339)
	code, nextSessionBlocked, diagnostic := runOrder(nextNYSession, 1, "1.04", nextSessionAsOf,
		nextNYSession.Add(-time.Minute).Format(time.RFC3339), "", "filled", 10_000, 200, 10_000)
	assertBlocked("latched drawdown breaker in next New York session", code, nextSessionBlocked, diagnostic)
	if !assertReason(nextSessionBlocked, "drawdown_breaker_tripped") || client.submitCalls.Load() != submitsBeforeBlocks {
		t.Fatalf("next-session drawdown breaker did not remain latched without submission: receipt=%+v submits=%d",
			nextSessionBlocked, client.submitCalls.Load())
	}
	control, err = store.LoadPaperRunnerControl()
	if err != nil || !control.BreakerTripped || !control.LockoutLatched || control.SessionDate != "2026-12-07" {
		t.Fatalf("blocked next-session evaluation advanced the latched breaker reset boundary: control=%+v err=%v", control, err)
	}

	resetAt := nextNYSession.Add(time.Minute)
	code, reset, diagnostic := runPaperRunnerFixture(t, resetArgs, resetAt, home, client, paperBase)
	if code != 0 || diagnostic != "" || reset.OrderSubmitted || reset.BreakerStatus != "clear" || reset.LockoutStatus != "halted" {
		t.Fatalf("next-session breaker reset after a blocked evaluation failed: code=%d diagnostic=%q receipt=%+v", code, diagnostic, reset)
	}
	control, err = store.LoadPaperRunnerControl()
	if err != nil || control.BreakerTripped || control.OperatorKillSwitchLatched == nil || !*control.OperatorKillSwitchLatched || !control.LockoutLatched || control.LockoutReason != "operator_kill_switch" || control.SessionDate != "2026-12-08" ||
		control.DayStartEquityUSD != 10_000 || control.HighWaterEquityUSD != 10_000 {
		t.Fatalf("breaker reset did not preserve the independent kill switch and equity baseline: %+v err=%v", control, err)
	}

	operatorLockoutAt := nextNYSession.Add(2 * time.Minute)
	operatorLockoutAsOf := operatorLockoutAt.Format(time.RFC3339)
	code, operatorLocked, diagnostic := runOrder(operatorLockoutAt, 1, "1.04", operatorLockoutAsOf,
		operatorLockoutAt.Add(-time.Minute).Format(time.RFC3339), "", "filled", 10_000, 200, 10_000)
	assertBlocked("preserved operator kill switch after breaker reset", code, operatorLocked, diagnostic)
	if operatorLocked.LockoutStatus != "halted" || client.submitCalls.Load() != submitsBeforeBlocks {
		t.Fatalf("breaker reset disabled the operator kill switch: receipt=%+v submits=%d", operatorLocked, client.submitCalls.Load())
	}
	clearAt := nextNYSession.Add(3 * time.Minute)
	code, cleared, diagnostic := runPaperRunnerFixture(t, []string{"--paper", "--confirm-paper", "--clear-kill-switch"}, clearAt, home, client, paperBase)
	if code != 0 || diagnostic != "" || cleared.OrderSubmitted || cleared.LockoutStatus != "clear" {
		t.Fatalf("safe kill-switch clear failed in replay: code=%d diagnostic=%q receipt=%+v", code, diagnostic, cleared)
	}
	control, err = store.LoadPaperRunnerControl()
	if err != nil || control.LockoutLatched || control.BreakerTripped || control.OperatorKillSwitchLatched == nil || *control.OperatorKillSwitchLatched {
		t.Fatalf("kill-switch recovery left a halt latched: %+v err=%v", control, err)
	}

	recoveryAt := nextNYSession.Add(4 * time.Minute)
	recoveryAsOf := recoveryAt.Format(time.RFC3339)
	recoveryQuoteAt := recoveryAt.Add(-time.Minute).Format(time.RFC3339)
	code, recovered, diagnostic := runOrder(recoveryAt, 1, "1.05", recoveryAsOf, recoveryQuoteAt, "", "filled", 10_000, 200, 10_000)
	if code != 0 || diagnostic != "" {
		t.Fatalf("order lifecycle did not recover after kill-switch clear: code=%d diagnostic=%q receipt=%+v", code, diagnostic, recovered)
	}
	assertFilled("post-recovery", recovered, "filled", 1, 1)
	if client.submitCalls.Load() != 4 {
		t.Fatalf("unexpected replay submit count: got %d want 4 accepted lifecycle submissions", client.submitCalls.Load())
	}
}

func TestPaperSessionDateAcrossDSTTransitions(t *testing.T) {
	cases := []struct {
		name string
		at   time.Time
		want string
	}{
		{"before spring midnight", time.Date(2026, time.March, 8, 4, 59, 59, 0, time.UTC), "2026-03-07"},
		{"after spring midnight", time.Date(2026, time.March, 8, 5, 0, 0, 0, time.UTC), "2026-03-08"},
		{"before spring forward", time.Date(2026, time.March, 8, 6, 59, 59, 0, time.UTC), "2026-03-08"},
		{"after spring forward", time.Date(2026, time.March, 8, 7, 0, 0, 0, time.UTC), "2026-03-08"},
		{"before fall back", time.Date(2026, time.November, 1, 5, 59, 59, 0, time.UTC), "2026-11-01"},
		{"after fall back", time.Date(2026, time.November, 1, 6, 0, 0, 0, time.UTC), "2026-11-01"},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			got, err := paperSessionDate(test.at)
			if err != nil || got != test.want {
				t.Fatalf("paperSessionDate(%s) = %q, %v; want %q", test.at.Format(time.RFC3339), got, err, test.want)
			}
		})
	}
}
