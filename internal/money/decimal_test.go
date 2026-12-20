package money

import (
	"encoding/json"
	"testing"
)

func TestExactCycles(t *testing.T) {
	var values []Decimal
	if err := json.Unmarshal([]byte(`[0.1,"0.20",3e-1,0.000207901,"0.000000520",0.000207381,0.000207247]`), &values); err != nil {
		t.Fatal(err)
	}
	a, b, c, gross, fee, net, floor := values[0], values[1], values[2], values[3], values[4], values[5], values[6]
	third := Int(1).Quo(Int(3))
	for range 1000 {
		if a.Add(b) != c || gross.Sub(fee) != net || net.Sub(floor).String() != "0.000000134" || third.Mul(Int(3)) != Int(1) {
			t.Fatal("precision drift")
		}
		raw, err := json.Marshal([]Decimal{a.Add(b).Sub(b), gross.Sub(fee).Add(fee), third})
		if err != nil {
			t.Fatal(err)
		}
		var saved []Decimal
		if err = json.Unmarshal(raw, &saved); err != nil {
			t.Fatal(err)
		}
		a, gross, third = saved[0], saved[1], saved[2]
	}
}
func TestRejectInvalidDecimals(t *testing.T) {
	for _, raw := range []string{`"NaN"`, `"1.0x"`, `"0x10"`, `"1/0"`, `"1/2"`, `"1e99999999"`, `null`, `true`, `1e309`} {
		var d Decimal
		if json.Unmarshal([]byte(raw), &d) == nil {
			t.Errorf("accepted %s", raw)
		}
	}
}
