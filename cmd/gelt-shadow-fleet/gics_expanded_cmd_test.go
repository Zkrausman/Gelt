//go:build linux

package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"gelt/internal/etfshadow"
	"gelt/internal/money"
)

func expandedJSON(t *testing.T, park string) []byte {
	t.Helper()
	f := etfshadow.ExpandedFixture{
		Source: "synthetic", Route: etfshadow.Route, Tier3Locked: true, CashPark: park,
		MinHold: 5, Bars: map[string][]etfshadow.ExpandedBar{},
	}
	for _, s := range etfshadow.ExpandedGICSSymbols() {
		day := time.Date(2024, 1, 1, 0, 0, 0, 0, time.UTC)
		for i := range 204 {
			if day.Weekday() == time.Saturday {
				day = day.AddDate(0, 0, 2)
			}
			closeUSD := money.Int(100)
			if s == "SPY" && (i == 199 || i == 200 || i == 202) || s == "XLY" && i == 199 || s == "XLC" && i == 200 {
				closeUSD = money.Int(110)
			}
			f.Bars[s] = append(f.Bars[s], etfshadow.ExpandedBar{
				Bar: etfshadow.Bar{At: day, Open: money.Int(100), Close: closeUSD},
				Low: money.Int(99), High: money.Int(115),
			})
			day = day.AddDate(0, 0, 1)
		}
	}
	data, err := json.Marshal(f)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func TestExpandedCLI(t *testing.T) {
	path := collectorPath(t)
	var idle money.Decimal
	for _, park := range []string{"", "BIL", "SGOV"} {
		data := expandedJSON(t, park)
		if err := os.WriteFile(path, data, 0600); err != nil {
			t.Fatal(err)
		}
		out := runOperatorCLI(t, 0, expandedOp, "-fixture", path)
		var b etfshadow.ExpandedBook
		if err := json.Unmarshal(out, &b); err != nil || len(b.Decisions) != 5 || !b.Tier3Locked ||
			b.Source != "synthetic" || b.Route != etfshadow.Route || b.Status != "NOT_QUALIFIED" ||
			b.Reserve != money.Int(50) || b.Sleeve != money.Int(225) || b.Breaker != money.Int(425) {
			t.Fatal(err, string(out))
		}
		d := b.Decisions
		if d[0].Held != "XLY" || d[1].Held != "XLY" || !d[1].Fees.IsZero() || !d[2].Veto ||
			d[2].Held != park || d[2].Sold.IsZero() || d[3].Held != "" || d[4].Execution != nil {
			t.Fatal(d)
		}
		if park == "" {
			idle = b.Equity
			if !bytes.Equal(out, runOperatorCLI(t, 0, "--op="+expandedOp, "--fixture", path)) {
				t.Fatal("non-deterministic CLI output")
			}
			// A later SPY close can change its own decision only.
			var f etfshadow.ExpandedFixture
			if err := json.Unmarshal(data, &f); err != nil {
				t.Fatal(err)
			}
			f.Bars["SPY"][201].Close = money.Int(111)
			changed, err := json.Marshal(f)
			if err != nil || os.WriteFile(path, changed, 0600) != nil {
				t.Fatal("write modified panel", err)
			}
			var next etfshadow.ExpandedBook
			if err := json.Unmarshal(runOperatorCLI(t, 0, "-op", expandedOp, "-fixture", path), &next); err != nil ||
				len(next.Decisions) != 5 || next.Decisions[2].Veto || !reflect.DeepEqual(d[:2], next.Decisions[:2]) {
				t.Fatal("lookahead", err, next)
			}
		} else if b.Equity.Cmp(idle) >= 0 || d[3].Sold != d[2].Bought || d[3].Fees.Sign() <= 0 {
			t.Fatal("missing cash-park drag", b)
		}
	}
}

func TestExpandedLegacyFlagValue(t *testing.T) {
	if out := runOperatorCLI(t, 0, "-state", expandedOp, "-h"); len(out) != 0 {
		t.Fatal("legacy help wrote a receipt", string(out))
	}
	t.Chdir(t.TempDir())
	if err := os.Mkdir(expandedOp, 0700); err != nil {
		t.Fatal(err)
	}
	const pin = "ca3d163bab055381827226140568f3bef7eaac187cebd76878e0b63e9e442356"
	dossier := func(dir string) []byte {
		return runOperatorCLI(t, 1, "-op", "dossier", "-dir", dir, "-sha256", pin, "--json")
	}
	got := dossier(expandedOp)
	if !bytes.Contains(got, []byte(`"status":"MISSING_EVIDENCE"`)) || !bytes.Equal(got, dossier("./"+expandedOp)) {
		t.Fatal("subcommand name consumed a dossier path", string(got))
	}
}

func TestExpandedCLIClosed(t *testing.T) {
	dir := collectorScratch(t)
	path := filepath.Join(dir, "input.json")
	data := expandedJSON(t, "")
	write := func(path string, raw []byte) {
		t.Helper()
		if err := os.WriteFile(path, raw, 0600); err != nil {
			t.Fatal(err)
		}
	}
	reject := func(args ...string) {
		t.Helper()
		if got := runOperatorCLI(t, 1, args...); len(got) != 0 {
			t.Fatal("partial receipt", string(got))
		}
	}
	write(path, data)
	reject(expandedOp)
	reject(expandedOp, "-fixture", path, "-fixture", path)
	reject(expandedOp, "-fixture", path, "-op", "collect-bars")
	reject("-mode", "live-forward", expandedOp, "-fixture", path)
	reject(expandedOp, "-fixture", "https://invalid.example/input.json")
	reject(expandedOp, "-fixture", filepath.Join(dir, "absent.json"))
	alias := filepath.Join(dir, "alias.json")
	if err := os.Symlink(path, alias); err != nil {
		t.Fatal(err)
	}
	reject(expandedOp, "-fixture", alias)
	// Use generated data under inert test names to prove path rejection
	// even when the JSON itself would be accepted.
	badDir := filepath.Join(dir, "prefix-sEaLeD-HoLdOuT-test")
	if err := os.Mkdir(badDir, 0700); err != nil {
		t.Fatal(err)
	}
	for _, bad := range []string{filepath.Join(dir, "sealed-holdout-test.json"), filepath.Join(badDir, "input.json")} {
		write(bad, data)
		reject(expandedOp, "-fixture", bad)
	}
	for _, change := range [][2]string{
		{`"source":"synthetic"`, `"source":"observed"`}, {`"tier3_locked":true`, `"tier3_locked":false`},
		{`"min_hold":5`, `"min_hold":null`}, {`"BIL":[`, `"BIL":[],"BIL":[`}, {`"XLU":[`, `"QQQ":[`},
		{`"o":100`, `"o":0`}, {`"h":115`, `"H":115`}, {`"c":100`, `"c":101,"c":100`},
		{`,"l":99`, ""}, {"2024-01-02", "2024-01-01"}, {"2024-01-01", "2024-01-03"},
	} {
		raw := bytes.Replace(data, []byte(change[0]), []byte(change[1]), 1)
		if bytes.Equal(raw, data) {
			t.Fatalf("missing fixture field %s", change[0])
		}
		write(path, raw)
		reject(expandedOp, "-fixture", path)
	}
	write(path, append(data, '{', '}'))
	reject(expandedOp, "-fixture", path)
}
