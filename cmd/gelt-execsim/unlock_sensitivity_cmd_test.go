package main

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"

	"gelt/internal/execsim"
)

func TestUnlockSensitivityCLI(t *testing.T) {
	var first string
	for range 2 {
		var out, diag bytes.Buffer
		input := strings.NewReader("unused")
		err := run([]string{"-op", "unlock-sensitivity"}, input, &out, &diag)
		if err != nil || input.Len() != len("unused") || diag.Len() != 0 || first != "" && first != out.String() {
			t.Fatal(err, out.String(), diag.String())
		}
		first = out.String()
	}
	var r execsim.UnlockReport
	if strings.Count(first, "\n") != 1 || !strings.HasSuffix(first, "\n") || strings.Contains(first, "/") ||
		json.Unmarshal([]byte(first), &r) != nil || r.Schema != "gelt.execsim.unlock_sensitivity.v1" ||
		!r.Synthetic || !r.Tier3Locked || !r.ShadowOnly || r.LiveAllocated != "0.00" ||
		r.OptionsLiveUnlockUSD != "2500.00" || r.OwnerBTCFloor != "0.000207247" || r.ReserveUSD != "50.00" ||
		len(r.Rows) != 4 || r.Rows[1].LiveOptionsUSD != "0.00" || r.Rows[2].WithVerticals.TotalFeesUSD != "10.685135" ||
		len(r.Probes) != 4 || r.Probes[1].Status != "DUST" {
		t.Fatal(first)
	}
}

func TestUnlockSensitivityCLIRefusals(t *testing.T) {
	if _, err := mode(nil); err == nil || !strings.Contains(err.Error(), unlockUsage) {
		t.Fatal("missing unlock usage")
	}
	for _, args := range [][]string{
		{"-op"}, {"-op", "private-marker"}, {"-op", "unlock-sensitivity", "--live"},
		{"-op", "unlock-sensitivity", "--fixture", "private-marker"},
		{"-op", "unlock-sensitivity", "-op", "unlock-sensitivity"},
		{"-op", "unlock-sensitivity", "--tier3-locked=false"},
	} {
		var out, diag bytes.Buffer
		err := run(args, nil, &out, &diag)
		if err == nil || err.Error() != "usage: gelt-execsim "+unlockUsage || out.Len() != 0 || diag.Len() != 0 {
			t.Fatal(args, err, out.String(), diag.String())
		}
	}
}
