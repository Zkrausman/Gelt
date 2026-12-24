package options

import (
	"reflect"
	"testing"
	"time"

	"gelt/internal/money"
)

func TestSpreadEntryBoundaries(t *testing.T) {
	const long = "SPY250221C00100000"
	const short = "SPY250221C00105000"
	const narrow = "SPY250221C00102500"
	for _, tc := range []struct {
		name, bid, ask, other, shortBid, shortAsk, stamp, cash, reason string
	}{
		{"both caps inclusive", "1.5", "2", short, "1", "1.1", "2025-02-06T18:45:00Z", "250", ""},
		{"relative one tick over", "1.4999999999999999", "2", short, "1", "1.1", "", "250", "relative_spread"},
		{"absolute inclusive", "3", "3.5", short, "1.05", "1.1", "", "250", ""},
		{"absolute one tick over", "3", "3.5000000000000001", short, "1.05", "1.1", "", "250", "absolute_spread"},
		{"zero bid", "0", "2", short, "1", "1.1", "", "250", "zero_bid"},
		{"zero ask", "1", "0", short, "1", "1.1", "", "250", "zero_ask"},
		{"crossed", "2.1", "2", short, "1", "1.1", "", "250", "inverted_quote"},
		{"stale", "2", "2.1", short, "1", "1.1", "2025-02-06T18:44:59.999999999Z", "250", "stale_quote"},
		{"future", "2", "2.1", short, "1", "1.1", "2025-02-06T19:00:00.000000001Z", "250", "future_quote"},
		{"cash boundary", "2", "2.1", short, "1", "1.1", "", "112.6", ""},
		{"cash cap", "2", "2.1", short, "1", "1.1", "", "112.5999999999999999", "unfunded"},
		{"250 inclusive", "3", "3.474", short, "1", "1.1", "", "250", ""},
		{"250 even with more cash", "3", "3.4740000000000001", short, "1", "1.1", "", "999", "unfunded"},
		{"payoff below risk", "3", "3.474", narrow, "1", "1.1", "", "250", "insufficient_payoff"},
		{"net payoff equals risk", "2", "2.237", narrow, "1", "1.1", "", "250", "insufficient_payoff"},
		{"net payoff exceeds risk", "2", "2.2369999999999999", narrow, "1", "1.1", "", "250", ""},
		{"credit", "1", "1.1", short, "1.2", "1.3", "", "250", "nonpositive_debit"},
		{"negative mark", "1", "1.2", short, "1", "1.1", "", "250", "invalid_mark"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			first := observed(t, "2025-02-06", 19, chainQuote{long, tc.bid, tc.ask, tc.stamp},
				chainQuote{tc.other, tc.shortBid, tc.shortAsk, ""})
			got, rejected, err := FilteredForwardSnapshots([]Snapshot{first}, "SPY", money.Int(101),
				money.MustParse(tc.cash), money.MustParse("0.65"), 2, DefaultSpreadLimits())
			if err != nil || !got.Tier3Locked || got.Route != "ROUTE_SHADOW_ONLY" || got.OptionsLiveUnlockUSD != "2500.00" {
				t.Fatal(got, err)
			}
			if tc.reason == "" {
				if len(rejected) != 0 || len(got.Marks) != 1 || got.Marks[0].Name != first.Name ||
					got.Marks[0].Book.Remaining != 1 || got.Marks[0].Book.Cash.Cmp(money.MustParse("1.30")) < 0 {
					t.Fatal(got, rejected)
				}
			} else if len(got.Marks) != 0 || len(rejected) != 1 || rejected[0].Reason != tc.reason ||
				rejected[0].Long != long || rejected[0].Short != tc.other {
				t.Fatal(got, rejected)
			}
		})
	}
}

func TestFilteredEntryWindowsAndPuts(t *testing.T) {
	for _, root := range []string{"SPY", "QQQ", "IBIT"} {
		for _, dte := range []int{13, 14, 45} {
			day := time.Date(2025, 2, 21-dte, 0, 0, 0, 0, time.UTC).Format(time.DateOnly)
			short, long := root+"250221P00100000", root+"250221P00105000"
			first := observed(t, day, 19, chainQuote{short, "1", "1.1", ""}, chainQuote{long, "2", "2.1", ""})
			run := func(limits SpreadLimits) (SnapshotReplay, []SpreadRejection) {
				t.Helper()
				r, refused, err := FilteredForwardSnapshots([]Snapshot{first}, root, money.Int(104), money.Int(250), money.Int(0), 2, limits)
				if err != nil {
					t.Fatal(err)
				}
				return r, refused
			}
			limits := DefaultSpreadLimits()
			r, refused := run(limits)
			if dte < 14 {
				if len(r.Marks) != 0 || len(refused) != 1 || refused[0].Reason != "entry_dte" {
					t.Fatal(root, dte, r, refused)
				}
				continue
			}
			if len(refused) != 0 || len(r.Marks) != 1 || r.Marks[0].Book.Long != long || r.Marks[0].Book.Short != short {
				t.Fatal(root, dte, r, refused)
			}
			limits.Width = money.MustParse("0.0999999999999999")
			if r, refused = run(limits); len(r.Marks) != 0 || len(refused) != 1 || refused[0].Leg != long || refused[0].Reason != "absolute_spread" {
				t.Fatal("custom width", r, refused)
			}
		}
	}
}

func TestFilteredWatchAuthentication(t *testing.T) {
	first := callObservation(t, "2025-02-06", 19, "3", "3.474")
	wide := callObservation(t, "2025-02-13", 19, "2", "4.50")
	exit := callObservation(t, "2025-02-19", 19, "4", "6")
	records := []Snapshot{first, wide, exit}
	run := func(records []Snapshot) (SnapshotReplay, []SpreadRejection, error) {
		return FilteredForwardSnapshots(records, "SPY", money.Int(101), money.Int(250), money.MustParse("0.65"), 2, DefaultSpreadLimits())
	}
	expected, err := ForwardSnapshots(records, "SPY", money.Int(101), money.Int(250), money.MustParse("0.65"), 2)
	if err != nil {
		t.Fatal(err)
	}
	got, refused, err := run(records)
	if err != nil || len(refused) != 0 || !reflect.DeepEqual(got, expected) || got.Marks[2].Book.Realized != money.Int(40) {
		t.Fatal("entry filter affected a held position", got, refused, err)
	}
	forged := first
	forged.Name = wide.Name
	rejected := callObservation(t, "2025-02-06", 19, "1", "3.474")
	for _, series := range [][]Snapshot{
		nil, {forged}, {first, first}, {first, wide, forged}, {rejected, forged},
		{fixtureDay(t, "2027-01-05", `"feed":`, `"extra":1,"feed":`)},
		{fixtureDay(t, "2027-01-05", `"feed":`, `"feed":"indicative","feed":`)},
		{fixtureDay(t, "2027-01-05", "14:45:00", "99:00:00")},
		{fixtureDay(t, "2027-01-05", "00105", "00100")},
		{fixtureDay(t, "2027-01-05", "00105", "00095")},
		{fixtureDay(t, "2027-01-05", "270219", "270220")},
		{fixtureDay(t, "2027-01-05", "270219", "270105")},
		{fixtureDay(t, "2027-01-05", `"3"`, `"3e0"`)},
	} {
		if r, bad, err := run(series); err == nil || len(r.Marks) != 0 || bad != nil {
			t.Fatal("accepted unauthenticated history", r, bad)
		}
	}
}
