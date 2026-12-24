//go:build linux

package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"gelt/internal/money"
	"gelt/internal/options"
)

// Compiler scratch can be inside a Git checkout. Keep test data private
// under testing's own cleanup, outside the checkout on Linux.
func privateReplayDir(t *testing.T) string {
	t.Helper()
	t.Setenv("GOTMPDIR", "/tmp")
	dir, err := os.MkdirTemp(t.TempDir(), "private-")
	if err != nil {
		t.Fatal(err)
	}
	return dir
}

func replayFlags(dir string) []string {
	return []string{"-op", optionsReplayOp, "-dir", dir, "-root", "SPY", "-spot", "101", "-cash", "250", "-fee", "0.65", "-close-dte", "2"}
}

func writeReplayDay(t *testing.T, dir string, dte int, clock string) string {
	t.Helper()
	day := time.Date(2025, 2, 21-dte, 0, 0, 0, 0, time.UTC).Format(time.DateOnly)
	stamp := day + "T" + clock + "Z"
	long := chainQuote{"SPY250221C00100000", "4", "4.5", stamp}
	switch dte {
	case 15:
		long.Bid, long.Ask = "3", "3.474"
	case 8:
		long.Bid, long.Ask = "3.5", "4"
	case 1:
		long.Bid, long.Ask = "1.1", "1.2"
	}
	record := chainRecord{day, "indicative", []chainQuote{
		long, {"SPY250221C00105000", "1", "1.1", stamp},
	}}
	raw, err := json.Marshal(record)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, fmt.Sprintf("%x.json", sha256.Sum256(raw)))
	if err := os.WriteFile(path, raw, 0600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestOptionsReplayCLI(t *testing.T) {
	dir := privateReplayDir(t)
	// February 17 was a holiday. Include only the NYSE sessions.
	days := []int{6, 7, 10, 11, 12, 13, 14, 18, 19, 20}
	for _, day := range days {
		writeReplayDay(t, dir, 21-day, "00:00:00")
	}
	args := replayFlags(dir)
	raw := runOperatorCLI(t, 0, args...)
	var receipt struct {
		Feed string `json:"feed"`
		options.SnapshotReplay
	}
	if err := json.Unmarshal(raw, &receipt); err != nil || receipt.Feed != "indicative" || !receipt.Tier3Locked ||
		receipt.Route != "ROUTE_SHADOW_ONLY" || receipt.OptionsLiveUnlockUSD != "2500.00" || receipt.CloseDTE != 2 || len(receipt.Marks) != len(days) {
		t.Fatal(string(raw), err)
	}
	for i, mark := range receipt.Marks {
		if mark.At != time.Date(2025, 2, days[i], 0, 0, 0, 0, time.UTC) || (days[i] < 19) != (mark.Book.Remaining == 1) {
			t.Fatal(mark)
		}
	}
	m := receipt.Marks
	if m[0].Book.Debit != money.MustParse("247.4") || m[5].Book.Unrealized != money.MustParse("-7.4") ||
		m[8].Book.Remaining != 0 || m[8].Book.Fees != money.MustParse("2.6") || m[8].Book.Realized != money.Int(40) ||
		m[8].Book != m[9].Book {
		t.Fatal(receipt)
	}
	want, err := json.Marshal(receipt)
	if err != nil || !bytes.Equal(raw, append(want, '\n')) || !bytes.Equal(raw, runOperatorCLI(t, 0, append(args[2:], "--op="+optionsReplayOp)...)) {
		t.Fatal("noncanonical receipt", err)
	}
	if files, err := os.ReadDir(dir); err != nil || len(files) != len(days) {
		t.Fatal("changed inventory", err)
	}
}

func refuseOptionsReplay(t *testing.T, args ...string) {
	t.Helper()
	var out bytes.Buffer
	if err := replayOptionsSnapshots(args, &out); err == nil || out.Len() != 0 {
		t.Fatalf("accepted %v: %s", args, out.String())
	}
}

func TestOptionsReplayArguments(t *testing.T) {
	dir := privateReplayDir(t)
	writeReplayDay(t, dir, 15, "00:00:00")
	writeReplayDay(t, dir, 14, "00:00:00")
	for key, bad := range map[string][]string{
		"-root": {"spy", "XYZ"}, "-spot": {"NaN", "0"}, "-cash": {"1/2", "0", "249.99999999999999"},
		"-fee": {"-1", "no", "0.6500000000000001"}, "-close-dte": {"1", "45", "2.0"},
	} {
		for _, value := range bad {
			args := replayFlags(dir)
			for i, arg := range args {
				if arg == key {
					args[i+1] = value
				}
			}
			refuseOptionsReplay(t, args...)
		}
	}
	for _, extra := range [][]string{{"-op", "collect-options"}, {"-env-file", "unused"}, {"-mode", "live-forward"}, {"-watch-file", "unused"}, {"-fee", "0"}} {
		if raw := runOperatorCLI(t, 1, append(replayFlags(dir), extra...)...); len(raw) != 0 {
			t.Fatal(string(raw))
		}
	}
}

func TestOptionsReplayDirectoryOrder(t *testing.T) {
	dir := privateReplayDir(t)
	// Both valid consecutive captures have midnight quotes. The later
	// date sorts first by digest, regardless of filesystem enumeration.
	write := func(day, ask string) string {
		t.Helper()
		stamp := day + "T00:00:00Z"
		raw, err := json.Marshal(chainRecord{day, "indicative", []chainQuote{
			{"SPY250221C00100000", "3", ask, stamp}, {"SPY250221C00105000", "1", "1.1", stamp},
		}})
		if err != nil {
			t.Fatal(err)
		}
		path := filepath.Join(dir, fmt.Sprintf("%x.json", sha256.Sum256(raw)))
		if err := os.WriteFile(path, raw, 0600); err != nil {
			t.Fatal(err)
		}
		return filepath.Base(path)
	}
	later := write("2025-02-07", "3.1")
	earlier := write("2025-02-06", "3.1")
	if earlier <= later {
		t.Fatal("fixture must reverse filename order")
	}
	var r options.SnapshotReplay
	if err := json.Unmarshal(runOperatorCLI(t, 0, replayFlags(dir)...), &r); err != nil || len(r.Marks) != 2 ||
		r.Marks[0].Name != earlier || r.Marks[1].Name != later {
		t.Fatal(r, err)
	}
	records, err := loadOptionsSnapshots(dir, "")
	if err != nil || len(records) != 2 {
		t.Fatal(err)
	}
	records[0], records[1] = records[1], records[0]
	if consecutiveSnapshots(records) {
		t.Fatal("accepted reversed replay sequence")
	}
	write("2025-02-07", "3.2")
	if raw := runOperatorCLI(t, 1, replayFlags(dir)...); len(raw) != 0 {
		t.Fatal("accepted duplicate date")
	}
}

func TestOptionsReplayDates(t *testing.T) {
	for _, tc := range []struct {
		name  string
		dte   int
		clock string
	}{
		{"gap", 13, "00:00:00"},
		{"future", 14, "00:00:00.000000001"}, {"daytime", 14, "15:00:00"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := privateReplayDir(t)
			writeReplayDay(t, dir, 15, "00:00:00")
			writeReplayDay(t, dir, tc.dte, tc.clock)
			if raw := runOperatorCLI(t, 1, replayFlags(dir)...); len(raw) != 0 {
				t.Fatal(string(raw))
			}
		})
	}
}

func TestOptionsReplayPrivateInventory(t *testing.T) {
	dir := privateReplayDir(t)
	refuseOptionsReplay(t, replayFlags(dir)...)
	writeReplayDay(t, dir, 15, "00:00:00")
	refuseOptionsReplay(t, replayFlags(dir)...)
	second := writeReplayDay(t, dir, 14, "00:00:00")
	if err := replayOptionsSnapshots(replayFlags(dir), &bytes.Buffer{}); err != nil {
		t.Fatal(err)
	}
	alias := filepath.Join(privateReplayDir(t), "alias")
	if err := os.Symlink(dir, alias); err != nil {
		t.Fatal(err)
	}
	refuseOptionsReplay(t, replayFlags(alias)...)
	for _, path := range []string{dir, second} {
		info, err := os.Stat(path)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.Chmod(path, info.Mode()|0040); err != nil {
			t.Fatal(err)
		}
		refuseOptionsReplay(t, replayFlags(dir)...)
		if err := os.Chmod(path, info.Mode()); err != nil {
			t.Fatal(err)
		}
	}
	target := filepath.Join(privateReplayDir(t), "target")
	if err := os.Rename(second, target); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, second); err != nil {
		t.Fatal(err)
	}
	refuseOptionsReplay(t, replayFlags(dir)...)

	parent := privateReplayDir(t)
	child := filepath.Join(parent, "captures")
	if err := os.Mkdir(child, 0700); err != nil {
		t.Fatal(err)
	}
	writeReplayDay(t, child, 15, "00:00:00")
	writeReplayDay(t, child, 14, "00:00:00")
	if err := os.WriteFile(filepath.Join(parent, ".git"), []byte("gitdir: elsewhere"), 0600); err != nil {
		t.Fatal(err)
	}
	refuseOptionsReplay(t, replayFlags(child)...)

	many := privateReplayDir(t)
	for i := 0; i < 257; i++ {
		if err := os.WriteFile(filepath.Join(many, fmt.Sprintf("%064x.json", i)), []byte("{}"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	refuseOptionsReplay(t, replayFlags(many)...)
	for _, name := range []string{"bad.json", strings.Repeat("f", 64) + ".json"} {
		bad := privateReplayDir(t)
		writeReplayDay(t, bad, 15, "00:00:00")
		valid := writeReplayDay(t, bad, 14, "00:00:00")
		if err := os.Rename(valid, filepath.Join(bad, name)); err != nil {
			t.Fatal(err)
		}
		refuseOptionsReplay(t, replayFlags(bad)...)
	}
	bad := privateReplayDir(t)
	writeReplayDay(t, bad, 15, "00:00:00")
	raw := []byte("{")
	if err := os.WriteFile(filepath.Join(bad, fmt.Sprintf("%x.json", sha256.Sum256(raw))), raw, 0600); err != nil {
		t.Fatal(err)
	}
	refuseOptionsReplay(t, replayFlags(bad)...)
}

func observedPair(t *testing.T, day1, day2, quote1, quote2 string) (string, string, string) {
	t.Helper()
	dir := privateReplayDir(t)
	write := func(day, clock string) string {
		t.Helper()
		at := day + "T" + clock + "Z"
		raw, err := json.Marshal(chainRecord{day, "indicative", []chainQuote{
			{"SPY270115C00100000", "3", "3.1", at},
			{"SPY270115C00105000", "1", "1.1", at},
		}})
		if err != nil {
			t.Fatal(err)
		}
		name := fmt.Sprintf("%x.json", sha256.Sum256(raw))
		if err := os.WriteFile(filepath.Join(dir, name), raw, 0600); err != nil {
			t.Fatal(err)
		}
		return name
	}
	return dir, write(day1, quote1), write(day2, quote2)
}

func observationFile(t *testing.T, body string) string {
	t.Helper()
	path := filepath.Join(privateReplayDir(t), "observed.txt")
	if err := os.WriteFile(path, []byte(body), 0600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestOptionsObservedSessions(t *testing.T) {
	for _, tc := range []struct {
		name, first, second string
		valid               bool
	}{
		{"weekend", "2026-12-18", "2026-12-21", true},
		{"four dates over 96 hours", "2026-12-24", "2026-12-28", true},
		{"adjacent", "2026-12-22", "2026-12-23", true},
		{"missing open Wednesday", "2026-12-22", "2026-12-24", false},
		{"holiday as endpoint", "2026-12-24", "2026-12-25", false},
		{"Saturday as endpoint", "2026-12-19", "2026-12-21", false},
		{"five dates", "2026-12-23", "2026-12-28", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir, a, b := observedPair(t, tc.first, tc.second, "14:45:00", "19:44:59.999999999")
			first := tc.first + "T15:00:00Z"
			second := tc.second + "T19:45:00Z"
			// A mapping's line order is independent of capture order.
			path := observationFile(t, b+"="+second+"\n"+a+"="+first+"\n")
			args := append(replayFlags(dir), "-observed-at-file", path)
			if !tc.valid {
				refuseOptionsReplay(t, args...)
				return
			}
			var r options.SnapshotReplay
			raw := runOperatorCLI(t, 0, args...)
			if err := json.Unmarshal(raw, &r); err != nil || len(r.Marks) != 2 ||
				r.Marks[0].Name != a || r.Marks[1].Name != b ||
				r.Marks[0].At.Format(time.RFC3339Nano) != first || r.Marks[1].At.Format(time.RFC3339Nano) != second {
				t.Fatalf("unexpected observations %s: %v", raw, err)
			}
		})
	}
	// Schedules outside the reviewed NYSE calendar must not extrapolate.
	for _, year := range []int{2024, 2028} {
		monday := time.Date(year, 1, 3, 19, 45, 0, 0, time.UTC)
		if consecutiveSnapshots([]options.Snapshot{{At: monday}, {At: monday.AddDate(0, 0, 1)}}) {
			t.Fatal("accepted unsupported calendar", year)
		}
	}
}

func TestOptionsObservedFreshness(t *testing.T) {
	for _, stamp := range []string{"19:29:59.999999999", "19:45:00.000000001"} {
		dir, a, b := observedPair(t, "2026-12-22", "2026-12-23", "19:45:00", stamp)
		path := observationFile(t, a+"=2026-12-22T19:45:00Z\n"+b+"=2026-12-23T19:45:00Z")
		refuseOptionsReplay(t, append(replayFlags(dir), "-observed-at-file", path)...)
	}
	dir, a, b := observedPair(t, "2026-12-22", "2026-12-22", "15:00:00", "19:45:00")
	path := observationFile(t, a+"=2026-12-22T15:00:00Z\n"+b+"=2026-12-22T19:45:00Z")
	refuseOptionsReplay(t, append(replayFlags(dir), "-observed-at-file", path)...)
}

func TestOptionsObservedMapping(t *testing.T) {
	dir, a, b := observedPair(t, "2026-12-22", "2026-12-23", "19:45:00", "19:45:00")
	const first = "2026-12-22T19:45:00Z"
	const second = "2026-12-23T19:45:00.000000001Z"
	row := a + "=" + first + "\n"
	body := row + b + "=" + second
	args := append(replayFlags(dir), "-observed-at-file")
	valid := observationFile(t, body)
	raw := runOperatorCLI(t, 0, append(args, valid)...)
	if !bytes.Contains(raw, []byte(second)) {
		t.Fatal("lost timestamp precision")
	}
	refuseOptionsReplay(t, replayFlags(dir)...)
	refuseOptionsReplay(t, append(args, valid, "-observed-at-file", valid)...)
	refuseOptionsReplay(t, append(args, "relative.txt")...)
	refuseOptionsReplay(t, append(args, filepath.Dir(valid)+"/./observed.txt")...)
	other := strings.Repeat("a", 64) + ".json"
	for name, bad := range map[string]string{
		"empty": "", "missing": row, "duplicate": row + body, "extra": body + "\n" + other + "=" + second,
		"unknown": row + other + "=" + second, "wrong day": row + b + "=" + first, "missing equals": row + b + second,
		"wrong key": row + "../" + b + "=" + second, "blank line": row + "\n" + b + "=" + second,
		"offset": row + b + "=2026-12-23T14:45:00-05:00", "invalid date": row + b + "=2026-12-32T19:45:00Z",
		"overprecision": row + b + "=2026-12-23T19:45:00.0000000001Z",
	} {
		t.Run(name, func(t *testing.T) {
			refuseOptionsReplay(t, append(args, observationFile(t, bad))...)
		})
	}
	var oversized strings.Builder
	for i := range 190 {
		fmt.Fprintf(&oversized, "%064x.json=%s\n", i, first)
	}
	if oversized.Len() <= 16<<10 {
		t.Fatal("fixture not oversized")
	}
	if _, err := readObservationTimes(observationFile(t, oversized.String())); err == nil {
		t.Fatal("accepted oversized sidecar")
	}
	link := filepath.Join(privateReplayDir(t), "link")
	if err := os.Symlink(valid, link); err != nil {
		t.Fatal(err)
	}
	refuseOptionsReplay(t, append(args, link)...)
	repo := observationFile(t, body)
	if err := os.WriteFile(filepath.Join(filepath.Dir(repo), ".git"), []byte("gitdir: synthetic"), 0600); err != nil {
		t.Fatal(err)
	}
	refuseOptionsReplay(t, append(args, repo)...)
	if err := os.Chmod(valid, 0644); err != nil { // #nosec G302 -- deliberately invalid synthetic permissions
		t.Fatal(err)
	}
	refuseOptionsReplay(t, append(args, valid)...)
}

// TestOptionsWatchLifecycleDriver is the test-only bridge for shadow_e2e.
// The collector lives in package main. Keep transport injection entirely
// in this test binary and use the real main dispatch for replay.
func TestOptionsWatchLifecycleDriver(t *testing.T) {
	const long = "SPY261218C00100000"
	const short = "SPY261218C00105000"
	dir := privateReplayDir(t)
	inputs := privateReplayDir(t)
	write := func(name, body string) string {
		t.Helper()
		path := filepath.Join(inputs, name)
		if err := os.WriteFile(path, []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
		return path
	}
	// The existing loopback transport checks both synthetic values before
	// dispatching to httptest. Neither the broker nor an env lookup is used.
	keys := write("synthetic", "APCA_API_KEY_ID="+fixtureID+"\nAPCA_API_SECRET_KEY="+fixtureSecret+"\n")
	watch := write("watch", long+"\n"+short+"\n")
	var observations strings.Builder
	for _, day := range []int{3, 4, 7, 8, 9, 10, 11, 14, 15, 16, 17} {
		at := time.Date(2026, 12, day, 19, 45, 0, 0, time.UTC)
		stamp := at.Add(-time.Minute).Format(time.RFC3339Nano)
		quote := func(symbol, bid, ask string) string {
			return fmt.Sprintf(`%q:{"latestQuote":{"bp":%s,"ap":%s,"t":%q}}`, symbol, bid, ask, stamp)
		}
		bid, ask := "3", "3.474"
		switch day {
		case 10: // 8 DTE
			bid, ask = "3.5", "4"
		case 16: // 2 DTE
			bid, ask = "4", "4.5"
		case 17: // 1 DTE, after liquidation
			bid, ask = "1.1", "1.2"
		}
		pair := quote(long, bid, ask) + "," + quote(short, "1", "1.1")
		var batches atomic.Int32
		tr := localOptionTransport(t, func(w http.ResponseWriter, r *http.Request) {
			q := r.URL.Query()
			root := q.Get("root_symbol")
			if q.Get("feed") != "indicative" {
				t.Error("unexpected feed")
			}
			var rows string
			if root == "" {
				batches.Add(1)
				if day <= 4 || q.Get("symbols") != long+","+short {
					t.Error("unexpected watch batch")
				}
				rows = pair
			} else {
				if q.Get("expiration_date_gte") != at.AddDate(0, 0, 14).Format(time.DateOnly) ||
					q.Get("expiration_date_lte") != at.AddDate(0, 0, 45).Format(time.DateOnly) {
					t.Error("incorrect discovery window")
				}
				rows = quote(root+"270108C00100000", "2", "2.1")
				if root == "SPY" && day <= 4 {
					rows = pair
				}
			}
			w.Header().Set("Content-Type", "application/json")
			_, _ = fmt.Fprintf(w, `{"snapshots":{%s},"next_page_token":null}`, rows) // #nosec G705 -- synthetic JSON, validated root on loopback
		}, true)
		var out bytes.Buffer
		args := []string{"-op", "collect-options", "-out", dir, "-env-file", keys, "-watch-file", watch}
		if err := watchedOptions(args, &out, tr, at); err != nil {
			t.Fatalf("collect %s: %v", at, err)
		}
		var capture struct {
			Digest string `json:"sha256"`
			Count  int    `json:"quotes"`
		}
		if err := json.Unmarshal(out.Bytes(), &capture); err != nil {
			t.Fatal(err)
		}
		if day <= 4 && (batches.Load() != 0 || capture.Count != 4) ||
			day > 4 && (batches.Load() != 1 || capture.Count != 5) {
			t.Fatalf("day %d: %d batches, %d quotes", day, batches.Load(), capture.Count)
		}
		fmt.Fprintf(&observations, "%s.json=%s\n", capture.Digest, at.Format(time.RFC3339Nano))
	}
	sidecar := write("observations", observations.String())
	raw := runOperatorCLI(t, 0, append(replayFlags(dir), "-observed-at-file", sidecar)...)
	if len(raw) == 0 {
		t.Fatal("missing lifecycle receipt")
	}
	fmt.Printf("options-lifecycle %s", raw)
}

func portfolioFlags(dir string) []string {
	return []string{"-op", "replay-options-portfolio", "-dir", dir,
		"-roots", "SPY,QQQ,IBIT", "-spots", "QQQ=201,IBIT=51,SPY=101",
		"-cash", "5000.00", "-fee", "0.65", "-close-dte", "2"}
}

func TestPortfolioOperatorCLI(t *testing.T) {
	dir := privateReplayDir(t)
	var times strings.Builder
	for _, day := range []string{"2025-02-10", "2025-02-07"} {
		stamp := day + "T19:45:00Z"
		record := chainRecord{day, "indicative", []chainQuote{
			{"IBIT250221C00050000", "2", "2.224", stamp},
			{"IBIT250221C00055000", "1", "1.1", stamp},
			{"QQQ250221C00200000", "2", "2.224", stamp},
			{"QQQ250221C00205000", "1", "1.1", stamp},
			{"SPY250221C00100000", "2", "2.224", stamp},
			{"SPY250221C00105000", "1", "1.1", stamp},
		}}
		raw, err := json.Marshal(record)
		if err != nil {
			t.Fatal(err)
		}
		name := fmt.Sprintf("%x.json", sha256.Sum256(raw))
		if err := os.WriteFile(filepath.Join(dir, name), raw, 0600); err != nil {
			t.Fatal(err)
		}
		fmt.Fprintf(&times, "%s=%s\n", name, stamp)
	}
	args := portfolioFlags(dir)
	refuseOptionsReplay(t, args...) // Daytime quotes cannot supply their own observation clock.
	args = append(args, "-observed-at-file", observationFile(t, times.String()))
	raw := runOperatorCLI(t, 0, args...)
	var got struct {
		Feed string `json:"feed"`
		options.PortfolioReplay
	}
	if err := json.Unmarshal(raw, &got); err != nil || got.Feed != "indicative" || !got.Tier3Locked ||
		got.Route != "ROUTE_SHADOW_ONLY" || got.OptionsLiveUnlockUSD != "2500.00" || got.RiskCap != money.Int(250) ||
		got.Committed != money.Int(250) || got.InitialCash != money.Int(5000) || got.CloseDTE != 2 ||
		len(got.SkippedRoots) != 1 || got.SkippedRoots[0] != "SPY" || len(got.Marks) != 2 {
		t.Fatal(string(raw), err)
	}
	first, last := got.Marks[0], got.Marks[1]
	if first.At.Format(time.RFC3339) != "2025-02-07T19:45:00Z" || len(first.Positions) != 2 ||
		first.Positions[0].Root != "IBIT" || first.Positions[1].Root != "QQQ" ||
		first.ExitReserve != money.MustParse("2.60") || last.Cash != money.Int(4930) || !last.OpenRisk.IsZero() {
		t.Fatal(got)
	}
	want, err := json.Marshal(got)
	if err != nil || !bytes.Equal(raw, append(want, '\n')) {
		t.Fatal("noncanonical receipt", err)
	}
	args[5] = "QQQ,SPY,IBIT"
	if !bytes.Equal(raw, runOperatorCLI(t, 0, append(args[2:], "--op=replay-options-portfolio")...)) {
		t.Fatal("CLI depends on root order")
	}
	if files, err := os.ReadDir(dir); err != nil || len(files) != 2 {
		t.Fatal("inventory changed", err)
	}
	if out := runOperatorCLI(t, 1, append(args, "-op", "sync-options-watch")...); len(out) != 0 {
		t.Fatal(string(out))
	}
}

func TestPortfolioStrictArguments(t *testing.T) {
	dir := privateReplayDir(t)
	writeReplayDay(t, dir, 15, "00:00:00")
	writeReplayDay(t, dir, 14, "00:00:00")
	args := portfolioFlags(dir)
	args[5], args[7] = "SPY", "SPY=101"
	var out bytes.Buffer
	if err := replayOptionsSnapshots(args, &out); err != nil || !json.Valid(out.Bytes()) {
		t.Fatal(err, out.String())
	}
	for i := 2; i < len(args); i += 2 {
		without := append([]string{}, args[:i]...)
		refuseOptionsReplay(t, append(without, args[i+2:]...)...)
		refuseOptionsReplay(t, append(args, args[i]+"="+args[i+1])...)
	}
	for _, tc := range []struct {
		index int
		value string
	}{
		{3, "relative"}, {5, "SPY,SPY"}, {5, "SPY,"}, {5, "spy"}, {5, "DIA"}, {5, "SPY,IBIT"},
		{7, "SPY=101,SPY=101"}, {7, "QQQ=101"}, {7, "SPY=101,QQQ=101"},
		{7, "101"}, {7, "SPY=0"}, {7, "SPY=-1"}, {7, "SPY=1e2"}, {7, "SPY=101,"},
		{9, "0"}, {9, "+250"}, {11, "-1"}, {11, "1/3"}, {13, "1"}, {13, "45"}, {13, "+2"},
	} {
		bad := append([]string{}, args...)
		bad[tc.index] = tc.value
		refuseOptionsReplay(t, bad...)
	}
	for _, flag := range []string{"-root=SPY", "-spot=101", "-watch-file=/unused", "-watch-out=/unused",
		"-op=replay-options-snapshots", "-op=collect-options", "-env-file=/unused", "-max-spread-pct=25", "--", "extra"} {
		refuseOptionsReplay(t, append(args, flag)...)
	}
	refuseOptionsReplay(t, append(replayFlags(dir), "-roots", "SPY")...)
}

func TestPortfolioFilterCLI(t *testing.T) {
	dir := privateReplayDir(t)
	writeReplayDay(t, dir, 15, "00:00:00")
	writeReplayDay(t, dir, 14, "00:00:00")
	base := portfolioFlags(dir)
	base[5], base[7] = "SPY", "SPY=101"
	path := filepath.Join(privateReplayDir(t), "terms.json")
	const standard = `{"multiplier":"100","deliverable_shares":"100","adjusted":false}`
	raw := []byte(`{"SPY250221C00100000":` + standard + `,"SPY250221C00105000":` + standard + `}`)
	if err := os.WriteFile(path, raw, 0600); err != nil {
		t.Fatal(err)
	}
	run := func(args ...string) []byte {
		t.Helper()
		var out bytes.Buffer
		if err := replayOptionsSnapshots(append(base, args...), &out); err != nil {
			t.Fatal(args, err)
		}
		return out.Bytes()
	}
	legacy := run()
	if !bytes.Equal(legacy, run("-filter-spreads=false")) || bytes.Contains(legacy, []byte("rejections")) {
		t.Fatal("legacy receipt changed")
	}
	flags := []string{"-filter-spreads", "-contract-terms-file", path}
	got := runOperatorCLI(t, 0, append(base, flags...)...)
	if !bytes.Equal(got, run("--filter-spreads=true", "--contract-terms-file="+path, "-max-spread-pct=25", "-max-spread-width", "0.474")) {
		t.Fatal("inclusive override changed result")
	}
	var receipt options.FilteredPortfolioReplay
	if json.Unmarshal(got, &receipt) != nil || receipt.Committed != money.Int(250) || len(receipt.Marks) != 2 || len(receipt.Rejections) != 0 {
		t.Fatal(string(got))
	}
	for flag, reason := range map[string]string{"-max-spread-pct=13": "relative_spread", "-max-spread-width=0.4739999999999999": "absolute_spread"} {
		var refused options.FilteredPortfolioReplay
		data := run(append(flags, flag)...)
		if json.Unmarshal(data, &refused) != nil || !refused.Committed.IsZero() || len(refused.Marks) != 0 ||
			len(refused.Rejections["SPY"]) != 1 || refused.Rejections["SPY"][0].Reason != reason {
			t.Fatal(string(data))
		}
	}

	for _, args := range [][]string{
		{"-filter-spreads"}, {"-contract-terms-file", path}, {"-max-spread-pct", "10"}, {"-filter-spreads=false", "-max-spread-width", "0.1"},
		{"-filter-spreads", "-contract-terms-file", "relative.json"}, {"-filter-spreads", "-contract-terms-file", path + "/../terms.json"},
		{"-filter-spreads=true", "-filter-spreads=false", "-contract-terms-file", path},
		{"-filter-spreads=1", "-contract-terms-file", path}, append(flags, "-contract-terms-file", path),
		append(flags, "-max-spread-width", "0.2", "-max-spread-width=0.4"),
		append(flags, "-max-spread-pct", "100.0000000000000001"),
		append(flags, "-max-spread-pct=0"), append(flags, "-max-spread-width=0"),
		append(flags, "-max-spread-pct=1e1"), append(flags, "-max-spread-width=1/2"),
	} {
		refuseOptionsReplay(t, append(base, args...)...)
	}
	refuseOptionsReplay(t, append(replayFlags(dir), flags...)...)
	if _, _, err := parseWatchRequest([]string{"-op", optionsWatchOp, "-dir", dir, "-observed-at-file", "clock", "-watch-out", "output",
		"-root", "SPY", "-spot", "101", "-cash", "250", "-fee", "0", "-close-dte", "2", "-filter-spreads", "-contract-terms-file", path}); err == nil {
		t.Fatal("portfolio flags leaked to watch")
	}

	refuse := func(file string) {
		t.Helper()
		refuseOptionsReplay(t, append(base, "-filter-spreads", "-contract-terms-file", file)...)
	}
	refuse(path + ".missing")
	if err := os.Symlink(path, path+".sym"); err != nil {
		t.Fatal(err)
	}
	refuse(path + ".sym")
	if err := os.WriteFile(path, append(raw, '{'), 0600); err != nil {
		t.Fatal(err)
	}
	refuse(path)
	if err := os.WriteFile(path, raw, 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(path, 0400); err != nil {
		t.Fatal(err)
	}
	refuse(path)
	if err := os.Chmod(path, 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Link(path, path+".other"); err != nil {
		t.Fatal(err)
	}
	refuse(path)
}
