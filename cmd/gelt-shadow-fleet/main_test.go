//go:build linux

package main

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func TestReplayCLI(t *testing.T) {
	if os.Getenv("GELT_FLEET_TEST_CHILD") == "1" {
		os.Args = append([]string{"fleet"}, os.Args[3:]...)
		main()
		os.Exit(0)
	}
	dir := t.TempDir()
	tape := filepath.Join(t.TempDir(), "bars.csv")
	if err := os.WriteFile(tape, []byte("symbol,t,o,h,l,c,v\nBTC/USD,2025-01-01T00:00:00Z,1,2,1,1,0\nETH/USD,2025-01-01T00:00:00Z,1,2,1,2,0\nBTC/USD,2025-01-02T00:00:00Z,1,2,1,1,0\n"), 0600); err != nil {
		t.Fatal(err)
	}
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(exe, "-test.run=^TestReplayCLI$", "--", "-mode", "replay", "-state", dir, "-manifests", "manifests", "-tape", tape) // #nosec G204 -- this test binary
	cmd.Env = append(os.Environ(), "GELT_FLEET_TEST_CHILD=1")
	out, err := cmd.Output()
	var summary []struct{ Mode string }
	if err != nil || json.Unmarshal(out, &summary) != nil || len(summary) != 5 || summary[0].Mode != "replay" {
		t.Fatalf("%v %s", err, out)
	}
	raw, err := os.ReadFile(filepath.Join(dir, "fleet.export.json")) // #nosec G304 -- test fixture
	var x struct {
		Schema    string
		Lifecycle struct{ Strategies []struct{ Stage string } }
		Books     []struct{ Virtual map[string]string }
	}
	if err != nil || json.Unmarshal(raw, &x) != nil || x.Schema != "gelt.synthetic.replay.v1" || len(x.Lifecycle.Strategies) != 5 || x.Lifecycle.Strategies[0].Stage != "replay" || len(x.Books) != 5 || x.Books[0].Virtual["Cash"] != "10000000000" {
		t.Fatal(err, string(raw))
	}
}

func TestSpineCLI(t *testing.T) {
	dir, err := os.MkdirTemp("", "spine-cli-")
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := os.RemoveAll(dir); err != nil {
			t.Error(err)
		}
	}()
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	fixture := "../../test/shadow_e2e/testdata/"
	run := func(args ...string) ([]byte, error) {
		flags := []string{"-test.run=^TestReplayCLI$", "--", "-spine", "-state", dir, "-tape", fixture + "bars.json", "-manifests", fixture + "manifests"}
		cmd := exec.Command(exe, append(flags, args...)...) // #nosec G204 -- this test binary
		cmd.Env = append(os.Environ(), "GELT_FLEET_TEST_CHILD=1")
		return cmd.Output()
	}
	for _, args := range [][]string{{"-mode", "live-forward"}, {"-sha256", "wrong"}} {
		if _, err = run(args...); err == nil {
			t.Fatalf("accepted %v", args)
		}
	}
	data, err := run()
	var view struct {
		Fleet     []struct{ Equity string }
		Lifecycle struct {
			Locked bool `json:"tier3_locked"`
		}
	}
	if err != nil || json.Unmarshal(data, &view) != nil || len(view.Fleet) != 2 || view.Fleet[0].Equity != "11408.00" || !view.Lifecycle.Locked {
		t.Fatalf("%v %s", err, data)
	}
}
