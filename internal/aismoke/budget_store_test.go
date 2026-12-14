package aismoke

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
	"time"
)

func openTestStore(t *testing.T) (*Store, string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "smoke.sqlite")
	store, err := OpenStore(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := store.Close(); err != nil {
			t.Errorf("close synthetic store: %v", err)
		}
	})
	return store, path
}

func TestCampaignCapIndependentOfMonthlyLimit(t *testing.T) {
	ctx := context.Background()
	at := time.Date(2026, time.December, 14, 12, 0, 0, 0, time.UTC)
	store, _ := openTestStore(t)
	if err := store.Reserve(ctx, "exact-two-dollar", CampaignCapMicroUSD, at); err != nil {
		t.Fatalf("reserve exact campaign cap: %v", err)
	}
	snapshot, err := store.Snapshot(ctx, at)
	if err != nil {
		t.Fatal(err)
	}
	if snapshot.MonthlySpentMicroUSD != 0 || snapshot.MonthlyHeldMicroUSD != CampaignCapMicroUSD ||
		snapshot.CampaignSpentMicroUSD != 0 || snapshot.CampaignHeldMicroUSD != CampaignCapMicroUSD {
		t.Fatalf("pre-dispatch accounting=%+v", snapshot)
	}
	if err := store.Settle(ctx, "exact-two-dollar", CampaignCapMicroUSD); err != nil {
		t.Fatalf("settle exact campaign cap: %v", err)
	}
	if err := store.Reserve(ctx, "over-campaign-cap", 1, at); !errors.Is(err, ErrCampaignCapExceeded) {
		t.Fatalf("reserve beyond campaign cap error=%v, want campaign-cap denial", err)
	}
	snapshot, err = store.Snapshot(ctx, at)
	if err != nil {
		t.Fatal(err)
	}
	if snapshot.MonthlySpentMicroUSD != CampaignCapMicroUSD || snapshot.MonthlySpentMicroUSD >= MonthlyCapMicroUSD ||
		snapshot.MonthlyHeldMicroUSD != 0 || snapshot.CampaignSpentMicroUSD != CampaignCapMicroUSD || snapshot.CampaignHeldMicroUSD != 0 {
		t.Fatalf("post-cap accounting=%+v", snapshot)
	}
	if _, err := store.Reservation(ctx, "over-campaign-cap"); !errors.Is(err, ErrReservationNotFound) {
		t.Fatalf("denied reservation lookup error=%v, want no reservation", err)
	}
}

func TestReservedUnknownLiabilitySurvivesStoreReopen(t *testing.T) {
	ctx := context.Background()
	at := time.Date(2026, time.December, 14, 12, 0, 0, 0, time.UTC)
	path := filepath.Join(t.TempDir(), "smoke.sqlite")
	store, err := OpenStore(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Reserve(ctx, "unknown-liability", 750_000, at); err != nil {
		t.Fatal(err)
	}
	if err := store.Close(); err != nil {
		t.Fatal(err)
	}
	store, err = OpenStore(path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := store.Close(); err != nil {
			t.Errorf("close reopened synthetic store: %v", err)
		}
	}()
	snapshot, err := store.Snapshot(ctx, at)
	if err != nil {
		t.Fatal(err)
	}
	if snapshot.MonthlySpentMicroUSD != 0 || snapshot.MonthlyHeldMicroUSD != 750_000 ||
		snapshot.CampaignSpentMicroUSD != 0 || snapshot.CampaignHeldMicroUSD != 750_000 {
		t.Fatalf("reopened unknown liability=%+v", snapshot)
	}
	if err := store.Reserve(ctx, "unknown-liability", 1, at); !errors.Is(err, ErrReservationAlreadyExists) {
		t.Fatalf("duplicate reservation error=%v, want duplicate denial", err)
	}
}

func TestSettlementCannotInventOverReservationUsage(t *testing.T) {
	ctx := context.Background()
	at := time.Date(2026, time.December, 14, 12, 0, 0, 0, time.UTC)
	store, _ := openTestStore(t)
	if err := store.Reserve(ctx, "over-reservation", 100, at); err != nil {
		t.Fatal(err)
	}
	if err := store.Settle(ctx, "over-reservation", 101); !errors.Is(err, ErrUsageExceedsReservation) {
		t.Fatalf("oversized settlement error=%v", err)
	}
	reservation, err := store.Reservation(ctx, "over-reservation")
	if err != nil {
		t.Fatal(err)
	}
	snapshot, err := store.Snapshot(ctx, at)
	if err != nil {
		t.Fatal(err)
	}
	if reservation.Status != "reserved" || reservation.ActualMicroUSD != nil ||
		snapshot.MonthlySpentMicroUSD != 0 || snapshot.MonthlyHeldMicroUSD != 100 {
		t.Fatalf("over-reservation liability state=%+v snapshot=%+v", reservation, snapshot)
	}
}
