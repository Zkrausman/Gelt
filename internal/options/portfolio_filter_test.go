package options

import (
	"encoding/json"
	"fmt"
	"reflect"
	"slices"
	"testing"
	"time"

	"gelt/internal/money"
)

const standardRow = `{"multiplier":"100","deliverable_shares":"100","adjusted":false}`

func testTerms(t *testing.T, rows map[string]json.RawMessage) ContractTerms {
	t.Helper()
	data, err := json.Marshal(rows)
	if err != nil {
		t.Fatal(err)
	}
	terms, err := ParseContractTerms(data)
	if err != nil {
		t.Fatal(err)
	}
	return terms
}

func TestPortfolioContractGuard(t *testing.T) {
	const long, short = "SPY250221C00100000", "SPY250221C00105000"
	records := []Snapshot{callObservation(t, "2025-02-07", 19, "2", "2.224"), callObservation(t, "2025-02-10", 19, "2", "4")}
	spots := map[string]money.Decimal{"SPY": money.Int(101)}
	cash, fee := money.Int(250), money.MustParse("0.65")
	roots := []string{"SPY"}
	limits := DefaultSpreadLimits()
	checkRefused := func(t *testing.T, r FilteredPortfolioReplay, err error, leg string) {
		t.Helper()
		want := []SpreadRejection{{Long: long, Short: short, Leg: leg, Reason: "nonstandard_contract"}}
		if err != nil || !r.Tier3Locked || r.Route != "ROUTE_SHADOW_ONLY" || r.OptionsLiveUnlockUSD != "2500.00" ||
			len(r.Marks) != 0 || !r.Committed.IsZero() || !slices.Equal(r.SkippedRoots, roots) || !slices.Equal(r.Rejections["SPY"], want) {
			t.Fatal(r, err)
		}
	}
	without, err := ReplayPortfolioFiltered(records, spots, roots, cash, fee, 2, limits)
	checkRefused(t, without, err, long)

	for _, leg := range []string{long, short} {
		for name, raw := range map[string]string{
			"absent":             "",
			"null":               "null",
			"adjusted":           `{"multiplier":"100","deliverable_shares":"100","adjusted":true}`,
			"mini":               `{"multiplier":"10","deliverable_shares":"100","adjusted":false}`,
			"adjusted shares":    `{"multiplier":"100","deliverable_shares":"99","adjusted":false}`,
			"unknown adjustment": `{"multiplier":"100","deliverable_shares":"100"}`,
			"null adjustment":    `{"multiplier":"100","deliverable_shares":"100","adjusted":null}`,
			"numeric":            `{"multiplier":100,"deliverable_shares":"100","adjusted":false}`,
			"cash component":     `{"multiplier":"100","deliverable_shares":"100","adjusted":false,"cash":"1"}`,
			"case alias":         `{"multiplier":"100","deliverable_shares":"100","Adjusted":false}`,
		} {
			t.Run(leg+"/"+name, func(t *testing.T) {
				rows := map[string]json.RawMessage{long: json.RawMessage(standardRow), short: json.RawMessage(standardRow)}
				if raw == "" {
					delete(rows, leg)
				} else {
					rows[leg] = json.RawMessage(raw)
				}
				got, err := testTerms(t, rows).ReplayPortfolioFiltered(records, spots, roots, cash, fee, 2, limits)
				checkRefused(t, got, err, leg)
			})
		}
	}

	verified := testTerms(t, map[string]json.RawMessage{long: json.RawMessage(standardRow), short: json.RawMessage(standardRow)})
	got, err := verified.ReplayPortfolioFiltered(records, spots, roots, cash, fee, 2, limits)
	if err != nil || len(got.Marks) != 2 || got.Committed != money.Int(125) || len(got.Rejections) != 0 ||
		got.Marks[0].OpenRisk != money.Int(125) || got.Marks[1].Cash != money.Int(215) || !got.Marks[1].OpenRisk.IsZero() {
		t.Fatal(got, err)
	}
	for _, encoded := range []string{
		`{"multiplier":"\u003100","deliverable_shares":"100","adjusted":false}`,
		`{"multiplier":"100","deliverable_shares":"1\u00300","adjusted":false}`,
	} {
		terms := testTerms(t, map[string]json.RawMessage{long: json.RawMessage(encoded), short: json.RawMessage(standardRow)})
		replay, err := terms.ReplayPortfolioFiltered(records, spots, roots, cash, fee, 2, limits)
		if err != nil || !reflect.DeepEqual(replay, got) {
			t.Errorf("escaped terms changed replay: %s, got %+v, %v", encoded, replay, err)
		}
	}
	// Same verified entry and wide held quotes. Losing either attestation
	// on the exit date must invalidate the entire receipt before marking.
	for _, lost := range []string{long, short} {
		rows := map[string]json.RawMessage{long: json.RawMessage(standardRow), short: json.RawMessage(standardRow)}
		delete(rows, lost)
		partial := testTerms(t, rows)
		var dates []time.Time
		replay, err := replayFiltered(records, spots, roots, cash, fee, 2, limits, func(at time.Time) ContractTerms {
			dates = append(dates, at)
			if at.Equal(records[0].At) {
				return verified
			}
			return partial
		})
		if err == nil || !reflect.DeepEqual(replay, FilteredPortfolioReplay{}) || !slices.Equal(dates, []time.Time{records[0].At, records[1].At}) {
			t.Fatal(lost, dates, replay, err)
		}
	}
}

func TestContractTermsAmbiguity(t *testing.T) {
	for _, raw := range []string{
		`null`, `[]`, `{}{}`, `{`, `{"bad":{}}`, `{"SPY250221C00100000":`,
		`{"SPY250221C00100000":null,"\u0053PY250221C00100000":` + standardRow + `}`,
		`{"SPY250221C00100000":{"adjusted":true,"\u0061djusted":false,"multiplier":"100","deliverable_shares":"100"}}`,
	} {
		if _, err := ParseContractTerms([]byte(raw)); err == nil {
			t.Fatalf("accepted %s", raw)
		}
	}
}

func TestFilteredPortfolioFunding(t *testing.T) {
	roots := []string{"SPY", "IBIT", "QQQ"}
	spots := map[string]money.Decimal{}
	rows := map[string]json.RawMessage{}
	var quotes []chainQuote
	for _, root := range []string{"IBIT", "QQQ", "SPY"} {
		spots[root] = money.Int(101)
		pair := portfolioPair(root, "250221", "2", "2.224")
		for _, q := range pair {
			rows[q.Symbol] = json.RawMessage(standardRow)
		}
		quotes = append(quotes, pair...)
	}
	terms := testTerms(t, rows)
	records := []Snapshot{observed(t, "2025-02-07", 19, slices.Clone(quotes)...), observed(t, "2025-02-10", 19, slices.Clone(quotes)...)}
	d := money.MustParse
	for _, raw := range []string{"5000", "250", "249.9999999999999999", "125"} {
		cash := d(raw)
		ref, err := ReplayPortfolio(records, spots, roots, cash, d("0.65"), 2)
		if err != nil {
			t.Fatal(err)
		}
		got, err := terms.ReplayPortfolioFiltered(records, spots, roots, cash, d("0.65"), 2, DefaultSpreadLimits())
		if err != nil || !reflect.DeepEqual(got.PortfolioReplay, ref) || len(got.Rejections) != len(ref.SkippedRoots) ||
			!slices.Equal(roots, []string{"SPY", "IBIT", "QQQ"}) {
			t.Fatal(raw, got, err)
		}
		for _, root := range ref.SkippedRoots {
			if bad := got.Rejections[root]; len(bad) != 1 || bad[0].Reason != "unfunded" {
				t.Fatal(root, bad)
			}
		}
	}

	// Skip the first root before it can consume the remaining two stakes.
	quotes[0].Timestamp = "2025-02-07T18:44:59.999999999Z"
	records[0] = observed(t, "2025-02-07", 19, quotes...)
	got, err := terms.ReplayPortfolioFiltered(records, spots, roots, d("5000"), d("0.65"), 2, DefaultSpreadLimits())
	if err != nil || got.Committed != d("250") || !slices.Equal(got.SkippedRoots, []string{"IBIT"}) ||
		len(got.Rejections["IBIT"]) != 1 || got.Rejections["IBIT"][0].Reason != "stale_quote" ||
		len(got.Marks) != 2 || len(got.Marks[0].Positions) != 2 || got.Marks[0].Positions[0].Root != "QQQ" ||
		got.Marks[0].Positions[1].Root != "SPY" {
		t.Fatal(got, err)
	}
}

func TestFilteredPortfolioAdjacencyAndExits(t *testing.T) {
	const short, middle, long = "SPY250221P00095000", "SPY250221P00100000", "SPY250221P00105000"
	rows := map[string]json.RawMessage{short: json.RawMessage(standardRow), long: json.RawMessage(standardRow)}
	var records []Snapshot
	for _, day := range []int{7, 10, 11, 12, 13, 14, 18, 19, 20} {
		ask := "2.224"
		if day > 7 {
			ask = "4"
		}
		records = append(records, observed(t, fmt.Sprintf("2025-02-%02d", day), 19,
			chainQuote{short, "0.9", "1.05", ""}, chainQuote{middle, "1", "1.1", ""}, chainQuote{long, "2", ask, ""}))
	}
	run := func(series []Snapshot, limits SpreadLimits) (FilteredPortfolioReplay, error) {
		return testTerms(t, rows).ReplayPortfolioFiltered(series, map[string]money.Decimal{"SPY": money.Int(104)}, []string{"SPY"}, money.Int(250), money.MustParse("0.65"), 2, limits)
	}
	limits := DefaultSpreadLimits()
	got, err := run(records, limits)
	if err != nil || len(got.Marks) != 0 || len(got.Rejections["SPY"]) != 2 {
		t.Fatal(got, err)
	}
	for _, r := range got.Rejections["SPY"] {
		if r.Leg != middle || r.Reason != "nonstandard_contract" {
			t.Fatal(r)
		}
	}
	reject := func(series []Snapshot, limits SpreadLimits) {
		t.Helper()
		if got, err := run(series, limits); err == nil || !reflect.DeepEqual(got, FilteredPortfolioReplay{}) {
			t.Fatal("partial result", got)
		}
	}
	broken := slices.Clone(records)
	broken[1].Name = records[0].Name
	reject(broken, limits)
	rows[middle] = json.RawMessage(standardRow)
	got, err = run(records, limits)
	if err != nil || len(got.Marks) != 9 || len(got.Marks[0].Positions) != 1 {
		t.Fatal(got, err)
	}
	book := got.Marks[0].Positions[0].Book
	if book.Long != long || book.Short != middle || got.Marks[6].OpenRisk != money.Int(125) ||
		!got.Marks[7].OpenRisk.IsZero() || got.Marks[7].Cash != money.Int(215) ||
		!reflect.DeepEqual(got.Marks[7].Positions, got.Marks[8].Positions) {
		t.Fatal(got)
	}
	reject(records[1:2], limits)
	reject(append([]Snapshot{records[0]}, records[2:]...), limits)
	reject(records, SpreadLimits{})
	broken[1] = observed(t, "2025-02-10", 19, chainQuote{short, "1", "1.1", ""}, chainQuote{long, "2", "2.1", ""})
	reject(broken, limits)
}
