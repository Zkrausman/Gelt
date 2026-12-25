//go:build legacy_parked

package aismoke

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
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

func TestOpenStoreEscapesQuestionMarkInPath(t *testing.T) {
	rootPath := t.TempDir()
	root, err := os.OpenRoot(rootPath)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := root.Close(); err != nil {
			t.Errorf("close sentinel root: %v", err)
		}
	})
	sentinelPath := filepath.Join(rootPath, "ledger")
	sentinelURI, err := sqliteURIForPath(sentinelPath)
	if err != nil {
		t.Fatal(err)
	}
	sentinel, err := sql.Open("sqlite", sentinelURI)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := sentinel.Exec(`CREATE TABLE sentinel (value TEXT NOT NULL)`); err != nil {
		t.Fatal(err)
	}
	if _, err := sentinel.Exec(`INSERT INTO sentinel(value) VALUES ('unchanged')`); err != nil {
		t.Fatal(err)
	}
	if err := sentinel.Close(); err != nil {
		t.Fatal(err)
	}
	readSentinel := func() []byte {
		t.Helper()
		file, err := root.Open("ledger")
		if err != nil {
			t.Fatal(err)
		}
		defer func() {
			if err := file.Close(); err != nil {
				t.Errorf("close sentinel file: %v", err)
			}
		}()
		content, err := io.ReadAll(file)
		if err != nil {
			t.Fatal(err)
		}
		return content
	}
	before := readSentinel()
	privateDir := filepath.Join(rootPath, "ledger?private")
	if err := os.Mkdir(privateDir, 0o700); err != nil {
		t.Fatal(err)
	}
	ledgerPath := filepath.Join(privateDir, "smoke.sqlite")
	uri, err := sqliteURIForPath(ledgerPath)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(uri, "%3F") {
		t.Fatalf("SQLite URI did not escape path query marker")
	}
	store, err := OpenStore(ledgerPath)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(ledgerPath); err != nil {
		t.Fatalf("intended ledger was not created: %v", err)
	}
	after := readSentinel()
	if !bytes.Equal(before, after) {
		t.Fatal("sibling sentinel database changed while opening question-mark path")
	}
}

func TestMonthlyLimitDenialRollsBackCampaignReservation(t *testing.T) {
	ctx := context.Background()
	at := time.Date(2026, time.December, 14, 12, 0, 0, 0, time.UTC)
	store, _ := openTestStore(t)
	month := at.UTC().Format("2006-01")
	if _, err := store.db.Exec(`INSERT INTO smoke_monthly_budget(month, spent_microusd, held_microusd)
		VALUES (?, ?, 0)`, month, MonthlyCapMicroUSD); err != nil {
		t.Fatal(err)
	}
	if err := store.Reserve(ctx, "over-monthly-cap", 1, at); !errors.Is(err, ErrMonthlyCapExceeded) {
		t.Fatalf("monthly cap error=%v", err)
	}
	snapshot, err := store.Snapshot(ctx, at)
	if err != nil {
		t.Fatal(err)
	}
	if snapshot.MonthlySpentMicroUSD != MonthlyCapMicroUSD || snapshot.MonthlyHeldMicroUSD != 0 ||
		snapshot.CampaignSpentMicroUSD != 0 || snapshot.CampaignHeldMicroUSD != 0 {
		t.Fatalf("monthly denial did not roll back campaign hold: %+v", snapshot)
	}
	if _, err := store.Reservation(ctx, "over-monthly-cap"); !errors.Is(err, ErrReservationNotFound) {
		t.Fatalf("denied monthly reservation lookup error=%v", err)
	}
}
