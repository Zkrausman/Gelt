package options

import (
	"bytes"
	"encoding/json"
	"os"
	"testing"

	"gelt/internal/money"
)

const halfWing = "SPY250221C00100500"

func selectionCase(t *testing.T, wing, bid, ask, spot, fee string) VerticalComparison {
	t.Helper()
	records := []Snapshot{
		creditDay(t, "2025-02-06", callShort, wing, bid, ask, "0.7", "0.7"),
		creditDay(t, "2025-02-07", callShort, wing, "0.89", "0.90", "0.7", "0.7"),
	}
	result, err := creditTerms(t, callShort, wing).CompareWithSelector(records,
		map[string]money.Decimal{"SPY": money.MustParse(spot)}, []string{"SPY"}, money.Int(250), money.MustParse(fee), 14, 1)
	if err != nil || result.Selector == nil || len(result.Selector.Selections) != 3 || result.Selector.Cap != money.Int(75) ||
		!result.Tier3Locked || result.Route != "ROUTE_SHADOW_ONLY" || result.Qualification != "NOT_QUALIFIED" ||
		result.OptionsLiveUnlockUSD != "2500.00" {
		t.Fatal(result, err)
	}
	return result
}

func TestVerticalSelectorStress(t *testing.T) {
	d := money.MustParse
	// With spot nearer the wing, debit orientation is ineligible.
	// The rolling $250 control can fund the $100 width. The selector
	// cannot, despite just $70 net loss and no spread drag.
	gross := selectionCase(t, callWing, "1", "1", "101", "0")
	credit := selectionCase(t, halfWing, "1", "1.0045", "100", "0.65")
	debit := selectionCase(t, callWing, "1.094", "1.1", "100", "0.65")
	wide := selectionCase(t, callWing, "1.0939999999999999", "1.1", "100", "0.65")
	for i, f := range []string{"2.6", "5.2", "7.8"} {
		fees := d(f)
		g := gross.Selector.Selections[i]
		if g.Kind != "NONE" || g.Committed.Sign() != 0 || gross.FeeStress[i].Credit.PeakCommitted != d("100") ||
			wide.Selector.Selections[i].Kind != "NONE" {
			t.Fatal(g, wide.Selector)
		}
		c := credit.Selector.Selections[i]
		if c.Kind != "credit" || c.Long != halfWing || c.Short != callShort || c.Drag != d("150") || c.Fees != fees ||
			c.Committed != d("50").Add(fees) || c.MaxLoss != d("20").Add(fees) || c.Premium != d("30") ||
			c.Realized != d("10").Sub(fees) || c.Closed != credit.Observations[1].Snapshot {
			t.Fatal(c)
		}
		b := debit.Selector.Selections[i]
		if b.Kind != "debit" || b.Long != callShort || b.Short != callWing || b.Drag != d("150") || b.Fees != fees ||
			b.Committed != d("40").Add(fees) || b.MaxLoss != b.Committed || b.Premium != d("40") ||
			b.Realized != d("-21").Sub(fees) || b.Closed != debit.Observations[1].Snapshot {
			t.Fatal(b)
		}
	}
	// A $74 debit plus four $0.25 fees fits exactly, then disappears.
	boundary := selectionCase(t, callWing, "1.44", "1.44", "100", "0.25")
	if s := boundary.Selector.Selections; s[0].Committed != d("75") || s[1].Kind != "NONE" || s[2].Kind != "NONE" {
		t.Fatal(s)
	}
	results := map[string]*VerticalSelector{"credit": credit.Selector, "debit": debit.Selector, "gross_rejected": gross.Selector,
		"above_150_bps": wide.Selector, "fee_boundary": boundary.Selector}
	got, err := json.Marshal(results)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile("../../docs/research/batch34-orthogonal-meanrev-and-options.json")
	var evidence struct {
		Options json.RawMessage `json:"synthetic_options"`
	}
	var want bytes.Buffer
	if err != nil || json.Unmarshal(raw, &evidence) != nil || json.Compact(&want, evidence.Options) != nil || !bytes.Equal(got, want.Bytes()) {
		t.Fatalf("options evidence drift: %s", got)
	}
}

func TestVerticalSelectorRefusals(t *testing.T) {
	tape := comparisonTape(t)
	spots := map[string]money.Decimal{"SPY": money.Int(100)}
	terms := creditTerms(t, callShort, callWing)
	for _, tc := range []struct {
		terms   ContractTerms
		dte     int
		records []Snapshot
	}{
		{ContractTerms{}, 2, tape}, {creditTerms(t, callShort), 2, tape}, {terms, 1, tape},
		{terms, 2, []Snapshot{tape[0], tape[0]}},
		{terms, 2, []Snapshot{tape[0], creditDay(t, "2025-02-07", callShort, halfWing, "1", "1", "0.7", "0.7")}},
	} {
		if r, err := tc.terms.CompareWithSelector(tc.records, spots, []string{"SPY"}, money.Int(75), money.Int(0), tc.dte, 1); err == nil || r.Selector != nil {
			t.Fatal("accepted invalid comparison", r)
		}
	}
	if withinDrag(money.MustParse("0.0150000000000001"), money.Int(1)) || !withinDrag(money.MustParse("0.015"), money.Int(1)) {
		t.Fatal("drag threshold")
	}
}

func TestVerticalSelectorDueAndMissing(t *testing.T) {
	for _, pair := range [][2]string{{callShort, halfWing}, {putShort, "SPY250221P00099500"}} {
		terms := creditTerms(t, pair[0], pair[1])
		tape := []Snapshot{}
		for _, day := range []string{"2025-02-04", "2025-02-05", "2025-02-06", "2025-02-07"} {
			tape = append(tape, creditDay(t, day, pair[0], pair[1], "1", "1", "0.7", "0.7"))
		}
		spots := map[string]money.Decimal{"SPY": money.Int(100)}
		r, err := terms.CompareWithSelector(tape, spots, []string{"SPY"}, money.Int(50), money.Int(0), 15, 1)
		if err != nil || r.Selector.Cap != money.Int(50) {
			t.Fatal(err)
		}
		for _, s := range r.Selector.Selections {
			if s.Kind != "credit" || s.Long != pair[1] || s.Short != pair[0] || s.Closed != tape[2].Name {
				t.Fatal(s)
			}
		}
		legs, err := decodeSnapshot(tape[0])
		if err != nil {
			t.Fatal(err)
		}
		pick := terms.pickVertical(legs, tape[0].At, spots, money.Int(50), money.Int(0), 15)
		if err := terms.flattenVertical(&pick, comparisonTape(t), money.Int(0), 15); err == nil {
			t.Fatal("missing required wing")
		}
	}
}
