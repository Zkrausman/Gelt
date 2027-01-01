package quotes

import (
	"math"
	"testing"
	"time"

	"gelt/internal/money"
)

func syntheticQuotes() Fixture {
	now := time.Date(2025, 2, 10, 13, 0, 0, 0, time.UTC)
	return Fixture{
		Synthetic: true, Tier3Locked: true, AsOf: now, MaxAgeMS: 1000, MaxSkewMS: 5,
		RejectLocked: true, MaxSpreadBPS: money.Int(2),
		Quotes: []Observation{{ID: "a", Symbol: "ABC", At: now, Bid: money.MustParse("99.99"), Ask: money.MustParse("100.01")}},
	}
}

func TestQuoteAuditBoundaries(t *testing.T) {
	for _, tc := range []struct {
		name       string
		adjust     func(*Fixture)
		wantReason string
	}{
		{"at spread limit", func(*Fixture) {}, ""},
		{"at age limit", func(f *Fixture) { f.Quotes[0].At = f.AsOf.Add(-time.Second) }, ""},
		{"past age limit", func(f *Fixture) { f.Quotes[0].At = f.AsOf.Add(-time.Second - 1) }, "stale"},
		{"at skew limit", func(f *Fixture) { f.Quotes[0].At = f.AsOf.Add(5 * time.Millisecond) }, ""},
		{"past skew limit", func(f *Fixture) { f.Quotes[0].At = f.AsOf.Add(5*time.Millisecond + 1) }, "future_skew"},
		{"past spread limit", func(f *Fixture) { f.MaxSpreadBPS = money.MustParse("1.99999999999999999999") }, "wide_spread"},
		{"zero bid", func(f *Fixture) { f.Quotes[0].Bid = money.Int(0) }, "non_positive"},
		{"negative bid", func(f *Fixture) { f.Quotes[0].Bid = money.Int(-1) }, "non_positive"},
		{"zero ask", func(f *Fixture) { f.Quotes[0].Ask = money.Int(0) }, "non_positive"},
		{"negative ask", func(f *Fixture) { f.Quotes[0].Ask = money.Int(-1) }, "non_positive"},
		{"crossed", func(f *Fixture) { f.Quotes[0].Bid = money.MustParse("100.01000000000000000001") }, "crossed"},
		{"locked", func(f *Fixture) { f.Quotes[0].Bid = f.Quotes[0].Ask }, "locked"},
		{"locked allowed", func(f *Fixture) {
			f.RejectLocked = false
			f.Quotes[0].Bid = f.Quotes[0].Ask
			f.MaxSpreadBPS, f.MaxAgeMS, f.MaxSkewMS = money.Int(0), 0, 0
		}, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := syntheticQuotes()
			tc.adjust(&f)
			r, err := Audit(f)
			pass := tc.wantReason == ""
			if (err == nil) != pass || r.Passed != pass || len(r.Quotes) != 1 || r.Quotes[0].Reason != tc.wantReason {
				t.Fatalf("want reason %q, got %+v, %v", tc.wantReason, r, err)
			}
			if pass && !f.RejectLocked && (r.Quotes[0].SpreadBPS != "0" || r.Quotes[0].MidUSD != "100.01") {
				t.Fatalf("bad locked book %+v", r)
			}
		})
	}
}

func TestQuoteAuditSequenceAndExactResults(t *testing.T) {
	f := syntheticQuotes()
	f.MaxSpreadBPS = money.Int(7000)
	second := Observation{ID: "b", Symbol: "XYZ", At: f.AsOf.Add(-time.Second), Bid: money.Int(1), Ask: money.Int(2)}
	f.Quotes = append(f.Quotes, second)
	r, err := Audit(f)
	if err != nil || !r.Passed || len(r.Quotes) != 2 ||
		r.Quotes[0].MidUSD != "100" || r.Quotes[0].SpreadBPS != "2" ||
		r.Quotes[1].MidUSD != "1.5" || r.Quotes[1].SpreadBPS != "20000/3" {
		t.Fatalf("unexpected exact report %+v, %v", r, err)
	}
	for i, offset := range []time.Duration{-3, -2, 0, 1} {
		q := f.Quotes[0]
		q.ID = []string{"c", "d", "e", "f"}[i]
		q.At = f.AsOf.Add(offset)
		f.Quotes = append(f.Quotes, q)
	}
	second.ID, second.At = "a", f.AsOf
	f.Quotes = append(f.Quotes, second)
	r, err = Audit(f)
	if err == nil || r.Passed || len(r.Quotes) != 7 || len(r.Symbols) != 2 ||
		r.Symbols["ABC"] != (SymbolSummary{Passed: 2, Failed: 3}) ||
		r.Symbols["XYZ"] != (SymbolSummary{Passed: 1, Failed: 1}) {
		t.Fatalf("unexpected sequence report %+v, %v", r, err)
	}
	for i, want := range []string{"", "", "non_monotonic", "non_monotonic", "non_monotonic", "", "duplicate_id"} {
		if r.Quotes[i].Reason != want {
			t.Fatalf("row %d want %q got %+v", i, want, r.Quotes[i])
		}
	}
}

func TestQuoteAuditInvalidFixture(t *testing.T) {
	for name, adjust := range map[string]func(*Fixture){
		"unlocked":          func(f *Fixture) { f.Tier3Locked = false },
		"not synthetic":     func(f *Fixture) { f.Synthetic = false },
		"empty":             func(f *Fixture) { f.Quotes = nil },
		"missing clock":     func(f *Fixture) { f.AsOf = time.Time{} },
		"missing timestamp": func(f *Fixture) { f.Quotes[0].At = time.Time{} },
		"negative age":      func(f *Fixture) { f.MaxAgeMS = -1 },
		"negative skew":     func(f *Fixture) { f.MaxSkewMS = -1 },
		"overflow age":      func(f *Fixture) { f.MaxAgeMS = math.MaxInt64 },
		"overflow skew":     func(f *Fixture) { f.MaxSkewMS = math.MaxInt64 },
		"negative spread":   func(f *Fixture) { f.MaxSpreadBPS = money.Int(-1) },
		"blank id":          func(f *Fixture) { f.Quotes[0].ID = " " },
		"ambiguous symbol":  func(f *Fixture) { f.Quotes[0].Symbol = "abc" },
	} {
		f := syntheticQuotes()
		adjust(&f)
		if r, err := Audit(f); err == nil || r.Passed || len(r.Quotes) != 0 {
			t.Fatalf("%s returned %+v, %v", name, r, err)
		}
	}
}
