//go:build legacy_parked

package aismoke

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/url"
	"path/filepath"
	"strings"
	"time"

	_ "modernc.org/sqlite"
)

const (
	CampaignCapMicroUSD int64 = 2_000_000
	MonthlyCapMicroUSD  int64 = 90_000_000
)

var (
	ErrCampaignCapExceeded      = errors.New("synthetic campaign cap exceeded")
	ErrMonthlyCapExceeded       = errors.New("synthetic monthly cap exceeded")
	ErrReservationAlreadyExists = errors.New("synthetic reservation already exists")
	ErrReservationNotFound      = errors.New("synthetic reservation not found")
	ErrReservationNotPending    = errors.New("synthetic reservation is not pending")
	ErrUsageExceedsReservation  = errors.New("synthetic usage exceeds reservation")
)

type Store struct {
	db *sql.DB
}

type Reservation struct {
	ID               string
	Month            string
	ReservedMicroUSD int64
	Status           string
	ActualMicroUSD   *int64
}

type Snapshot struct {
	Month                 string
	MonthlySpentMicroUSD  int64
	MonthlyHeldMicroUSD   int64
	CampaignSpentMicroUSD int64
	CampaignHeldMicroUSD  int64
}

func OpenStore(path string) (*Store, error) {
	dsn, err := sqliteURIForPath(path)
	if err != nil {
		return nil, err
	}
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, fmt.Errorf("open synthetic ledger: %w", err)
	}
	db.SetMaxOpenConns(1)
	if err := db.Ping(); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("ping synthetic ledger: %w", err)
	}
	if _, err := db.Exec(`PRAGMA busy_timeout = 5000`); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("configure synthetic ledger: %w", err)
	}
	store := &Store{db: db}
	if err := store.migrate(); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("initialize synthetic ledger: %w", err)
	}
	return store, nil
}

func sqliteURIForPath(path string) (string, error) {
	if strings.TrimSpace(path) == "" {
		return "", errors.New("synthetic ledger path is required")
	}
	absolute, err := filepath.Abs(path)
	if err != nil {
		return "", fmt.Errorf("resolve synthetic ledger path: %w", err)
	}
	uri := url.URL{Scheme: "file", Path: filepath.ToSlash(absolute), RawQuery: "mode=rwc"}
	return uri.String(), nil
}

func (s *Store) migrate() error {
	_, err := s.db.Exec(`
		CREATE TABLE IF NOT EXISTS smoke_monthly_budget (
			month TEXT PRIMARY KEY,
			spent_microusd INTEGER NOT NULL CHECK (spent_microusd >= 0),
			held_microusd INTEGER NOT NULL CHECK (held_microusd >= 0)
		);
		CREATE TABLE IF NOT EXISTS smoke_campaign_budget (
			singleton INTEGER PRIMARY KEY CHECK (singleton = 1),
			spent_microusd INTEGER NOT NULL CHECK (spent_microusd >= 0),
			held_microusd INTEGER NOT NULL CHECK (held_microusd >= 0)
		);
		CREATE TABLE IF NOT EXISTS smoke_reservations (
			reservation_id TEXT PRIMARY KEY,
			month TEXT NOT NULL,
			reserved_microusd INTEGER NOT NULL CHECK (reserved_microusd > 0),
			status TEXT NOT NULL CHECK (status IN ('reserved', 'settled')),
			actual_microusd INTEGER,
			CHECK ((status = 'reserved' AND actual_microusd IS NULL) OR
			       (status = 'settled' AND actual_microusd IS NOT NULL))
		);`)
	return err
}

func (s *Store) Reserve(ctx context.Context, id string, amountMicroUSD int64, at time.Time) error {
	if s == nil || s.db == nil || strings.TrimSpace(id) == "" || strings.TrimSpace(id) != id || at.IsZero() || amountMicroUSD <= 0 {
		return errors.New("invalid synthetic reservation")
	}
	if amountMicroUSD > CampaignCapMicroUSD {
		return ErrCampaignCapExceeded
	}
	if amountMicroUSD > MonthlyCapMicroUSD {
		return ErrMonthlyCapExceeded
	}
	month := at.UTC().Format("2006-01")
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin synthetic reservation: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	var existing string
	err = tx.QueryRowContext(ctx, `SELECT reservation_id FROM smoke_reservations WHERE reservation_id = ?`, id).Scan(&existing)
	if err == nil {
		return ErrReservationAlreadyExists
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return fmt.Errorf("check synthetic reservation identity: %w", err)
	}

	if _, err := tx.ExecContext(ctx, `INSERT INTO smoke_monthly_budget(month, spent_microusd, held_microusd)
		VALUES (?, 0, 0) ON CONFLICT(month) DO NOTHING`, month); err != nil {
		return fmt.Errorf("initialize synthetic month: %w", err)
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO smoke_campaign_budget(singleton, spent_microusd, held_microusd)
		VALUES (1, 0, 0) ON CONFLICT(singleton) DO NOTHING`); err != nil {
		return fmt.Errorf("initialize synthetic campaign: %w", err)
	}

	result, err := tx.ExecContext(ctx, `UPDATE smoke_campaign_budget
		SET held_microusd = held_microusd + ?
		WHERE singleton = 1
		  AND spent_microusd <= ?
		  AND held_microusd <= ? - spent_microusd
		  AND ? <= ? - spent_microusd - held_microusd`,
		amountMicroUSD, CampaignCapMicroUSD, CampaignCapMicroUSD, amountMicroUSD, CampaignCapMicroUSD)
	if err != nil {
		return fmt.Errorf("admit synthetic campaign reservation: %w", err)
	}
	if affected, err := result.RowsAffected(); err != nil {
		return fmt.Errorf("inspect synthetic campaign admission: %w", err)
	} else if affected != 1 {
		return ErrCampaignCapExceeded
	}

	result, err = tx.ExecContext(ctx, `UPDATE smoke_monthly_budget
		SET held_microusd = held_microusd + ?
		WHERE month = ?
		  AND spent_microusd <= ?
		  AND held_microusd <= ? - spent_microusd
		  AND ? <= ? - spent_microusd - held_microusd`,
		amountMicroUSD, month, MonthlyCapMicroUSD, MonthlyCapMicroUSD, amountMicroUSD, MonthlyCapMicroUSD)
	if err != nil {
		return fmt.Errorf("admit synthetic monthly reservation: %w", err)
	}
	if affected, err := result.RowsAffected(); err != nil {
		return fmt.Errorf("inspect synthetic monthly admission: %w", err)
	} else if affected != 1 {
		return ErrMonthlyCapExceeded
	}

	if _, err := tx.ExecContext(ctx, `INSERT INTO smoke_reservations
		(reservation_id, month, reserved_microusd, status, actual_microusd)
		VALUES (?, ?, ?, 'reserved', NULL)`, id, month, amountMicroUSD); err != nil {
		return fmt.Errorf("persist synthetic reservation: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit synthetic reservation: %w", err)
	}
	return nil
}

func (s *Store) Settle(ctx context.Context, id string, actualMicroUSD int64) error {
	if s == nil || s.db == nil || id == "" || actualMicroUSD < 0 {
		return errors.New("invalid synthetic settlement")
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin synthetic settlement: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	var month, status string
	var reserved int64
	if err := tx.QueryRowContext(ctx, `SELECT month, reserved_microusd, status
		FROM smoke_reservations WHERE reservation_id = ?`, id).Scan(&month, &reserved, &status); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return ErrReservationNotFound
		}
		return fmt.Errorf("read synthetic reservation: %w", err)
	}
	if status != "reserved" {
		return ErrReservationNotPending
	}
	if actualMicroUSD > reserved {
		return ErrUsageExceedsReservation
	}

	result, err := tx.ExecContext(ctx, `UPDATE smoke_campaign_budget
		SET spent_microusd = spent_microusd + ?, held_microusd = held_microusd - ?
		WHERE singleton = 1 AND held_microusd >= ?
		  AND spent_microusd <= ? AND ? <= ? - spent_microusd`,
		actualMicroUSD, reserved, reserved, CampaignCapMicroUSD, actualMicroUSD, CampaignCapMicroUSD)
	if err != nil {
		return fmt.Errorf("settle synthetic campaign: %w", err)
	}
	if affected, err := result.RowsAffected(); err != nil {
		return fmt.Errorf("inspect synthetic campaign settlement: %w", err)
	} else if affected != 1 {
		return ErrReservationNotPending
	}
	result, err = tx.ExecContext(ctx, `UPDATE smoke_monthly_budget
		SET spent_microusd = spent_microusd + ?, held_microusd = held_microusd - ?
		WHERE month = ? AND held_microusd >= ?
		  AND spent_microusd <= ? AND ? <= ? - spent_microusd`,
		actualMicroUSD, reserved, month, reserved, MonthlyCapMicroUSD, actualMicroUSD, MonthlyCapMicroUSD)
	if err != nil {
		return fmt.Errorf("settle synthetic month: %w", err)
	}
	if affected, err := result.RowsAffected(); err != nil {
		return fmt.Errorf("inspect synthetic monthly settlement: %w", err)
	} else if affected != 1 {
		return ErrReservationNotPending
	}
	result, err = tx.ExecContext(ctx, `UPDATE smoke_reservations
		SET status = 'settled', actual_microusd = ?
		WHERE reservation_id = ? AND status = 'reserved'`, actualMicroUSD, id)
	if err != nil {
		return fmt.Errorf("settle synthetic reservation: %w", err)
	}
	if affected, err := result.RowsAffected(); err != nil {
		return fmt.Errorf("inspect synthetic reservation settlement: %w", err)
	} else if affected != 1 {
		return ErrReservationNotPending
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit synthetic settlement: %w", err)
	}
	return nil
}

func (s *Store) Snapshot(ctx context.Context, at time.Time) (Snapshot, error) {
	if s == nil || s.db == nil || at.IsZero() {
		return Snapshot{}, errors.New("invalid synthetic snapshot time")
	}
	month := at.UTC().Format("2006-01")
	snapshot := Snapshot{Month: month}
	err := s.db.QueryRowContext(ctx, `SELECT spent_microusd, held_microusd
		FROM smoke_monthly_budget WHERE month = ?`, month).Scan(&snapshot.MonthlySpentMicroUSD, &snapshot.MonthlyHeldMicroUSD)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return Snapshot{}, fmt.Errorf("read synthetic monthly snapshot: %w", err)
	}
	err = s.db.QueryRowContext(ctx, `SELECT spent_microusd, held_microusd
		FROM smoke_campaign_budget WHERE singleton = 1`).Scan(&snapshot.CampaignSpentMicroUSD, &snapshot.CampaignHeldMicroUSD)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return Snapshot{}, fmt.Errorf("read synthetic campaign snapshot: %w", err)
	}
	return snapshot, nil
}

func (s *Store) Reservation(ctx context.Context, id string) (Reservation, error) {
	if s == nil || s.db == nil || id == "" {
		return Reservation{}, errors.New("invalid synthetic reservation lookup")
	}
	var reservation Reservation
	var actual sql.NullInt64
	err := s.db.QueryRowContext(ctx, `SELECT reservation_id, month, reserved_microusd, status, actual_microusd
		FROM smoke_reservations WHERE reservation_id = ?`, id).Scan(
		&reservation.ID, &reservation.Month, &reservation.ReservedMicroUSD, &reservation.Status, &actual)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return Reservation{}, ErrReservationNotFound
		}
		return Reservation{}, fmt.Errorf("read synthetic reservation: %w", err)
	}
	if actual.Valid {
		reservation.ActualMicroUSD = &actual.Int64
	}
	return reservation, nil
}

func (s *Store) Close() error {
	if s == nil || s.db == nil {
		return nil
	}
	return s.db.Close()
}
