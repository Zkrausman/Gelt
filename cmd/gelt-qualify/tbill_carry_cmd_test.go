package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"slices"
	"strings"
	"testing"
	"time"

	"gelt/internal/barbell500"
)

// Independent closure list through the last eligible session. Prices
// are invented, including a core gap following a long idle spell.
func billCLIInputs(t *testing.T) ([]string, map[string]any) {
	t.Helper()
	const closed = `
2020-09-07 2020-11-26 2020-12-25
2021-01-01 2021-01-18 2021-02-15 2021-04-02 2021-05-31 2021-07-05 2021-09-06 2021-11-25 2021-12-24
2022-01-17 2022-02-21 2022-04-15 2022-05-30 2022-06-20 2022-07-04 2022-09-05 2022-11-24 2022-12-26
2023-01-02 2023-01-16 2023-02-20 2023-04-07 2023-05-29 2023-06-19 2023-07-04 2023-09-04 2023-11-23 2023-12-25
2024-01-01 2024-01-15 2024-02-19 2024-03-29 2024-05-27 2024-06-19 2024-07-04 2024-09-02 2024-11-28 2024-12-25
2025-01-01 2025-01-09 2025-01-20 2025-02-17 2025-04-18 2025-05-26 2025-06-19 2025-07-04 2025-09-01`
	dir, err := os.MkdirTemp("/tmp", "gelt-trainval-test51")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	bills := dir + "/tbill"
	if err := os.Mkdir(bills, 0700); err != nil {
		t.Fatal(err)
	}
	e := barbell500.Tape{Source: "synthetic", Route: barbell500.Route, Tier3Locked: true, Bars: map[string][][]string{}}
	for d := time.Date(2020, 7, 27, 0, 0, 0, 0, time.UTC); d.Unix() < 1757548800; d = d.AddDate(0, 0, 1) {
		if d.Weekday() == time.Saturday || d.Weekday() == time.Sunday || strings.Contains(closed, d.Format(time.DateOnly)) {
			continue
		}
		e.Sessions = append(e.Sessions, d.Unix())
		for _, symbol := range []string{"GLD", "QQQ", "SMH", "SPY", "TLT", "XLE"} {
			e.Bars[symbol] = append(e.Bars[symbol], []string{"100", "100"})
		}
	}
	for _, start := range []int64{1640995200, 1677974400} {
		n, _ := slices.BinarySearch(e.Sessions, start)
		e.Bars["GLD"][n+32][1] = "105"
		e.Bars["GLD"][n+34][0] = "50"
	}
	writeFixture(t, dir+"/macro.json", e)
	writeFixture(t, dir+"/coinbase.json", manifestFixture(true))
	writeFixture(t, dir+"/alpaca.json", manifestFixture(true))
	origin := map[string]any{"feed": "iex", "timeframe": "1d", "adjustment": "all", "splits": true, "dividends": true, "total_return": true}
	pins := map[string]string{}
	for _, s := range []string{"BIL", "SGOV"} {
		var rows []map[string]any
		for i, ts := range e.Sessions {
			v := "100"
			if s == "SGOV" && i%2 == 1 {
				v = "101"
			}
			rows = append(rows, map[string]any{"ts": ts, "o": v, "c": v, "h": v, "l": v})
		}
		payload := map[string]any{"symbol": s, "bars": rows, "provenance": origin}
		pins[s] = billHash(t, payload)
		writeFixture(t, bills+"/"+pins[s]+".json", payload)
	}
	m := map[string]any{"schema": "gelt.tbill-etf-train-val.v1", "symbols": []string{"BIL", "SGOV"}, "sessions": e.Sessions,
		"timeframe": "1d", "total_common_sessions": 1288, "end": 1757548800, "holdout_materialized": false, "provenance": origin, "trainval": pins}
	writeFixture(t, bills+"/manifest.json", map[string]any{"sha256": billHash(t, m), "manifest": m})
	return []string{tbillFlag, "-tbill-tape", bills, "-coinbase-crypto-tape", dir + "/coinbase.json",
		"-alpaca-crypto-tape", dir + "/alpaca.json", "-etf-tape", dir + "/macro.json"}, m
}

func billHash(t *testing.T, v any) string {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return fmt.Sprintf("%x", sha256.Sum256(b))
}

func TestTBillCLI(t *testing.T) {
	args, m := billCLIInputs(t)
	run := func(code int, args ...string) []byte {
		t.Helper()
		exe, err := os.Executable()
		if err != nil {
			t.Fatal(err)
		}
		cmd := exec.CommandContext(t.Context(), exe, append([]string{"-test.run=^TestQualifyMain$", "--"}, args...)...) // #nosec G204 -- current test executable and invented inputs.
		cmd.Env = []string{"GELT_TEST_QUALIFY_MAIN=1", "GOMAXPROCS=2"}
		out, err := cmd.Output()
		if cmd.ProcessState == nil || cmd.ProcessState.ExitCode() != code || code == 2 && len(out) != 0 {
			t.Fatalf("want %d, got %v, output length %d", code, err, len(out))
		}
		return out
	}
	var r barbell500.TBillReport
	if err := json.Unmarshal(run(0, args...), &r); err != nil {
		t.Fatal(err)
	}
	if !r.Synthetic || !r.Locked || r.Holdout || r.Route != barbell500.Route || r.Status != "NOT_QUALIFIED" ||
		r.Feed != "iex" || r.Width != 4 || r.Sessions != 1288 || r.Tapes["tbill"] != billHash(t, m) || len(r.Rows) != 36 {
		t.Fatal("invalid receipt")
	}
	for i, row := range r.Rows {
		want := 1
		if i < 12 {
			want = 2
		}
		if i%4 == 0 {
			want = 0
		}
		if row.Breaker != 1 || row.Trips != want ||
			i < 12 && (row.Observations != 251 || row.ETFSessions != 251) || i >= 12 && (row.Observations != 921 || row.ETFSessions != 632) {
			t.Fatal("wrong window or account", i, row)
		}
	}
	var md bytes.Buffer
	if writeTBillMarkdown(&md, r) != nil || !strings.Contains(md.String(), "synthetic: true") || !strings.Contains(md.String(), "sgov_idle_confirm_5d_minhold_10d") {
		t.Fatal("markdown")
	}
	run(2, args[:7]...)
	run(2, append(args, "-markdown", "-markdown")...)
	run(2, append(args, "-tbill-tape", args[2])...)
	run(2, append([]string{"--tbill-carry-screen"}, args[1:]...)...)
	run(2, append([]string{tbillFlag, "-tbill-tape", args[2] + "/.."}, args[3:]...)...)
	path := args[2] + "/manifest.json"
	writeFixture(t, path, map[string]any{"manifest": m, "sha256": strings.Repeat("0", 64)})
	run(2, append(args, "-markdown")...)
	m["holdout_materialized"] = true
	writeFixture(t, path, map[string]any{"manifest": m, "sha256": billHash(t, m)})
	run(2, args...)
	m["holdout_materialized"] = false
	m["sessions"].([]int64)[1287] = 1757548800
	writeFixture(t, path, map[string]any{"manifest": m, "sha256": billHash(t, m)})
	run(2, args...)
}
