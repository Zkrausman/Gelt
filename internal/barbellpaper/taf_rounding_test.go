package barbellpaper

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"
)

func splitTAFExit() (tafExit, tafProvenance) {
	f := tafExit{
		Schema: "gelt.synthetic.taf_rounding.v1", Locked: true, Reserve: "50.00",
		Breaker: "425.00", OwnerFloor: "0.000207247", Symbol: "GLD", Side: "sell",
		Fills: []tafFill{{"f1", "1.125", "100.00"}, {"f2", "1.125", "100.00"}},
	}
	p := tafProvenance{
		Day: "2024-06-12", Rate: "0.0002", Grouping: "per_trade", Rounding: "ceil_cent",
		Assignments: []tafAssignment{{"f1", "t1"}, {"f2", "t2"}},
	}
	return f, p
}

func tafJSON(t *testing.T, f tafExit, p tafProvenance) []byte {
	t.Helper()
	var err error
	f.Provenance, err = json.Marshal(p)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := json.Marshal(f)
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

func verifiedTAF(t *testing.T, f tafExit, p tafProvenance) TAFComparison {
	t.Helper()
	r, err := AuditTAFRounding(tafJSON(t, f, p))
	if err != nil || r.Verdict != "VERIFIED_SYNTHETIC" || r.Comparison == nil ||
		!r.Locked || r.Reserve != "50.00" || r.Breaker != "425.00" || r.OwnerFloor != "0.000207247" {
		t.Fatalf("audit %+v, err %v", r, err)
	}
	return *r.Comparison
}

func TestTAFSplitExit(t *testing.T) {
	f, p := splitTAFExit()
	want := TAFComparison{
		Symbol: "GLD", Day: "2024-06-12", Fills: 2, Trades: 2, Shares: "2.25",
		Notional: "225.00", Rate: "0.0002", Grouping: "per_trade", Rounding: "ceil_cent",
		Unrounded: "0.00045", PerTrade: "0.02", EOD: "0.01", Delta: "0.01",
		DeltaBPS: "0.4444", Selected: "0.02",
	}
	if got := verifiedTAF(t, f, p); got != want {
		t.Fatalf("per trade %+v", got)
	}
	p.Grouping = "eod_aggregate"
	want.Grouping, want.Selected = "eod_aggregate", "0.01"
	if got := verifiedTAF(t, f, p); got != want {
		t.Fatalf("aggregate %+v", got)
	}
}

func TestTAFTradePartition(t *testing.T) {
	f, p := splitTAFExit()
	p.Assignments[1].Trade = "t1"
	together := verifiedTAF(t, f, p)
	if together.Trades != 1 || together.PerTrade != "0.01" || together.EOD != "0.01" ||
		together.DeltaBPS != "0.0000" || together.Selected != "0.01" {
		t.Fatalf("two fills of one trade %+v", together)
	}

	// Split one trade without changing its quantity. The nonadjacent
	// fragments must be joined by identity before the cent ceiling.
	p.Assignments[1].Trade = "t2"
	f.Fills[0].Qty = "0.125"
	f.Fills = append(f.Fills, tafFill{"f3", "1.00", "100.00"})
	p.Assignments = append(p.Assignments, tafAssignment{"f3", "t1"})
	got := verifiedTAF(t, f, p)
	if got.Fills != 3 || got.Trades != 2 || got.PerTrade != "0.02" ||
		got.EOD != "0.01" || got.Notional != "225.00" || got.DeltaBPS != "0.4444" {
		t.Fatal(got)
	}
	slices.Reverse(f.Fills)
	p.Assignments[0], p.Assignments[1] = p.Assignments[1], p.Assignments[0]
	if permuted := verifiedTAF(t, f, p); permuted != got {
		t.Fatalf("order changed comparison %+v", permuted)
	}
}

func TestTAFCentBoundaries(t *testing.T) {
	for _, tc := range []struct {
		shares, raw, perTrade, eod string
	}{
		{"1.999999999", "0.019999999995", "0.02", "0.02"},
		{"2", "0.02", "0.02", "0.02"},
		{"2.000000001", "0.020000000005", "0.03", "0.03"},
		{"4.000000001", "0.030000000005", "0.04", "0.04"},
	} {
		f, p := splitTAFExit()
		p.Rate = "0.005"
		f.Fills[0].Qty, f.Fills[1].Qty = tc.shares, "2"
		got := verifiedTAF(t, f, p)
		if got.Unrounded != tc.raw || got.PerTrade != tc.perTrade || got.EOD != tc.eod {
			t.Fatal(tc, got)
		}
	}
}

func TestTAFExactNotionalBeforeBasisPoints(t *testing.T) {
	f, p := splitTAFExit()
	// $225.045 yields 0.4444 bps. Rounding to $225.05 first yields 0.4443.
	f.Fills[1].Price = "100.04"
	got := verifiedTAF(t, f, p)
	if got.Notional != "225.045" || got.DeltaBPS != "0.4444" {
		t.Fatal(got)
	}
}

func TestTAFMultipleCentsPerTrade(t *testing.T) {
	f, p := splitTAFExit()
	f.Fills[0].Qty, f.Fills[1].Qty = "2", "3"
	f.Fills = append(f.Fills, tafFill{"f3", "3.01", "100.00"})
	p.Assignments = append(p.Assignments, tafAssignment{"f3", "t3"})
	p.Rate, p.Grouping = "0.004", "eod_aggregate"
	got := verifiedTAF(t, f, p)
	// Ceil $0.008, $0.012 and $0.01204 separately or $0.03204 once.
	if got.Unrounded != "0.03204" || got.PerTrade != "0.05" || got.EOD != "0.04" ||
		got.Notional != "801.00" || got.Selected != "0.04" || got.DeltaBPS != "0.1248" {
		t.Fatal(got)
	}
	p.Assignments = nil
	requireTAFHold(t, tafJSON(t, f, p))
}

func requireTAFHold(t *testing.T, raw []byte) {
	t.Helper()
	got, err := AuditTAFRounding(raw)
	if err != nil || got.Verdict != "HOLD_MISSING_FEE_PROVENANCE" ||
		got.Comparison != nil || !got.Locked || got.OwnerFloor != "0.000207247" ||
		got.Breaker != "425.00" || got.Reserve != "50.00" {
		t.Fatalf("expected a hold without a fee, got %+v, err %v", got, err)
	}
}

func TestTAFHoldOnUncertainProvenance(t *testing.T) {
	for name, mutate := range map[string]func(*tafProvenance){
		"no grouping":          func(p *tafProvenance) { p.Grouping = "" },
		"per fill":             func(p *tafProvenance) { p.Grouping = "per_fill" },
		"two modes":            func(p *tafProvenance) { p.Grouping = "per_trade,eod_aggregate" },
		"unspecified rounding": func(p *tafProvenance) { p.Rounding = "" },
		"nearest":              func(p *tafProvenance) { p.Rounding = "nearest_cent" },
		"wrong day":            func(p *tafProvenance) { p.Day = "2024-06-31" },
		"zero":                 func(p *tafProvenance) { p.Rate = "0" },
		"negative":             func(p *tafProvenance) { p.Rate = "-0.0002" },
		"whole cent":           func(p *tafProvenance) { p.Rate = "0.01" },
		"scientific":           func(p *tafProvenance) { p.Rate = "2e-4" },
		"rate precision":       func(p *tafProvenance) { p.Rate = "0.0000000001" },
		"no assignments":       func(p *tafProvenance) { p.Assignments = nil },
		"incomplete":           func(p *tafProvenance) { p.Assignments = p.Assignments[:1] },
		"unmatched":            func(p *tafProvenance) { p.Assignments[1].Fill = "f3" },
		"ambiguous":            func(p *tafProvenance) { p.Assignments[1].Fill = "f1" },
		"repeated":             func(p *tafProvenance) { p.Assignments[1] = p.Assignments[0] },
		"blank":                func(p *tafProvenance) { p.Assignments[1].Trade = "" },
		"padded":               func(p *tafProvenance) { p.Assignments[1].Trade = "t1 " },
	} {
		t.Run(name, func(t *testing.T) {
			f, p := splitTAFExit()
			mutate(&p)
			requireTAFHold(t, tafJSON(t, f, p))
		})
	}
}

func TestTAFHoldOnAmbiguousWire(t *testing.T) {
	f, p := splitTAFExit()
	p.Assignments[1].Trade = "t1" // equal fees still need provenance
	raw := string(tafJSON(t, f, p))
	for _, tc := range []struct{ from, to string }{
		{`"grouping":"per_trade",`, ""},
		{`"rounding":"ceil_cent",`, ""},
		{`"trade_date":"2024-06-12",`, ""},
		{`"grouping":"per_trade"`, `"grouping":null`},
		{`"grouping":"per_trade"`, `"grouping":["per_trade","eod_aggregate"]`},
		{`"rounding":`, `"rounding":"nearest","rounding":`},
		{`"grouping":`, `"grouping":"eod_aggregate","grouping":`},
		{`"trade_id":`, `"trade_id":"t2","trade_id":`},
		{`"grouping":`, `"grouping_override":"eod_aggregate","grouping":`},
		{`"fee_provenance":`, `"fee_provenance":{},"fee_provenance":`},
	} {
		requireTAFHold(t, []byte(strings.Replace(raw, tc.from, tc.to, 1)))
	}
	without, _, _ := strings.Cut(raw, `,"fee_provenance":`)
	requireTAFHold(t, []byte(without+"}"))
	requireTAFHold(t, []byte(without+`,"fee_provenance":null}`))
}

func TestTAFRejectInvalidExit(t *testing.T) {
	f, p := splitTAFExit()
	raw := string(tafJSON(t, f, p))
	for _, tc := range []struct{ from, to string }{
		{"true", "false"}, {"50.00", "49.99"}, {"425.00", "424.99"},
		{"0.000207247", "0.000207246"}, {"GLD", "BTC/USD"}, {"sell", "buy"},
		{"f1", "f2"}, {"1.125", "0"}, {"1.125", "-1.125"}, {"100.00", "0.00"},
		{`"1.125"`, "1.125"}, {"synthetic", "account"},
	} {
		if got, err := AuditTAFRounding([]byte(strings.Replace(raw, tc.from, tc.to, 1))); err == nil || got != (TAFRoundingAudit{}) {
			t.Fatal(tc, got, err)
		}
	}
	f.Fills = []tafFill{}
	for _, bad := range [][]byte{tafJSON(t, f, p), []byte(raw + "{}"), []byte(raw + strings.Repeat(" ", 4<<20))} {
		if _, err := AuditTAFRounding(bad); err == nil {
			t.Fatal("invalid fixture accepted")
		}
	}
}
