package options

import (
	"crypto/sha256"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"gelt/internal/money"
)

func fixtureDay(t *testing.T, day string, changes ...string) Snapshot {
	t.Helper()
	raw := strings.ReplaceAll(`{"utc_date":"DATE","feed":"indicative","quotes":[{"symbol":"SPY270219C00100000","bid":"3","ask":"3.1000000000000001","timestamp":"DATET14:45:00Z"},{"symbol":"SPY270219C00105000","bid":"1","ask":"1.1","timestamp":"DATET15:00:00Z"}]}`, "DATE", day)
	data := []byte(strings.NewReplacer(changes...).Replace(raw))
	name := fmt.Sprintf("%x.json", sha256.Sum256(data))
	dir := t.TempDir()
	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, data, 0600); err != nil {
		t.Fatal(err)
	}
	got, err := fs.ReadFile(os.DirFS(dir), name)
	if err != nil {
		t.Fatal(err)
	}
	at, err := time.Parse(time.RFC3339, day+"T15:00:00Z")
	if err != nil {
		t.Fatal(err)
	}
	return Snapshot{name, got, at}
}

func TestSnapshotReplay(t *testing.T) {
	for _, root := range []string{"SPY", "QQQ", "IBIT"} {
		days := []Snapshot{fixtureDay(t, "2027-01-05", "SPY", root), fixtureDay(t, "2027-02-05", "SPY", root, `"3"`, `"3.1"`)}
		build := func() Tape {
			tape, err := SnapshotTape(days, root, money.Int(101), money.Int(500), money.MustParse("0.65"), 2)
			if err != nil {
				t.Fatal(err)
			}
			return tape
		}
		tape := build()
		book, err := Replay(tape, days[1].At)
		if err != nil || !reflect.DeepEqual(tape, build()) || !tape.Frames[1].Close || book.Remaining != 0 ||
			book.Long != root+"270219C00100000" || book.Short != root+"270219C00105000" ||
			book.Debit != money.MustParse("210.00000000000001") || book.Realized != money.MustParse("-12.60000000000001") {
			t.Fatalf("unexpected shadow result %+v %v", book, err)
		}
	}
}

func TestSnapshotPut(t *testing.T) {
	put := func(day string) Snapshot {
		return fixtureDay(t, day, "C001", "P001", `"3"`, `"1"`, `"3.1000000000000001"`, `"1.1"`, `"1"`, `"3"`, `"1.1"`, `"3.1"`)
	}
	days := []Snapshot{put("2027-02-04"), put("2027-02-05")}
	tape, err := SnapshotTape(days, "SPY", money.Int(104), money.Int(500), money.Int(0), 14)
	if err != nil || tape.Frames[0].Long.OCC != "SPY270219P00105000" || tape.Frames[0].Short.OCC != "SPY270219P00100000" {
		t.Fatal(tape, err)
	}
}

func TestSnapshotRefusals(t *testing.T) {
	const start, end = "2027-01-05", "2027-02-05"
	a, b := fixtureDay(t, start), fixtureDay(t, end)
	reject := func(days []Snapshot, dte int) {
		t.Helper()
		got, err := SnapshotTape(days, "SPY", money.Int(101), money.Int(500), money.Int(0), dte)
		if err == nil || !reflect.DeepEqual(got, Tape{}) {
			t.Fatalf("accepted invalid tape %+v", got)
		}
	}
	for name, change := range map[string][]string{
		"duplicate key": {`"feed":`, `"feed":"other","feed":`},
		"unknown":       {`"feed":`, `"extra":1,"feed":`},
		"feed":          {"indicative", "opra"}, "date": {start, "2027-01-06"},
		"old": {"14:45:00", "14:44:59.999999999"}, "future": {"15:00:00", "15:00:01"},
		"bad time": {"14:45:00", "24:00:00"}, "duplicate": {"00105", "00100"},
		"unsorted": {"00105", "00099"}, "other root": {"SPY", "XYZ"},
		"mixed root":   {"SPY270219C00100", "QQQ270219C00100"},
		"mixed expiry": {"270219C00105", "270218C00105"}, "mixed right": {"C00105", "P00105"},
		"expired": {"270219", "270104"}, "late": {"270219", "270220"}, "early": {"270219", "270118"},
		"bad expiry": {"270219", "270230"}, "zero strike": {"00100", "00000"},
		"nan": {`"3"`, `"NaN"`}, "inf": {`"3"`, `"Inf"`}, "scientific": {`"3"`, `"3e0"`},
		"negative": {`"3"`, `"-3"`}, "zero": {`"3"`, `"0"`}, "crossed": {`"3"`, `"4"`},
		"wide debit": {"3.1000000000000001", "6"}, "negative mark": {`"3"`, `"1"`},
		"malformed": {`{"utc_date"`, `[`},
	} {
		t.Run(name, func(t *testing.T) { reject([]Snapshot{fixtureDay(t, start, change...), b}, 2) })
	}
	bad := a
	bad.Name = b.Name
	for _, days := range [][]Snapshot{nil, {a}, {b, a}, {a, a}, {bad, b},
		{a, fixtureDay(t, end, "00100", "00095")}, {a, fixtureDay(t, end, "00105", "00110")},
		{a, fixtureDay(t, end, "14:45:00", "13:00:00")}, {a, fixtureDay(t, end, `"3"`, `"1"`)},
		{a, fixtureDay(t, "2027-02-19")}} {
		reject(days, 2)
	}
	reject([]Snapshot{a, b}, 1)
	reject([]Snapshot{a, b}, 45)
}

func TestSnapshotEntryDoesNotLookAhead(t *testing.T) {
	const extra = `,{"symbol":"SPY270219C00110000","bid":"0.5","ask":"0.6","timestamp":"2027-01-05T15:00:00Z"}]}`
	entry := fixtureDay(t, "2027-01-05", "]}", extra)
	// The later chain can close only the second eligible pair.
	exit := fixtureDay(t, "2027-01-06", "00100", "00105", "00105", "00110")
	if _, err := SnapshotTape([]Snapshot{entry, exit}, "SPY", money.Int(101), money.Int(500), money.Int(0), 2); err == nil {
		t.Fatal("selected entry using future liquidity")
	}
}

func TestSnapshotExpiryWindows(t *testing.T) {
	for _, tc := range []struct {
		day           string
		decode, enter bool
	}{
		{"2025-01-06", false, false}, // 46 DTE
		{"2025-01-07", true, true},
		{"2025-02-07", true, true}, // 14 DTE
		{"2025-02-08", true, false},
		{"2025-02-20", true, false}, // 1 DTE
		{"2025-02-21", false, false},
		{"2025-02-22", false, false},
	} {
		s := callObservation(t, tc.day, 15, "3", "3.1")
		legs, err := decodeSnapshot(s)
		if (err == nil) != tc.decode {
			t.Fatalf("%s decode: %v", tc.day, err)
		}
		if !tc.decode {
			continue
		}
		tape := Tape{Spot: money.Int(101), Cash: money.Int(250), Fee: money.Int(0), Contracts: 1, CloseDTE: 2}
		_, err = snapshotEntry(tape, legs, "SPY", tape.Cash, s.At)
		if (err == nil) != tc.enter {
			t.Fatalf("%s entry: %v", tc.day, err)
		}
	}
	exit := callObservation(t, "2025-02-19", 15, "3", "3.1")
	for _, day := range []string{"2025-02-07", "2025-02-08"} {
		start := callObservation(t, day, 15, "3", "3.1")
		_, err := SnapshotTape([]Snapshot{start, exit}, "SPY", money.Int(101), money.Int(250), money.Int(0), 2)
		if (err == nil) != (day == "2025-02-07") {
			t.Fatalf("%s tape: %v", day, err)
		}
	}
}

func TestSnapshotCollectorQuoteLimit(t *testing.T) {
	// Three full discovery chains plus the separate watched batch.
	const stamp = "2026-12-22T19:45:00Z"
	for _, watched := range []int{2, 64, 65} {
		quotes := make([]chainQuote, 0, 15000+watched)
		for _, root := range []string{"IBIT", "QQQ", "SPY"} {
			if root == "SPY" {
				for i := 1; i <= watched; i++ {
					quotes = append(quotes, chainQuote{fmt.Sprintf("SPY261224C%08d", i), "1", "1.1", stamp})
				}
			}
			for i := 1; i <= 5000; i++ {
				quotes = append(quotes, chainQuote{fmt.Sprintf("%s270115C%08d", root, i), "1", "1.1", stamp})
			}
		}
		s := observed(t, "2026-12-22", 20, quotes...)
		if len(s.Data) > 8<<20 {
			t.Fatal("fixture exceeds file limit")
		}
		legs, err := decodeSnapshot(s)
		if watched > 64 {
			if err == nil || legs != nil {
				t.Fatalf("accepted %d quotes", len(quotes))
			}
		} else if err != nil || len(legs) != len(quotes) {
			t.Fatalf("decoded %d of %d quotes: %v", len(legs), len(quotes), err)
		}
	}
}
