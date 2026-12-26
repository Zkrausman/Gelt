package server

import (
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"gelt/internal/etfshadow"
	"gelt/internal/money"
	"gelt/internal/shadowfleet"
)

func buildCobaltFixtureTool(t *testing.T, target string) string {
	t.Helper()
	binary := filepath.Join(t.TempDir(), "tool")
	cmd := exec.CommandContext(t.Context(), "go", "build", "-p", "2", "-buildvcs=false", "-o", binary, target) // #nosec G204 -- fixed repository targets.
	cmd.Dir = "../.."
	cmd.Env = append(os.Environ(), "GOPROXY=off")
	if output, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("build %s: %v\n%s", target, err, output)
	}
	return binary
}

type forwardInputs struct {
	binary, dir string
	dates       []time.Time
}

func newForwardInputs(t *testing.T) forwardInputs {
	t.Helper()
	dates, err := etfshadow.Sessions(time.Date(2025, 7, 3, 0, 0, 0, 0, time.UTC))
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	if err = os.Chmod(dir, 0700); err != nil { // #nosec G302 -- producer requires a private directory.
		t.Fatal(err)
	}
	return forwardInputs{buildCobaltFixtureTool(t, "./cmd/gelt-shadow-fleet"), dir, dates}
}

// The only source of accepted receipts is the compiled producer. It consumes
// invented prices, no provider configuration and a private temporary directory.
func (f forwardInputs) publish(t *testing.T, days, finalPrice int) (string, string) {
	t.Helper()
	return f.publishSeries(t, days, func(i int) int {
		if i == days-1 {
			return finalPrice
		}
		return 100 + i
	})
}

func (f forwardInputs) publishSeries(t *testing.T, days int, btcPrice func(int) int) (string, string) {
	t.Helper()
	out := t.TempDir()
	if err := os.Chmod(out, 0700); err != nil { // #nosec G302 -- synthetic private publication.
		t.Fatal(err)
	}
	dates := f.dates[max(0, len(f.dates)-days):]
	if days < 55 {
		dates = f.dates[:days]
	}
	etf := etfshadow.Tape{
		AsOf: dates[len(dates)-1].Add(16 * time.Hour), Calendar: etfshadow.Calendar,
		Tier3Locked: true, Route: etfshadow.Route, Bars: map[string][]etfshadow.Bar{},
	}
	for _, symbol := range etfshadow.Symbols() {
		for _, at := range dates {
			etf.Bars[symbol] = append(etf.Bars[symbol], etfshadow.Bar{At: at, Open: money.Int(100), Close: money.Int(100)})
		}
	}
	var frames []shadowfleet.CoinbaseFrame
	last := etf.AsOf.Truncate(24*time.Hour).AddDate(0, 0, 1)
	for i := range days {
		at := last.AddDate(0, 0, 1+i-days)
		frame := shadowfleet.CoinbaseFrame{At: at}
		for _, s := range []string{"BTC/USD", "ETH/USD", "SOL/USD", "AVAX/USD", "LINK/USD", "LTC/USD"} {
			price := "100"
			if s == "BTC/USD" {
				price = fmt.Sprint(btcPrice(i))
			}
			frame.Bars = append(frame.Bars, shadowfleet.CoinbaseBar{
				Bar:    shadowfleet.Bar{Symbol: s, T: at.AddDate(0, 0, -1), O: price, H: price, L: price, C: price, V: "1"},
				Closed: true, Timeframe: "1d", Provenance: "coinbase-exchange received_at=" + at.Add(time.Minute).Format(time.RFC3339),
			})
		}
		frames = append(frames, frame)
	}
	write := func(name string, value any) string {
		t.Helper()
		raw, err := json.Marshal(value)
		if err != nil {
			t.Fatal(err)
		}
		path := filepath.Join(f.dir, name)
		if err = os.WriteFile(path, raw, 0600); err != nil {
			t.Fatal(err)
		}
		return path
	}
	args := []string{"-op", "simulate-barbell-forward", "-etf-tape", write("macro.json", etf), "-crypto-tape", write("daily.json", frames), "-out", out}
	for _, inverse := range []bool{false, true} {
		if inverse {
			args = append(args, "-invvol")
		}
		cmd := exec.CommandContext(t.Context(), f.binary, args...) // #nosec G204 -- compiled local producer and synthetic paths only.
		cmd.Dir, cmd.Env = out, []string{"HOME=" + out, "PATH=" + out}
		if output, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("producer: %v\n%s", err, output)
		}
	}
	return filepath.Join(out, "barbell.forward.json"), filepath.Join(out, "barbell.invvol.forward.json")
}

const (
	fixedSetting   = "GELT_COBALT_BARBELL_FORWARD"
	inverseSetting = "GELT_COBALT_BARBELL_INVVOL"
	noBook         = `{"status":"UNAVAILABLE"}`
	fixedBook      = `{"status":"NOT_QUALIFIED","state":"breaker_halted","as_of":"2025-07-03T00:00:00Z","bars_processed":90,"equity_usd":"444.94","net_return_pct":"-11.012","max_dd_pct":"18.471964","breaker_state":"TRIPPED"}`
	inverseBook    = `{"status":"NOT_QUALIFIED","state":"active","as_of":"2025-07-03T00:00:00Z","bars_processed":90,"equity_usd":"464.88","net_return_pct":"-7.024","max_dd_pct":"12.438438","breaker_state":"ARMED"}`
)

func checkBarbellState(t *testing.T, h http.Handler, fixed, inverse string) {
	t.Helper()
	body := opsRequest(t, h, "GET", "/api/state?route=LIVE&"+fixedSetting+"=private-marker", 200)
	for _, forbidden := range []string{"private-marker", "tape_sha256", "crypto_held", "etf_held", "50/3", "barbell.forward.json"} {
		if strings.Contains(body, forbidden) {
			t.Fatalf("unprojected data %q", forbidden)
		}
	}
	var doc struct {
		Forward json.RawMessage `json:"barbell_forward"`
	}
	want := `{"tier3_locked":true,"route":"ROUTE_SHADOW_ONLY","owner_btc_floor":"0.000207247","fixed":` + fixed + `,"invvol":` + inverse + `}`
	if err := json.Unmarshal([]byte(body), &doc); err != nil || string(doc.Forward) != want {
		t.Fatalf("barbell_forward = %s (%v), want %s", doc.Forward, err, want)
	}
}

func TestCobaltBarbellForward(t *testing.T) {
	f := newForwardInputs(t)
	fixed, inverse := f.publish(t, 90, 118)
	open := func(a, b string) *console {
		t.Helper()
		t.Setenv(fixedSetting, a)
		t.Setenv(inverseSetting, b)
		return NewCobaltConsole(CobaltFiles{}).(*console)
	}
	both := open(fixed, inverse)
	checkBarbellState(t, open("", ""), noBook, noBook)
	checkBarbellState(t, open(inverse, fixed), noBook, noBook)
	// A valid sibling is present on disk even when only one path is set.
	checkBarbellState(t, open("", inverse), noBook, inverseBook)
	checkBarbellState(t, open(fixed, ""), fixedBook, noBook)
	checkBarbellState(t, both, fixedBook, inverseBook)
	opsRequest(t, both, "POST", "/api/state", 405)
	opsRequest(t, both, "GET", "/api/barbell_forward", 404)
	page := opsRequest(t, both, "GET", "/", 200)
	for _, text := range []string{"Live $500 Barbell Forward Shadow", "function forwardBooks", "#forward-books", "forwardBooks(null)"} {
		if !strings.Contains(page, text) {
			t.Errorf("missing embedded ops component %q", text)
		}
	}

	t.Run("withdrawal", func(t *testing.T) {
		hash := both.fingerprint()
		if err := os.Rename(fixed, fixed+".away"); err != nil {
			t.Fatal(err)
		}
		checkBarbellState(t, both, noBook, inverseBook)
		both.checked = time.Time{}
		if hash == both.fingerprint() {
			t.Fatal("withdrawn receipt did not invalidate stream")
		}
		if err := os.Rename(fixed+".away", fixed); err != nil {
			t.Fatal(err)
		}
		checkBarbellState(t, both, fixedBook, inverseBook)
	})
	t.Run("warmup", func(t *testing.T) {
		a, b := f.publish(t, 2, 100)
		const warm = `{"status":"NOT_QUALIFIED","state":"warmup","as_of":"2025-01-04T00:00:00Z","bars_processed":2,"equity_usd":"500.00","net_return_pct":"0.000","max_dd_pct":"0.000000","breaker_state":"ARMED"}`
		checkBarbellState(t, open(a, b), warm, warm)
	})
	raw, err := os.ReadFile(filepath.Clean(fixed))
	if err != nil {
		t.Fatal(err)
	}
	// This control tripped on the last bar and still has a position.
	if !strings.Contains(string(raw), `"crypto_held":"BTC/USD"`) {
		t.Fatal("missing retained position control")
	}
	t.Run("private files", func(t *testing.T) { checkForwardFiles(t, string(raw), inverse) })
	t.Run("invalid receipts", func(t *testing.T) { checkForwardSchema(t, string(raw), inverse) })
}

func checkForwardFiles(t *testing.T, raw, inverse string) {
	t.Helper()
	dir := clockFixtureDir(t)
	path := filepath.Join(dir, "selected.json")
	writeBench(t, path, raw)
	check := func(name, want string) {
		t.Helper()
		t.Setenv(fixedSetting, name)
		t.Setenv(inverseSetting, inverse)
		checkBarbellState(t, NewCobaltConsole(CobaltFiles{}), want, inverseBook)
	}
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	check(path, fixedBook)
	for _, bad := range []string{"selected.json", dir, dir + "/./selected.json", path + ".missing"} {
		check(bad, noBook)
	}
	must(os.Symlink(path, path+".link"))
	check(path+".link", noBook)
	must(os.Symlink(dir, dir+"-link"))
	check(filepath.Join(dir+"-link", "selected.json"), noBook)
	must(os.Link(path, path+".hard"))
	check(path, noBook)
	must(os.Remove(path + ".hard"))
	must(os.Chmod(path, 0644)) // #nosec G302 -- deliberately insecure synthetic file.
	check(path, noBook)
	must(os.Chmod(path, 0600))
	must(os.Chmod(dir, 0750)) // #nosec G302 -- deliberately insecure synthetic directory.
	check(path, noBook)
	must(os.Chmod(dir, 0700)) // #nosec G302 -- restore producer mode.
	const maxForward = 512 << 10
	writeBench(t, path, strings.Repeat("x", maxForward))
	if len(readForwardReceipt(path)) != maxForward {
		t.Fatal("reader rejected the exact forward byte limit")
	}
	check(path, noBook) // The bytes are within bounds but malformed.
	writeBench(t, path, strings.Repeat("x", maxForward+1))
	if readForwardReceipt(path) != nil {
		t.Fatal("read over limit")
	}
	check(path, noBook)
	writeBench(t, path, raw)
	check(path, fixedBook)
	parent, err := os.Stat(dir)
	must(err)
	opened, err := os.Stat(path)
	must(err)
	if !forwardUnchanged(path, parent, opened) {
		t.Fatal("stable control rejected")
	}
	must(os.Rename(dir, dir+"-away"))
	must(os.Rename(dir+"-away", dir))
	if forwardUnchanged(path, parent, opened) {
		t.Fatal("restored directory accepted during read")
	}
	check(path, fixedBook)
}

func checkForwardSchema(t *testing.T, raw, inverse string) {
	t.Helper()
	path := filepath.Join(clockFixtureDir(t), "fixed.json")
	t.Setenv(fixedSetting, path)
	t.Setenv(inverseSetting, inverse)
	h := NewCobaltConsole(CobaltFiles{}).(*console)
	writeBench(t, path, raw)
	checkBarbellState(t, h, fixedBook, inverseBook)
	if got := h.barbellForward(time.Date(2025, 7, 2, 23, 59, 0, 0, time.UTC)); got.Fixed.Status != "UNAVAILABLE" || got.InvVol.Status != "UNAVAILABLE" {
		t.Fatal("future receipts accepted")
	}
	for _, mutation := range [][2]string{
		{`"schema":`, `"extra":0,"schema":`}, {`"status":`, `"status":"NOT_QUALIFIED","status":`},
		{`"route"`, `"Route"`}, {`"etf_held":""`, `"etf_held":null`},
		{"forward.v1", "forward.v2"}, {"barbell500-volcap-lowvol", "private-marker"},
		{"NOT_QUALIFIED", "PASS"}, {"ROUTE_SHADOW_ONLY", "LIVE"}, {"true", "false"},
		{`"crypto_tape_sha256":"`, `"crypto_tape_sha256":"g`},
		{`"breaker_trips":1`, `"breaker_trips":0`}, {"BTC/USD", "SOL/USD"}, {`"etf_held":""`, `"etf_held":"SPY"`},
		{`"444.94"`, `444.94`}, {"444.94", "50/3"}, {"444.94", "444.940"}, {"444.94", "49.99"},
		{"50.00", "51.00"}, {"225.00", "224.00"}, {"18.471964", "18.47"}, {"18.471964", "100.000001"},
		{`"bars_processed":90`, `"bars_processed":0`}, {`"etf_bars_processed":90`, `"etf_bars_processed":91`},
		{`"etf_bars_processed":90,`, ` `}, {"2025-02-24", "2025-02-25"}, {"2025-04-04", "2025-04-03"},
		{"00:00:00Z", "00:00:00+00:00"}, {"2025-07-03T00", "2025-07-03T01"},
		{`,"etf_first_date":"2025-02-24T00:00:00Z"`, ""}, {`}`, `}{}`}, {`}`, ""},
	} {
		bad := strings.Replace(raw, mutation[0], mutation[1], 1)
		if bad == raw {
			t.Fatalf("ineffective mutation %q", mutation)
		}
		writeBench(t, path, bad)
		checkBarbellState(t, h, noBook, inverseBook)
	}
}

func TestCobaltForwardEpisodeSize(t *testing.T) {
	f := newForwardInputs(t)
	asOf := time.Date(2026, 9, 1, 0, 0, 0, 0, time.UTC)
	dates, err := etfshadow.Sessions(asOf)
	if err != nil {
		t.Fatal(err)
	}
	f.dates = dates
	// A breakout followed by alternating small dips and full recoveries
	// accumulates hundreds of real episodes in the compiled producer.
	fixed, inverse := f.publishSeries(t, 600, func(i int) int {
		if i < 100 {
			return 100 + i
		}
		return 200 - i%2
	})
	for mode, path := range map[string]string{"fixed": fixed, "invvol": inverse} {
		raw, err := os.ReadFile(filepath.Clean(path))
		if err != nil || len(raw) <= 64<<10 || len(raw) > 512<<10 || strings.Count(string(raw), `"recovered":true`) < 200 {
			t.Fatalf("%s fixture size %d: %v", mode, len(raw), err)
		}
		t.Logf("%s compiled receipt %d bytes", mode, len(raw))
		if got := readForwardBook(path, mode, asOf); got.Status != "NOT_QUALIFIED" || got.Bars != 600 {
			t.Fatalf("%s valid book unavailable: %+v", mode, got)
		}
	}
}
