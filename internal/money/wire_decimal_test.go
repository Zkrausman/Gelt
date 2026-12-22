package money_test

import (
	"encoding/json"
	"math/big"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"gelt/internal/money"
	"gelt/internal/shadowfleet"
)

func TestWireDecimalGoldenContracts(t *testing.T) {
	raw, err := os.ReadFile("../../testdata/wire_contracts.json")
	if err != nil {
		t.Fatal(err)
	}
	var fx struct {
		Decimals []struct {
			Input, Expected, Floor string
			Scale                  int
			HalfEven               string `json:"half_even"`
		} `json:"wire_decimals"`
		Parse []struct {
			Token json.RawMessage
			OK    bool
		} `json:"wire_parse"`
	}
	if err = json.Unmarshal(raw, &fx); err != nil || len(fx.Decimals) != 10 || len(fx.Parse) != 7 {
		t.Fatal(err, len(fx.Decimals), len(fx.Parse))
	}
	for _, tc := range fx.Decimals {
		var d money.Decimal
		if err = json.Unmarshal([]byte(`"`+tc.Input+`"`), &d); err != nil {
			t.Fatal(tc, err)
		}
		w, err := money.NewWireDecimal(d, tc.Scale)
		if err != nil || w.String() != tc.Expected || strings.Contains(w.String(), "/") {
			t.Fatal(tc, w, err)
		}
		b, err := json.Marshal(w)
		if err != nil || string(b) != `"`+tc.Expected+`"` {
			t.Fatal(tc, string(b), err)
		}
		var round money.WireDecimal
		if err = json.Unmarshal(b, &round); err != nil || round.String() != tc.Expected {
			t.Fatal(tc, round, err)
		}
		if tc.HalfEven != "" {
			r, ok := new(big.Rat).SetString(tc.Input)
			if !ok || r.FloatString(tc.Scale) != tc.Expected || w.String() == tc.HalfEven {
				t.Fatal(tc, w)
			}
		}
		if tc.Floor != "" {
			verifyFleetFloor(t, tc.Input, tc.Floor)
		}
	}
	for _, scale := range []int{-1, 19} {
		if _, err := money.NewWireDecimal(money.Int(1), scale); err == nil {
			t.Fatal(scale)
		}
	}
	for _, row := range fx.Parse {
		var w money.WireDecimal
		if err := json.Unmarshal(row.Token, &w); (err == nil) != row.OK || row.OK && string(row.Token) != `"`+w.String()+`"` {
			t.Fatal(string(row.Token), w, err)
		}
	}
	for _, n := range []int{128, 129} {
		var w money.WireDecimal
		if err := json.Unmarshal([]byte(`"`+strings.Repeat("1", n)+`"`), &w); (err == nil) != (n == 128) {
			t.Fatal(n, err)
		}
	}
}

// A fee-free day-five buy at 104000 routes the unrounded quantity through
// shadowfleet's private floor function before any display rounding.
func verifyFleetFloor(t *testing.T, input, want string) {
	t.Helper()
	const root = "../../test/shadow_e2e/testdata/"
	raw, err := os.ReadFile(root + "manifests/btc.json")
	if err != nil {
		t.Fatal(err)
	}
	var m map[string]any
	if err = json.Unmarshal(raw, &m); err != nil {
		t.Fatal(err)
	}
	// Scale the prices so the buy clears shadowfleet's $10 minimum.
	raw, err = os.ReadFile(root + "bars.json")
	if err != nil {
		t.Fatal(err)
	}
	var bars []shadowfleet.Bar
	if err = json.Unmarshal(raw, &bars); err != nil {
		t.Fatal(err)
	}
	bars = bars[:10]
	b := &bars[8]
	b.O, b.H, b.L, b.C = "104000", "104000", "104000", "104000"
	m["starting_cash"] = money.MustParse(input).Mul(money.MustParse(b.O)).String()
	m["fee_bps"], m["slippage_bps"] = 0, 0
	dir := t.TempDir()
	tape := filepath.Join(t.TempDir(), "bars.json")
	for path, v := range map[string]any{filepath.Join(dir, "btc.json"): m, tape: bars} {
		data, err := json.Marshal(v)
		if err != nil {
			t.Fatal(err)
		}
		if err = os.WriteFile(path, data, 0600); err != nil {
			t.Fatal(err)
		}
	}
	states, err := shadowfleet.Run(t.Context(), shadowfleet.Options{Mode: "replay", Dir: t.TempDir(), Manifests: dir, Tape: tape})
	expected, ok := new(big.Rat).SetString(want)
	if err != nil || !ok || len(states) != 1 || len(states[0].Legs) != 1 || states[0].Legs[0].Qty.Cmp(expected) != 0 {
		t.Fatal(states, err)
	}
}
