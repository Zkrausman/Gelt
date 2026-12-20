package shadow

import (
	"bytes"
	"errors"
	"math"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"gelt/internal/money"
	"gelt/pkg/options/offlinefixture"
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

const (
	fixtureSymbolError   = offlinefixture.ErrSymbol
	fixtureDateError     = offlinefixture.ErrDate
	fixtureQuoteError    = offlinefixture.ErrQuote
	fixtureQuantityError = offlinefixture.ErrQuantity
)

func validateOfflineOptionFixture(f offlineOptionFixture) error {
	// Preserve M4's exact fictional limits and test oracle; the reusable
	// package does not infer or supply default limits.
	return offlinefixture.ValidateInput(offlinefixture.Input{
		Symbol: f.symbol, AsOfDate: f.asOf, BidCents: f.bidCents,
		AskCents: f.askCents, Quantity: f.quantity,
	}, offlinefixture.Limits{MaxQuoteCents: 1_000_000, MaxQuantity: 8})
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
	record := syntheticOfflineFixtureRecord(id, fixture.symbol, fixture.asOf, fixture.quantity)
	return record, store.addTrade(record)
}

// syntheticOfflineFixtureRecord is test-only, and is called only after the
// enclosing fixture validation. No quote or trade observation becomes a fill.
func syntheticOfflineFixtureRecord(id, symbol, asOf string, quantity float64) ShadowTrade {
	day, _ := time.Parse("2006-01-02", asOf) // validated by the caller
	return ShadowTrade{
		ID: id, PlanName: "SYNTHETIC-FIXTURE-ONLY", Symbol: symbol,
		AssetClass: "option", Quantity: money.Ratio(quantity), Status: "CLOSED",
		SignalTime: day, EntryTime: day, ExitTime: day,
	}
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
						Symbol: f.symbol, AssetClass: "option", Quantity: money.Int(1),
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
