package shadow

import (
	"bytes"
	"errors"
	"math"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"testing"
	"time"
)

// These are fixture-only constraints. They are not a complete OCC parser or
// an option eligibility, quote quality, or order-admission policy.
type offlineOptionFixture struct {
	symbol   string
	asOf     string
	bidCents int64
	askCents int64
	quantity float64
}

type offlineFixtureError string

func (e offlineFixtureError) Error() string { return string(e) }

const (
	fixtureSymbolError   offlineFixtureError = "fixture-symbol"
	fixtureDateError     offlineFixtureError = "fixture-date"
	fixtureQuoteError    offlineFixtureError = "fixture-quote"
	fixtureQuantityError offlineFixtureError = "fixture-quantity"
)

var fixtureSymbolPattern = regexp.MustCompile(`^[A-Z]{1,6}([0-9]{6})[CP]([0-9]{8})$`)

func validateOfflineOptionFixture(f offlineOptionFixture) error {
	// This deliberately narrow, unpadded ASCII example format covers only
	// fixture symbols; full OCC symbology and contract adjustment are unknown.
	match := fixtureSymbolPattern.FindStringSubmatch(f.symbol)
	if match == nil || match[2] == "00000000" {
		return fixtureSymbolError
	}
	expiry, expiryErr := time.Parse("20060102", "20"+match[1])
	asOf, asOfErr := time.Parse("2006-01-02", f.asOf)
	if expiryErr != nil || asOfErr != nil || !expiry.After(asOf) {
		return fixtureDateError
	}
	// Integral cents avoid NaN, infinities and binary rounding for quotes.
	// The bound is just a small-fixture bound, not a market or risk limit.
	const maxFixtureQuoteCents = 1_000_000
	if f.bidCents < 0 || f.askCents <= 0 || f.bidCents > f.askCents || f.askCents > maxFixtureQuoteCents {
		return fixtureQuoteError
	}
	if math.IsNaN(f.quantity) || math.IsInf(f.quantity, 0) ||
		f.quantity < 1 || f.quantity > 8 || math.Trunc(f.quantity) != f.quantity {
		return fixtureQuantityError
	}
	return nil
}

type offlineOptionCase struct {
	name string
	edit func(*offlineOptionFixture)
	want error
}

func offlineOptionCases() []offlineOptionCase {
	return []offlineOptionCase{
		{"valid-repository-example", func(*offlineOptionFixture) {}, nil},
		{"zero-bid", func(f *offlineOptionFixture) { f.bidCents = 0 }, nil},
		{"locked-quote", func(f *offlineOptionFixture) { f.bidCents = f.askCents }, nil},
		{"leap-day-future", func(f *offlineOptionFixture) { f.symbol = "AAPL280229C00200000" }, nil},
		{"missing-root", func(f *offlineOptionFixture) { f.symbol = "260821C00200000" }, fixtureSymbolError},
		{"lowercase-root", func(f *offlineOptionFixture) { f.symbol = "aapl260821C00200000" }, fixtureSymbolError},
		{"truncated-strike", func(f *offlineOptionFixture) { f.symbol = "AAPL260821C0020000" }, fixtureSymbolError},
		{"unknown-right", func(f *offlineOptionFixture) { f.symbol = "AAPL260821X00200000" }, fixtureSymbolError},
		{"zero-strike", func(f *offlineOptionFixture) { f.symbol = "AAPL260821C00000000" }, fixtureSymbolError},
		{"non-leap-february", func(f *offlineOptionFixture) { f.symbol = "AAPL270229C00200000" }, fixtureDateError},
		{"impossible-month", func(f *offlineOptionFixture) { f.symbol = "AAPL261321C00200000" }, fixtureDateError},
		{"invalid-as-of", func(f *offlineOptionFixture) { f.asOf = "2026-08-32" }, fixtureDateError},
		{"same-day", func(f *offlineOptionFixture) { f.asOf = "2026-08-21" }, fixtureDateError},
		{"past-day", func(f *offlineOptionFixture) { f.asOf = "2026-08-22" }, fixtureDateError},
		{"negative-bid", func(f *offlineOptionFixture) { f.bidCents = -1 }, fixtureQuoteError},
		{"negative-ask", func(f *offlineOptionFixture) { f.askCents = -1 }, fixtureQuoteError},
		{"crossed", func(f *offlineOptionFixture) { f.bidCents = f.askCents + 1 }, fixtureQuoteError},
		{"zero-ask", func(f *offlineOptionFixture) { f.askCents = 0; f.bidCents = 0 }, fixtureQuoteError},
		{"quote-bound", func(f *offlineOptionFixture) { f.askCents = 1_000_001 }, fixtureQuoteError},
		{"zero-quantity", func(f *offlineOptionFixture) { f.quantity = 0 }, fixtureQuantityError},
		{"negative-quantity", func(f *offlineOptionFixture) { f.quantity = -1 }, fixtureQuantityError},
		{"fractional-quantity", func(f *offlineOptionFixture) { f.quantity = 1.5 }, fixtureQuantityError},
		{"nan-quantity", func(f *offlineOptionFixture) { f.quantity = math.NaN() }, fixtureQuantityError},
		{"infinite-quantity", func(f *offlineOptionFixture) { f.quantity = math.Inf(1) }, fixtureQuantityError},
		{"quantity-bound", func(f *offlineOptionFixture) { f.quantity = 9 }, fixtureQuantityError},
	}
}

func newOfflineOptionFixture() offlineOptionFixture {
	// The symbol is the existing pkg/options/options_test.go example.
	return offlineOptionFixture{
		symbol: "AAPL260821C00200000", asOf: "2026-08-20",
		bidCents: 125, askCents: 150, quantity: 1,
	}
}

// appendOfflineOptionFixture is a test-only journal exercise. Its CLOSED
// record is explicitly synthetic; it does not model a fill or execution.
func appendOfflineOptionFixture(store *Store, id string, fixture offlineOptionFixture) (ShadowTrade, error) {
	if err := validateOfflineOptionFixture(fixture); err != nil {
		return ShadowTrade{}, err
	}
	day, _ := time.Parse("2006-01-02", fixture.asOf) // validated above
	record := ShadowTrade{
		ID: id, PlanName: "SYNTHETIC-FIXTURE-ONLY", Symbol: fixture.symbol,
		AssetClass: "option", Quantity: fixture.quantity, Status: "CLOSED",
		SignalTime: day, EntryTime: day, ExitTime: day,
	}
	return record, store.addTrade(record)
}

func TestOfflineOptionFixtureValidationAndJournal(t *testing.T) {
	run := func(t *testing.T) []byte {
		path := filepath.Join(t.TempDir(), "synthetic-journal.json")
		store := NewStore(path, path+".cycles")
		var expected []ShadowTrade
		for _, tc := range offlineOptionCases() {
			t.Run(tc.name, func(t *testing.T) {
				f := newOfflineOptionFixture()
				tc.edit(&f)
				before, beforeErr := os.ReadFile(path)
				if beforeErr != nil && !os.IsNotExist(beforeErr) {
					t.Fatal(beforeErr)
				}
				record, err := appendOfflineOptionFixture(store, tc.name, f)
				if !errors.Is(err, tc.want) {
					t.Fatalf("validation/append error = %v; want %v", err, tc.want)
				}
				if tc.want == nil {
					// An independent, fixed field oracle for the fixture record.
					day := time.Date(2026, 8, 20, 0, 0, 0, 0, time.UTC)
					want := ShadowTrade{
						ID: tc.name, PlanName: "SYNTHETIC-FIXTURE-ONLY",
						Symbol: f.symbol, AssetClass: "option", Quantity: 1,
						Status: "CLOSED", SignalTime: day, EntryTime: day, ExitTime: day,
					}
					if !reflect.DeepEqual(record, want) {
						t.Fatalf("fixture record mismatch: got %+v, want %+v", record, want)
					}
					expected = append(expected, want)
				} else {
					if record != (ShadowTrade{}) {
						t.Fatal("rejected fixture produced a record")
					}
					after, afterErr := os.ReadFile(path)
					if beforeErr == nil {
						if afterErr != nil || !bytes.Equal(before, after) {
							t.Fatal("rejected fixture changed journal bytes")
						}
					} else if !os.IsNotExist(afterErr) {
						t.Fatal("rejected fixture created journal")
					}
				}
			})
		}
		reopened, err := NewStore(path, path+".cycles").Load()
		if err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(reopened, expected) || len(reopened) != 4 {
			t.Fatalf("reopened records mismatch: got %+v, want %+v", reopened, expected)
		}
		journal, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		return journal
	}
	first := run(t)
	second := run(t)
	if !bytes.Equal(first, second) {
		t.Fatal("independent journal runs produced different bytes")
	}
	// M5 consumes these exact persisted bytes through the actual CLI reader.
	golden, err := os.ReadFile(filepath.Join("testdata", "m4-synthetic-shadow-journal.json.fixture"))
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(first, golden) {
		t.Fatal("generated M4 journal differs from the committed synthetic fixture")
	}
}

func TestOfflineOptionInvalidFirstDoesNotCreateJournal(t *testing.T) {
	path := filepath.Join(t.TempDir(), "synthetic-journal.json")
	f := newOfflineOptionFixture()
	f.quantity = 0
	if _, err := appendOfflineOptionFixture(NewStore(path, path+".cycles"), "invalid-first", f); !errors.Is(err, fixtureQuantityError) {
		t.Fatalf("got %v; want fixture quantity rejection", err)
	}
	entries, err := os.ReadDir(filepath.Dir(path))
	if err != nil || len(entries) != 0 {
		t.Fatalf("rejected first fixture created a journal or sidecar: %v, %v", entries, err)
	}
}
