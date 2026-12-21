//go:build linux

package bench

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"gelt/internal/money"
	"gelt/pkg/rules"
)

func BenchmarkFillEquity(b *testing.B) {
	a := account{Cash: money.Int(10000)}
	price := money.MustParse("100.25")
	measure(b, 1, "fills", "one fill and equity update", 1, func(s []samples) {
		start := time.Now()
		a.update(a.Quantity.IsZero(), price)
		s[0].record(start)
	})
	if !a.Equity.Valid() {
		b.Fatal("invalid equity")
	}
}

func BenchmarkCompile(b *testing.B) {
	raw, err := os.ReadFile("../../pkg/rules/testdata/btc.json")
	must(b, err)
	measure(b, 1, "manifests", "one registry compile", 1, func(s []samples) {
		start := time.Now()
		var r rules.Registry
		receipt := r.Compile(raw)
		s[0].record(start)
		if receipt.Status != rules.Accepted || receipt.Config == nil {
			b.Fatal(receipt.Reason)
		}
	})
}

func BenchmarkFlush(b *testing.B) {
	root := b.TempDir()
	journal, err := os.CreateTemp(root, "journal-*.jsonl")
	must(b, err)
	defer func() { must(b, journal.Close()) }()
	tmp := filepath.Join(root, "snapshot.tmp")
	dst := filepath.Join(root, "snapshot.json")
	a := account{Cash: money.Int(10000)}
	a.update(true, money.Int(100))
	enc := json.NewEncoder(journal)
	measure(b, 1, "flushes", "one synced JSONL append and snapshot replacement", 1, func(s []samples) {
		start := time.Now()
		must(b, enc.Encode(a))
		must(b, journal.Sync())
		f, err := os.OpenFile(tmp, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0600) // #nosec G304 -- constant snapshot name inside b.TempDir().
		must(b, err)
		must(b, json.NewEncoder(f).Encode(a))
		must(b, f.Sync())
		must(b, f.Close())
		must(b, os.Rename(tmp, dst))
		s[0].record(start)
	})
}

func TestBenchFixtures(t *testing.T) {
	a := account{Cash: money.Int(10000)}
	a.update(true, money.Int(100))
	a.update(false, money.Int(110))
	if a.Equity.String() != "10000.09475" || !a.Quantity.IsZero() {
		t.Fatal(a)
	}
	var trace samples
	must(t, hourly(49, 100, &trace))
	if len(trace.times) != 100 {
		t.Fatal("short hourly replay")
	}
	o := dailyFixture(t, 3)
	o.Dir = t.TempDir()
	must(t, daily(t.Context(), o, 3, &trace))
}
