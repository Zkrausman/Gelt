package options

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"reflect"
	"testing"
	"time"

	"gelt/internal/money"
)

// Invented quotes. At is the observation instant, not a field from the wire.
func observed(t *testing.T, day string, hour int, quotes ...chainQuote) Snapshot {
	t.Helper()
	at, err := time.Parse(time.RFC3339, fmt.Sprintf("%sT%02d:00:00Z", day, hour))
	if err != nil {
		t.Fatal(err)
	}
	for i := range quotes {
		if quotes[i].Timestamp == "" {
			quotes[i].Timestamp = at.Format(time.RFC3339Nano)
		}
	}
	raw, err := json.Marshal(chainRecord{Date: day, Feed: "indicative", Quotes: quotes})
	if err != nil {
		t.Fatal(err)
	}
	return Snapshot{Name: fmt.Sprintf("%x.json", sha256.Sum256(raw)), Data: raw, At: at}
}

func callObservation(t *testing.T, day string, hour int, bid, ask string) Snapshot {
	t.Helper()
	return observed(t, day, hour, chainQuote{Symbol: "SPY250221C00100000", Bid: bid, Ask: ask},
		chainQuote{Symbol: "SPY250221C00105000", Bid: "1", Ask: "1.10"})
}

func TestReplaySnapshotsNaturalAndForced(t *testing.T) {
	d := money.MustParse
	records := []Snapshot{
		callObservation(t, "2025-01-07", 15, "3", "3.1000000000000001"), // 45 DTE
		callObservation(t, "2025-01-07", 19, "2.1", "2.2"),
		callObservation(t, "2025-01-31", 15, "3.75", "4"), // 21 DTE
		callObservation(t, "2025-02-07", 15, "5", "5.1"),  // 14 DTE
	}
	run := func(closeDTE int) SnapshotReplay {
		got, err := ReplaySnapshots(records, "SPY", d("101"), d("3000"), d("0.65"), closeDTE)
		if err != nil || len(got.Marks) != 4 || got.CloseDTE != closeDTE {
			t.Fatal(got, err)
		}
		return got
	}
	r := run(21)
	if !reflect.DeepEqual(r, run(21)) || !r.Tier3Locked || r.Route != "ROUTE_SHADOW_ONLY" || r.OptionsLiveUnlockUSD != "2500.00" {
		t.Fatal(r)
	}
	for i, m := range r.Marks {
		b := m.Book
		if m.Name != records[i].Name || !m.At.Equal(records[i].At) || b.Long != "SPY250221C00100000" || b.Short != "SPY250221C00105000" ||
			b.MaxLoss != d("210.00000000000001") || b.Debit != b.MaxLoss || b.ExitPending ||
			b.Cash.Add(b.Basis) != d("3000").Add(b.Realized) || b.Equity != d("3000").Add(b.Realized).Add(b.Unrealized) {
			t.Fatalf("mark %d: %+v", i, m)
		}
	}
	a, m, z := r.Marks[0].Book, r.Marks[1].Book, r.Marks[2].Book
	if a.Cash != d("2788.69999999999999") || a.Fees != d("1.3") || a.Remaining != 1 || m.Remaining != 1 ||
		m.Unrealized != d("-110.00000000000001") || z.Remaining != 0 || z.Fees != d("2.6") || z.Realized != d("52.39999999999999") ||
		z.Equity != z.Cash || z != r.Marks[3].Book {
		t.Fatal(r)
	}
	early := run(2)
	if early.Marks[2].Book.Remaining != 1 || early.Marks[3].Book.Realized != d("177.39999999999999") {
		t.Fatal(early)
	}
	// The held pair drops out of the collector universe after liquidation.
	records[3] = callObservation(t, "2025-02-07", 19, "3", "4")
	records[3].Data = bytes.ReplaceAll(records[3].Data, []byte("250221"), []byte("250228"))
	records[3].Name = fmt.Sprintf("%x.json", sha256.Sum256(records[3].Data))
	if run(21).Marks[3].Book != z {
		t.Fatal("re-entered after forced close")
	}
}

func TestReplaySnapshotsFunding(t *testing.T) {
	d := money.MustParse
	for _, tc := range []struct {
		ask, cash, fee string
		ok             bool
	}{
		{"3.5", "250", "0", true},
		{"3.5000000000000001", "10000", "0", false},
		{"3.474", "250", "0.65", true},
		{"3.4740000000000001", "3000", "0.65", false},
		{"3.474", "249.99999999999999", "0.65", false},
		{"3.474", "250", "-0.1", false},
	} {
		days := []Snapshot{callObservation(t, "2025-02-06", 15, "3", tc.ask), callObservation(t, "2025-02-07", 15, "1.1", "1.2")}
		r, err := ReplaySnapshots(days, "SPY", d("101"), d(tc.cash), d(tc.fee), 2)
		if (err == nil) != tc.ok {
			t.Fatal(tc, r, err)
		}
		if tc.ok && (!r.Marks[1].Book.Equity.IsZero() || r.Marks[1].Book.Remaining != 0) {
			t.Fatal(r)
		}
	}
}

func TestReplaySnapshotsRejectsWithoutPartialResults(t *testing.T) {
	a := callObservation(t, "2025-01-07", 15, "3", "3.1")
	b := callObservation(t, "2025-02-06", 15, "3", "3.1")
	c := callObservation(t, "2025-02-07", 15, "3", "3.1")
	reject := func(records []Snapshot, root string, closeDTE int) {
		t.Helper()
		r, err := ReplaySnapshots(records, root, money.Int(101), money.Int(500), money.Int(0), closeDTE)
		if err == nil || !reflect.DeepEqual(r, SnapshotReplay{}) {
			t.Fatalf("invalid replay returned %+v", r)
		}
	}
	stale := b
	stale.At = stale.At.Add(15*time.Minute + time.Nanosecond)
	bad := c
	bad.Name = a.Name
	for _, records := range [][]Snapshot{
		nil, {a}, {a, a}, {b, a}, {a, callObservation(t, "2025-01-07", 19, "3", "4")},
		{a, stale, c}, {a, b, bad}, {a, callObservation(t, "2025-02-06", 15, "4", "3"), c},
		{callObservation(t, "2025-02-08", 15, "3", "3.1"), callObservation(t, "2025-02-13", 15, "3", "4")},
		{callObservation(t, "2025-01-06", 15, "3", "4"), b},
		{a, callObservation(t, "2025-02-06", 15, "1", "1.1")},
	} {
		reject(records, "SPY", 2)
	}
	reject([]Snapshot{a, b}, "XYZ", 2)
	reject([]Snapshot{a, b}, "SPY", 1)
	reject([]Snapshot{a, b}, "SPY", 45)
	reject([]Snapshot{a, b, bad}, "SPY", 15)
	// Both adjacent pairs work at entry. Only the second can be closed later.
	q1 := chainQuote{Symbol: "SPY250221C00100000", Bid: "3", Ask: "3.1"}
	q2 := chainQuote{Symbol: "SPY250221C00105000", Bid: "1", Ask: "1.1"}
	q3 := chainQuote{Symbol: "SPY250221C00110000", Bid: "0.5", Ask: "0.6"}
	start := observed(t, "2025-01-07", 15, q1, q2, q3)
	last := observed(t, "2025-02-07", 15, q2, q3)
	reject([]Snapshot{start, last}, "SPY", 2)
	q1.Ask = "4"
	start = observed(t, "2025-01-07", 15, q1, q2, q3)
	r, err := ReplaySnapshots([]Snapshot{start, last}, "SPY", money.Int(101), money.Int(500), money.Int(0), 2)
	if err != nil || r.Marks[0].Book.Long != q2.Symbol {
		t.Fatal("first affordable pair", err)
	}
}

func TestReplaySnapshotsWatchedExit(t *testing.T) {
	d := money.MustParse
	records := []Snapshot{
		callObservation(t, "2025-02-06", 15, "3", "3.474"), // 15 DTE
		callObservation(t, "2025-02-13", 15, "3.5", "4"),   // 8 DTE
		callObservation(t, "2025-02-19", 15, "4", "4.5"),   // 2 DTE
		callObservation(t, "2025-02-20", 15, "1.1", "1.2"), // 1 DTE
	}
	r, err := ReplaySnapshots(records, "SPY", d("101"), d("250"), d("0.65"), 2)
	if err != nil || len(r.Marks) != len(records) || !r.Tier3Locked || r.Route != "ROUTE_SHADOW_ONLY" || r.OptionsLiveUnlockUSD != "2500.00" {
		t.Fatal(r, err)
	}
	for i, m := range r.Marks {
		b := m.Book
		if m.At != records[i].At || b.ExitPending || b.Cash.Add(b.Basis) != d("250").Add(b.Realized) ||
			b.Equity != d("250").Add(b.Realized).Add(b.Unrealized) {
			t.Fatalf("mark %d: %+v", i, m)
		}
	}
	a, mid, z := r.Marks[0].Book, r.Marks[1].Book, r.Marks[2].Book
	if a.Debit != d("247.4") || a.Remaining != 1 || mid.Remaining != 1 || mid.Fees != d("1.3") ||
		mid.Unrealized != d("-7.4") || z.Remaining != 0 || z.Fees != d("2.6") || z.Realized != d("40") ||
		z.Cash != d("290") || r.Marks[3].Book != z {
		t.Fatal(r)
	}
}

func TestReplaySnapshotsSkipsWatchedPairAtEntry(t *testing.T) {
	start := observed(t, "2025-02-07", 15,
		chainQuote{Symbol: "SPY250220C00100000", Bid: "3", Ask: "3.1"},
		chainQuote{Symbol: "SPY250220C00105000", Bid: "1", Ask: "1.1"},
		chainQuote{Symbol: "SPY250221C00100000", Bid: "3", Ask: "3.1"},
		chainQuote{Symbol: "SPY250221C00105000", Bid: "1", Ask: "1.1"})
	exit := callObservation(t, "2025-02-19", 15, "4", "4.5")
	r, err := ReplaySnapshots([]Snapshot{start, exit}, "SPY", money.Int(101), money.Int(250), money.Int(0), 2)
	if err != nil || len(r.Marks) != 2 || r.Marks[0].Book.Long != "SPY250221C00100000" {
		t.Fatal(r, err)
	}
}
