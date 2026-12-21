package store

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"gelt/internal/money"
)

func mustFleet(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}
func openFleet(t *testing.T, path string) *FleetStore {
	t.Helper()
	s, err := OpenFleetStore(path)
	mustFleet(t, err)
	t.Cleanup(func() {
		if err := s.Close(); err != nil {
			t.Error(err)
		}
	})
	return s
}
func fixtureStep(t *testing.T, s *FleetStore, id string) BarStep {
	t.Helper()
	when := time.Date(2026, 1, 2, 0, 0, 0, 0, time.UTC)
	mustFleet(t, s.RegisterStrategy(t.Context(), Strategy{id, "digest", "BTC/USD", "daily", "shadow", "{}", when}))
	initial := money.MustParse("99999999.123456789")
	qty := money.MustParse("0.000207247")
	return BarStep{
		Bar:   MarketBar{"BTC/USD", "1d", when, money.Int(10), money.Int(11), money.Int(9), money.Int(10), money.Int(5), "fixture"},
		Book:  VirtualBook{StrategyID: id, Mode: "shadow", Cash: initial.Sub(qty.Mul(money.Int(10))), Qty: qty, Basis: qty.Mul(money.Int(10)), Equity: initial, PeakEquity: initial, LastBar: when, Freshness: "fresh"},
		Fills: []FleetFill{{ID: "f", Side: "buy", Qty: qty, Price: money.Int(10)}}, Regime: "flat", Initial: &initial,
	}
}
func snapshot(t *testing.T, s *FleetStore) string {
	t.Helper()
	var out bytes.Buffer
	mustFleet(t, s.ExportJSONL(t.Context(), &out))
	return out.String()
}

func TestFleetMigrationAndRestart(t *testing.T) {
	ctx := t.Context()
	path := filepath.Join(t.TempDir(), "fleet.db")
	s := openFleet(t, path)
	step := fixtureStep(t, s, "one")
	mustFleet(t, s.ApplyBarStep(ctx, step))
	mustFleet(t, s.Close())
	s = openFleet(t, path)
	s.db.SetMaxIdleConns(0)
	for query, want := range map[string]string{
		"PRAGMA journal_mode": "wal", "PRAGMA foreign_keys": "1", "PRAGMA busy_timeout": "5000", "PRAGMA synchronous": "1",
		"SELECT count(*) FROM schema_migrations WHERE version=1": "1",
		"SELECT typeof(equity)||':'||equity FROM virtual_books":  "text:99999999.123456789",
		"SELECT typeof(qty)||':'||qty FROM fills":                "text:0.000207247",
	} {
		var got string
		mustFleet(t, s.db.QueryRow(query).Scan(&got))
		if got != want {
			t.Fatalf("%s = %q", query, got)
		}
	}
	if s.db.Stats().MaxOpenConnections != 1 {
		t.Fatal("unserialized database")
	}
	mustFleet(t, s.VerifyIntegrity(ctx))
	v, err := s.Book(ctx, "one")
	mustFleet(t, err)
	if v != step.Book {
		t.Fatalf("book changed: %+v", v)
	}
	_, err = s.db.Exec("INSERT INTO schema_migrations VALUES(2,'future')")
	mustFleet(t, err)
	mustFleet(t, s.Close())
	if _, err = OpenFleetStore(path); !errors.Is(err, errUnsupportedSchemaVersion) {
		t.Fatalf("future schema: %v", err)
	}
}

func TestFleetAtomicReplay(t *testing.T) {
	ctx := t.Context()
	s := openFleet(t, filepath.Join(t.TempDir(), "fleet.db"))
	a, b := fixtureStep(t, s, "one"), fixtureStep(t, s, "two")
	mustFleet(t, s.ApplyBarStep(ctx, a))
	mustFleet(t, s.ApplyBarStep(ctx, b))
	receipt := LifecycleReceipt{"key", 1, a.Bar.Timestamp, "one", "start", "shadow", "digest", "new", "{}"}
	mustFleet(t, s.AppendReceipt(ctx, receipt))
	if err := s.AppendReceipt(ctx, receipt); !errors.Is(err, ErrDuplicate) {
		t.Fatal(err)
	}
	receipt.ToStage = "other"
	if err := s.AppendReceipt(ctx, receipt); !errors.Is(err, ErrConflict) {
		t.Fatal(err)
	}
	before := snapshot(t, s)
	if err := s.ApplyBarStep(ctx, a); !errors.Is(err, ErrDuplicate) {
		t.Fatal(err)
	}
	bad := a
	bad.Book.Mode = "different"
	if err := s.ApplyBarStep(ctx, bad); !errors.Is(err, ErrConflict) {
		t.Fatal(err)
	}
	bad = a
	bad.Fills = nil
	if err := s.ApplyBarStep(ctx, bad); !errors.Is(err, ErrConflict) {
		t.Fatal(err)
	}
	bad = a
	bad.Bar.Timestamp = a.Bar.Timestamp.Add(24 * time.Hour)
	bad.Book.LastBar = bad.Bar.Timestamp
	if err := s.ApplyBarStep(ctx, bad); !errors.Is(err, ErrConflict) {
		t.Fatal(err)
	}
	bad.Fills = []FleetFill{{ID: "new", Side: "buy", Price: money.Int(10), Qty: money.Int(-1)}}
	if err := s.ApplyBarStep(ctx, bad); err == nil {
		t.Fatal("negative fill")
	}
	bad.Fills[0].Qty = money.Int(1)
	bad.Book.Cash = money.Int(0)
	if err := s.ApplyBarStep(ctx, bad); err == nil || !strings.Contains(err.Error(), "conservation") {
		t.Fatalf("expected conservation failure: %v", err)
	}
	bad.Book.Cash = a.Book.Cash
	bad.Book.Drawdown = money.Int(50).Quo(money.Int(3))
	if err := s.ApplyBarStep(ctx, bad); err == nil {
		t.Fatal("stored recurring quotient")
	}
	if snapshot(t, s) != before {
		t.Fatal("failed or duplicate transaction changed state")
	}
	next := a
	next.Bar.Timestamp = bad.Bar.Timestamp
	next.Book.LastBar = next.Bar.Timestamp
	next.Fills = nil
	mustFleet(t, s.ApplyBarStep(ctx, next))
	if err := s.ApplyBarStep(ctx, a); !errors.Is(err, ErrDuplicate) {
		t.Fatal(err)
	}
	before = snapshot(t, s)
	bad = a
	bad.Book.Basis = bad.Book.Basis.Add(money.Int(1))
	if err := s.ApplyBarStep(ctx, bad); err == nil || !strings.Contains(err.Error(), "conservation") {
		t.Errorf("historical replay skipped conservation: %v", err)
	}
	bad = a
	bad.Book.Fees = money.Int(50).Quo(money.Int(3))
	if err := s.ApplyBarStep(ctx, bad); err == nil || errors.Is(err, ErrDuplicate) {
		t.Errorf("historical replay skipped decimal validation: %v", err)
	}
	bad = next
	wrongInitial := next.Initial.Add(money.Int(1))
	bad.Initial = &wrongInitial
	if err := s.ApplyBarStep(ctx, bad); err == nil || !strings.Contains(err.Error(), "conservation") {
		t.Errorf("latest replay skipped conservation: %v", err)
	}
	if snapshot(t, s) != before {
		t.Fatal("invalid replay changed ledger")
	}
	got, err := s.Book(ctx, "one")
	mustFleet(t, err)
	if got != next.Book {
		t.Fatal("historical replay changed current book")
	}
}

func TestFleetJSONL(t *testing.T) {
	ctx := t.Context()
	s := openFleet(t, filepath.Join(t.TempDir(), "fleet.db"))
	a := fixtureStep(t, s, "one")
	mustFleet(t, s.ApplyBarStep(ctx, a))
	mustFleet(t, s.AppendReceipt(ctx, LifecycleReceipt{"key", 1, a.Bar.Timestamp, "one", "start", "shadow", "digest", "new", "{}"}))
	mustFleet(t, s.AppendAlert(ctx, FleetAlert{"id", a.Bar.Timestamp, "event", "warning", "", "test", "observe"}))
	original := snapshot(t, s)
	ratio := strings.ReplaceAll(original, `"0.000207247"`, `"207247/1000000000"`)
	if ratio == original {
		t.Fatal("quantity missing")
	}
	dest := openFleet(t, filepath.Join(t.TempDir(), "copy.db"))
	bad := []byte(strings.Replace(ratio, `"price":"10"`, `"price":"50/3"`, 1))
	saved := bytes.Clone(bad)
	if err := dest.ImportJSONL(ctx, bytes.NewReader(bad)); err == nil || !strings.Contains(err.Error(), "exact decimal") {
		t.Fatalf("recurring ratio: %v", err)
	}
	if !bytes.Equal(bad, saved) || snapshot(t, dest) != "" {
		t.Fatal("refusal mutated source or destination")
	}
	for range 2 {
		mustFleet(t, dest.ImportJSONL(ctx, strings.NewReader(ratio)))
		if snapshot(t, dest) != original {
			t.Fatal("round trip differs")
		}
	}
}

func TestFleetWALSnapshot(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	path := filepath.Join(t.TempDir(), "fleet.db")
	s := openFleet(t, path)
	reader := openFleet(t, path)
	step := fixtureStep(t, s, "id")
	tx, err := reader.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	mustFleet(t, err)
	defer func() { _ = tx.Rollback() }()
	count := func() {
		var n int
		mustFleet(t, tx.QueryRowContext(ctx, "SELECT count(*) FROM virtual_books").Scan(&n))
		if n != 0 {
			t.Fatal("torn read")
		}
	}
	count()
	done := make(chan error, 1)
	go func() { done <- s.ApplyBarStep(ctx, step) }()
	mustFleet(t, <-done)
	count()
	mustFleet(t, tx.Commit())
	_, err = reader.Book(ctx, "id")
	mustFleet(t, err)
}

func TestFleetRejectsRealAffinityBeforeWAL(t *testing.T) {
	path := filepath.Join(t.TempDir(), "incompatible.db")
	db, err := sql.Open("sqlite", path)
	mustFleet(t, err)
	defer func() { _ = db.Close() }()
	_, err = db.Exec(strings.Replace(fleetV1, "cash TEXT", "cash REAL", 1))
	mustFleet(t, err)
	_, err = db.Exec("INSERT INTO schema_migrations VALUES(1,'existing')")
	mustFleet(t, err)
	if s, err := OpenFleetStore(path); err == nil {
		_ = s.Close()
		t.Fatal("accepted incompatible schema")
	}
	var mode string
	mustFleet(t, db.QueryRow("PRAGMA journal_mode").Scan(&mode))
	if mode != "delete" {
		t.Fatalf("changed journal mode to %s", mode)
	}
}
