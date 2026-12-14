package ai

import (
	"os"
	"testing"
	"time"
)

func TestSyntheticBudgetSmokeExercisesInjectedFakeResponsesEndToEnd(t *testing.T) {
	at := time.Date(2026, 12, 14, 12, 0, 0, 0, time.UTC)
	snapshot, session, rateCard, exactResponse, unknownResponse, err := syntheticSmokeFixture(at)
	if err != nil {
		t.Fatal(err)
	}
	root, err := os.MkdirTemp("/tmp", "gelt-ai-smoke-test-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := os.RemoveAll(root); err != nil {
			t.Errorf("remove synthetic smoke test directory: %v", err)
		}
	})
	receipt, err := runSyntheticBudgetSmokeWith(
		t.Context(), root, at, snapshot, session, rateCard,
		&syntheticSmokeRoundTripper{response: exactResponse},
		&syntheticSmokeRoundTripper{response: unknownResponse},
	)
	if err != nil {
		t.Fatal(err)
	}
	if !receipt.SyntheticOnly || receipt.TransportMode != "injected_fake_round_tripper" || receipt.CampaignReservationMicroUSD != syntheticSmokeCampaignMicroUSD || receipt.LocalMonthlyGrossLimitMicroUSD != aiGrossMonthlyLimitMicroUSD {
		t.Fatalf("synthetic budget identity or caps changed: %+v", receipt)
	}
	if !receipt.ExactFitReservedBeforeDispatch || receipt.ExactFitDispatches != 1 || !receipt.SecondDispatchDeniedBeforeTransport {
		t.Fatalf("exact-fit fake dispatch did not reserve once and stop at cap: %+v", receipt)
	}
	if !receipt.UnknownReservationAfterReopen || !receipt.UnknownProposalWithheld || receipt.UnknownAttemptDispatches != 1 || !receipt.RetryDeniedBeforeTransport {
		t.Fatalf("unknown fake outcome did not retain and enforce the reopened hold: %+v", receipt)
	}
	if receipt.ProviderHardCapVerified || receipt.ProviderDispatchEnabled || receipt.ProductCampaignGuardVerified || receipt.RealOneShotCommandReady {
		t.Fatalf("mock receipt claimed live arming or product-specific cap readiness: %+v", receipt)
	}
}
