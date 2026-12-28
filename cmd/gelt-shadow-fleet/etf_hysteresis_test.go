package main

import (
	"encoding/json"
	"os"
	"testing"

	"gelt/internal/barbell500"
)

func TestHysteresisCLI(t *testing.T) {
	dir, err := os.MkdirTemp("/tmp", "gelt-trainval-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	root, err := os.OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = root.Close() })
	paths := []string{"macro.json", "coinbase.json", "alpaca.json"}
	args := []string{"-op", hysteresisOp, "-etf-tape", dir + "/" + paths[0], "-coinbase-crypto-tape", dir + "/" + paths[1], "-alpaca-crypto-tape", dir + "/" + paths[2]}
	write := func(path string, data []byte) {
		t.Helper()
		if err := root.WriteFile(path, data, 0600); err != nil {
			t.Fatal(err)
		}
	}
	for i, path := range paths {
		data, err := os.ReadFile(weekendTape(t, i != 0))
		if err != nil {
			t.Fatal(err)
		}
		write(path, data)
	}
	var got barbell500.HysteresisReport
	if err := json.Unmarshal(runOperatorCLI(t, 0, args...), &got); err != nil {
		t.Fatal(err)
	}
	if len(got.Rows) != 36 || len(got.Rules) != 4 || !got.Synthetic || !got.Locked || !got.EnforceBreaker || got.Route != barbell500.Route || got.Status != "NOT_QUALIFIED" {
		t.Fatal("unsafe or incomplete report")
	}
	for i, row := range got.Rows {
		if row.ID != got.Rules[i%4].ID || row.Stress != int64(i/4%3+1) || row.Venue != []string{"etf_only", "coinbase", "alpaca"}[i/12] || i%4 == 0 && (row.Delta.Net != "0" || row.Delta.Fees != "0" || row.Delta.DD != "0") {
			t.Fatal(i, row)
		}
		if i < 12 && (row.Metrics.Calmar != nil || row.Metrics.Trips != 0) {
			t.Fatal("idle", row)
		}
	}
	for i, path := range paths {
		raw, err := root.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		for _, bad := range []string{"cutoff", "lock", "pin"} {
			var tape barbell500.Tape
			if err := json.Unmarshal(raw, &tape); err != nil {
				t.Fatal(err)
			}
			switch bad {
			case "cutoff":
				tape.Sessions[len(tape.Sessions)/2] = 1757548800
			case "lock":
				tape.Tier3Locked = false
			case "pin":
				tape.Source = []string{"macro", "coinbase", "alpaca"}[i]
			}
			write(path, forwardJSON(t, tape))
			if out := runOperatorCLI(t, 1, args...); len(out) != 0 {
				t.Fatal("published partial results", bad)
			}
		}
		write(path, raw)
	}
}
