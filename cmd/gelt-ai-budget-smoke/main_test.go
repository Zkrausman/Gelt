package main

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"

	"gelt/pkg/ai"
)

func TestCommandRejectsArgumentsIncludingArmRequests(t *testing.T) {
	var stdout, stderr bytes.Buffer
	if code := run([]string{"--arm"}, &stdout, &stderr); code != 2 {
		t.Fatalf("run exit=%d, want usage exit 2", code)
	}
	if stdout.Len() != 0 || !strings.Contains(stderr.String(), "usage: gelt-ai-budget-smoke") {
		t.Fatalf("unexpected command output: stdout=%q stderr=%q", stdout.String(), stderr.String())
	}
}

func TestCommandRunsMockOnlyBudgetBoundaryEndToEnd(t *testing.T) {
	var stdout, stderr bytes.Buffer
	if code := run(nil, &stdout, &stderr); code != 0 {
		t.Fatalf("run exit=%d stderr=%q", code, stderr.String())
	}
	var receipt ai.SyntheticBudgetSmokeReceipt
	decoder := json.NewDecoder(&stdout)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&receipt); err != nil {
		t.Fatalf("decode sanitized smoke receipt: %v; output=%q", err, stdout.String())
	}
	if receipt.Schema != "gelt.ai-budget-smoke.v2" || !receipt.SyntheticOnly || receipt.TransportMode != "injected_fake_round_tripper" || receipt.CampaignReservationMicroUSD != 2_000_000 || receipt.LocalMonthlyGrossLimitMicroUSD != 90_000_000 || receipt.ExternalProviderHardLimitUnverifiedMicroUSD != 100_000_000 || !receipt.ExactFitReservedBeforeDispatch || receipt.ExactFitDispatches != 1 || !receipt.SecondDispatchDeniedBeforeTransport || !receipt.UnknownReservationAfterReopen || !receipt.UnknownProposalWithheld || receipt.UnknownAttemptDispatches != 1 || !receipt.RetryDeniedBeforeTransport {
		t.Fatalf("smoke receipt omitted expected mock-only proof: %+v", receipt)
	}
	if receipt.ProviderHardCapVerified || receipt.ProviderDispatchEnabled || receipt.ProductCampaignGuardVerified || receipt.RealOneShotCommandReady {
		t.Fatalf("smoke overclaimed provider or product readiness: %+v", receipt)
	}
	if strings.Contains(stdout.String(), "synthetic-smoke-only-key") || strings.Contains(stdout.String(), "Authorization") || strings.Contains(stderr.String(), "synthetic-smoke-only-key") {
		t.Fatalf("smoke output included transport credential material: stdout=%q stderr=%q", stdout.String(), stderr.String())
	}
}
