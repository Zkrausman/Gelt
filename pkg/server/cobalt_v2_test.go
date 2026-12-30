package server

import (
	"bufio"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"gelt/internal/buildinfo"
	"gelt/internal/money"
)

const opsDir = "testdata/ops/"

func opsFixture(t *testing.T, name string) string {
	t.Helper()
	root, err := os.OpenRoot(opsDir)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = root.Close() }()
	b, err := root.ReadFile(name)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func opsRequest(t *testing.T, h http.Handler, method, path string, status int) string {
	t.Helper()
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest(method, path, nil))
	if w.Code != status {
		t.Fatalf("%s %s: got %d", method, path, w.Code)
	}
	return w.Body.String()
}

func TestCobaltOps(t *testing.T) {
	replay := strings.Replace(opsFixture(t, "fleet.export.json"), `"Realized":"0","Unrealized"`, `"Realized":"-50/3","Unrealized"`, 1)
	replay = strings.ReplaceAll(replay, `"Cash":"0","Qty"`, `"Cash":"1000000000000001/3","Qty"`)
	files := CobaltFiles{
		Fleet: terminalFixture(t, replay), Lifecycle: opsDir + "snapshot.json", Funnel: opsDir + "funnel.json",
		Observer: terminalFixture(t, `{"View":{"Now":"2024-01-01T00:00:00Z","Samples":0,"Gaps":0,"State":"expired"},"session":"private"}`),
		Audit:    opsDir + "alerts.jsonl", Benchmark: boardFixture,
	}
	h := NewCobaltConsole(files)
	for _, path := range []string{"/", "/api/state", "/events"} {
		for _, method := range []string{"POST", "PATCH", "PUT", "HEAD", "DELETE", "OPTIONS"} {
			opsRequest(t, h, method, path, 405)
		}
	}
	opsRequest(t, h, "GET", "/api/stop", 404)
	body := opsRequest(t, h, "GET", "/api/state?path=private", 200)
	var stamp buildinfo.Metadata
	if json.Unmarshal([]byte(body), &stamp) != nil || stamp.Version != buildinfo.Version || stamp.Commit != buildinfo.Commit {
		t.Fatal("invalid Cobalt provenance", stamp)
	}
	for _, value := range []string{"-16.67", "333333333333333.67", "REPLAY", `"Unit":"ETH"`, `"Unit":"BTC"`, `"Gaps":0`, "0.18000000", "0.10000000", "paper_allocated", "daily_clock", "strategy_promoted", "0,6 600,82", "-8.33%"} {
		if !strings.Contains(body, value) {
			t.Errorf("missing %s", value)
		}
	}
	for _, bad := range []string{"50/3", "1000000000000001/3", "private", "NaN", "undefined", "rule_digest", "ConfigSHA256"} {
		if strings.Contains(body, bad) {
			t.Errorf("unexpected %q", bad)
		}
	}
	files.Fleet = "../../internal/shadowfleet/testdata/forward-gap.json"
	s := (&console{files: files}).stateAt(time.Now().UTC())
	if len(s.Fleet) != 5 || s.Fleet[0].Mode != "LIVE-FORWARD" || s.Correlations[0][1] != "Unavailable" || s.Correlations[0][0] != "1.00" {
		t.Fatal("forward or interval mismatch")
	}
}

func TestCobaltOpsUnavailable(t *testing.T) {
	empty := opsRequest(t, NewCobaltConsole(CobaltFiles{}), "GET", "/api/state?fleet=testdata/ops/fleet.export.json", 200)
	empty = strings.Replace(empty, `"CryptoStatus":"absent"`, `"CryptoStatus":"invalid"`, 1)
	for _, raw := range []string{"private-corruption", strings.Repeat(" ", leaderboardLimit+1), strings.Replace(opsFixture(t, "fleet.export.json"), `"mode":"replay"`, `"mode":"live-forward"`, 1)} {
		file := terminalFixture(t, raw)
		h := NewCobaltConsole(CobaltFiles{Fleet: file, Lifecycle: file, Funnel: file, Observer: file, Audit: file, Benchmark: file})
		if got := opsRequest(t, h, "GET", "/api/state", 200); got != empty {
			t.Fatalf("unavailable state mismatch %.100s", got)
		}
	}
	if decodeAllocation([]byte(strings.Replace(opsFixture(t, "snapshot.json"), "0.18", "1.18", 1))) != nil {
		t.Fatal("overallocated")
	}
	if decodeFunnel([]byte(strings.Replace(opsFixture(t, "funnel.json"), `"duplicate_count": 0`, `"duplicate_count": -1`, 1))) != nil {
		t.Fatal("negative duplicates")
	}
}

func TestCobaltOpsTail(t *testing.T) {
	var b strings.Builder
	b.WriteString(strings.Repeat("x", 300000) + "\n")
	for i := range 40 {
		fmt.Fprintf(&b, `{"event_type":"feed_gap","timestamp":"2026-01-01T00:00:00Z","severity":"warning","decision":"send","strategy_id":"id-%d","message":"secret"}`+"\n", i)
	}
	a := decodeAlerts(auditTail(terminalFixture(t, b.String())))
	if len(a) != 25 || a[0].StrategyID != "id-39" || a[24].StrategyID != "id-15" || a[0].Message != "[redacted]" {
		t.Fatal("tail mismatch")
	}
}

func TestCobaltOpsStream(t *testing.T) {
	path := terminalFixture(t, "one")
	c := NewCobaltConsole(CobaltFiles{Fleet: path}).(*console)
	done := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer close(done)
		c.ServeHTTP(w, r)
	}))
	defer srv.Close()
	ctx, cancel := context.WithTimeout(t.Context(), 8*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, "GET", srv.URL+"/events", nil)
	if err != nil {
		t.Fatal(err)
	}
	resp, err := srv.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	scanner := bufio.NewScanner(resp.Body)
	read := func() string {
		t.Helper()
		if !scanner.Scan() || scanner.Text() != "event: state_updated" || !scanner.Scan() {
			t.Fatal("missing event", scanner.Err())
		}
		line := scanner.Text()
		if !strings.HasPrefix(line, "data: ") || len(line) != 70 || !scanner.Scan() || scanner.Text() != "" {
			t.Fatal("invalid event")
		}
		return line
	}
	first := read()
	start := time.Now()
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(path, []byte("two"), 0600); err != nil {
		t.Fatal(err)
	}
	if err = os.Chtimes(path, info.ModTime(), info.ModTime()); err != nil {
		t.Fatal(err)
	}
	if read() == first || time.Since(start) < 1800*time.Millisecond {
		t.Fatal("SHA change or rate limit")
	}
	cancel()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("handler did not return on cancel")
	}
	if len(c.slots) != 0 {
		t.Fatal("stream slot leaked")
	}
	for range cap(c.slots) {
		c.slots <- struct{}{}
	}
	opsRequest(t, c, "GET", "/events", 503)
}

func forwardBooks(day time.Time, eq string) (string, string) {
	var rows, books []string
	for _, symbol := range []string{"BTC", "ETH"} {
		rows = append(rows, fmt.Sprintf(`{"strategy_id":"%s-donchian-55-20","mode":"live-forward","Freshness":"current","bar_ts":%q,"Bars":56,"Initial":"10000","Peak":"10000","Equity":"10000","Drawdown":"0","Legs":[{"Symbol":"%s/USD","Cash":"10000","Initial":"10000","Qty":"0","Mark":"1","Basis":"0","Realized":"0","Unrealized":"0"}]}`, strings.ToLower(symbol), day.Format(time.RFC3339), symbol))
	}
	for _, cap := range []int{450, 225} {
		for _, bps := range []int{15, 10, 5} {
			mark := eq
			if cap != 225 || bps != 5 {
				mark = "225"
			}
			books = append(books, fmt.Sprintf(`{"bps":%d,"sleeve":%d,"held":"GLD","target":"SMH","latest_decision":{"signal_session":%q,"held":"GLD","target":"SMH","cash":0,"shares":1},"equity":%s,"spy_equity":%d}`, bps, cap, day.Add(5*time.Hour).Format(time.RFC3339), mark, cap))
		}
	}
	return fmt.Sprintf(`{"Schema":"gelt.shadowfleet.forward.v1","Source":{"Mode":"live-forward"},"mode":"live-forward","expected_bar_ts":%q,"Fleet":[%s]}`, day.Format(time.RFC3339), strings.Join(rows, ",")),
		fmt.Sprintf(`{"schema":"gelt.etf.forward.v1","route":"ROUTE_SHADOW_ONLY","calendar":"NYSE-2025-2027-v1","tier3_locked":true,"tape_sha256":%q,"as_of":%q,"books":[%s]}`, strings.Repeat("a", 64), day.Add(22*time.Hour+6*time.Minute).Format(time.RFC3339), strings.Join(books, ","))
}

func TestBarbellForward(t *testing.T) {
	root := t.TempDir()
	fleet := root + "/state/forward/current/fleet.export.json"
	dir := root + "/etf-forward"
	path := dir + "/etf.forward.json"
	for _, p := range []string{dir, root + "/state/forward/current"} {
		if err := os.MkdirAll(p, 0700); err != nil {
			t.Fatal(err)
		}
	}
	write := func(path, data string) {
		t.Helper()
		if err := os.WriteFile(path, []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
	}
	const setting = "GELT_COBALT_ETF_FORWARD"
	start := func(report string) *console {
		t.Helper()
		t.Setenv(setting, report)
		return NewCobaltConsole(CobaltFiles{Fleet: fleet}).(*console)
	}
	c := start(path)
	day := time.Date(2026, 12, 21, 0, 0, 0, 0, time.UTC)
	fixture := forwardBooks
	at := func() barbellView { return c.stateAt(day.Add(30 * time.Hour)).Barbell }
	crypto, etf := fixture(day, "325")
	write(fleet, crypto)
	if v := at(); v.ETFStatus != "absent" || v.NAV != "" || v.Breaker != "unknown" {
		t.Fatal(v)
	}
	write(path, etf)
	c = start("")
	t.Setenv(setting, path)
	if v := at(); v.ETFStatus != "absent" || v.ETF != "" || v.NAV != "" {
		t.Fatalf("fleet alone enrolled ETF: %+v", v)
	}
	if got := opsRequest(t, c, "GET", "/api/state?etf="+path, 200); !strings.Contains(got, `"ETFStatus":"absent"`) {
		t.Fatal("request enrolled ETF")
	}
	for _, bad := range []string{"etf.forward.json", dir + "/../etf-forward/etf.forward.json", fleet} {
		c = start(bad)
		if v := at(); v.ETFStatus != "unsafe" || v.ETF != "" || v.NAV != "" {
			t.Fatal(v)
		}
	}
	mustCobalt(t, os.Mkdir(root+"/alternate", 0700))
	other := root + "/alternate/etf.forward.json"
	write(other, strings.Replace(etf, `"equity":325`, `"equity":300`, 1))
	c = start(other)
	if v := at(); v.NAV != "575.00" {
		t.Fatalf("independent ETF path: %+v", v)
	}
	c = start(path)
	t.Setenv(setting, "")
	if v := at(); v.NAV != "600.00" || v.Drawdown != "" || v.Held != "GLD" || v.Target != "SMH" || v.Breaker != "unknown" {
		t.Fatal(v)
	}
	day = day.AddDate(0, 0, 1)
	if v := at(); v.NAV != "" || v.CryptoStatus != "stale" || v.ETFStatus != "stale" {
		t.Fatal(v)
	}
	crypto, etf = fixture(day, "235")
	write(fleet, crypto)
	write(path, etf)
	if v := at(); v.NAV != "510.00" || v.Drawdown != "-15.00" || v.Breaker != "DD hit" {
		t.Fatal(v)
	}
	// Recovery cannot erase an observed breach. Missing clocks still
	// suppress the badge until the next aligned pair.
	for _, tc := range []struct{ initial, low, want string }{
		{"225", "150", "floor hit"}, {"325", "235", "DD hit"},
	} {
		c = start(path)
		for i, eq := range []string{tc.initial, tc.low, tc.initial} {
			date := day.AddDate(0, 0, i-1)
			a, b := fixture(date, eq)
			write(fleet, a)
			if i == 2 {
				if v := c.stateAt(date.Add(30 * time.Hour)).Barbell; v.Breaker != "unknown" || v.NAV != "" {
					t.Fatal(v)
				}
			}
			write(path, b)
			v := c.stateAt(date.Add(30 * time.Hour)).Barbell
			if v.NAV == "" || i == 1 && v.Breaker != tc.want || i == 2 && v.Breaker != tc.want+" on 2026-12-22" {
				t.Fatalf("close %d: %+v", i, v)
			}
		}
	}
	write(fleet, crypto)
	for _, tc := range []struct{ input, nav, breaker string }{
		{"150", "425.00", "floor hit"}, {"150.001", "425.00", "unknown"}, {`"15000000/68701"`, "493.34", "unknown"},
	} {
		c = start(path)
		_, data := fixture(day, tc.input)
		write(path, data)
		if v := at(); v.NAV != tc.nav || v.Breaker != tc.breaker {
			t.Fatal(v)
		}
	}
	unavailable := func() {
		t.Helper()
		if v := at(); v.NAV != "" || v.Drawdown != "" || v.Breaker != "unknown" {
			t.Fatal(v)
		}
	}
	for _, pair := range [][2]string{{"true", "false"}, {"true", `true,"tier3_locked":false`}, {"ROUTE_SHADOW_ONLY", "live"}, {"GLD", "SPY"}, {`"bps":5`, `"bps":10`}, {"235", `"1/0"`}, {"2026-12-22T22", "2026-12-23T22"}, {"2026-12-22T22", "2026-12-21T22"}} {
		write(path, strings.Replace(etf, pair[0], pair[1], 1))
		unavailable()
	}
	write(path, etf)
	for _, pair := range [][2]string{{"current", "gap"}, {"10000", "9999"}, {"2026-12-22", "2026-12-21"}, {"btc-donchian-55-20", "btc-daily"}} {
		write(fleet, strings.Replace(crypto, pair[0], pair[1], 1))
		unavailable()
	}
	write(fleet, crypto)
	_, later := fixture(day.AddDate(0, 0, 1), "235")
	write(path, later)
	if v := c.stateAt(day.Add(47 * time.Hour)).Barbell; v.Status != "misaligned" || v.NAV != "" || v.Breaker != "unknown" {
		t.Fatal(v)
	}
	write(path, etf)
	mustCobalt(t, os.Chmod(path, 0644)) // #nosec G302 -- synthetic public file must be refused inside t.TempDir.
	unavailable()
	mustCobalt(t, os.Chmod(path, 0600))
	mustCobalt(t, os.Link(path, path+".link"))
	unavailable()
	mustCobalt(t, os.Remove(path))
	mustCobalt(t, os.Symlink(path+".link", path))
	unavailable()
	mustCobalt(t, os.Remove(path))
	write(path, etf+strings.Repeat(" ", 512<<10))
	unavailable()
	write(path, etf)
	mustCobalt(t, os.Chmod(dir, 0755)) // #nosec G302 -- synthetic public directory must be refused inside t.TempDir.
	unavailable()
	mustCobalt(t, os.Chmod(dir, 0700)) // #nosec G302 -- restore private directory before the symlink test.
	mustCobalt(t, os.Rename(dir, dir+"-real"))
	mustCobalt(t, os.Symlink(dir+"-real", dir))
	unavailable()
}

const clockSetting = "GELT_COBALT_OPTIONS_DIR"

func clockFixtureDir(t *testing.T) string {
	t.Helper()
	dir, err := os.MkdirTemp(t.TempDir(), "clock-")
	if err != nil {
		t.Fatal(err)
	}
	return dir
}

func clockFixture(day time.Time, roots ...string) []byte {
	var rows []string
	for i, root := range roots {
		rows = append(rows, fmt.Sprintf(`{"symbol":"%s%sC%08d","bid":"1.23","ask":"1.45","timestamp":"%sT00:00:00Z"}`,
			root, day.AddDate(0, 0, 21).Format("060102"), 100000+i, day.Format(time.DateOnly)))
	}
	return []byte(fmt.Sprintf(`{"utc_date":"%s","feed":"indicative","quotes":[%s]}`, day.Format(time.DateOnly), strings.Join(rows, ",")))
}

func writeClock(t *testing.T, dir string, raw []byte) string {
	t.Helper()
	name := filepath.Join(dir, fmt.Sprintf("%x.json", sha256.Sum256(raw)))
	if err := os.WriteFile(name, raw, 0600); err != nil {
		t.Fatal(err)
	}
	return name
}

func readClockState(t *testing.T, h http.Handler, query string) optionsView {
	t.Helper()
	body := opsRequest(t, h, "GET", "/api/state"+query, 200)
	var state struct {
		Options optionsView `json:"options"`
	}
	if err := json.Unmarshal([]byte(body), &state); err != nil {
		t.Fatal(err)
	}
	v := state.Options
	if !v.Tier3Locked || v.Unlock != "$2,500.00" || v.Route != "ROUTE_SHADOW_ONLY" || v.Feed != "indicative" || v.Disclaimer != "Indicative ≠ OPRA" {
		t.Fatal(v)
	}
	for _, bad := range []string{"private-marker", "clock-", ".json", "timestamp", "C00100000", "1.23", "1.45"} {
		if strings.Contains(body, bad) {
			t.Fatalf("unexpected snapshot detail %q", bad)
		}
	}
	return v
}

func requireClockAbsent(t *testing.T, v optionsView) {
	t.Helper()
	if v.Status != "unavailable" || v.Date != "" || len(v.Roots) != 0 || v.Quotes != 0 || v.Captures != 0 {
		t.Fatalf("unexpected clock: %+v", v)
	}
}

func TestCobaltOptionsStartup(t *testing.T) {
	dir := clockFixtureDir(t)
	day := time.Now().UTC()
	writeClock(t, dir, clockFixture(day, "QQQ", "SPY"))
	// Place the valid directory next to the explicitly configured export.
	fleet := filepath.Join(filepath.Dir(dir), "fleet.forward.json")
	if err := os.WriteFile(fleet, []byte(opsFixture(t, "fleet.export.json")), 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv(clockSetting, "")
	files := CobaltFiles{Fleet: fleet}
	off := NewCobaltConsole(files)
	t.Setenv(clockSetting, dir)
	on := NewCobaltConsole(files)
	t.Setenv(clockSetting, filepath.Join(dir, "missing"))
	requireClockAbsent(t, readClockState(t, off, "?options="+dir))
	v := readClockState(t, on, "?options=/unused")
	if v.Status != "current" || v.Date != day.Format(time.DateOnly) || strings.Join(v.Roots, ",") != "SPY,QQQ" || v.Quotes != 2 || v.Captures != 1 {
		t.Fatal(v)
	}
	opsRequest(t, on, "POST", "/api/state", 405)
	opsRequest(t, on, "GET", "/api/options", 404)
}

func TestCobaltOptionsUTCDate(t *testing.T) {
	dir := clockFixtureDir(t)
	t.Setenv(clockSetting, dir)
	c := NewCobaltConsole(CobaltFiles{}).(*console)
	day := time.Date(2026, 12, 22, 0, 0, 0, 0, time.UTC)
	requireClockAbsent(t, c.stateAt(day).Options)
	writeClock(t, dir, clockFixture(day, "IBIT", "SPY"))
	writeClock(t, dir, clockFixture(day, "QQQ", "SPY", "SPY"))
	older := writeClock(t, dir, clockFixture(day.AddDate(0, 0, -1), "IBIT"))
	if err := os.Chtimes(older, day, day.AddDate(0, 0, 10)); err != nil {
		t.Fatal(err)
	}
	// Neither the newest mtime nor the local calendar date ranks records.
	beforeMidnight := day.Add(24*time.Hour - time.Nanosecond).In(time.FixedZone("east", 9*3600))
	v := c.stateAt(beforeMidnight).Options
	if v.Status != "current" || v.Date != "2026-12-22" || v.Captures != 2 || v.Quotes != 5 || strings.Join(v.Roots, ",") != "SPY,QQQ,IBIT" {
		t.Fatal(v)
	}
	v = c.stateAt(beforeMidnight.Add(time.Nanosecond)).Options
	if v.Status != "stale" || v.Quotes != 5 || v.Date != "2026-12-22" {
		t.Fatal(v)
	}
	requireClockAbsent(t, c.stateAt(day.Add(-time.Second)).Options)
}

func TestCobaltOptionsUnsafe(t *testing.T) {
	day := time.Now().UTC()
	valid := clockFixture(day, "SPY")
	dir := clockFixtureDir(t)
	path := writeClock(t, dir, valid)
	check := func(folder string) {
		t.Helper()
		t.Setenv(clockSetting, folder)
		requireClockAbsent(t, readClockState(t, NewCobaltConsole(CobaltFiles{}), ""))
	}
	for _, bad := range []string{"relative", dir + "/.", dir + "/../" + filepath.Base(dir), path, filepath.Join(dir, "missing")} {
		check(bad)
	}
	link := filepath.Join(t.TempDir(), "ancestor")
	if err := os.Symlink(filepath.Dir(dir), link); err != nil {
		t.Fatal(err)
	}
	check(filepath.Join(link, filepath.Base(dir)))
	for _, kind := range []string{"file symlink", "hard link", "subdirectory", "bad mode", "bad hash", "bad name", "oversize", "overcount", "overbudget"} {
		t.Run(kind, func(t *testing.T) {
			bad := clockFixtureDir(t)
			writeClock(t, bad, clockFixture(day, "IBIT"))
			target := filepath.Join(bad, filepath.Base(path))
			var err error
			switch kind {
			case "file symlink":
				err = os.Symlink(path, target)
			case "hard link":
				err = os.Link(path, target)
			case "subdirectory":
				err = os.Mkdir(target, 0700)
			case "bad mode":
				err = os.Chmod(writeClock(t, bad, valid), 0644) // #nosec G302 -- intentional refusal case
			case "bad hash":
				err = os.WriteFile(target, clockFixture(day, "QQQ"), 0600)
			case "bad name":
				err = os.WriteFile(filepath.Join(bad, "private-marker"), valid, 0600)
			case "oversize":
				err = os.Truncate(writeClock(t, bad, valid), 8<<20+1)
			case "overcount", "overbudget":
				n, size := 256, int64(1)
				if kind == "overbudget" {
					n, size = 16, 8<<20
				}
				for i := range n {
					f := filepath.Join(bad, fmt.Sprintf("%064x.json", i))
					if err = os.WriteFile(f, []byte("x"), 0600); err != nil {
						break
					}
					if err = os.Truncate(f, size); err != nil {
						break
					}
				}
			}
			if err != nil {
				t.Fatal(err)
			}
			check(bad)
		})
	}
	if err := os.Chmod(dir, 0755); err != nil { // #nosec G302 -- intentional refusal case
		t.Fatal(err)
	}
	check(dir)
}

func TestCobaltOptionsWire(t *testing.T) {
	day := time.Date(2026, 12, 22, 0, 0, 0, 0, time.UTC)
	valid := string(clockFixture(day, "SPY"))
	for name, raw := range map[string]string{
		"malformed": "{", "empty": string(clockFixture(day)),
		"opra":          strings.Replace(valid, "indicative", "opra", 1),
		"unknown root":  string(clockFixture(day, "ABC")),
		"bad date":      strings.Replace(valid, "2026-12-22", "2026-12-32", 1),
		"bad timestamp": strings.Replace(valid, "00:00:00Z", "24:00:00Z", 1),
		"duplicate":     strings.Replace(valid, `"feed":`, `"feed":"opra","feed":`, 1),
		"extra":         strings.Replace(valid, `"feed":`, `"private-marker":"ignored","feed":`, 1),
		"crossed":       strings.Replace(valid, "1.23", "2.23", 1),
		"unsorted":      string(clockFixture(day, "SPY", "IBIT")),
	} {
		t.Run(name, func(t *testing.T) {
			dir := clockFixtureDir(t)
			writeClock(t, dir, []byte(raw))
			writeClock(t, dir, clockFixture(day.AddDate(0, 0, -1), "SPY"))
			t.Setenv(clockSetting, dir)
			requireClockAbsent(t, readClockState(t, NewCobaltConsole(CobaltFiles{}), ""))
		})
	}
	roots := strings.Split(strings.Repeat("SPY,", 15064)+"SPY", ",")
	for _, n := range []int{15064, 15065} {
		row, ok := decodeClockCapture(clockFixture(day, roots[:n]...))
		if (n == 15064 && (!ok || row.count != n)) || (n > 15064 && ok) {
			t.Fatal("quote cap", n, ok)
		}
	}
}

func TestCobaltOptionsRefresh(t *testing.T) {
	dir := clockFixtureDir(t)
	t.Setenv(clockSetting, dir)
	c := NewCobaltConsole(CobaltFiles{}).(*console)
	first := c.fingerprint()
	day := time.Now().UTC()
	path := writeClock(t, dir, clockFixture(day, "SPY"))
	c.checked = time.Time{}
	if second := c.fingerprint(); first == second || readClockState(t, c, "").Quotes != 1 {
		t.Fatal("missing options refresh")
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, clockFixture(day, "QQQ"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(path, info.ModTime(), info.ModTime()); err != nil {
		t.Fatal(err)
	}
	requireClockAbsent(t, readClockState(t, c, ""))
	writeClock(t, dir, clockFixture(day, "SPY"))
	if readClockState(t, c, "").Status != "current" {
		t.Fatal("did not recover")
	}
	if err := os.Chmod(path, 0644); err != nil { // #nosec G302 -- invalidate previously accepted capture
		t.Fatal(err)
	}
	requireClockAbsent(t, readClockState(t, c, ""))
}

const benchSetting = "GELT_COBALT_BENCH_SUMMARY"

// Synthetic aggregate only. These values are deliberately unrelated to any
// historical report and cannot be used as qualification evidence.
const benchFixture = `{
  "schema":"gelt.cobalt.bench.v1","evidence":"synthetic",
  "status":"NOT_QUALIFIED","tier3_locked":true,"route":"ROUTE_SHADOW_ONLY",
  "owner_btc_floor":"0.000207247","lead_id":"f8dc7ebc","holdout_result":"FAIL",
  "bench_scope":"Train+Val only","bench":"volcap + lowvol",
  "results":{
    "lead":{"net_pct":"-50/3","max_dd_pct":"19.25"},
    "batch17":{"net_pct":"35.75","max_dd_pct":"20/3"},
    "batch18":{"net_pct":"0","max_dd_pct":"7.21"},
    "batch20":{"net_pct":"42.10","max_dd_pct":"8.52"}
  }
}`

func writeBench(t *testing.T, path, value string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(value), 0600); err != nil {
		t.Fatal(err)
	}
}

func benchState(t *testing.T, h http.Handler) benchView {
	t.Helper()
	body := opsRequest(t, h, "GET", "/api/state?bench=private-bench.json&status=PASS", 200)
	for _, forbidden := range []string{"private-bench", "private-token", "50/3", "20/3", "PASS", "/private-"} {
		if strings.Contains(body, forbidden) {
			t.Fatal("unexpected private or unprojected state")
		}
	}
	var doc struct {
		Bench benchView `json:"bench"`
	}
	if err := json.Unmarshal([]byte(body), &doc); err != nil {
		t.Fatal(err)
	}
	v := doc.Bench
	if !v.Tier3Locked || v.Route != "ROUTE_SHADOW_ONLY" || v.OwnerFloor != "0.000207247" {
		t.Fatal("missing safety boundary")
	}
	return v
}

func benchAbsent(t *testing.T, h http.Handler) {
	t.Helper()
	v := benchState(t, h)
	if v.Status != "UNAVAILABLE" || v.Results != nil || v.Evidence != "" || v.LeadID != "" ||
		v.Holdout != "" || v.BenchScope != "" {
		t.Fatal("expected unavailable with no historical claims")
	}
}

func TestCobaltBenchStartup(t *testing.T) {
	dir := clockFixtureDir(t)
	path := filepath.Join(dir, "private-bench.json")
	writeBench(t, path, benchFixture)
	t.Setenv(benchSetting, "")
	disabled := NewCobaltConsole(CobaltFiles{})
	t.Setenv(benchSetting, path)
	enabled := NewCobaltConsole(CobaltFiles{})
	t.Setenv(benchSetting, filepath.Join(dir, "missing"))
	benchAbsent(t, disabled)
	benchAbsent(t, NewCobaltConsole(CobaltFiles{}))
	v := benchState(t, enabled)
	if v.Status != "NOT_QUALIFIED" || v.LeadID != "f8dc7ebc" || v.Holdout != "FAIL" ||
		v.BenchScope != "Train+Val only" || v.Evidence != "synthetic" || len(v.Results) != 4 {
		t.Fatal("missing or inaccurate evidence labels")
	}
	for name, expected := range map[string][2]string{
		"lead": {"-16.67", "19.25"}, "batch17": {"35.75", "6.67"},
		"batch18": {"0.00", "7.21"}, "batch20": {"42.10", "8.52"},
	} {
		got := v.Results[name]
		if got.Net.String() != expected[0] || got.DD.String() != expected[1] {
			t.Errorf("wrong wire decimals for %s", name)
		}
	}
	for _, method := range []string{"POST", "PATCH", "PUT", "DELETE"} {
		opsRequest(t, enabled, method, "/api/state", http.StatusMethodNotAllowed)
	}
	opsRequest(t, enabled, "GET", "/api/bench", http.StatusNotFound)
	opsRequest(t, enabled, "GET", "/api/promote", http.StatusNotFound)
	root, err := os.OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = root.Close() }()
	after, err := root.ReadFile("private-bench.json")
	if err != nil || string(after) != benchFixture {
		t.Fatal("console changed the publication")
	}
}

func TestCobaltBenchUnsafe(t *testing.T) {
	dir := clockFixtureDir(t)
	path := filepath.Join(dir, "private-bench.json")
	writeBench(t, path, benchFixture)
	reject := func(name string) {
		t.Helper()
		t.Setenv(benchSetting, name)
		benchAbsent(t, NewCobaltConsole(CobaltFiles{}))
	}
	reject("private-bench.json")
	reject(dir)
	reject(dir + "/./private-bench.json")
	link := filepath.Join(dir, "link")
	mustCobalt(t, os.Symlink(path, link))
	reject(link)
	ancestor := filepath.Join(t.TempDir(), "alias")
	mustCobalt(t, os.Symlink(dir, ancestor))
	reject(filepath.Join(ancestor, filepath.Base(path)))
	for _, perm := range []os.FileMode{0400, 0640, 0644, 0700} {
		mustCobalt(t, os.Chmod(path, perm))
		reject(path)
	}
	mustCobalt(t, os.Chmod(path, 0600))
	hard := filepath.Join(dir, "extra")
	mustCobalt(t, os.Link(path, hard))
	reject(path)
	reject(hard)
}

func TestCobaltBenchRevalidation(t *testing.T) {
	dir := clockFixtureDir(t)
	path := filepath.Join(dir, "private-bench.json")
	t.Setenv(benchSetting, path)
	h := NewCobaltConsole(CobaltFiles{})
	benchAbsent(t, h)
	exact := benchFixture + strings.Repeat(" ", benchLimit-len(benchFixture))
	writeBench(t, path, exact)
	if benchState(t, h).Status != "NOT_QUALIFIED" {
		t.Fatal("valid size boundary rejected")
	}
	writeBench(t, path, exact+" ")
	benchAbsent(t, h)
	writeBench(t, path, strings.Replace(benchFixture, "synthetic", "published", 1))
	if benchState(t, h).Evidence != "published" {
		t.Fatal("did not reload replaced publication")
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	benchAbsent(t, h)
}

func TestCobaltBenchInvalid(t *testing.T) {
	path := filepath.Join(clockFixtureDir(t), "private-bench.json")
	t.Setenv(benchSetting, path)
	h := NewCobaltConsole(CobaltFiles{})
	for _, change := range [][2]string{
		{"NOT_QUALIFIED", "QUALIFIED"}, {"FAIL", "PASS"}, {"f8dc7ebc", "00000000"},
		{"Train+Val only", "Combined"}, {"volcap + lowvol", "alternate"},
		{"true", "false"}, {"ROUTE_SHADOW_ONLY", "ROUTE_PAPER"}, {"0.000207247", "0"},
		{"synthetic", "private-token"}, {"bench.v1", "bench.v2"}, {"batch18", "batch19"},
		{"batch17", "batch20"}, {"batch17", "BATCH18"}, {"lead_id", "LEAD_ID"},
		{`"net_pct":"0"`, `"net_pct":null`}, {`"net_pct":"0"`, `"net_pct":0`},
		{`"net_pct":"0"`, `"net_pct":"1","net_pct":"0"`},
		{`"net_pct":"0"`, `"net_pct":"0","path":"private-token"`},
		{`"net_pct":"0",`, ""}, {`"schema"`, `"secret":"private-token","schema"`},
		{"-50/3", "-100.00001"}, {"-50/3", "5/0"}, {"-50/3", "NaN"},
		{"19.25", "100.00001"}, {"7.21", "-0.001"}, {"42.10", "1e3"},
	} {
		raw := strings.Replace(benchFixture, change[0], change[1], 1)
		if raw == benchFixture {
			t.Fatalf("unused mutation %q", change[0])
		}
		writeBench(t, path, raw)
		benchAbsent(t, h)
	}
	for _, raw := range []string{"", "{", "null", benchFixture + "{}", benchFixture + "\xff"} {
		writeBench(t, path, raw)
		benchAbsent(t, h)
	}
}

const lowVolSetting = "GELT_COBALT_ETF_LOWVOL"

func companionBooks(day time.Time, equity string) string {
	_, raw := forwardBooks(day, equity)
	return strings.NewReplacer(
		`"schema":"gelt.etf.forward.v1"`, `"schema":"gelt.etf.lowvol.forward.v1","status":"NOT_QUALIFIED","strategy":"macro6_lowvol_60"`,
		"GLD", "QQQ", "SMH", "TLT",
	).Replace(raw)
}

func mustCobalt(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func TestCobaltLowVolIsolation(t *testing.T) {
	must := func(err error) { mustCobalt(t, err) }
	dir := clockFixtureDir(t)
	fleet, primary, path := dir+"/fleet.json", dir+"/etf.forward.json", dir+"/"+lowVolName
	t.Setenv("GELT_COBALT_ETF_FORWARD", primary)
	t.Setenv(lowVolSetting, path)
	c := NewCobaltConsole(CobaltFiles{Fleet: fleet}).(*console)
	day := time.Date(2026, 12, 21, 0, 0, 0, 0, time.UTC)
	crypto, main := forwardBooks(day, "176")
	// Each leg loses 1/9 of its seed, leaving exactly $200 in the proxy.
	crypto = strings.NewReplacer(`"Equity":"10000"`, `"Equity":"80000/9"`,
		`"Cash":"10000"`, `"Cash":"80000/9"`, `"Realized":"0"`, `"Realized":"-10000/9"`).Replace(crypto)
	writeBench(t, fleet, crypto)
	writeBench(t, primary, main)
	now := day.Add(30 * time.Hour)
	baseline := c.stateAt(now)
	v := baseline.Barbell
	if v.Status != "aligned" || v.Crypto != "200.00" || v.ETF != "176.00" || v.Reserve != "50.00" ||
		v.NAV != "426.00" || v.Breaker != "unknown" || v.Drawdown != "" || baseline.LowVol != unavailableLowVol() {
		t.Fatalf("first close: %+v %+v", v, baseline.LowVol)
	}
	raw := companionBooks(day, "174")
	wrong := strings.Replace(raw, strings.Repeat("a", 64), strings.Repeat("b", 64), 1)
	equity, err := money.ParseWireDecimal("174.00")
	must(err)
	valid := lowVolView{Status: "NOT_QUALIFIED", Tier3Locked: true, Route: "ROUTE_SHADOW_ONLY", Held: "QQQ", Target: "TLT", Equity: equity}
	check := func(want lowVolView) {
		t.Helper()
		state := c.stateAt(now)
		if state.Barbell != v || state.LowVol != want {
			t.Fatalf("primary %+v vs %+v, companion %+v vs %+v", state.Barbell, v, state.LowVol, want)
		}
	}
	writeBench(t, path, raw)
	check(valid)
	first := c.fingerprint()
	info, err := os.Stat(path)
	must(err)
	writeBench(t, path, wrong)
	must(os.Chtimes(path, info.ModTime(), info.ModTime()))
	c.checked = time.Time{}
	if first == c.fingerprint() {
		t.Fatal("SSE missed same-size companion replacement")
	}
	check(unavailableLowVol())
	writeBench(t, path, raw)
	check(valid)
	if c.observedBreach != "" {
		t.Fatal("companion tripped the floor")
	}
	// Trip the real floor and recover. Withdrawing the companion cannot
	// clear the primary's previously observed breach.
	writeBench(t, primary, strings.Replace(main, `"equity":176`, `"equity":175`, 1))
	if got := c.stateAt(now).Barbell; got.Breaker != "floor hit" || got.NAV != "425.00" {
		t.Fatal(got)
	}
	writeBench(t, primary, main)
	v.Breaker = "floor hit on 2026-12-21"
	check(valid)
	writeBench(t, path, wrong)
	check(unavailableLowVol())
	writeBench(t, path, raw)
	// Bracket the primary read just like stateAt. Force an unrelated
	// sibling creation inside the interval without relying on scheduler luck.
	before := c.primaryIdentity()
	parent := len(before) - 3
	done := make(chan error, 1)
	go func() { done <- os.Mkdir(dir+"-sibling", 0700) }()
	observed := c.barbell([]byte(crypto), baseline.Fleet, now)
	must(<-done)
	after := c.primaryIdentity()
	if !os.SameFile(before[parent], after[parent]) || clockUnchanged(before[parent], after[parent]) {
		t.Fatal("fixture did not change shared parent metadata")
	}
	if observed != v || c.lowVolSummary(before, observed, now) != valid {
		t.Fatal("shared sibling invalidated a stable publication")
	}
	before[parent] = after[parent+1]
	if c.lowVolSummary(before, observed, now) != unavailableLowVol() {
		t.Fatal("different ancestor identity accepted")
	}
	// An in-place edit leaves the directory and file inode alone. The
	// digest and timestamp still match the companion, so only ctime detects it.
	before = after
	writeBench(t, primary, strings.Replace(main, `"equity":176`, `"equity":177`, 1))
	if c.lowVolSummary(before, v, now) != unavailableLowVol() {
		t.Fatal("same-size primary edit accepted")
	}
	writeBench(t, primary, main)
	check(valid)
	before = c.primaryIdentity()
	writeBench(t, primary+".next", main)
	must(os.Rename(primary+".next", primary))
	if c.lowVolSummary(before, v, now) != unavailableLowVol() {
		t.Fatal("mixed primary generations")
	}
	check(valid)
	// Exchange directories only during the barbell read. The restored
	// primary file has exactly its original inode, size and ctime.
	other := dir + "-other"
	must(os.Mkdir(other, 0700))
	writeBench(t, other+"/etf.forward.json", strings.Replace(main, strings.Repeat("a", 64), strings.Repeat("b", 64), 1))
	before = c.primaryIdentity()
	must(os.Rename(dir, dir+"-saved"))
	must(os.Rename(other, dir))
	b := c.barbell([]byte(crypto), baseline.Fleet, now)
	must(os.Rename(dir, other))
	must(os.Rename(dir+"-saved", dir))
	if b != v || c.lowVolSummary(before, b, now) != unavailableLowVol() {
		t.Fatalf("mixed tapes after directory exchange: %+v", b)
	}
	check(valid)
}

func TestCobaltLowVolState(t *testing.T) {
	dir := clockFixtureDir(t)
	primary, path := dir+"/etf.forward.json", dir+"/"+lowVolName
	day := time.Date(2025, 8, 5, 0, 0, 0, 0, time.UTC)
	_, main := forwardBooks(day, "176")
	raw := companionBooks(day, `"523/3"`)
	writeBench(t, primary, main)
	writeBench(t, path, raw)
	t.Setenv("GELT_COBALT_ETF_FORWARD", primary)
	start := func(name string) http.Handler {
		t.Setenv(lowVolSetting, name)
		return NewCobaltConsole(CobaltFiles{})
	}
	disabled := start("")
	enabled := start(path)
	state := func(h http.Handler, want string) {
		t.Helper()
		body := opsRequest(t, h, "GET", "/api/state?GELT_COBALT_ETF_LOWVOL="+path, 200)
		if strings.Contains(body, dir) || strings.Contains(body, "523/3") || strings.Contains(body, "private-marker") || strings.Contains(body, strings.Repeat("a", 64)) {
			t.Fatal("private input escaped projection")
		}
		var doc struct {
			LowVol json.RawMessage `json:"etf_lowvol"`
		}
		if err := json.Unmarshal([]byte(body), &doc); err != nil || string(doc.LowVol) != want {
			t.Fatalf("companion %s, expected %s (%v)", doc.LowVol, want, err)
		}
	}
	const absent = `{"status":"UNAVAILABLE","tier3_locked":true,"route":"ROUTE_SHADOW_ONLY"}`
	const valid = `{"status":"NOT_QUALIFIED","tier3_locked":true,"route":"ROUTE_SHADOW_ONLY","held":"QQQ","target":"TLT","equity":"174.33"}`
	state(disabled, absent)
	for _, name := range []string{lowVolName, dir + "/./" + lowVolName, primary} {
		state(start(name), absent)
	}
	t.Setenv("GELT_COBALT_ETF_FORWARD", "")
	state(start(path), absent)
	state(enabled, valid)
	opsRequest(t, enabled, "POST", "/api/state", 405)
	for _, pair := range [][2]string{
		{"gelt.etf.lowvol.forward.v1", "gelt.etf.forward.v1"},
		{"macro6_lowvol_60", "private-marker"}, {"NOT_QUALIFIED", "QUALIFIED"},
		{"ROUTE_SHADOW_ONLY", "other"}, {`"tier3_locked":true`, `"tier3_locked":false`},
		{`"status"`, `"Status"`}, {`"status"`, `"STATUS":"PASS","status"`},
		{"NYSE-2025-2027-v1", "unknown"}, {"22:06:00", "22:05:00"},
		{"tape_sha256", "other"}, {"QQQ", "private-marker"}, {"TLT", "SPY"},
		{`"bps":5,`, `"bps":15,`}, {`"523/3"`, "null"}, {`"523/3"`, "0"},
		{`"523/3"`, `"1/0"`}, {`"books"`, `"BOOKS"`},
	} {
		bad := strings.Replace(raw, pair[0], pair[1], 1)
		if bad == raw {
			t.Fatal("ineffective mutation", pair)
		}
		writeBench(t, path, bad)
		state(enabled, absent)
	}
	for _, bad := range []string{"", raw + "{}", raw + "\xff", raw + strings.Repeat(" ", lowVolLimit)} {
		writeBench(t, path, bad)
		state(enabled, absent)
	}
	writeBench(t, path, raw)
	state(enabled, valid)
	writeBench(t, primary, strings.Replace(main, `"tier3_locked":true`, `"tier3_locked":false`, 1))
	state(enabled, absent)
	writeBench(t, primary, main)
	state(enabled, valid)
}

func TestCobaltLowVolCash(t *testing.T) {
	day := time.Date(2026, 12, 21, 0, 0, 0, 0, time.UTC)
	_, main := forwardBooks(day, "176")
	raw := strings.NewReplacer(`"QQQ"`, `""`, `"TLT"`, `""`,
		`"cash":0,"shares":1`, `"cash":225,"shares":0`).Replace(companionBooks(day, "225"))
	now := day.Add(30 * time.Hour)
	got := decodeLowVol([]byte(raw), []byte(main), now)
	if got.Status != "NOT_QUALIFIED" || got.Held != "" || got.Target != "" || got.Equity.String() != "225.00" {
		t.Fatalf("explicit cash position: %+v", got)
	}
	missing := strings.Replace(raw, `"held":""`, `"held":null`, 1)
	if decodeLowVol([]byte(missing), []byte(main), now) != unavailableLowVol() {
		t.Fatal("absent holding reported as cash")
	}
}

func TestCobaltLowVolPrivateFile(t *testing.T) {
	dir := clockFixtureDir(t)
	path := dir + "/" + lowVolName
	writeBench(t, path, "sample")
	check := func(valid bool) {
		t.Helper()
		if got := readLowVol(path); (valid && string(got) != "sample") || (!valid && got != nil) {
			t.Fatal("private file check", valid)
		}
	}
	must := func(err error) { mustCobalt(t, err) }
	check(true)
	must(os.Chmod(path, 0644)) // #nosec G302 -- unsafe synthetic input
	check(false)
	must(os.Chmod(path, 0600))
	must(os.Link(path, path+".link"))
	check(false)
	must(os.Remove(path + ".link"))
	check(true)
	must(os.Chmod(dir, 0755)) // #nosec G302 -- unsafe synthetic parent
	check(false)
	must(os.Chmod(dir, 0700)) // #nosec G302 -- restore private synthetic parent
	must(os.Rename(dir, dir+"-real"))
	must(os.Symlink(dir+"-real", dir))
	check(false)
	must(os.Remove(dir))
	must(os.Rename(dir+"-real", dir))
	must(os.Rename(path, path+".real"))
	must(os.Symlink(path+".real", path))
	check(false)
	must(os.Remove(path))
	must(os.Mkdir(path, 0700))
	check(false)
}
