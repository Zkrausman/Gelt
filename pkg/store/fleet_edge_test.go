package store

import (
	"bytes"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestFleetEdgeRefusesInvalidFiles(t *testing.T) {
	dir := t.TempDir()
	seed := filepath.Join(dir, "seed.db")
	s := openFleet(t, seed)
	mustFleet(t, s.ApplyBarStep(t.Context(), fixtureStep(t, s, "seed")))
	mustFleet(t, s.Close())
	raw, err := os.ReadFile(filepath.Clean(seed))
	mustFleet(t, err)
	if len(raw) <= 100 {
		t.Fatal("expected a populated SQLite fixture")
	}

	for _, tc := range []struct {
		name     string
		data     []byte
		readOnly bool
	}{
		{"truncated", raw[:100], false},
		{"corrupt", bytes.Repeat([]byte("invented non-database fixture\n"), 32), false},
		{"read-only blank", nil, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "fixture.db")
			mustFleet(t, os.WriteFile(path, tc.data, 0600))
			dsn := path
			if tc.readOnly {
				dsn = readOnlyFleetURI(path)
			}
			got, err := OpenFleetStore(dsn)
			if got != nil {
				_ = got.Close()
				t.Fatal("returned a store for invalid input")
			}
			if err == nil {
				t.Fatal("missing open error")
			}
			after, err := os.ReadFile(filepath.Clean(path))
			mustFleet(t, err)
			if !bytes.Equal(after, tc.data) {
				t.Fatal("refused input was modified")
			}
		})
	}
}

// A SQLite read-only URI works even when chmod would not restrict the test user.
func readOnlyFleetURI(path string) string {
	return (&url.URL{Scheme: "file", Path: path, RawQuery: "mode=ro"}).String()
}

func TestFleetEdgeReadOnlyAndRestore(t *testing.T) {
	ctx := t.Context()
	dir := t.TempDir()
	path := filepath.Join(dir, "source.db")
	s := openFleet(t, path)
	step := fixtureStep(t, s, "synthetic")
	mustFleet(t, s.ApplyBarStep(ctx, step))
	before := snapshot(t, s)
	mustFleet(t, s.Close())

	// A migrated WAL database can be readable without permitting writes.
	ro := openFleet(t, readOnlyFleetURI(path))
	if snapshot(t, ro) != before {
		t.Fatal("read-only snapshot changed")
	}
	alert := FleetAlert{ID: "new", Timestamp: step.Bar.Timestamp, EventType: "feed_gap",
		Severity: "warning", Message: "fixture", Decision: "send"}
	if err := ro.AppendAlert(ctx, alert); err == nil {
		t.Fatal("read-only database accepted a write")
	}
	mustFleet(t, ro.Close())

	reopened := openFleet(t, path)
	mustFleet(t, reopened.VerifyIntegrity(ctx))
	if snapshot(t, reopened) != before {
		t.Fatal("reopening changed the journal")
	}
	restored := openFleet(t, filepath.Join(dir, "restored.db"))
	mustFleet(t, restored.ImportJSONL(ctx, strings.NewReader(before)))
	mustFleet(t, restored.VerifyIntegrity(ctx))
	book, err := restored.Book(ctx, step.Book.StrategyID)
	mustFleet(t, err)
	if book != step.Book || snapshot(t, restored) != before {
		t.Fatal("round trip changed book or journal")
	}
	if book.Cash.Add(book.Basis) != step.Initial.Add(book.RealizedPnL) || book.Cash.Add(book.Qty.Mul(step.Bar.Close)) != book.Equity {
		t.Fatal("restored cash, basis or marked equity fails exact conservation")
	}
	// Control: the same alert is valid on a writable copy.
	mustFleet(t, restored.AppendAlert(ctx, alert))
}
