package options

import (
	"fmt"
	"reflect"
	"slices"
	"testing"
	"time"

	"gelt/internal/money"
)

func watchBook(at time.Time, long, short string) SnapshotReplay {
	return SnapshotReplay{Tier3Locked: true, Route: "ROUTE_SHADOW_ONLY", OptionsLiveUnlockUSD: "2500.00", CloseDTE: 2,
		Marks: []SnapshotMark{{At: at, Book: Book{Long: long, Short: short, Remaining: 1}}}}
}

func TestWatchSymbolsBoundaries(t *testing.T) {
	day := time.Date(2026, 12, 3, 19, 45, 0, 0, time.UTC)
	const long, short = "SPY261218C00100000", "SPY261218C00105000"
	for _, dte := range []int{1, 13, 14, 45} {
		at := time.Date(2026, 12, 18-dte, 23, 59, 59, 0, time.UTC)
		r := watchBook(at, long, short)
		got, err := WatchSymbols(r)
		if err != nil || !slices.Equal(got, []string{long, short}) {
			t.Fatal(dte, got, err)
		}
	}
	put := watchBook(day, "IBIT261218P00105000", "IBIT261218P00100000")
	closed := watchBook(day, long, short)
	closed.Marks = append(closed.Marks, SnapshotMark{At: day.AddDate(0, 0, 20), Book: Book{Long: long, Short: short}})
	got, err := WatchSymbols(closed, put)
	if err != nil || !slices.Equal(got, []string{"IBIT261218P00100000", "IBIT261218P00105000"}) {
		t.Fatal(got, err)
	}
	var many []SnapshotReplay
	for i := range 33 {
		many = append(many, watchBook(day, fmt.Sprintf("QQQ261218C%08d", 100000+i*2000),
			fmt.Sprintf("QQQ261218C%08d", 101000+i*2000)))
	}
	if got, err := WatchSymbols(many[:32]...); err != nil || len(got) != 64 || !slices.IsSorted(got) {
		t.Fatal(got, err)
	}
	for _, bad := range [][]SnapshotReplay{
		many, {put, put}, {{}}, {watchBook(day, long, long)}, {watchBook(day, short, long)},
		{watchBook(day, long, "")}, {watchBook(day, long, "SPY261218P00105000")},
		{watchBook(day, long, "SPY261219C00105000")}, {watchBook(day, "SPY   261218C00100000", short)},
		{watchBook(day, long, "QQQ261218C00105000")}, {watchBook(day, "XYZ261218C00100000", "XYZ261218C00105000")},
		{watchBook(day.AddDate(0, 0, 15), long, short)}, {watchBook(day.AddDate(0, 0, -31), long, short)},
	} {
		if got, err := WatchSymbols(bad...); err == nil || got != nil {
			t.Fatal("invalid watch produced output", got)
		}
	}
}

func TestForwardSnapshotsPrefixAndExit(t *testing.T) {
	d := money.MustParse
	open := callObservation(t, "2025-02-06", 19, "3", "3.474")
	mid := callObservation(t, "2025-02-13", 19, "3.50", "4")
	due := callObservation(t, "2025-02-19", 19, "4", "4.5")
	after := observed(t, "2025-02-24", 19, chainQuote{Symbol: "QQQ250321C00100000", Bid: "3", Ask: "3.1"},
		chainQuote{Symbol: "QQQ250321C00105000", Bid: "1", Ask: "1.1"})
	records := []Snapshot{open, mid, due, after}
	full, err := ReplaySnapshots(records, "SPY", d("101"), d("250"), d("0.65"), 2)
	if err != nil {
		t.Fatal(err)
	}
	for n := 1; n <= len(records); n++ {
		r, err := ForwardSnapshots(records[:n], "SPY", d("101"), d("250"), d("0.65"), 2)
		if err != nil || !reflect.DeepEqual(r.Marks, full.Marks[:n]) {
			t.Fatal("prefix changed", n, r, err)
		}
		symbols, err := WatchSymbols(r)
		if err != nil || (n < 3) != (len(symbols) == 2) || n >= 3 && len(symbols) != 0 {
			t.Fatal(n, symbols, err)
		}
	}
	// A terminal historical replay still exits early on the last observation.
	old, err := ReplaySnapshots(records[:2], "SPY", d("101"), d("250"), d("0.65"), 2)
	if err != nil || old.Marks[1].Book.Remaining != 0 {
		t.Fatal(old, err)
	}
	if r, err := ForwardSnapshots(records[:2], "SPY", d("101"), d("250"), d("0.65"), 8); err != nil || r.Marks[1].Book.Remaining != 0 {
		t.Fatal("custom close threshold", r, err)
	}
}

func TestForwardSnapshotsFailWithoutPartialMarks(t *testing.T) {
	first := callObservation(t, "2025-02-06", 19, "3", "3.474")
	missing := observed(t, "2025-02-13", 19, chainQuote{Symbol: "SPY250221C00100000", Bid: "3", Ask: "3.5"},
		chainQuote{Symbol: "SPY250221C00110000", Bid: "1", Ask: "1.1"})
	bad := first
	bad.Name = "forged"
	for _, tc := range []struct {
		records  []Snapshot
		cash     string
		closeDTE int
	}{
		{nil, "250", 2}, {[]Snapshot{first}, "249.99", 2}, {[]Snapshot{first}, "250", 1},
		{[]Snapshot{bad}, "250", 2}, {[]Snapshot{first, first}, "250", 2},
		{[]Snapshot{first, missing}, "250", 2}, {[]Snapshot{missing}, "250", 2},
		{[]Snapshot{first, callObservation(t, "2025-02-19", 19, "4", "4.5"), callObservation(t, "2025-02-22", 19, "3", "4")}, "250", 2},
	} {
		r, err := ForwardSnapshots(tc.records, "SPY", money.Int(101), money.MustParse(tc.cash), money.MustParse("0.65"), tc.closeDTE)
		if err == nil || len(r.Marks) != 0 {
			t.Fatal("partial or invalid replay", r, err)
		}
	}
}
