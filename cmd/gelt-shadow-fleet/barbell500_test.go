package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"gelt/internal/barbell500"
	"gelt/internal/money"
)

func TestBarbellPaths(t *testing.T) {
	dir := collectorScratch(t)
	input := filepath.Join(dir, "tape.json")
	out := filepath.Join(dir, "out.json")
	run := func(in, path string, extra ...string) error {
		args := []string{"-op", "replay-barbell500", "-etf-tape", in, "-crypto-tape", in, "-out", path}
		tr := collectTransport(func(*http.Request) (*http.Response, error) { t.Fatal("network"); return nil, nil })
		return operatorWithTransport(append(args, extra...), io.Discard, tr)
	}
	raw := []byte(`{"tier3_locked":true,"route":"ROUTE_SHADOW_ONLY","source":"synthetic","sessions":[],"bars":{}}`)
	write := func(data []byte) {
		t.Helper()
		if err := os.WriteFile(input, data, 0600); err != nil {
			t.Fatal(err)
		}
	}
	write(raw)
	if _, err := barbellTape(input); err != nil {
		t.Fatal(err)
	}
	for _, bad := range [][]byte{
		bytes.Replace(raw, []byte("{"), []byte(`{"source":"synthetic",`), 1),
		bytes.Replace(raw, []byte("source"), []byte("Source"), 1),
		bytes.Replace(raw, []byte("true"), []byte("false"), 1),
		append(bytes.Clone(raw), '0'),
		bytes.Repeat([]byte(" "), barbellLimit+1),
	} {
		write(bad)
		if _, err := barbellTape(input); err == nil {
			t.Fatal("bad wire accepted")
		}
	}
	write(raw)
	alias := filepath.Join(dir, "link.json")
	parent := filepath.Join(dir, "link")
	if os.Symlink(input, alias) != nil || os.Symlink(dir, parent) != nil {
		t.Fatal("fixture links")
	}
	for _, path := range []string{"tape.json", dir + "/./tape.json", alias, filepath.Join(parent, "tape.json"), dir + "/SEALED-HOLDOUT-fixture.json"} {
		if _, err := barbellTape(path); err == nil {
			t.Fatal("unsafe input", path)
		}
	}
	if os.Chmod(input, 0644) != nil { // #nosec G302 -- intentionally public synthetic file must be refused.
		t.Fatal("chmod")
	}
	if _, err := barbellTape(input); err == nil {
		t.Fatal("public input")
	}
	if os.Chmod(input, 0600) != nil || os.Link(input, filepath.Join(dir, "hard.json")) != nil {
		t.Fatal("fixture")
	}
	if _, err := barbellTape(input); err == nil {
		t.Fatal("hard link")
	}
	if _, err := barbellRoot(filepath.Join(parent, "out.json")); err == nil {
		t.Fatal("parent link")
	}
	for _, extra := range [][]string{nil, {"-json"}, {"-env-file", "no"}, {"-op", "collect-bars"}, {"-etf-tape", input}} {
		if run(input, out, extra...) == nil {
			t.Fatal("invalid invocation")
		}
	}
	if _, err := os.Lstat(out); !os.IsNotExist(err) {
		t.Fatal("published failed replay")
	}
	root, err := barbellRoot(out)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = root.Close() }()
	if publishBarbell(root, alias, raw) == nil || publishBarbell(root, input, raw) == nil {
		t.Fatal("replaced existing path")
	}
	if err := publishBarbell(root, out, raw); err != nil {
		t.Fatal(err)
	}
	if publishBarbell(root, out, []byte("overwrite")) == nil {
		t.Fatal("overwrite")
	}
	got, err := readPrivate(root, "out.json", barbellLimit)
	if err != nil || !bytes.Equal(got, raw) {
		t.Fatal("bad private output")
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		if strings.HasPrefix(entry.Name(), ".barbell-") {
			t.Fatal("stale temporary")
		}
	}
}

func weekendTape(t *testing.T, spot bool) string {
	t.Helper()
	tape := barbell500.Tape{Source: "synthetic", Tier3Locked: true, Route: barbell500.Route, Bars: map[string][][]string{}}
	first := time.Date(2021, 1, 4, 0, 0, 0, 0, time.UTC)
	symbols := []string{"SPY", "GLD", "QQQ", "TLT", "SMH", "XLE"}
	if spot {
		first = time.Date(2023, 3, 5, 0, 0, 0, 0, time.UTC)
		symbols = []string{"BTC/USD", "ETH/USD"}
	}
	end := time.Date(2025, 9, 11, 0, 0, 0, 0, time.UTC)
	for at := first; at.Before(end); at = at.AddDate(0, 0, 1) {
		if !spot && (at.Weekday() == time.Saturday || at.Weekday() == time.Sunday) {
			continue
		}
		tape.Sessions = append(tape.Sessions, at.Unix())
		for _, s := range symbols {
			o, c := "100", "100"
			switch at.Format(time.DateOnly) {
			case "2023-04-28":
				if s == "GLD" {
					c = "110"
				}
			case "2023-04-30":
				if s == "BTC/USD" {
					c = "110"
				}
			case "2023-05-05":
				// Friday's mark trips both rules. Closes would support re-entry.
				if s == "GLD" || s == "BTC/USD" {
					o, c = "70", "120"
				}
			case "2023-05-06":
				if s == "BTC/USD" {
					o, c = "150", "150"
				}
			case "2023-05-07":
				if s == "BTC/USD" {
					o, c = "160", "160"
				}
			case "2023-05-08":
				if s == "GLD" {
					o = "140"
				}
			}
			tape.Bars[s] = append(tape.Bars[s], []string{o, c})
		}
	}
	path := collectorPath(t)
	if err := os.WriteFile(path, forwardJSON(t, tape), 0600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestBarbellWeekendHalt(t *testing.T) {
	etf, crypto := weekendTape(t, false), weekendTape(t, true)
	path := filepath.Join(collectorScratch(t), "halt.json")
	args := []string{"-op", "replay-barbell500", "-etf-tape", etf, "-crypto-tape", crypto, "-out", path}
	for _, flags := range [][]string{{"-enforce-breaker=false"}, {"-enforce-breaker", "-enforce-breaker"}, {"-enforce-breaker", "-json"}} {
		if operator(append(slices.Clone(args), flags...), io.Discard) == nil {
			t.Fatal("accepted", flags)
		}
	}
	if !operatorRequested([]string{"--enforce-breaker"}) || operator([]string{"-op", "dossier", "-dir", "absent", "-enforce-breaker"}, io.Discard) != errOperator {
		t.Fatal("enforcement leaked outside replay")
	}
	var receipt bytes.Buffer
	if err := operator(append(args, "-enforce-breaker"), &receipt); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Clean(path))
	if err != nil || receipt.String() != fmt.Sprintf("{\"sha256\":\"%x\"}\n", sha256.Sum256(data)) {
		t.Fatal("bad receipt", err)
	}
	var report barbell500.Result
	if json.Unmarshal(data, &report) != nil || !report.Tier3Locked || report.Route != "ROUTE_SHADOW_ONLY" || report.MinHoldSessions != 1 || len(report.Runs) != 3 {
		t.Fatal("unsafe report")
	}
	for i, r := range report.Runs {
		friday := []string{"2023-05-05"}
		if !r.Halted || !slices.Equal(r.Hard, friday) || !slices.Equal(r.Peak, friday) ||
			len(r.Flattened) != 2 || r.Flattened["BTC/USD"] != "2023-05-06" || r.Flattened["GLD"] != "2023-05-08" ||
			r.Dust != 0 || r.Sides != [2]int{2, 2} || r.Switches != [2]int{2, 2} {
			t.Fatalf("unexpected exits %+v", r)
		}
		// Both entered Monday at 100. A profitable Saturday exit recovers
		// above both thresholds before Monday's ETF liquidation.
		want := money.Int(50)
		for j, prices := range [][3]int64{{5, 5, 140}, {15, 25, 150}} {
			tier := int64(i + 1)
			units := money.Int(22500).Quo(money.Int(10000 + tier*prices[0]))
			gross := units.Mul(money.Int(prices[2]))
			exitFee := gross.Mul(money.Int(prices[1] * tier)).Quo(money.Int(10000))
			entryFee := money.Int(225).Sub(units.Mul(money.Int(100)))
			if r.Fees[j] != entryFee.Add(exitFee) {
				t.Fatal("fee mismatch", r)
			}
			want = want.Add(gross.Sub(exitFee))
		}
		if r.Final != want || r.Stress != int64(i+1) {
			t.Fatal("liquidation conservation", r)
		}
	}
}

func TestBarbellQualificationManifest(t *testing.T) {
	const pin = "f8dc7ebcc28402ba84a7468745372b15ec39246bcbeff9ec971165ea3b401069"
	raw, err := os.ReadFile("manifests/candidates/qualification/barbell500-225-225.json")
	if err != nil || fmt.Sprintf("%x", sha256.Sum256(raw)) != pin {
		t.Fatal("qualification manifest pin mismatch", err)
	}
	// Compare the entire object, including key spelling, value types and
	// array order. No extra tuning fields or executable strategy envelope.
	want := map[string]any{
		"schema": "gelt.barbell500.qualification.v1", "candidate": "barbell500-225-225",
		"tier3_locked": true, "route": barbell500.Route, "starting_cash_usd": "500.00",
		"reserve_usd": "50.00", "min_hold_sessions": 1, "cost_multipliers": []int{1, 2, 3},
		"fill": "next_session_open", "terminal": "last_open_flat",
		"etf": map[string]any{
			"strategy": "macro-6", "symbols": []string{"GLD", "QQQ", "SMH", "SPY", "TLT", "XLE"},
			"exclude": []string{"SPY"}, "momentum_sessions": 120, "rotation_sessions": 5, "anchor": "first_2021_session",
			"cap_usd": "225.00", "entry_floor_usd": "100.00", "deadband_usd": "25.00", "entry_bps": 5, "exit_bps": 5,
		},
		"crypto": map[string]any{
			"strategy": "spot_close_breakout", "symbols": []string{"BTC/USD", "ETH/USD"},
			"entry_sessions": 55, "exit_sessions": 20, "cap_usd": "225.00", "entry_floor_usd": "150.00",
			"deadband_usd": "50.00", "entry_bps": 15, "exit_bps": 25,
		},
		"breaker": map[string]any{"equity_floor_usd": "425.00", "drawdown_pct": "-15.00",
			"inclusive": true, "action": "halt_and_flatten_next_available_open", "reentry": false},
	}
	var got map[string]any
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	if _, err := decodeChainPage(raw); err != nil || dec.Decode(&got) != nil || !bytes.Equal(forwardJSON(t, got), forwardJSON(t, want)) {
		t.Fatal("unexpected qualification schema or parameters")
	}
}
