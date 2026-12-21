package money

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

type wireContractFixture struct {
	WireDecimals []struct {
		Input    string `json:"input"`
		Scale    int    `json:"scale"`
		Expected string `json:"expected"`
	} `json:"wire_decimals"`
}

func TestWireDecimalGoldenContracts(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("..", "..", "testdata", "wire_contracts.json"))
	if err != nil {
		t.Fatal(err)
	}
	var fx wireContractFixture
	if err := json.Unmarshal(raw, &fx); err != nil {
		t.Fatal(err)
	}
	for _, tc := range fx.WireDecimals {
		var d Decimal
		if err := json.Unmarshal([]byte(`"`+tc.Input+`"`), &d); err != nil {
			var err2 error
			d, err2 = Parse(tc.Input)
			if err2 != nil {
				t.Fatalf("parse %q failed: %v / %v", tc.Input, err, err2)
			}
		}
		w, err := NewWireDecimal(d, tc.Scale)
		if err != nil {
			t.Fatalf("NewWireDecimal(%q, %d): %v", tc.Input, tc.Scale, err)
		}
		if w.String() != tc.Expected || strings.Contains(w.String(), "/") {
			t.Fatalf("input %q scale %d: got %q want %q", tc.Input, tc.Scale, w.String(), tc.Expected)
		}
		b, err := json.Marshal(w)
		if err != nil || string(b) != `"`+tc.Expected+`"` {
			t.Fatalf("marshal %q: got %s err %v", tc.Input, b, err)
		}
		var round WireDecimal
		if err := json.Unmarshal(b, &round); err != nil || round.String() != tc.Expected {
			t.Fatalf("unmarshal %s: got %q err %v", b, round.String(), err)
		}
	}
	var bad WireDecimal
	if err := json.Unmarshal([]byte(`"50/3"`), &bad); err == nil {
		t.Fatal("expected WireDecimal to reject raw rational string 50/3")
	}
}
