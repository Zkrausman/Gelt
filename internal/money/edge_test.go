package money

import (
	"encoding/json"
	"math"
	"testing"
)

func TestEdgeDecimalRoundTrip(t *testing.T) {
	for _, tc := range []struct {
		input, exact, wire string
		scale              int
	}{
		{"0", "0", "0.00", 2},
		{"-12.3400", "-12.34", "-12.3400", 4},
		{"1e-18", "0.000000000000000001", "0.000000000000000001", 18},
		{"-1e-18", "-0.000000000000000001", "-0.000000000000000001", 18},
		{"0.005", "0.005", "0.01", 2},
		{"-0.005", "-0.005", "-0.01", 2},
	} {
		t.Run(tc.input, func(t *testing.T) {
			d, err := Parse(tc.input)
			if err != nil {
				t.Fatal(err)
			}
			raw, err := json.Marshal(d)
			if err != nil || string(raw) != tc.exact {
				t.Fatal(string(raw), err)
			}
			var exact Decimal
			if err = json.Unmarshal(raw, &exact); err != nil || exact != d {
				t.Fatal(exact, err)
			}
			w, err := NewWireDecimal(d, tc.scale)
			if err != nil {
				t.Fatal(err)
			}
			raw, err = json.Marshal(w)
			if err != nil || string(raw) != `"`+tc.wire+`"` {
				t.Fatal(string(raw), err)
			}
			var wire WireDecimal
			if err = json.Unmarshal(raw, &wire); err != nil || wire != w {
				t.Fatal(wire, err)
			}
		})
	}
}

func TestEdgeDecimalRejection(t *testing.T) {
	for _, raw := range []string{`"`, `null`, `{}`, `"1/0"`, `"1.2.3"`, `NaN`, `Infinity`, `-Infinity`, `"NaN"`, `"+Inf"`, `"-Inf"`} {
		d := Int(7)
		w := WireDecimal{}
		if json.Unmarshal([]byte(raw), &d) == nil || d != Int(7) {
			t.Errorf("Decimal accepted or mutated on %q", raw)
		}
		if json.Unmarshal([]byte(raw), &w) == nil || w != (WireDecimal{}) {
			t.Errorf("WireDecimal accepted or mutated on %q", raw)
		}
	}
	if _, err := ParseWireDecimal("1e-18"); err == nil {
		t.Fatal("wire exponent accepted")
	}
	for _, x := range []float64{math.NaN(), math.Inf(-1), math.Inf(1)} {
		d := Ratio(x)
		if _, err := json.Marshal(d); d.Valid() || err == nil {
			t.Fatal("nonfinite journal value", x)
		}
		if _, err := NewWireDecimal(d, 2); err == nil {
			t.Fatal("nonfinite wire value", x)
		}
	}
}

func TestEdgeDecimalZeroDivisor(t *testing.T) {
	// Quo inherits big.Rat's panic contract. Invalid JSON is checked separately.
	defer func() {
		if recover() != "division by zero" {
			t.Error("expected division by zero panic")
		}
	}()
	Int(1).Quo(Decimal{})
}
