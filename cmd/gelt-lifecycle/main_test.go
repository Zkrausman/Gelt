package main

import (
	"os"
	"path/filepath"
	"testing"

	"gelt/internal/shadowfleet"
)

func TestReplayExport(t *testing.T) {
	tape := filepath.Join(t.TempDir(), "bars.csv")
	if err := os.WriteFile(tape, []byte("symbol,t,o,h,l,c,v\nBTC/USD,2024-01-01T00:00:00Z,10,10,10,10,0\nETH/USD,2024-01-01T00:00:00Z,20,20,20,20,0\n"), 0600); err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	states, err := shadowfleet.Run(t.Context(), shadowfleet.Options{Mode: "replay", Dir: dir, Tape: tape, Manifests: "../gelt-shadow-fleet/manifests"})
	if err != nil || len(states) == 0 {
		t.Fatal(err)
	}
	args := []string{"-fleet", filepath.Join(dir, "fleet.export.json"), "-policy", "policy.example.json", "-as-of", "2024-01-02T00:00:00Z", "-state", t.TempDir()}
	for _, want := range []int{len(states), 0} {
		if n, err := run(args); err != nil || n != want {
			t.Fatal(n, err)
		}
	}
}
