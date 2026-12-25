package options

import (
	"encoding/json"
	"reflect"
	"testing"
	"time"

	"gelt/internal/money"
)

func TestCorpusAuditMarkets(t *testing.T) {
	const day = "2025-02-07"
	first := observed(t, day, 15,
		chainQuote{"IBIT250221C00050000", "0", "1", ""},
		chainQuote{"IBIT250221C00051000", "1", "0", ""},
		chainQuote{"QQQ250221C00100000", "2", "1", ""},
		chainQuote{"QQQ250221C00101000", "2", "3", day + "T14:44:59.999999999Z"},
		chainQuote{callShort, "2", "3", day + "T14:45:00Z"},
		chainQuote{callWing, "1", "1", ""})
	second := observed(t, day, 16,
		chainQuote{"QQQ250221P00100000", "3", "4", ""},
		chainQuote{"QQQ250221P00101000", "9", "10", ""},
		chainQuote{callShort, "1", "2", ""})
	r, err := (ContractTerms{}).AuditCorpus([]Snapshot{first, second}, 2)
	if err != nil {
		t.Fatal(err)
	}
	if len(r.Roots) != 3 || *r.Roots["IBIT"] != (CorpusStats{Captures: 1, Quotes: 2, RejectedZero: 2, UnverifiedQuotes: 2}) {
		t.Fatal(r.Roots)
	}
	check := func(s *CorpusStats, captures, quotes, zero, crossed, stale int, median, p90 money.Decimal) {
		t.Helper()
		if s.Captures != captures || s.Quotes != quotes || s.RejectedZero != zero ||
			s.RejectedCrossed != crossed || s.RejectedStale != stale || s.UnverifiedQuotes != quotes ||
			s.MedianSpreadBPS == nil || *s.MedianSpreadBPS != median || s.P90SpreadBPS == nil || *s.P90SpreadBPS != p90 {
			t.Fatalf("wrong market stats %+v", s)
		}
	}
	check(r.Roots["QQQ"], 2, 4, 0, 1, 1, money.Int(1750), money.Int(2500))
	check(r.Roots["SPY"], 2, 3, 0, 0, 0, money.Int(10000).Quo(money.Int(3)), money.Int(5000))
	check(&r.Aggregate, 2, 9, 2, 1, 1, money.Int(2500), money.Int(5000))
}

func TestCorpusAuditPercentileRanks(t *testing.T) {
	var stats CorpusStats
	var values []money.Decimal
	for i := int64(10); i > 0; i-- {
		values = append(values, money.Int(i).Quo(money.Int(3)))
	}
	stats.percentiles(values)
	if *stats.MedianSpreadBPS != money.Int(11).Quo(money.Int(6)) || *stats.P90SpreadBPS != money.Int(3) {
		t.Fatal(stats)
	}
}

func TestCorpusAuditVerticalBounds(t *testing.T) {
	const day = "2025-02-07"
	for _, tc := range []struct {
		name, date, short, wing, bid, ask string
		closeDTE, debit, credit           int
	}{
		{"call 14 DTE", day, callShort, callWing, "1.2", "1.3", 2, 1, 1},
		{"put 45 DTE", "2025-01-07", putShort, putWing, "1.2", "1.3", 44, 1, 1},
		{"13 DTE", "2025-02-08", callShort, callWing, "1.2", "1.3", 2, 0, 0},
		{"close due", day, callShort, callWing, "1.2", "1.3", 14, 0, 0},
		{"debit cap", day, callShort, "SPY250221C00105000", "3.4", "3.5", 2, 1, 0},
		{"over debit cap", day, callShort, "SPY250221C00105000", "3.4", "3.5000000000000001", 2, 0, 0},
		{"gross cap", day, callShort, "SPY250221C00102500", "1.2", "1.3", 2, 1, 1},
		{"premium cannot fund width", day, callShort, "SPY250221C00102501", "1.2", "1.3", 2, 1, 0},
		{"zero credit", day, callShort, callWing, "1.1", "1.2", 2, 1, 0},
		{"zero debit", day, callShort, callWing, "0.9", "1", 2, 0, 0},
		{"debit equals width", day, callShort, callWing, "1.9", "2", 2, 0, 1},
		{"credit equals width", day, callShort, callWing, "2.1", "2.2", 2, 0, 0},
		{"mixed expiry", day, callShort, "SPY250222C00101000", "1.2", "1.3", 2, 0, 0},
		{"mixed right", day, callShort, "SPY250221P00101000", "1.2", "1.3", 2, 0, 0},
		{"mixed root", day, "QQQ250221C00100000", callWing, "1.2", "1.3", 2, 0, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := creditDay(t, tc.date, tc.short, tc.wing, tc.bid, tc.ask, "1", "1.1")
			r, err := creditTerms(t, tc.short, tc.wing).AuditCorpus([]Snapshot{s}, tc.closeDTE)
			if err != nil || r.ContractTermsStatus != "VERIFIED_STANDARD_CONTRACTS" {
				t.Fatal(r, err)
			}
			for _, stats := range []*CorpusStats{&r.Aggregate, r.Roots["SPY"]} {
				if stats.DebitCandidates != tc.debit || stats.CreditCandidates != tc.credit ||
					stats.EligibleDebitPairs != tc.debit || stats.EligibleCreditPairs != tc.credit {
					t.Fatal(stats)
				}
			}
		})
	}
}

func TestCorpusAuditAllPairsAndTerms(t *testing.T) {
	const last = "SPY250221C00102000"
	terms := creditTerms(t, callShort, callWing, last)
	build := func(bid, ask, stamp string) Snapshot {
		return observed(t, "2025-02-07", 15,
			chainQuote{callShort, "1.5", "1.6", ""},
			chainQuote{callWing, bid, ask, stamp},
			chainQuote{last, "1", "1.1", ""})
	}
	good := []Snapshot{build("1.2", "1.3", "")}
	check := func(terms ContractTerms, series []Snapshot, candidates, eligible int) {
		t.Helper()
		r, err := terms.AuditCorpus(series, 2)
		a := r.Aggregate
		if err != nil || a.DebitCandidates != candidates || a.CreditCandidates != candidates ||
			a.EligibleDebitPairs != eligible || a.EligibleCreditPairs != eligible ||
			(a.UnverifiedQuotes > 0) != (r.ContractTermsStatus == "UNVERIFIED_CONTRACT_TERMS") {
			t.Fatal(r, err)
		}
	}
	// The $100/$102 combination adds a $60 debit and a $200 gross-width
	// credit opportunity in addition to the two neighboring pairs.
	check(terms, good, 3, 3)
	const highPut = "SPY250221P00101000"
	puts := observed(t, "2025-02-07", 15,
		chainQuote{putWing, "1", "1.1", ""},
		chainQuote{putShort, "1.2", "1.3", ""},
		chainQuote{highPut, "1.5", "1.6", ""})
	check(creditTerms(t, putWing, putShort, highPut), []Snapshot{puts}, 3, 3)
	check(ContractTerms{}, good, 3, 0)
	check(creditTerms(t, callShort, callWing), good, 3, 1)
	for _, row := range []string{
		`{"multiplier":"10","deliverable_shares":"100","adjusted":false}`,
		`{"multiplier":"100","deliverable_shares":"100","adjusted":true}`,
		`{"multiplier":"100","deliverable_shares":"100","adjusted":false,"cash":"1"}`,
	} {
		check(testTerms(t, map[string]json.RawMessage{
			callShort: json.RawMessage(standardRow), callWing: json.RawMessage(row), last: json.RawMessage(standardRow),
		}), good, 3, 1)
	}
	for _, bad := range []Snapshot{build("0", "1.3", ""), build("1.4", "1.3", ""), build("1.2", "1.3", "2025-02-07T14:44:59Z")} {
		check(terms, []Snapshot{bad}, 1, 1)
	}
}

func TestCorpusAuditPriorDay(t *testing.T) {
	for _, stamp := range []string{"2025-02-06T19:00:00Z", "2025-02-06T23:59:59Z"} {
		s := observed(t, "2025-02-07", 0,
			chainQuote{callShort, "1.2", "1.3", stamp},
			chainQuote{callWing, "1", "1", ""})
		got, err := creditTerms(t, callShort, callWing).AuditCorpus([]Snapshot{s}, 2)
		if err != nil {
			t.Fatal(err)
		}
		for _, stats := range []*CorpusStats{got.Roots["SPY"], &got.Aggregate} {
			if stats.Quotes != 2 || stats.RejectedStale != 1 || stats.DebitCandidates != 0 ||
				stats.CreditCandidates != 0 || stats.MedianSpreadBPS == nil || !stats.MedianSpreadBPS.IsZero() ||
				stats.P90SpreadBPS == nil || !stats.P90SpreadBPS.IsZero() {
				t.Fatal(stats)
			}
		}
		if _, err := decodeSnapshot(s); err == nil {
			t.Fatal("replay accepted prior-day quote")
		}
	}
}

func TestCorpusAuditRefusals(t *testing.T) {
	first := fixtureDay(t, "2027-01-05")
	last := fixtureDay(t, "2027-01-07")
	badHash := last
	badHash.Name = first.Name
	duplicate := first
	duplicate.At = first.At.Add(time.Minute)
	refuse := func(records []Snapshot, dte int) {
		t.Helper()
		got, err := (ContractTerms{}).AuditCorpus(records, dte)
		if err == nil || !reflect.DeepEqual(got, CorpusAudit{}) {
			t.Fatalf("accepted invalid corpus %+v", got)
		}
	}
	for _, series := range [][]Snapshot{nil, make([]Snapshot, 257), {badHash}, {last, first}, {first, duplicate},
		{first, fixtureDay(t, "2027-01-05", "3.1000000000000001", "3.1")}} {
		refuse(series, 2)
	}
	for _, change := range [][]string{
		{`"feed":`, `"feed":"indicative","feed":`}, {`"quotes":`, ` "quotes":`},
		{"indicative", "opra"}, {"14:45:00", "25:00:00"}, {"15:00:00", "15:00:00.000000001"},
		{"00105", "00100"}, {"SPY", "XYZ"}, {`"3"`, `"3e0"`}, {"270219", "270222"},
	} {
		refuse([]Snapshot{first, fixtureDay(t, "2027-01-07", change...)}, 2)
	}
	for _, dte := range []int{1, 45} {
		refuse([]Snapshot{first}, dte)
	}
}
