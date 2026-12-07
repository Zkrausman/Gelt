package main

import (
	"math"
	"os"
	"path/filepath"
	"testing"
)

func TestGeneratedModelsUseBoundedPricingAndPreserveUnavailable(t *testing.T) {
	source := fixtureSource()
	snapshot := buildSnapshot(source)
	if snapshot.AsOf != source.asOf || len(snapshot.Rows) != 4 {
		t.Fatalf("unexpected fixture shape: %+v", snapshot)
	}
	wantModels := []ModelResult{
		{MidpointPrice: 4.25, ImpliedVolatility: 0.35444958068415866, Delta: 0.5304396906666183, Gamma: 0.03814701516089217, Vega: 11.702315165853197, Theta: -20.2797460176017, Rho: 4.646830997923771},
		{MidpointPrice: 0.15, ImpliedVolatility: 0.018425870328064777, Delta: -0.3110483396767476, Gamma: 0.47317106167254486, Vega: 14.317594580951805, Theta: -0.0877357015737148, Rho: -5.705977923966703},
		{MidpointPrice: 2.35, ImpliedVolatility: 0.48740629789172085, Delta: 0.2849396070097084, Gamma: 0.02367429411312568, Vega: 9.98676743956348, Theta: -23.243825538162096, Rho: 2.4890082756280596},
	}
	for i := range wantModels {
		row := snapshot.Rows[i]
		if row.Model == nil {
			t.Fatalf("complete row %s has no model output", row.ID)
		}
		if !finite(row.Model.ImpliedVolatility) || row.Model.ImpliedVolatility < 0.01 || row.Model.ImpliedVolatility > 5 ||
			!finite(row.Model.Delta) || !finite(row.Model.Gamma) || !finite(row.Model.Vega) || !finite(row.Model.Theta) || !finite(row.Model.Rho) {
			t.Fatalf("nonfinite or out-of-domain output for %s: %+v", row.ID, row.Model)
		}
		got := []float64{row.Model.MidpointPrice, row.Model.ImpliedVolatility, row.Model.Delta, row.Model.Gamma, row.Model.Vega, row.Model.Theta, row.Model.Rho}
		want := []float64{wantModels[i].MidpointPrice, wantModels[i].ImpliedVolatility, wantModels[i].Delta, wantModels[i].Gamma, wantModels[i].Vega, wantModels[i].Theta, wantModels[i].Rho}
		for field := range want {
			if math.Abs(got[field]-want[field]) > 1e-9 {
				t.Errorf("%s model field %d = %.12g; want %.12g", row.ID, field, got[field], want[field])
			}
		}
	}
	if snapshot.Rows[3].Model != nil {
		t.Fatalf("missing quote was filled with invented model values: %+v", snapshot.Rows[3])
	}
}

func TestModelUnavailableForIncompleteOrInvalidInputs(t *testing.T) {
	source := fixtureSource()
	row := source.rows[0]
	for name, tc := range map[string]struct {
		asOf        string
		row         sourceRow
		assumptions *ModelAssumptions
	}{
		"missing assumptions":     {source.asOf, row, nil},
		"invalid spot assumption": {source.asOf, row, &ModelAssumptions{UnderlyingSpot: 0, AnnualRate: 0.02}},
		"missing bid":             {source.asOf, sourceRow{side: row.side, expiration: row.expiration, strike: row.strike, ask: row.ask}, &source.assumptions},
		"missing ask":             {source.asOf, sourceRow{side: row.side, expiration: row.expiration, strike: row.strike, bid: row.bid}, &source.assumptions},
		"negative bid":            {source.asOf, sourceRow{id: row.id, side: row.side, expiration: row.expiration, strike: row.strike, bid: number(-1), ask: row.ask}, &source.assumptions},
		"ask below bid":           {source.asOf, sourceRow{id: row.id, side: row.side, expiration: row.expiration, strike: row.strike, bid: number(4), ask: number(3)}, &source.assumptions},
		"nonfinite quote":         {source.asOf, sourceRow{id: row.id, side: row.side, expiration: row.expiration, strike: row.strike, bid: number(math.NaN()), ask: row.ask}, &source.assumptions},
		"invalid as-of date":      {"not-a-date", row, &source.assumptions},
		"invalid expiration date": {source.asOf, sourceRow{id: row.id, side: row.side, expiration: "2027-02-30", strike: row.strike, bid: row.bid, ask: row.ask}, &source.assumptions},
		"expired":                 {source.asOf, sourceRow{id: row.id, side: row.side, expiration: source.asOf, strike: row.strike, bid: row.bid, ask: row.ask}, &source.assumptions},
		"outside time domain":     {source.asOf, sourceRow{id: row.id, side: row.side, expiration: "2040-01-15", strike: row.strike, bid: row.bid, ask: row.ask}, &source.assumptions},
		"invalid side":            {source.asOf, sourceRow{id: row.id, side: "invalid", expiration: row.expiration, strike: row.strike, bid: row.bid, ask: row.ask}, &source.assumptions},
		"zero midpoint":           {source.asOf, sourceRow{id: row.id, side: row.side, expiration: row.expiration, strike: row.strike, bid: number(0), ask: number(0)}, &source.assumptions},
		"unbracketed midpoint":    {source.asOf, sourceRow{id: row.id, side: row.side, expiration: row.expiration, strike: row.strike, bid: number(1000), ask: number(1000)}, &source.assumptions},
	} {
		t.Run(name, func(t *testing.T) {
			if got := calculateModel(tc.asOf, tc.row, tc.assumptions); got != nil {
				t.Fatalf("incomplete/invalid row produced values: %+v", got)
			}
		})
	}
}

func TestCommittedGeneratedSnapshotMatchesPricing(t *testing.T) {
	got, err := renderSnapshot(fixtureSource())
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join("..", "..", defaultOutputPath)
	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read committed generated snapshot: %v", err)
	}
	if string(got) != string(want) {
		t.Fatalf("%s is stale; run go run ./cmd/options-fixture-generator", path)
	}
}
