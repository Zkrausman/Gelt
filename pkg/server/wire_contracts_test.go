package server

import (
	"encoding/json"
	"os"
	"testing"
)

func TestCobaltWireContracts(t *testing.T) {
	data, err := os.ReadFile("../../testdata/wire_contracts.json")
	if err != nil {
		t.Fatal(err)
	}
	var fx struct {
		Rows []struct {
			Input, Cobalt, Expected string
			Scale                   int
		} `json:"wire_decimals"`
	}
	if err = json.Unmarshal(data, &fx); err != nil || len(fx.Rows) != 10 {
		t.Fatal(err, len(fx.Rows))
	}
	for _, r := range fx.Rows[:3] {
		if got := replayAmount(r.Input).Display(); got != r.Cobalt {
			t.Fatal(r, got)
		}
		n, err := fleetNumber(r.Input, r.Scale)
		if err != nil || n.String() != r.Expected {
			t.Fatal(r, n, err)
		}
	}
}
