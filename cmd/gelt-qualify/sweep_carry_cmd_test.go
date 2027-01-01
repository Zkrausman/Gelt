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

	"gelt/internal/barbell500"
	"gelt/internal/money"
)

// Rebuild only the previously pinned synthetic weekend tapes. The price
// gap exercises the breaker with interest present, without private data.
func sweepFixture(t *testing.T, dir, name string) string {
	t.Helper()
	tape := manifestFixture(name != "macro")
	for j, ts := range tape.Sessions {
		date := time.Unix(ts, 0).UTC().Format(time.DateOnly)
		for symbol, rows := range tape.Bars {
			o, c := "100", "100"
			switch date + symbol {
			case "2023-04-28GLD", "2023-04-30BTC/USD":
				c = "110"
			case "2023-05-05GLD", "2023-05-05BTC/USD":
				o, c = "70", "120"
			case "2023-05-06BTC/USD":
				o, c = "150", "150"
			case "2023-05-07BTC/USD":
				o, c = "160", "160"
			case "2023-05-08GLD":
				o = "140"
			}
			rows[j] = []string{o, c}
		}
	}
	data, err := json.Marshal(tape)
	if err != nil {
		t.Fatal(err)
	}
	path := fmt.Sprintf("%s/%s-%x.json", dir, name, sha256.Sum256(data))
	if err := os.WriteFile(path, data, 0600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestSweepCarryCLI(t *testing.T) {
	dir, err := os.MkdirTemp("/tmp", "gelt-trainval-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	args := []string{sweepFlag, "-etf-tape", sweepFixture(t, dir, "macro"), "-coinbase-crypto-tape", sweepFixture(t, dir, "coinbase"), "-alpaca-crypto-tape", sweepFixture(t, dir, "alpaca")}
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	run := func(code int, args ...string) []byte {
		t.Helper()
		cmd := exec.CommandContext(t.Context(), exe, append([]string{"-test.run=^TestQualifyMain$", "--"}, args...)...) // #nosec G204 -- own test binary and synthetic inputs.
		cmd.Env = []string{"GELT_TEST_QUALIFY_MAIN=1", "GOMAXPROCS=2"}
		out, err := cmd.Output()
		if cmd.ProcessState == nil || cmd.ProcessState.ExitCode() != code || code != 0 && len(out) != 0 {
			t.Fatalf("expected %d, got %v and %d bytes", code, err, len(out))
		}
		return out
	}
	var r barbell500.SweepReport
	if err := json.Unmarshal(run(0, args...), &r); err != nil {
		t.Fatal(err)
	}
	if !r.Synthetic || r.Holdout || !r.Locked || r.Route != barbell500.Route || r.Status != "NOT_QUALIFIED" ||
		r.Width != 4 || len(r.Rows) != 36 || len(r.Tapes) != 3 {
		t.Fatal("incorrect report")
	}
	for i, row := range r.Rows {
		base := r.Rows[i-i%4]
		if row.APY != []string{"0", "2", "3.5", "4.25"}[i%4] || row.Stress != int64(i/4%3+1) ||
			row.Sides != base.Sides || row.Fees != base.Fees || row.Breaker != base.Breaker ||
			row.Trades != 0 || row.Lag != 0 || row.SwitchFees != "0" {
			t.Fatal(i, row)
		}
		if i < 12 {
			if row.Days != 365 || row.Credits != 0 && row.Credits != 12 || row.Net != row.SettledNet ||
				i%4 == 2 && (row.SettledIdle != "465.750000000000000000" || row.Delta != "3.150000000000000000") {
				t.Fatal(i, row)
			}
		} else if row.Days != 921 || row.Breaker != 1 || i%4 != 0 && (row.Credits != 30 || money.MustParse(row.Pending).Sign() <= 0 ||
			money.MustParse(row.Net).Cmp(money.MustParse(row.SettledNet)) <= 0) {
			t.Fatal(i, row)
		}
		if i%4 == 0 && (row.Credits != 0 || row.Net != row.SettledNet || row.Delta != "0.000000000000000000") {
			t.Fatal("control", row)
		}
	}
	var md bytes.Buffer
	if writeSweepMarkdown(&md, r) != nil || !strings.Contains(md.String(), "synthetic: true") || strings.Count(md.String(), "× |") != 36 {
		t.Fatal("missing markdown rows")
	}
	run(2, args[:5]...)
	run(2, append(args, "-markdown", "-markdown")...)
	run(2, append(args, "-apy", "5")...)
	run(2, append(args, "-etf-tape", args[2])...)
	run(2, append([]string{sweepFlag, "-etf-tape", dir + "/sealed-holdout-fake.json"}, args[3:]...)...)
	root, err := os.OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = root.Close() }()
	for _, path := range []string{args[2], args[4], args[6]} {
		name := filepath.Base(path)
		old, err := root.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		for _, changed := range [][]byte{bytes.Replace(old, []byte("1757462400"), []byte("1757548800"), 1), bytes.Replace(old, []byte(`"100"`), []byte(`"101"`), 1)} {
			if err := root.WriteFile(name, changed, 0600); err != nil {
				t.Fatal(err)
			}
			run(2, args...)
		}
		if err := root.WriteFile(name, old, 0600); err != nil {
			t.Fatal(err)
		}
	}
}
