package shadow

import (
	"bytes"
	"crypto/sha256"
	"errors"
	"fmt"
	"math/big"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"gelt/internal/money"
	"gelt/pkg/broker"
	"gelt/pkg/options/offlinefixture"
)

const (
	m10Call = "AAPL260821C00200000"
	m10Put  = "AAPL260821P00200000"
	m10AsOf = "2026-08-20"
)

var (
	errM10Unknown   = errors.New("synthetic snapshot observation unavailable")
	errM10Cents     = errors.New("synthetic fixture requires exact integral cents")
	errM10Selection = errors.New("synthetic fixture quantity selection mismatch")
)

func readM7SnapshotFixture(t *testing.T) string {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join("..", "broker", "testdata", "m7-synthetic-option-snapshot.json.fixture"))
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}

func m10Page(first, second string) []byte {
	return []byte(fmt.Sprintf(`{"snapshots":{"%s":%s,"%s":%s},"next_page_token":null}`, m10Call, first, m10Put, second))
}

// This conversion is confined to the fictional cents fixture adapter. M7's
// exact bounded lexemes are never rounded into cents or inferred as fills.
func exactFixtureCents(raw string) (int64, error) {
	value, ok := new(big.Rat).SetString(raw)
	if !ok {
		return 0, errM10Cents
	}
	value.Mul(value, big.NewRat(100, 1))
	if !value.IsInt() || !value.Num().IsInt64() {
		return 0, errM10Cents
	}
	return value.Num().Int64(), nil
}

// appendM10SyntheticGroup is a test-only adapter. All observations, explicit
// fictional quantities and the whole group must validate before any append.
// It uses the M4 journal seam but confers no production admission authority.
func appendM10SyntheticGroup(store *Store, body []byte, symbols []string, quantities map[string]float64, underlying, asOf string, limits offlinefixture.GroupLimits) (broker.SuppliedOptionsPage, error) {
	page, err := broker.DecodeSuppliedOptionSnapshots(body, symbols, "indicative")
	if err != nil {
		return broker.SuppliedOptionsPage{}, err
	}
	if len(quantities) != len(symbols) {
		return page, errM10Selection
	}
	group := offlinefixture.Group{Underlying: underlying, AsOfDate: asOf}
	for _, observation := range page.Observations {
		if !observation.Returned || observation.Quote == nil {
			return page, errM10Unknown
		}
		qty, exists := quantities[observation.Symbol]
		if !exists {
			return page, errM10Selection
		}
		bid, err := exactFixtureCents(observation.Quote.Bid)
		if err != nil {
			return page, err
		}
		ask, err := exactFixtureCents(observation.Quote.Ask)
		if err != nil {
			return page, err
		}
		group.Members = append(group.Members, offlinefixture.Member{
			Kind: "option", Symbol: observation.Symbol, BidCents: bid, AskCents: ask, Quantity: qty,
		})
	}
	if err := offlinefixture.ValidateGroup(group, limits); err != nil {
		return page, err
	}
	// No observation is copied to any price, amount, fill or PnL field.
	for _, member := range group.Members {
		record := syntheticOfflineFixtureRecord("m10-"+member.Symbol, member.Symbol, asOf, member.Quantity)
		if err := store.addTrade(record); err != nil {
			return page, err
		}
	}
	return page, nil
}

func m10Limits() offlinefixture.GroupLimits {
	return offlinefixture.GroupLimits{PerMember: offlinefixture.Limits{MaxQuoteCents: 25, MaxQuantity: 1}, MaxMembers: 2}
}

func m10Quantities() map[string]float64 { return map[string]float64{m10Call: 1, m10Put: 1} }

func TestOfflineM10SnapshotGroupJournalReplay(t *testing.T) {
	fixture := readM7SnapshotFixture(t)
	body := m10Page(fixture, fixture)
	golden, err := os.ReadFile(filepath.Join("testdata", "m10-synthetic-shadow-journal.json.fixture"))
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		path := filepath.Join(t.TempDir(), "synthetic-m10-journal.json")
		store := NewStore(path, path+".cycles")
		page, err := appendM10SyntheticGroup(store, body, []string{m10Put, m10Call}, m10Quantities(), "AAPL", m10AsOf, m10Limits())
		if err != nil {
			t.Fatal(err)
		}
		if len(page.Observations) != 2 || page.Report.Records != 2 || page.Report.MissingSnapshots != 0 ||
			!strings.Contains(page.Report.Text, "quote bid=0 ask=0.25") {
			t.Fatal("observed zero was not preserved through actual parser")
		}
		for _, obs := range page.Observations {
			if !obs.Returned || obs.Quote == nil || obs.Quote.Bid != "0" || obs.Quote.Ask != "0.25" {
				t.Fatal("synthetic observation became unknown or changed precision")
			}
		}
		day := time.Date(2026, 8, 20, 0, 0, 0, 0, time.UTC)
		want := []ShadowTrade{
			{ID: "m10-" + m10Call, PlanName: "SYNTHETIC-FIXTURE-ONLY", Symbol: m10Call, AssetClass: "option", Quantity: money.Int(1), Status: "CLOSED", SignalTime: day, EntryTime: day, ExitTime: day},
			{ID: "m10-" + m10Put, PlanName: "SYNTHETIC-FIXTURE-ONLY", Symbol: m10Put, AssetClass: "option", Quantity: money.Int(1), Status: "CLOSED", SignalTime: day, EntryTime: day, ExitTime: day},
		}
		reopened, err := NewStore(path, path+".cycles").Load()
		if err != nil || !reflect.DeepEqual(reopened, want) {
			t.Fatalf("reopened synthetic placeholders mismatch: %v", err)
		}
		actual, err := os.ReadFile(path)
		if err != nil || !bytes.Equal(actual, golden) {
			t.Fatalf("M10 journal did not match byte-bound CLI fixture: %v", err)
		}
	}
	t.Logf("M10 synthetic replay: fixture_object_sha256=%x; complete_page_sha256=%x; journal_sha256=%x; two deterministic runs; two CLOSED placeholders; no fills", sha256.Sum256([]byte(fixture)), sha256.Sum256(body), sha256.Sum256(golden))
}

func TestOfflineM10InvalidGroupBeforeAnyAppend(t *testing.T) {
	fixture := readM7SnapshotFixture(t)
	valid := m10Page(fixture, fixture)
	for _, tc := range []struct {
		name string
		edit func(*[]byte, *[]string, map[string]float64, *string, *string, *offlinefixture.GroupLimits)
		want error
	}{
		{"missing-second-snapshot", func(body *[]byte, _ *[]string, _ map[string]float64, _ *string, _ *string, _ *offlinefixture.GroupLimits) {
			*body = []byte(fmt.Sprintf(`{"snapshots":{"%s":%s},"next_page_token":null}`, m10Call, fixture))
		}, errM10Unknown},
		{"missing-second-quote", func(body *[]byte, _ *[]string, _ map[string]float64, _ *string, _ *string, _ *offlinefixture.GroupLimits) {
			*body = m10Page(fixture, `{"latestQuote":null}`)
		}, errM10Unknown},
		{"malformed-second-quote", func(body *[]byte, _ *[]string, _ map[string]float64, _ *string, _ *string, _ *offlinefixture.GroupLimits) {
			*body = m10Page(fixture, strings.Replace(fixture, `"bp":0`, `"bp":1`, 1))
		}, broker.ErrOptionsReadResponse},
		{"fractional-cent-second", func(body *[]byte, _ *[]string, _ map[string]float64, _ *string, _ *string, _ *offlinefixture.GroupLimits) {
			*body = m10Page(fixture, strings.Replace(fixture, `"ap":0.25`, `"ap":0.251`, 1))
		}, errM10Cents},
		{"second-quote-over-fictional-cap", func(body *[]byte, _ *[]string, _ map[string]float64, _ *string, _ *string, _ *offlinefixture.GroupLimits) {
			*body = m10Page(fixture, strings.Replace(fixture, `"ap":0.25`, `"ap":0.26`, 1))
		}, offlinefixture.ErrQuote},
		{"second-quantity", func(_ *[]byte, _ *[]string, q map[string]float64, _ *string, _ *string, _ *offlinefixture.GroupLimits) {
			q[m10Put] = 2
		}, offlinefixture.ErrQuantity},
		{"bad-quantity-selection", func(_ *[]byte, _ *[]string, q map[string]float64, _ *string, _ *string, _ *offlinefixture.GroupLimits) {
			delete(q, m10Put)
			q["OTHER"] = 1
		}, errM10Selection},
		{"as-of-boundary", func(_ *[]byte, _ *[]string, _ map[string]float64, _ *string, asOf *string, _ *offlinefixture.GroupLimits) {
			*asOf = "2026-08-21"
		}, offlinefixture.ErrDate},
		{"wrong-declared-root", func(_ *[]byte, _ *[]string, _ map[string]float64, root *string, _ *string, _ *offlinefixture.GroupLimits) {
			*root = "OTHER"
		}, offlinefixture.ErrUnderlying},
		{"duplicate-selection", func(_ *[]byte, symbols *[]string, _ map[string]float64, _ *string, _ *string, _ *offlinefixture.GroupLimits) {
			*symbols = []string{m10Call, m10Call}
		}, broker.ErrOptionsReadConfig},
		{"incomplete-page", func(body *[]byte, _ *[]string, _ map[string]float64, _ *string, _ *string, _ *offlinefixture.GroupLimits) {
			*body = bytes.Replace(*body, []byte(`"next_page_token":null`), []byte(`"next_page_token":"more"`), 1)
		}, broker.ErrOptionsReadResponse},
		{"invalid-group-cap", func(_ *[]byte, _ *[]string, _ map[string]float64, _ *string, _ *string, l *offlinefixture.GroupLimits) {
			l.MaxMembers = 1
		}, offlinefixture.ErrLimits},
	} {
		t.Run(tc.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "synthetic-m10-journal.json")
			store := NewStore(path, path+".cycles")
			body := append([]byte(nil), valid...)
			symbols := []string{m10Put, m10Call}
			quantities, root, asOf, limits := m10Quantities(), "AAPL", m10AsOf, m10Limits()
			tc.edit(&body, &symbols, quantities, &root, &asOf, &limits)
			// First rejection must not even create the journal or lock.
			page, err := appendM10SyntheticGroup(store, body, symbols, quantities, root, asOf, limits)
			if err != tc.want {
				t.Fatalf("got %v, want %v", err, tc.want)
			}
			if tc.want == errM10Unknown {
				if len(page.Observations) != 2 || page.Observations[0].Quote == nil || page.Observations[0].Quote.Bid != "0" ||
					page.Observations[1].Symbol != m10Put || page.Observations[1].Quote != nil {
					t.Fatal("unknown observation was confused with observed zero")
				}
				if tc.name == "missing-second-snapshot" {
					if page.Observations[1].Returned || !strings.Contains(page.Report.Text, m10Put+" snapshot=N/A (not returned)") {
						t.Fatal("missing snapshot was not distinguished")
					}
				} else if !page.Observations[1].Returned || !strings.Contains(page.Report.Text, m10Put+" | quote=N/A") {
					t.Fatal("returned snapshot with missing quote was not distinguished")
				}
			}
			entries, err := os.ReadDir(filepath.Dir(path))
			if err != nil || len(entries) != 0 {
				t.Fatalf("invalid group touched filesystem: %v %v", entries, err)
			}
			// Repeat against a valid populated fixture and prove no append
			// reached the actual journal replacement seam.
			if _, err := appendM10SyntheticGroup(store, valid, []string{m10Put, m10Call}, m10Quantities(), "AAPL", m10AsOf, m10Limits()); err != nil {
				t.Fatal(err)
			}
			before, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			writes := 0
			store.replace = func(path string, data []byte) error { writes++; return durableReplace(path, data) }
			if _, err := appendM10SyntheticGroup(store, body, symbols, quantities, root, asOf, limits); err != tc.want {
				t.Fatalf("second rejection got %v", err)
			}
			after, err := os.ReadFile(path)
			if err != nil || writes != 0 || !bytes.Equal(before, after) {
				t.Fatal("invalid group changed existing journal")
			}
		})
	}
}
