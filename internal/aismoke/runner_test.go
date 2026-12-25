//go:build legacy_parked

package aismoke

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
	"time"
)

func newRunnerStore(t *testing.T) *Store {
	t.Helper()
	store, err := OpenStore(filepath.Join(t.TempDir(), "runner.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := store.Close(); err != nil {
			t.Errorf("close runner store: %v", err)
		}
	})
	return store
}

func TestIncompleteKnownUsageRetainsHoldWithoutDecisionOrRetry(t *testing.T) {
	ctx := context.Background()
	at := time.Date(2026, time.December, 14, 12, 0, 0, 0, time.UTC)
	store := newRunnerStore(t)
	calls := 0
	exchange := func(ctx context.Context) ([]byte, error) {
		calls++
		reservation, err := store.Reservation(ctx, "incomplete")
		if err != nil {
			return nil, err
		}
		snapshot, err := store.Snapshot(ctx, at)
		if err != nil {
			return nil, err
		}
		if reservation.Status != "reserved" || reservation.ReservedMicroUSD != 1_000_000 || snapshot.MonthlyHeldMicroUSD != 1_000_000 || snapshot.CampaignHeldMicroUSD != 1_000_000 {
			return nil, errors.New("reservation was not durable before fake dispatch")
		}
		return []byte(`{"status":"incomplete","incomplete_details":{"reason":"max_output_tokens"},"usage":{"input_tokens":125,"output_tokens":25}}`), nil
	}
	outcome, err := Run(ctx, store, "incomplete", 1_000_000, at, exchange)
	if err != nil {
		t.Fatal(err)
	}
	if outcome.Disposition != DispositionPending || outcome.DispatchCount != 1 || !outcome.UsageKnown || outcome.ProposalReturned || calls != 1 {
		t.Fatalf("incomplete outcome=%+v calls=%d", outcome, calls)
	}
	reservation, err := store.Reservation(ctx, "incomplete")
	if err != nil {
		t.Fatal(err)
	}
	snapshot, err := store.Snapshot(ctx, at)
	if err != nil {
		t.Fatal(err)
	}
	if reservation.Status != "reserved" || reservation.ActualMicroUSD != nil ||
		snapshot.MonthlySpentMicroUSD != 0 || snapshot.MonthlyHeldMicroUSD != 1_000_000 ||
		snapshot.CampaignSpentMicroUSD != 0 || snapshot.CampaignHeldMicroUSD != 1_000_000 {
		t.Fatalf("incomplete retained liability=%+v snapshot=%+v", reservation, snapshot)
	}
	if _, err := Run(ctx, store, "incomplete", 1_000_000, at, func(context.Context) ([]byte, error) {
		calls++
		return nil, nil
	}); !errors.Is(err, ErrReservationAlreadyExists) {
		t.Fatalf("duplicate attempt error=%v", err)
	}
	if calls != 1 {
		t.Fatalf("duplicate attempt dispatched again: calls=%d", calls)
	}
	newIDCalls := 0
	if _, err := Run(ctx, store, "different-incomplete-attempt", 1_000_001, at, func(context.Context) ([]byte, error) {
		newIDCalls++
		return nil, nil
	}); !errors.Is(err, ErrCampaignCapExceeded) {
		t.Fatalf("fresh ID exceeded held campaign capacity: error=%v", err)
	}
	finalSnapshot, err := store.Snapshot(ctx, at)
	if err != nil {
		t.Fatal(err)
	}
	if calls != 1 || newIDCalls != 0 || finalSnapshot.CampaignSpentMicroUSD != 0 || finalSnapshot.CampaignHeldMicroUSD != 1_000_000 ||
		finalSnapshot.MonthlySpentMicroUSD != 0 || finalSnapshot.MonthlyHeldMicroUSD != 1_000_000 {
		t.Fatalf("fresh-ID denial changed accounting: calls=%d newIDCalls=%d snapshot=%+v", calls, newIDCalls, finalSnapshot)
	}
}

func TestCompletedResponseSettlesPairedControl(t *testing.T) {
	ctx := context.Background()
	at := time.Date(2026, time.December, 14, 12, 0, 0, 0, time.UTC)
	store := newRunnerStore(t)
	calls := 0
	outcome, err := Run(ctx, store, "completed", 1_000_000, at, func(context.Context) ([]byte, error) {
		calls++
		return []byte(`{"status":"completed","incomplete_details":null,"usage":{"input_tokens":125,"output_tokens":25}}`), nil
	})
	if err != nil {
		t.Fatal(err)
	}
	reservation, err := store.Reservation(ctx, "completed")
	if err != nil {
		t.Fatal(err)
	}
	snapshot, err := store.Snapshot(ctx, at)
	if err != nil {
		t.Fatal(err)
	}
	if outcome.Disposition != DispositionSettled || outcome.DispatchCount != 1 || !outcome.UsageKnown || outcome.ProposalReturned || calls != 1 ||
		reservation.Status != "settled" || reservation.ActualMicroUSD == nil || *reservation.ActualMicroUSD != 150 ||
		snapshot.MonthlySpentMicroUSD != 150 || snapshot.MonthlyHeldMicroUSD != 0 || snapshot.CampaignSpentMicroUSD != 150 || snapshot.CampaignHeldMicroUSD != 0 {
		t.Fatalf("completed control outcome=%+v reservation=%+v snapshot=%+v calls=%d", outcome, reservation, snapshot, calls)
	}
}

func TestCompletedStatusWithIncompleteReasonRetainsHold(t *testing.T) {
	ctx := context.Background()
	at := time.Date(2026, time.December, 14, 12, 0, 0, 0, time.UTC)
	store := newRunnerStore(t)
	calls := 0
	outcome, err := Run(ctx, store, "contradictory-status", 500_000, at, func(context.Context) ([]byte, error) {
		calls++
		return []byte(`{"status":"completed","incomplete_details":{"reason":"max_output_tokens"},"usage":{"input_tokens":125,"output_tokens":25}}`), nil
	})
	if err != nil {
		t.Fatal(err)
	}
	reservation, err := store.Reservation(ctx, "contradictory-status")
	if err != nil {
		t.Fatal(err)
	}
	snapshot, err := store.Snapshot(ctx, at)
	if err != nil {
		t.Fatal(err)
	}
	if outcome.Disposition != DispositionPending || outcome.DispatchCount != 1 || !outcome.UsageKnown || outcome.ProposalReturned || calls != 1 ||
		reservation.Status != "reserved" || reservation.ActualMicroUSD != nil || snapshot.MonthlySpentMicroUSD != 0 || snapshot.MonthlyHeldMicroUSD != 500_000 {
		t.Fatalf("contradictory status outcome=%+v reservation=%+v snapshot=%+v calls=%d", outcome, reservation, snapshot, calls)
	}
}

func TestExchangeFailureRetainsUnknownReservation(t *testing.T) {
	ctx := context.Background()
	at := time.Date(2026, time.December, 14, 12, 0, 0, 0, time.UTC)
	store := newRunnerStore(t)
	calls := 0
	outcome, err := Run(ctx, store, "exchange-failed", 500_000, at, func(context.Context) ([]byte, error) {
		calls++
		return nil, errors.New("synthetic transport failure with private detail")
	})
	if err != ErrReconciliationPending {
		t.Fatalf("transport failure error=%v, want pending reconciliation", err)
	}
	reservation, err := store.Reservation(ctx, "exchange-failed")
	if err != nil {
		t.Fatal(err)
	}
	snapshot, err := store.Snapshot(ctx, at)
	if err != nil {
		t.Fatal(err)
	}
	if outcome.Disposition != DispositionPending || outcome.DispatchCount != 1 || outcome.UsageKnown || outcome.ProposalReturned || calls != 1 ||
		reservation.Status != "reserved" || reservation.ActualMicroUSD != nil || snapshot.MonthlySpentMicroUSD != 0 || snapshot.MonthlyHeldMicroUSD != 500_000 {
		t.Fatalf("unknown outcome=%+v reservation=%+v snapshot=%+v calls=%d", outcome, reservation, snapshot, calls)
	}
}

func TestKnownUsageAboveReservationRetainsLiability(t *testing.T) {
	ctx := context.Background()
	at := time.Date(2026, time.December, 14, 12, 0, 0, 0, time.UTC)
	store := newRunnerStore(t)
	calls := 0
	outcome, err := Run(ctx, store, "over-reservation", 100, at, func(context.Context) ([]byte, error) {
		calls++
		return []byte(`{"status":"completed","usage":{"input_tokens":101,"output_tokens":0}}`), nil
	})
	if err != nil {
		t.Fatal(err)
	}
	reservation, err := store.Reservation(ctx, "over-reservation")
	if err != nil {
		t.Fatal(err)
	}
	snapshot, err := store.Snapshot(ctx, at)
	if err != nil {
		t.Fatal(err)
	}
	if outcome.Disposition != DispositionPending || !outcome.UsageKnown || calls != 1 ||
		reservation.Status != "reserved" || reservation.ActualMicroUSD != nil || snapshot.MonthlySpentMicroUSD != 0 || snapshot.MonthlyHeldMicroUSD != 100 {
		t.Fatalf("over-reservation liability=%+v reservation=%+v snapshot=%+v calls=%d", outcome, reservation, snapshot, calls)
	}
}

func TestAmbiguousAccountingFieldsRetainHoldWithoutRelease(t *testing.T) {
	ctx := context.Background()
	at := time.Date(2026, time.December, 14, 12, 0, 0, 0, time.UTC)
	for _, test := range []struct {
		name       string
		body       string
		usageKnown bool
	}{
		{
			name: "duplicate token count",
			body: `{"status":"completed","usage":{"input_tokens":2000001,"input_tokens":1,"output_tokens":0}}`,
		},
		{
			name: "case-folded token count",
			body: `{"status":"completed","usage":{"input_tokens":2000001,"INPUT_TOKENS":1,"output_tokens":0}}`,
		},
		{
			name: "case-folded output count",
			body: `{"status":"completed","usage":{"input_tokens":1,"output_tokens":2000001,"OUTPUT_TOKENS":0}}`,
		},
		{
			name: "duplicate status",
			body: `{"status":"incomplete","status":"completed","usage":{"input_tokens":1,"output_tokens":0}}`,
		},
		{
			name: "duplicate usage object",
			body: `{"status":"completed","usage":{"input_tokens":2000001,"output_tokens":0},"usage":{"input_tokens":1,"output_tokens":0}}`,
		},
		{
			name: "case-folded usage object",
			body: `{"status":"completed","usage":{"input_tokens":2000001,"output_tokens":0},"USAGE":{"input_tokens":1,"output_tokens":0}}`,
		},
		{
			name: "conflicting total tokens",
			body: `{"status":"completed","usage":{"input_tokens":1,"output_tokens":0,"total_tokens":2000001}}`,
		},
		{
			name: "top-level error",
			body: `{"status":"completed","error":{"message":"rejected"},"usage":{"input_tokens":1,"output_tokens":0}}`,
		},
		{
			name:       "null incomplete reason object",
			body:       `{"status":"completed","incomplete_details":{"reason":null},"usage":{"input_tokens":1,"output_tokens":0}}`,
			usageKnown: true,
		},
		{
			name:       "empty incomplete details object",
			body:       `{"status":"completed","incomplete_details":{},"usage":{"input_tokens":1,"output_tokens":0}}`,
			usageKnown: true,
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			store := newRunnerStore(t)
			calls := 0
			outcome, err := Run(ctx, store, "ambiguous", 500_000, at, func(context.Context) ([]byte, error) {
				calls++
				return []byte(test.body), nil
			})
			if test.usageKnown {
				if err != nil {
					t.Fatal(err)
				}
			} else if err != ErrReconciliationPending {
				t.Fatalf("ambiguous response error=%v, want pending reconciliation", err)
			}
			reservation, err := store.Reservation(ctx, "ambiguous")
			if err != nil {
				t.Fatal(err)
			}
			snapshot, err := store.Snapshot(ctx, at)
			if err != nil {
				t.Fatal(err)
			}
			if outcome.Disposition != DispositionPending || outcome.DispatchCount != 1 || outcome.UsageKnown != test.usageKnown || outcome.ProposalReturned || calls != 1 ||
				reservation.Status != "reserved" || reservation.ActualMicroUSD != nil || snapshot.MonthlySpentMicroUSD != 0 || snapshot.MonthlyHeldMicroUSD != 500_000 ||
				snapshot.CampaignSpentMicroUSD != 0 || snapshot.CampaignHeldMicroUSD != 500_000 {
				t.Fatalf("ambiguous outcome=%+v reservation=%+v snapshot=%+v calls=%d", outcome, reservation, snapshot, calls)
			}
		})
	}
}
