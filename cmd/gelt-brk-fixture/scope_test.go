package main

import (
	"database/sql"
	"path/filepath"
	"testing"
	"time"
)

// All three dates have independently frozen native-shaped synthetic inputs.
// No test below retries the earlier session or advances its expiry clock.
func sibling(t *testing.T, db *sql.DB, end time.Time) event {
	t.Helper()
	key := end.Format(time.DateOnly)
	r, err := freezeSession(db, key, sampleAt("100.01", end))
	if err != nil || r.Verdict != breakout {
		t.Fatal(err)
	}
	e := proposal(r)
	e.Key = key
	return e
}
func closeTrade(t *testing.T, db *sql.DB, e event) book {
	t.Helper()
	b := apply(t, db, dispatch(e, apply(t, db, e).Version))
	return apply(t, db, event{Kind: "report", Key: e.Key, Report: brokerReport(b, "canceled", 1)})
}
func TestNewMonthUnresolved(t *testing.T) {
	path := filepath.Join(t.TempDir(), "scope.sqlite")
	db, jan := prepared(t, path)
	feb := sibling(t, db, time.Date(2030, 2, 1, 0, 0, 0, 0, time.UTC))
	if jan.Order.ClientID == feb.Order.ClientID || jan.Scope.Month == feb.Scope.Month || !feb.Scope.fits(feb.At.UTC, micros(feb.MaximumNano)) {
		t.Fatal("bad February fixture")
	}
	b := closeTrade(t, db, jan)
	if !b.Terminal || b.Pending != 0 || b.ModelHeldMicroUSD == 0 || b.Expired {
		t.Fatal(b)
	}
	cold := store(t, path, false)
	reject(t, cold, feb)
	if got := current(t, db); got.ModelHeldMicroUSD != 1_000_000 || got.Expired || got.ClockFault {
		t.Fatal(got)
	}
	// Only settlement changes. The exact same eligible February request
	// then wins, proving that duplicate ID, expiry and order holds did not veto it.
	apply(t, db, usageReport(b, 1000))
	win := apply(t, cold, feb)
	if win.Order != feb.Order || win.ModelHeldMicroUSD != 1_000_000 {
		t.Fatal(win)
	}
}
func TestDistinctIntentContention(t *testing.T) {
	path := filepath.Join(t.TempDir(), "scope.sqlite")
	db, a := prepared(t, path)
	other := store(t, path, false)
	b := sibling(t, db, a.At.UTC.Truncate(day).Add(day))
	if a.Order.ClientID == b.Order.ClientID || a.Scope.Month != b.Scope.Month {
		t.Fatal("not distinct")
	}
	for _, e := range []*event{&a, &b} {
		e.Scope.Prior = localLimit - 1
		e.Scope.Outside = grossLimit - localLimit
		e.MaximumNano = 1
		if !e.Scope.fits(e.At.UTC, 1) {
			t.Fatal("not eligible alone")
		}
	}
	ready, start := make(chan struct{}, 2), make(chan struct{})
	result := make(chan book, 2)
	for i, e := range []event{a, b} {
		worker := []*sql.DB{db, other}[i]
		go func() { ready <- struct{}{}; <-start; got, _ := transition(worker, e); result <- got }()
	}
	<-ready
	<-ready
	close(start)
	winners := 0
	for range 2 {
		got := <-result
		if got.Order.ClientID != "" {
			winners++
			if got.ModelHeldMicroUSD != 1 || got.FakeDispatches != 0 || (got.Order != a.Order && got.Order != b.Order) {
				t.Fatal(got)
			}
		}
	}
	var n int
	if err := db.QueryRow("SELECT count(*) FROM history").Scan(&n); err != nil || winners != 1 || n != 1 {
		t.Fatal(winners, n, err)
	}
}
func TestDistinctSettledHeadroom(t *testing.T) {
	for _, charged := range []int64{0, 1} {
		db, a := prepared(t, ":memory:")
		b := sibling(t, db, a.At.UTC.Truncate(day).Add(day))
		for _, e := range []*event{&a, &b} {
			e.Scope.Prior = localLimit - 1
			e.Scope.Outside = grossLimit - localLimit
			e.MaximumNano = 1
		}
		first := closeTrade(t, db, a)
		apply(t, db, usageReport(first, charged))
		if charged == 1 {
			reject(t, db, b)
		} else {
			apply(t, db, b)
		}
	}
}

func TestSiblingExpiry(t *testing.T) {
	db, a := prepared(t, ":memory:")
	next := sibling(t, db, a.At.UTC.Truncate(day).Add(day))
	late := next
	late.At.UTC = late.At.UTC.Add(90 * time.Second)
	late.At.Boot += 90 * time.Second
	reject(t, db, late)
	if current(t, db).Expired {
		t.Fatal("sibling expiry written on primary")
	}
	reject(t, db, next)
	tx, err := db.Begin()
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback() }()
	b, _, _, err := restore(tx, next.Key)
	if err != nil || !b.Expired || b.FakeDispatches != 0 {
		t.Fatal(err, b)
	}
}
