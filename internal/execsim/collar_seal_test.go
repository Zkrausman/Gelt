package execsim

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"
)

func sampleCollarEvidence() collarEvidence {
	return collarEvidence{
		Schema: "gelt.synthetic.collar_calibration.v1", Locked: true, Synthetic: true,
		Quotes: collarQuotes{Schema: "gelt.execsim.equity_quotes.v1", Locked: true, Synthetic: true, Quotes: []collarAsk{
			{"2025-10-31", "sip", "round_lots", "pre_2025_11_03_cta_utp", "100", "1", "100", "10000", false},
			{"2025-11-03", "sip", "shares", "post_2025_11_03_shares", "100.1", "100", "100", "10010", false},
			{"2025-11-04", "sip", "shares", "post_2025_11_03_shares", "100", "100", "100", "10000", false},
		}},
		Observations: collarObservations{Orders: []collarOutcome{
			{"first", "buy", "99.9", "100", "1", "closed_partial", "0.5", "99.98"},
			{"second", "sell", "100", "100", "2", "filled", "2", "100.05"},
			{"third", "buy", "99.9", "100", "1", "expired", "0", "0"},
		}},
	}
}

func pinnedCollar(t *testing.T, e collarEvidence) []byte {
	t.Helper()
	e.Observations.QuotesSHA = collarDigest(e.Quotes)
	e.ObservationsSHA = collarDigest(e.Observations)
	raw, err := json.Marshal(e)
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

func TestCollarSealExposure(t *testing.T) {
	e := sampleCollarEvidence()
	raw := pinnedCollar(t, e)
	seal, err := SealCollarCalibration(raw)
	var got collarSeal
	if err != nil || json.Unmarshal(seal, &got) != nil || VerifyCollarCalibration(raw, seal) != nil ||
		!got.Locked || !got.Synthetic || !got.Normalized || got.Orders != 3 || got.Fills != 2 || got.FullFills != 1 ||
		got.FillRate != "6666.666666666667" || got.FullFillRate != "3333.333333333333" ||
		got.Intended != "400" || got.Filled != "250" || got.Unfinished != "150" ||
		got.Completion != "6250.000000000000" || got.Shortfall != "3750.000000000000" {
		t.Fatal(err, string(seal))
	}
	// A new valid observation with identical exposure still invalidates the retained seal.
	e.Observations.Orders[0].Average = "99.99"
	if VerifyCollarCalibration(pinnedCollar(t, e), seal) == nil {
		t.Fatal("accepted different observations")
	}
}

func TestCollarSealExactBoundary(t *testing.T) {
	e := sampleCollarEvidence()
	e.Quotes.Quotes = e.Quotes.Quotes[:1]
	e.Observations.Orders = e.Observations.Orders[:1]
	q, o := &e.Quotes.Quotes[0], &e.Observations.Orders[0]
	q.Ask, q.Depth, o.Limit, o.Bid = "100.1", "10010", "100.1", "99.9"
	o.Qty, o.Filled, o.Status, o.Average = "1.0000000000000000001", "1", "closed_partial", "100"
	seal, err := SealCollarCalibration(pinnedCollar(t, e))
	if err != nil || !bytes.Contains(seal, []byte(`"unfinished_notional_usd":"0.00000000000000001001"`)) {
		t.Fatal(err, string(seal))
	}
	o.Bid = "99.8999999999999999999"
	if _, err := SealCollarCalibration(pinnedCollar(t, e)); err == nil {
		t.Fatal("rounded an excessive spread down to 20 bps")
	}
}

func TestCollarSealRejectsRehashedInvalidEvidence(t *testing.T) {
	for name, change := range map[string]func(*collarEvidence){
		"schema":           func(e *collarEvidence) { e.Schema = "other" },
		"unlocked":         func(e *collarEvidence) { e.Locked = false },
		"real":             func(e *collarEvidence) { e.Synthetic = false },
		"quote schema":     func(e *collarEvidence) { e.Quotes.Schema = "raw" },
		"quote unlock":     func(e *collarEvidence) { e.Quotes.Locked = false },
		"real quote":       func(e *collarEvidence) { e.Quotes.Synthetic = false },
		"feed":             func(e *collarEvidence) { e.Quotes.Quotes[0].Feed = "iex" },
		"stale era":        func(e *collarEvidence) { e.Quotes.Quotes[0].Date = "2025-11-03" },
		"missing unit":     func(e *collarEvidence) { e.Quotes.Quotes[1].Unit = "" },
		"raw lot":          func(e *collarEvidence) { e.Quotes.Quotes[0].Shares = "1" },
		"scaled twice":     func(e *collarEvidence) { e.Quotes.Quotes[2].Depth = "1000000" },
		"guaranteed":       func(e *collarEvidence) { e.Quotes.Quotes[2].Guaranteed = true },
		"no orders":        func(e *collarEvidence) { e.Quotes.Quotes = nil; e.Observations.Orders = nil },
		"orphan quote":     func(e *collarEvidence) { e.Observations.Orders = e.Observations.Orders[:2] },
		"duplicate order":  func(e *collarEvidence) { e.Observations.Orders[1].ID = "first" },
		"side":             func(e *collarEvidence) { e.Observations.Orders[1].Side = "other" },
		"passive":          func(e *collarEvidence) { e.Observations.Orders[0].Limit = "99.99" },
		"buy above limit":  func(e *collarEvidence) { e.Observations.Orders[0].Average = "100.01" },
		"sell below limit": func(e *collarEvidence) { e.Observations.Orders[1].Average = "99.99" },
		"overfill":         func(e *collarEvidence) { e.Observations.Orders[0].Filled = "1.1" },
		"open partial":     func(e *collarEvidence) { e.Observations.Orders[0].Status = "partial" },
		"false fill":       func(e *collarEvidence) { e.Observations.Orders[2].Status = "filled" },
		"expiration price": func(e *collarEvidence) { e.Observations.Orders[2].Average = "1" },
		"exponent":         func(e *collarEvidence) { e.Observations.Orders[1].Qty = "2e0" },
		"wire overflow":    func(e *collarEvidence) { e.Observations.Orders[0].Qty = strings.Repeat("9", 128) },
	} {
		t.Run(name, func(t *testing.T) {
			e := sampleCollarEvidence()
			change(&e)
			raw := pinnedCollar(t, e)
			if got, err := SealCollarCalibration(raw); err == nil || got != nil || VerifyCollarCalibration(raw, nil) == nil {
				t.Fatal("invalid evidence produced a seal", string(got))
			}
		})
	}
}

func TestCollarSealNoFills(t *testing.T) {
	e := sampleCollarEvidence()
	e.Quotes.Quotes = e.Quotes.Quotes[2:]
	e.Observations.Orders = e.Observations.Orders[2:]
	raw := pinnedCollar(t, e)
	seal, err := SealCollarCalibration(raw)
	var got collarSeal
	if err != nil || json.Unmarshal(seal, &got) != nil || got.Orders != 1 || got.Fills != 0 ||
		got.FillRate != "0.000000000000" || got.Shortfall != "10000.000000000000" ||
		got.Unfinished != "100" || got.Filled != "0" {
		t.Fatal(err, string(seal))
	}
}

func TestCollarSealRejectsUnboundQuotes(t *testing.T) {
	e := sampleCollarEvidence()
	e.Observations.QuotesSHA = collarDigest(e.Quotes)
	e.ObservationsSHA = collarDigest(e.Observations)
	// The replacement quote is internally consistent and the observation
	// pin is still correct. Only the link between the two groups is stale.
	e.Quotes.Quotes[0].Size = "2"
	e.Quotes.Quotes[0].Shares = "200"
	e.Quotes.Quotes[0].Depth = "20000"
	raw, err := json.Marshal(e)
	if err != nil {
		t.Fatal(err)
	}
	if got, err := SealCollarCalibration(raw); err == nil || got != nil {
		t.Fatal("accepted a different quote report")
	}
}
