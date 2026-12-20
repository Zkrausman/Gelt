package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"gelt/internal/money"
	"gelt/pkg/shadow"
)

func writeShadowRunnerInputs(t *testing.T, dir string, chain, definitions []byte, state shadowRunnerRiskStateInput) []string {
	t.Helper()
	chainPath := filepath.Join(dir, "chain.json")
	definitionsPath := filepath.Join(dir, "structures.json")
	statePath := filepath.Join(dir, "risk-state.json")
	stateRaw, err := json.Marshal(state)
	if err != nil {
		t.Fatal(err)
	}
	for path, body := range map[string][]byte{chainPath: chain, definitionsPath: definitions, statePath: stateRaw} {
		if err := os.WriteFile(path, body, 0600); err != nil {
			t.Fatal(err)
		}
	}
	return []string{"--spot=100", "--rate=0.03", "--as-of=" + scanSpreadAsOf, chainPath, definitionsPath, statePath}
}

func validShadowRunnerState(at time.Time) shadowRunnerRiskStateInput {
	return shadowRunnerRiskStateInput{
		ObservedAt: at.Add(-20 * time.Second), Healthy: true,
		EquityUSD: money.Int(10_000), DayStartEquityUSD: money.Int(10_000), HighWaterEquityUSD: money.Int(10_000),
		OpenOptionOrders: 0, ExistingPositionRiskUSD: money.Int(0), LockedOut: false,
		Limits: shadowRunnerLimitsInput{
			MaxOpenOrders: 10, MaxDailyLossUSD: money.Int(200), MaxDrawdownPercent: money.Int(10),
			MaxPositionRiskUSD: money.Int(10_000), MaxQuoteAgeSeconds: 15 * 60, MaxStateAgeSeconds: 5 * 60,
		},
	}
}

func TestShadowRunnerDefaultDryRunEvaluatesAndJournalsWithoutSubmission(t *testing.T) {
	root := t.TempDir()
	home := filepath.Join(root, "home")
	if err := os.Mkdir(home, 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	// A live-looking URL and fake secrets must remain unused and never be echoed.
	t.Setenv("APCA_API_BASE_URL", "https://api.alpaca.markets")
	t.Setenv("APCA_API_KEY_ID", "PRIVATE_KEY_SENTINEL")
	t.Setenv("APCA_API_SECRET_KEY", "PRIVATE_SECRET_SENTINEL")
	now := time.Date(2026, 12, 7, 15, 0, 10, 0, time.UTC)
	definitions, err := json.Marshal(scanSpreadDefinitions())
	if err != nil {
		t.Fatal(err)
	}
	args := writeShadowRunnerInputs(t, t.TempDir(), scanSpreadChainFixture(t, "", ""), definitions, validShadowRunnerState(now))
	var out, diagnostic bytes.Buffer
	if code := runShadowRunnerAt(args, &out, &diagnostic, func() time.Time { return now }); code != 0 || diagnostic.Len() != 0 {
		t.Fatalf("code=%d stderr=%q", code, diagnostic.String())
	}
	var receipt shadowRunnerReceipt
	if err := json.Unmarshal(out.Bytes(), &receipt); err != nil {
		t.Fatal(err)
	}
	if receipt.Mode != "dry-run" || receipt.OrderSubmitted || !receipt.RoundTripVerified || receipt.DataBasis != "caller_supplied_unverified" ||
		receipt.RiskStatus != "within_limits" || receipt.BreakerStatus != "clear" || len(receipt.Candidates) != 4 {
		t.Fatalf("unexpected receipt: %+v", receipt)
	}
	for _, candidate := range receipt.Candidates {
		if !candidate.ChecksPassed || candidate.StructureStatus != "analyzed" {
			t.Fatalf("valid candidate not evaluated cleanly: %+v", candidate)
		}
	}
	if strings.Contains(out.String()+diagnostic.String(), "PRIVATE_KEY_SENTINEL") || strings.Contains(out.String()+diagnostic.String(), "PRIVATE_SECRET_SENTINEL") {
		t.Fatal("dry-run output disclosed credential environment values")
	}
	store := shadow.NewStore(filepath.Join(home, ".gelt", "journals", "shadow_journal.json"), "")
	entries, err := store.LoadShadowObservations()
	if err != nil || len(entries) != 1 || entries[0].ID != receipt.ObservationID || entries[0].SourceKind != "m30_scan_spreads" {
		t.Fatalf("observation journal entries=%+v err=%v", entries, err)
	}
	if _, err := os.Stat(filepath.Join(home, ".gelt", "journals", "shadow_journal.json")); !os.IsNotExist(err) {
		t.Fatalf("dry-run created or changed the trade journal: %v", err)
	}
	out.Reset()
	if code := runShadowRunnerAt(append([]string{"--dry-run"}, args...), &out, &diagnostic, func() time.Time { return now.Add(time.Minute) }); code != 0 {
		t.Fatalf("explicit dry-run was not idempotent: code=%d stdout=%q stderr=%q", code, out.String(), diagnostic.String())
	}
	var retry shadowRunnerReceipt
	if err := json.Unmarshal(out.Bytes(), &retry); err != nil || !retry.AlreadyPresent || retry.ObservationID != receipt.ObservationID {
		t.Fatalf("retry did not reuse the stable observation: receipt=%+v err=%v", retry, err)
	}
	entries, err = store.LoadShadowObservations()
	if err != nil || len(entries) != 1 || entries[0].ID != receipt.ObservationID {
		t.Fatalf("retry duplicated observation: entries=%+v err=%v", entries, err)
	}
	changedState := validShadowRunnerState(now)
	changedState.EquityUSD = changedState.EquityUSD.Sub(money.Int(1))
	changedArgs := writeShadowRunnerInputs(t, t.TempDir(), scanSpreadChainFixture(t, "", ""), definitions, changedState)
	out.Reset()
	if code := runShadowRunnerAt(changedArgs, &out, &diagnostic, func() time.Time { return now.Add(time.Minute) }); code != 0 {
		t.Fatalf("changed risk input failed: code=%d stdout=%q stderr=%q", code, out.String(), diagnostic.String())
	}
	var changed shadowRunnerReceipt
	if err := json.Unmarshal(out.Bytes(), &changed); err != nil || changed.AlreadyPresent || changed.ObservationID == receipt.ObservationID {
		t.Fatalf("changed risk input reused the prior observation: receipt=%+v err=%v", changed, err)
	}
	entries, err = store.LoadShadowObservations()
	if err != nil || len(entries) != 2 {
		t.Fatalf("changed risk input was not journaled separately: entries=%+v err=%v", entries, err)
	}
}

func TestShadowRunnerObservationIdentityIncludesCandidateGateResults(t *testing.T) {
	root := t.TempDir()
	home := filepath.Join(root, "home")
	if err := os.Mkdir(home, 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	now := time.Date(2026, 12, 7, 15, 0, 10, 0, time.UTC)
	definitions, err := json.Marshal(scanSpreadDefinitions())
	if err != nil {
		t.Fatal(err)
	}
	state := validShadowRunnerState(now)
	state.ExistingPositionRiskUSD = money.Int(9_999)
	state.Limits.MaxQuoteAgeSeconds = 120
	args := writeShadowRunnerInputs(t, t.TempDir(), scanSpreadChainFixture(t, "", ""), definitions, state)
	var out, diagnostic bytes.Buffer
	if code := runShadowRunnerAt(args, &out, &diagnostic, func() time.Time { return now }); code != 0 || diagnostic.Len() != 0 {
		t.Fatalf("first evaluation code=%d stderr=%q", code, diagnostic.String())
	}
	var first shadowRunnerReceipt
	if err := json.Unmarshal(out.Bytes(), &first); err != nil {
		t.Fatal(err)
	}
	out.Reset()
	if code := runShadowRunnerAt(args, &out, &diagnostic, func() time.Time { return now.Add(2 * time.Minute) }); code != 0 || diagnostic.Len() != 0 {
		t.Fatalf("later evaluation code=%d stderr=%q", code, diagnostic.String())
	}
	var later shadowRunnerReceipt
	if err := json.Unmarshal(out.Bytes(), &later); err != nil {
		t.Fatal(err)
	}
	if first.RiskStatus != "limit_exceeded" || later.RiskStatus != first.RiskStatus ||
		first.BreakerStatus != "clear" || later.BreakerStatus != first.BreakerStatus {
		t.Fatalf("aggregate status unexpectedly changed: first=%+v later=%+v", first, later)
	}
	firstReasons := strings.Join(first.Candidates[0].Reasons, ",")
	laterReasons := strings.Join(later.Candidates[0].Reasons, ",")
	if firstReasons == laterReasons || !strings.Contains(laterReasons, "quote_stale_or_unavailable") || later.ObservationID == first.ObservationID {
		t.Fatalf("changed candidate gate reused observation: first=%+v later=%+v", first.Candidates[0], later.Candidates[0])
	}
	store := shadow.NewStore(filepath.Join(home, ".gelt", "journals", "shadow_journal.json"), "")
	entries, err := store.LoadShadowObservations()
	if err != nil || len(entries) != 2 {
		t.Fatalf("changed candidate outcomes were not recorded separately: entries=%+v err=%v", entries, err)
	}
}

func TestShadowRunnerFailsClosedForRiskAndQuoteGates(t *testing.T) {
	baseNow := time.Date(2026, 12, 7, 15, 0, 10, 0, time.UTC)
	definitions := scanSpreadsInput{Structures: []scanSpreadDefinition{scanSpreadDefinitions().Structures[0]}}
	definitionsRaw, err := json.Marshal(definitions)
	if err != nil {
		t.Fatal(err)
	}
	for _, test := range []struct {
		name         string
		stateMutate  func(*shadowRunnerRiskStateInput)
		chainCrossed bool
		now          time.Time
		wantRisk     string
		wantBreaker  string
		wantLockout  string
		wantReason   string
	}{
		{"lockout", func(s *shadowRunnerRiskStateInput) { s.LockedOut = true }, false, baseNow, "limit_exceeded", "halted", "halted", "lockout_halted"},
		{"daily loss breaker", func(s *shadowRunnerRiskStateInput) { s.EquityUSD = money.Int(9700) }, false, baseNow, "limit_exceeded", "halted", "clear", "daily_loss_breaker_tripped"},
		{"drawdown breaker", func(s *shadowRunnerRiskStateInput) {
			s.EquityUSD = money.Int(8900)
			s.DayStartEquityUSD = money.Int(10000)
			s.Limits.MaxDailyLossUSD = money.Int(2000)
		}, false, baseNow, "limit_exceeded", "halted", "clear", "drawdown_breaker_tripped"},
		{"open order cap", func(s *shadowRunnerRiskStateInput) { s.OpenOptionOrders = s.Limits.MaxOpenOrders }, false, baseNow, "limit_exceeded", "clear", "clear", "max_open_orders_reached"},
		{"position cap", func(s *shadowRunnerRiskStateInput) { s.ExistingPositionRiskUSD = money.Int(9900) }, false, baseNow, "limit_exceeded", "clear", "clear", "position_risk_cap_exceeded"},
		{"stale risk state", func(s *shadowRunnerRiskStateInput) { s.ObservedAt = baseNow.Add(-10 * time.Minute) }, false, baseNow, "unavailable", "unavailable", "unavailable", "risk_state_unavailable_or_stale"},
		{"unhealthy risk state", func(s *shadowRunnerRiskStateInput) { s.Healthy = false }, false, baseNow, "unavailable", "unavailable", "unavailable", "risk_state_unavailable_or_stale"},
		{"stale quote snapshot", func(_ *shadowRunnerRiskStateInput) {}, false, baseNow.Add(20 * time.Minute), "limit_exceeded", "clear", "clear", "chain_snapshot_stale_or_future"},
		{"crossed quote", func(_ *shadowRunnerRiskStateInput) {}, true, baseNow, "limit_exceeded", "clear", "clear", "quote_crossed"},
	} {
		t.Run(test.name, func(t *testing.T) {
			home := t.TempDir()
			t.Setenv("HOME", home)
			state := validShadowRunnerState(test.now)
			test.stateMutate(&state)
			chain := scanSpreadChainFixture(t, "", "")
			if test.chainCrossed {
				chain = scanSpreadChainFixture(t, "MOCK270115C00100000", "")
			}
			args := writeShadowRunnerInputs(t, t.TempDir(), chain, definitionsRaw, state)
			var out, diagnostic bytes.Buffer
			if code := runShadowRunnerAt(args, &out, &diagnostic, func() time.Time { return test.now }); code != 0 || diagnostic.Len() != 0 {
				t.Fatalf("code=%d stderr=%q", code, diagnostic.String())
			}
			var receipt shadowRunnerReceipt
			if err := json.Unmarshal(out.Bytes(), &receipt); err != nil {
				t.Fatal(err)
			}
			candidate := receipt.Candidates[0]
			if candidate.ChecksPassed || candidate.RiskStatus != test.wantRisk || candidate.CircuitBreakerStatus != test.wantBreaker || candidate.LockoutStatus != test.wantLockout {
				t.Fatalf("unexpected fail-closed result: %+v", candidate)
			}
			if !strings.Contains(strings.Join(candidate.Reasons, ","), test.wantReason) {
				t.Fatalf("reason %q absent: %+v", test.wantReason, candidate.Reasons)
			}
		})
	}
}

func TestShadowRunnerRejectsMalformedAndAmbiguousInputs(t *testing.T) {
	now := time.Date(2026, 12, 7, 15, 0, 10, 0, time.UTC)
	tests := []struct {
		name string
		args []string
	}{
		{"missing mode parameters", []string{"--dry-run"}},
		{"paper mode not in dry-run path", []string{"--paper", "--confirm-paper"}},
		{"duplicate numeric flag", []string{"--spot=100", "--spot=100", "--rate=.03", "--as-of=" + scanSpreadAsOf}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if _, err := parseShadowRunnerArgs(test.args); err == nil {
				t.Fatalf("accepted invalid arguments: %v", test.args)
			}
		})
	}
	valid := validShadowRunnerState(now)
	encoded, err := json.Marshal(valid)
	if err != nil {
		t.Fatal(err)
	}
	for _, malformed := range [][]byte{
		bytes.Replace(encoded, []byte(`"locked_out":false`), []byte(`"locked_out":null`), 1),
		bytes.Replace(encoded, []byte(`"open_option_orders":0`), []byte(`"open_option_orders":null`), 1),
		bytes.Replace(encoded, []byte(`"max_drawdown_percent":10`), []byte(`"max_drawdown_percent":null`), 1),
		bytes.Replace(encoded, []byte(`"max_daily_loss_usd":200`), []byte(`"max_open_orders":4,"max_daily_loss_usd":200`), 1),
	} {
		if _, err := decodeShadowRunnerRiskState(malformed); err == nil {
			t.Fatalf("accepted malformed or ambiguous risk state: %s", malformed)
		}
	}
}

func TestShadowRunnerHelpIsDiscoverable(t *testing.T) {
	if !strings.Contains(globalHelp("test"), "shadow-runner") {
		t.Fatal("global help omitted shadow-runner")
	}
	var out, diagnostic bytes.Buffer
	if handled, code := runOfflineHelp([]string{"help", "shadow-runner"}, &out, &diagnostic); !handled || code != 0 ||
		diagnostic.Len() != 0 || !strings.Contains(out.String(), "--dry-run") || !strings.Contains(out.String(), "submits a broker order") {
		t.Fatalf("shadow-runner help unavailable: handled=%t code=%d stdout=%q stderr=%q", handled, code, out.String(), diagnostic.String())
	}
}
