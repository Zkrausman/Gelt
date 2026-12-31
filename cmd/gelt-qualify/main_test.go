package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"

	"strings"
	"testing"
	"time"

	"gelt/pkg/backtest"
	"gelt/pkg/rules"
)

// Run main in the test executable so stdin, stdout and the actual exit
// status are exercised without building another command or using a provider.
func TestQualifyMain(t *testing.T) {
	if os.Getenv("GELT_TEST_QUALIFY_MAIN") == "1" {
		os.Args = append([]string{"gelt-qualify"}, os.Args[3:]...)
		main()
		os.Exit(0)
	}
}

func TestDossierCLI(t *testing.T) {
	t.Parallel()
	parent := t.TempDir()
	dir := filepath.Join(parent, "-barbell-manifest")
	if err := os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = root.Close() }()
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	runAt := func(dir string, code int, stdin []byte, args ...string) []byte {
		t.Helper()
		cmd := exec.CommandContext(t.Context(), exe, append([]string{"-test.run=^TestQualifyMain$", "--"}, args...)...) // #nosec G204 -- current test binary and local fixture arguments only
		cmd.Dir = dir
		cmd.Env = append(os.Environ(), "GELT_TEST_QUALIFY_MAIN=1")
		cmd.Stdin = bytes.NewReader(stdin)
		out, err := cmd.Output()
		if cmd.ProcessState == nil || cmd.ProcessState.ExitCode() != code {
			t.Fatalf("%s %v %s", args, err, out)
		}
		return out
	}
	run := func(code int, stdin []byte, args ...string) []byte {
		t.Helper()
		return runAt(dir, code, stdin, args...)
	}
	run(2, nil, "-dossier")
	if out := run(1, nil, "-dossier", ".", "absent"); !bytes.Contains(out, []byte("MISSING_EVIDENCE")) {
		t.Fatal(string(out))
	}
	marshal := func(v any) []byte {
		b, err := json.Marshal(v)
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	pins := map[string]string{}
	write := func(name string, b []byte) string {
		if err := root.WriteFile(name, b, 0600); err != nil {
			t.Fatal(err)
		}
		pins[name] = fmt.Sprintf("%x", sha256.Sum256(b))
		return pins[name]
	}
	// Temporary contract simulation only. No real history or qualification.
	packet, err := os.ReadFile("../../pkg/rules/testdata/btc-native.json")
	if err != nil {
		t.Fatal(err)
	}
	write("packet.json", packet)
	c := new(rules.Registry).Compile(packet)
	const source = "local-hourly"
	t0 := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	at := func(i int) time.Time { return t0.Add(time.Duration(i) * time.Hour) }
	var rows []map[string]any
	for i := 0; i < 27; i++ {
		price := 100
		if i == 24 {
			price = 105
		} else if i > 24 {
			price = 101
		}
		rows = append(rows, map[string]any{"Start": at(i), "End": at(i + 1), "known_at": at(i + 1), "Open": 100, "High": 106, "Low": 99, "Close": price, "Volume": 1})
	}
	tape := marshal(map[string]any{"Source": source, "Origin": "native", "Pair": "BTC/USD", "Rows": rows})
	tapePin := write("tape.json", tape)
	minNet, dd := int64(0), int64(200)
	p := backtest.QualificationPlan{
		ConfigSHA256:    c.Digest,
		Source:          source,
		Alias:           "BTCUSD",
		Controls:        "CASH+PASSIVE",
		FrozenAt:        t0,
		Folds:           []backtest.QualificationWindow{{Start: at(25), End: at(27)}},
		InitialCash:     "10",
		MinSamples:      2,
		MinNetReturnBps: &minNet,
		MaxDrawdownBps:  &dd,
		Costs: backtest.ExecutionScenario{
			FixedFee:       "0",
			FeeBps:         "0",
			BuyAdverseBps:  "0",
			SellAdverseBps: "0",
		},
	}
	qualify := func(plan string) []byte {
		pin := write(plan, marshal(p))
		return run(0, tape, "packet.json", plan, pin, tapePin)
	}
	write("qualification.json", qualify("plan.json"))
	write("replay.json", qualify("plan.json"))
	p.Costs.BuyAdverseBps, p.Costs.SellAdverseBps = "5", "5"
	write("stress.json", qualify("stress-plan.json"))
	monitor, err := os.ReadFile("testdata/invented-monitor.json")
	if err != nil {
		t.Fatal(err)
	}
	write("decay.json", monitor)
	manifest := map[string]any{
		"Schema":       "gelt.dossier.v1",
		"StrategyID":   c.Config.StrategyID,
		"Source":       source,
		"Origin":       "authorized_local",
		"ConfigSHA256": c.Digest,
		"AsOf":         "2026-01-07T00:00:00Z",
		"Pins":         pins,
	}
	pin := write("manifest.json", marshal(manifest))
	out := run(0, nil, "-dossier", ".", pin)
	var d backtest.Dossier
	if json.Unmarshal(out, &d) != nil || d.Status != "PASS" || !strings.Contains(d.Markdown, "0.10000000 USD") ||
		!bytes.Equal(out, run(0, nil, "-dossier", ".", pin)) ||
		!bytes.Equal(out, runAt(parent, 0, nil, "-dossier", "-barbell-manifest", pin)) ||
		string(run(0, nil, "-dossier", ".", pin, "markdown")) != d.Markdown {
		t.Fatal(string(out))
	}
	t.Log(d.Markdown)
	// A dossier directory is a positional argument, even if it looks
	// like a selector or a path flag from an offline screen.
	for _, name := range []string{"-tbill-tape", "-tbill-carry-screen", "-gics11-rotation-screen"} {
		next := filepath.Join(parent, name)
		if err := os.Rename(dir, next); err != nil {
			t.Fatal(err)
		}
		dir = next
		if !bytes.Equal(out, runAt(parent, 0, nil, "-dossier", name, pin)) {
			t.Fatal("changed dossier dispatch", name)
		}
	}
	delete(pins, "manifest.json")
	manifest["Source"] = "invented-fixture"
	pin = write("manifest.json", marshal(manifest))
	if out := run(1, nil, "-dossier", ".", pin); !bytes.Contains(out, []byte("invalid or non-native provenance")) {
		t.Fatal(string(out))
	}
}
