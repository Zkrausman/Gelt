//go:build linux

package shadow_e2e

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"gelt/internal/barbell500"
	"gelt/internal/etfshadow"
	"gelt/internal/money"
	optionbook "gelt/internal/options"
	"gelt/pkg/server"
)

var (
	wireFraction = regexp.MustCompile(`[0-9]+[[:space:]]*/[[:space:]]*[0-9]+`)
	wireExponent = regexp.MustCompile(`^-?[0-9]+(\.[0-9]+)?[eE][+-]?[0-9]+$`)
	wireNumber   = regexp.MustCompile(`^-?(0|[1-9][0-9]*)(\.[0-9]+)?$`)
)

// Walk the original bytes before typed decoding. Token handles escaped
// slashes, duplicate keys and unknown nested display fields. UseNumber
// preserves the original decimal spelling and avoids binary rounding.
func inspectDisplay(raw []byte) error {
	if !json.Valid(raw) {
		return fmt.Errorf("expected one JSON document")
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	for {
		token, err := dec.Token()
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return err
		}
		switch value := token.(type) {
		case string:
			if wireFraction.MatchString(value) || wireExponent.MatchString(value) {
				return fmt.Errorf("non-decimal string at byte %d: %q", dec.InputOffset(), value)
			}
		case json.Number:
			if !wireNumber.MatchString(value.String()) {
				return fmt.Errorf("non-decimal at byte %d: %q", dec.InputOffset(), value)
			}
		}
	}
}

func TestDisplayContractControls(t *testing.T) {
	for _, invalid := range []string{
		`{"equity":"50/3"}`,
		`{"marks":[{"book":{"Cash":"-50\/3"}}]}`,
		`{"label":"NAV 50\u002f3 USD","label":"16.67"}`,
		`{"fees":[1e-6]}`,
		`{"price":"1E-6"}`,
		`{"cash":1} {"cash":2}`,
	} {
		if inspectDisplay([]byte(invalid)) == nil {
			t.Fatalf("display checker accepted %s", invalid)
		}
	}
	check(t, inspectDisplay([]byte(`{"pair":"BTC/USD","equity":"16.67","delta":-0.000000000000000001}`)))

	// Drive the production display codec with the recurring journal value.
	exact := money.Int(50).Quo(money.Int(3))
	raw := matrixJSON(t, exact)
	require(t, string(raw) == `"50/3"` && inspectDisplay(raw) != nil, "missing recurring control")
	wire, err := money.NewWireDecimal(exact, 2)
	check(t, err)
	raw = matrixJSON(t, wire)
	check(t, inspectDisplay(raw))
	require(t, string(raw) == `"16.67"`, "unexpected display rounding", string(raw))
}

func matrixJSON(t *testing.T, v any) []byte {
	t.Helper()
	raw, err := json.Marshal(v)
	check(t, err)
	return raw
}

func matrixWrite(t *testing.T, dir, name string, raw []byte) string {
	t.Helper()
	path := filepath.Join(dir, name)
	check(t, os.WriteFile(path, raw, 0600))
	return path
}

func matrixDir(t *testing.T) string {
	t.Helper()
	dir, err := os.MkdirTemp(t.TempDir(), "private-")
	check(t, err)
	return dir
}

type matrixOperator struct {
	ctx context.Context
	bin string
}

func (op matrixOperator) run(t *testing.T, args ...string) []byte {
	t.Helper()
	cmd := exec.CommandContext(op.ctx, op.bin, args...) // #nosec G204 -- local test build and private synthetic fixtures
	cmd.Env = []string{"TZ=UTC", "GOMAXPROCS=2"}
	raw, err := cmd.Output()
	if err != nil {
		t.Fatalf("%s: %v (deadline: %v)", args[1], err, op.ctx.Err())
	}
	if err := inspectDisplay(raw); err != nil {
		t.Fatalf("%s stdout: %v", args[1], err)
	}
	return raw
}

// The bench and ETF operators return digests. Bind both receipts to
// private, lossless publications. Neither publication is the UI response.
func (op matrixOperator) publish(t *testing.T, file string, args ...string) ([]byte, string) {
	t.Helper()
	var first, receipt []byte
	var path string
	for attempt := 0; attempt < 2; attempt++ {
		path = filepath.Join(matrixDir(t), file)
		stdout := op.run(t, append(args, "-out", path)...)
		info, err := os.Lstat(path)
		check(t, err)
		require(t, info.Mode() == 0600, "unsafe publication", info.Mode())
		data, err := os.ReadFile(filepath.Clean(path))
		check(t, err)
		expected := fmt.Sprintf("{\"sha256\":\"%x\"}\n", sha256.Sum256(data))
		require(t, string(stdout) == expected, "digest does not bind exact output", args[1])
		if attempt == 0 {
			first, receipt = data, stdout
		} else if !bytes.Equal(receipt, stdout) || !bytes.Equal(first, data) {
			t.Fatalf("%s changed bytes across private destinations", args[1])
		}
	}
	return first, path
}

func checkMatrixLocks(t *testing.T, raw []byte) {
	t.Helper()
	var fields map[string]json.RawMessage
	check(t, json.Unmarshal(raw, &fields))
	if string(fields["tier3_locked"]) != "true" || string(fields["route"]) != `"ROUTE_SHADOW_ONLY"` {
		t.Fatal("missing literal Tier 3 lock or shadow route")
	}
}

func (op matrixOperator) bench(t *testing.T) {
	left, right := benchTapes704()
	dir := matrixDir(t)
	etf := matrixWrite(t, dir, "etf.json", matrixJSON(t, left))
	crypto := matrixWrite(t, dir, "crypto.json", matrixJSON(t, right))
	raw, _ := op.publish(t, "bench.json", "-op", "replay-barbell500-bench",
		"-etf-tape", etf, "-crypto-tape", crypto, "-enforce-breaker")
	checkMatrixLocks(t, raw)
	var report struct {
		barbell500.Result
		Candidate string `json:"candidate"`
		Status    string `json:"status"`
		Manifest  string `json:"manifest_sha256"`
		Enforce   bool   `json:"enforce_breaker"`
	}
	check(t, json.Unmarshal(raw, &report))
	if !bytes.Equal(raw, matrixJSON(t, report)) || report.Candidate != "barbell500-volcap-lowvol" || report.Status != "NOT_QUALIFIED" ||
		report.Manifest != "0e1af1ad0391172aca2b0b14c32a26afb8a0bde81dd4b69a5d53b1b338cb403f" ||
		!report.Enforce || report.Source != "synthetic" || len(report.Runs) != 3 {
		t.Fatal("wrong bench or incomplete receipt")
	}
	for i, r := range report.Runs {
		// Both legs cost $225 including entry fees and liquidate at $240.
		want := money.Int(50)
		for _, bps := range [][2]int64{{5, 5}, {15, 25}} {
			want = want.Add(money.Int(240).Mul(money.Int(10000 - bps[1]*r.Stress)).Quo(money.Int(10000 + bps[0]*r.Stress)))
		}
		if r.Stress != int64(i+1) || r.Dust != 0 || !r.Halted || r.Sides != [2]int{2, 2} ||
			r.Final != want || len(r.Flattened) != 2 || r.Flattened["BTC/USD"] != "2023-05-06" ||
			r.Flattened["GLD"] != "2023-05-08" || i > 0 && report.Runs[i-1].Final.Cmp(r.Final) < 0 {
			t.Fatalf("incorrect bench tier %d: %+v", i+1, r)
		}
	}
}

func matrixForward(t *testing.T) etfshadow.Tape {
	t.Helper()
	sessions, err := etfshadow.Sessions(time.Date(2025, 7, 31, 22, 0, 0, 0, time.UTC))
	check(t, err)
	require(t, len(sessions) >= 126, "short synthetic calendar")
	tape := etfshadow.Tape{
		AsOf: sessions[125].Add(16 * time.Hour), Calendar: etfshadow.Calendar,
		Tier3Locked: true, Route: "ROUTE_SHADOW_ONLY", Bars: make(map[string][]etfshadow.Bar),
	}
	for _, symbol := range etfshadow.Symbols() {
		for i, at := range sessions[:126] {
			closePrice := money.Int(100)
			if symbol == "GLD" && i == 120 || symbol == "QQQ" && i == 125 {
				closePrice = money.Int(130)
			}
			tape.Bars[symbol] = append(tape.Bars[symbol], etfshadow.Bar{
				At: at, Open: money.Int(103), Close: closePrice,
			})
		}
	}
	return tape
}

func (op matrixOperator) forward(t *testing.T) {
	tape := matrixForward(t)
	input := matrixJSON(t, tape)
	path := matrixWrite(t, matrixDir(t), "input.json", input)
	raw, publication := op.publish(t, "etf.forward.json", "-op", "simulate-etf-shadow", "-tape", path)
	checkMatrixLocks(t, raw)
	var ledger struct {
		Schema   string    `json:"schema"`
		Digest   string    `json:"tape_sha256"`
		Calendar string    `json:"calendar"`
		AsOf     time.Time `json:"as_of"`
		Locked   bool      `json:"tier3_locked"`
		Route    string    `json:"route"`
		Books    []struct {
			Sleeve money.Decimal       `json:"sleeve"`
			BPS    int64               `json:"bps"`
			Held   string              `json:"held"`
			Target string              `json:"target"`
			Latest *etfshadow.Decision `json:"latest_decision"`
			Equity money.Decimal       `json:"equity"`
			SPY    money.Decimal       `json:"spy_equity"`
		} `json:"books"`
	}
	check(t, json.Unmarshal(raw, &ledger))
	if !bytes.Equal(raw, matrixJSON(t, ledger)) || ledger.Calendar != tape.Calendar ||
		ledger.Schema != "gelt.etf.forward.v1" || ledger.Digest != fmt.Sprintf("%x", sha256.Sum256(input)) ||
		!ledger.AsOf.Equal(tape.AsOf) || len(ledger.Books) != 6 {
		t.Fatal("wrong ETF journal")
	}
	for i, b := range ledger.Books {
		capital, bps := money.Int(int64(225*(1+i/3))), int64(5*(i%3+1))
		d := b.Latest
		shares := capital.Mul(money.Int(10000)).Quo(money.Int(103 * (10000 + bps)))
		if b.Sleeve != capital || b.BPS != bps || b.Held != "GLD" || b.Target != "QQQ" ||
			d == nil || b.SPY != capital.Mul(money.Int(100)).Quo(money.Int(103)) || d.Shares.Sign() <= 0 || d.Shares != shares ||
			!d.Cash.IsZero() || d.Cash.Add(d.Shares.Mul(money.Int(100))) != b.Equity {
			t.Fatalf("wrong holdings or nonconserving ETF book %d: %+v", i, b)
		}
	}

	// Exercise the actual journal-to-display adapter with a recurring
	// equity. No listener, network request or operator data is involved.
	exact := ledger.Books[0].Equity
	require(t, strings.Contains(exact.String(), "/"), "expected recurring input")
	t.Setenv("GELT_COBALT_ETF_FORWARD", publication)
	t.Setenv("GELT_COBALT_OPTIONS_DIR", "")
	console := server.NewCobaltConsole(server.CobaltFiles{})
	rec := httptest.NewRecorder()
	console.ServeHTTP(rec, httptest.NewRequestWithContext(op.ctx, http.MethodGet, "/api/state", nil))
	require(t, rec.Code == http.StatusOK, "Cobalt state", rec.Code)
	check(t, inspectDisplay(rec.Body.Bytes()))
	var response struct {
		View struct {
			ETF, ETFAt, ETFStatus, Held, Target string
		} `json:"barbell500"`
	}
	check(t, json.Unmarshal(rec.Body.Bytes(), &response))
	view := response.View
	if view.ETF != exact.Fixed(2) || view.ETFAt != tape.AsOf.UTC().Format(time.RFC3339) ||
		view.Held != "GLD" || view.Target != "QQQ" || view.ETFStatus != "stale" {
		t.Fatalf("missing or incorrect Cobalt display: %+v", view)
	}
}

func (op matrixOperator) snapshots(t *testing.T) {
	dir := matrixDir(t)
	var evidence strings.Builder
	days := []int{6, 7, 10, 11, 12, 13, 14, 18, 19, 20}
	var names []string
	for _, day := range days {
		date := fmt.Sprintf("2025-02-%02d", day)
		bid, ask := "4", "4.5"
		switch day {
		case 6:
			bid, ask = "3", "3.474"
		case 13:
			bid, ask = "3.5", "4"
		case 20:
			bid, ask = "1.1", "1.2"
		}
		// collect-options hashes its exact struct encoding, including field order.
		type quote struct {
			Symbol    string `json:"symbol"`
			Bid       string `json:"bid"`
			Ask       string `json:"ask"`
			Timestamp string `json:"timestamp"`
		}
		stamp := date + "T19:44:00Z"
		raw := matrixJSON(t, struct {
			Date   string  `json:"utc_date"`
			Feed   string  `json:"feed"`
			Quotes []quote `json:"quotes"`
		}{date, "indicative", []quote{
			{"SPY250221C00100000", bid, ask, stamp},
			{"SPY250221C00105000", "1", "1.1", stamp},
		}})
		name := fmt.Sprintf("%x.json", sha256.Sum256(raw))
		matrixWrite(t, dir, name, raw)
		names = append(names, name)
		fmt.Fprintf(&evidence, "%s=%sT19:45:00Z\n", name, date)
	}
	sidecar := matrixWrite(t, matrixDir(t), "observed.txt", []byte(evidence.String()))
	args := []string{"-op", "replay-options-snapshots", "-dir", dir, "-root", "SPY",
		"-observed-at-file", sidecar, "-spot", "101", "-cash", "250", "-fee", "0.65", "-close-dte", "2"}
	raw := op.run(t, args...)
	require(t, bytes.Equal(raw, op.run(t, args...)), "options receipt changed on repeat")
	checkMatrixLocks(t, raw)
	var receipt struct {
		Feed string `json:"feed"`
		optionbook.SnapshotReplay
	}
	check(t, json.Unmarshal(raw, &receipt))
	if receipt.Feed != "indicative" || receipt.OptionsLiveUnlockUSD != "2500.00" ||
		receipt.CloseDTE != 2 || len(receipt.Marks) != len(days) ||
		!bytes.Equal(raw, append(matrixJSON(t, receipt), '\n')) {
		t.Fatal("missing disclaimer or noncanonical options receipt")
	}
	for i, mark := range receipt.Marks {
		b := mark.Book
		wantAt := time.Date(2025, 2, days[i], 19, 45, 0, 0, time.UTC)
		if mark.At != wantAt || mark.Name != names[i] || b.ExitPending || b.Cash.Sign() < 0 ||
			b.Cash.Add(b.Basis) != money.Int(250).Add(b.Realized) ||
			b.Equity != money.Int(250).Add(b.Realized).Add(b.Unrealized) {
			t.Fatalf("nonconserving or unobserved options mark %d: %+v", i, mark)
		}
		// Natural long Bid less short Ask, times the 100 multiplier.
		value := money.Int(290)
		switch days[i] {
		case 6:
			value = money.Int(190)
		case 13:
			value = money.Int(240)
		case 20:
			value = money.Int(0)
		}
		if b.Equity != b.Cash.Add(value.Mul(money.Int(b.Remaining))) {
			t.Fatalf("wrong natural mark on %s: %+v", mark.At, b)
		}
		if days[i] < 19 {
			if b.Remaining != 1 || b.Debit != money.MustParse("247.4") || b.Fees != money.MustParse("1.3") {
				t.Fatalf("incorrect open spread: %+v", b)
			}
		} else if b.Remaining != 0 || b.Realized != money.Int(40) || b.Cash != money.Int(290) ||
			b.Fees != money.MustParse("2.6") || b != receipt.Marks[8].Book {
			t.Fatalf("2 DTE liquidation changed: %+v", b)
		}
	}
}

func TestWireContractMatrix(t *testing.T) {
	// Compiler scratch can live under Git. Operator input must not.
	t.Setenv("GOTMPDIR", "/tmp")
	bin := benchBinary704(t)
	// One budget for fixture creation, six compiled invocations, durable
	// publications, byte comparisons and the in-process HTTP response.
	started := time.Now()
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	op := matrixOperator{ctx, bin}
	op.bench(t)
	op.snapshots(t)
	op.forward(t)
	elapsed := time.Since(started)
	if elapsed >= 5*time.Second {
		t.Fatalf("compiled matrix took %s", elapsed)
	}
	t.Logf("compiled shadow operators and display: %s", elapsed)
}

// The journal is lossless. The operator's digest carries the corresponding
// quoted, rounded amount on a separate display boundary.
func lowVolPublication723(t *testing.T, op matrixOperator, root string) []byte {
	t.Helper()
	input := matrixWrite(t, matrixDir(t), "tape.json", lowVolFixture718(t))
	dir := filepath.Join(root, "etf-forward")
	check(t, os.Mkdir(dir, 0700))
	receipt := op.run(t, "-op", "simulate-etf-shadow", "-lowvol", "-tape", input, "-out", dir)
	read := func(name string) []byte {
		path := filepath.Join(dir, name)
		info, err := os.Lstat(path)
		check(t, err)
		require(t, info.Mode() == 0600, name, info.Mode())
		raw, err := os.ReadFile(filepath.Clean(path))
		check(t, err)
		return raw
	}
	primary, companion := read("etf.forward.json"), read("etf.lowvol.forward.json")
	want := fmt.Sprintf("{\"sha256\":\"%x\",\"lowvol_sha256\":\"%x\"}\n",
		sha256.Sum256(primary), sha256.Sum256(companion))
	require(t, string(receipt) == want, "incorrect dual publication receipt")
	return companion
}

type vectors723 struct {
	LowVol struct {
		Journal json.RawMessage `json:"journal"`
		Equity  json.RawMessage `json:"equity_usd"`
	} `json:"etf_lowvol_forward"`
	Bench struct {
		Publication json.RawMessage `json:"publication"`
		Display     json.RawMessage `json:"display"`
	} `json:"cobalt_bench"`
}

func checkHeader723(t *testing.T, raw []byte, schema string) {
	t.Helper()
	checkMatrixLocks(t, raw)
	var h struct{ Schema, Status string }
	check(t, json.Unmarshal(raw, &h))
	require(t, h.Schema == schema && h.Status == "NOT_QUALIFIED", "wrong schema or qualification", h)
}

func checkLowVol723(t *testing.T, op matrixOperator, v vectors723) {
	t.Helper()
	root := matrixDir(t)
	raw := lowVolPublication723(t, op, root)
	checkHeader723(t, raw, "gelt.etf.lowvol.forward.v1")
	require(t, bytes.Equal(raw, v.LowVol.Journal), "low-vol journal drift", string(raw))
	// The GLD mark recurs in base ten. Preserve the exact journal shares
	// and check the actual quoted operator amount after the projection.
	var ledger struct {
		Books []struct {
			Sleeve, Equity money.Decimal
			BPS            int64
			Latest         *etfshadow.Decision `json:"latest_decision"`
		}
	}
	check(t, json.Unmarshal(raw, &ledger))
	require(t, len(ledger.Books) == 6, "missing low-vol books")
	for i, b := range ledger.Books {
		cap, bps := money.Int(int64(225*(1+i/3))), int64(5*(1+i%3))
		units := cap.Mul(money.Int(10000)).Quo(money.Int(103 * (10000 + bps)))
		d := b.Latest
		if b.Sleeve != cap || b.BPS != bps || d == nil || d.Held != "GLD" ||
			d.Shares != units || !d.Cash.IsZero() || b.Equity != units.Mul(money.Int(119)) {
			t.Fatalf("journal mismatch at book %d: %+v", i, b)
		}
	}
	digest := op.run(t, "-op", "daily-digest", "-shadow-root", root)
	checkMatrixLocks(t, digest)
	var display struct {
		Companion struct {
			Strategy, Qualification, Holding, Target string
			Equity                                   json.RawMessage `json:"equity_usd"`
		} `json:"etf_lowvol"`
	}
	check(t, json.Unmarshal(digest, &display))
	c := display.Companion
	if c.Strategy != "macro6_lowvol_60" || c.Qualification != "NOT_QUALIFIED" ||
		c.Holding != "GLD" || c.Target != "GLD" || !bytes.Equal(c.Equity, v.LowVol.Equity) ||
		string(c.Equity) != `"259.82"` {
		t.Fatalf("unexpected low-vol digest: %+v", c)
	}
}

func checkBench723(t *testing.T, ctx context.Context, v vectors723) {
	t.Helper()
	raw := v.Bench.Publication
	checkHeader723(t, raw, "gelt.cobalt.bench.v1")
	check(t, inspectDisplay(raw))
	path := matrixWrite(t, matrixDir(t), "bench.json", raw)
	t.Setenv("GELT_COBALT_BENCH_SUMMARY", path)
	t.Setenv("GELT_COBALT_ETF_FORWARD", "")
	t.Setenv("GELT_COBALT_OPTIONS_DIR", "")
	console := server.NewCobaltConsole(server.CobaltFiles{})
	read := func() (string, json.RawMessage) {
		t.Helper()
		rec := httptest.NewRecorder()
		console.ServeHTTP(rec, httptest.NewRequestWithContext(ctx, http.MethodGet, "/api/state", nil))
		require(t, rec.Code == http.StatusOK, "Cobalt state", rec.Code)
		var doc struct{ Bench json.RawMessage }
		check(t, json.Unmarshal(rec.Body.Bytes(), &doc))
		checkMatrixLocks(t, doc.Bench)
		check(t, inspectDisplay(doc.Bench))
		var b struct {
			Status, Evidence string
			Floor            string `json:"owner_btc_floor"`
			Results          json.RawMessage
		}
		check(t, json.Unmarshal(doc.Bench, &b))
		require(t, b.Floor == "0.000207247", "owner floor drift", b.Floor)
		if b.Status == "NOT_QUALIFIED" {
			require(t, b.Evidence == "synthetic", "wrong evidence", b.Evidence)
		}
		return b.Status, b.Results
	}
	status, display := read()
	require(t, status == "NOT_QUALIFIED" && bytes.Equal(display, v.Bench.Display), "bench wire drift", status, string(display))
	// Exercise production rejection of unquoted or exponential metrics,
	// promoted status and weakened locks on subsequent reads of the file.
	for _, edit := range [][2]string{
		{`"-1.005"`, `-1.005`},
		{`"-1.005"`, `"-1005e-3"`},
		{`"-1.005"`, `-1005e-3`},
		{`"NOT_QUALIFIED"`, `"QUALIFIED"`},
		{`"tier3_locked":true`, `"tier3_locked":false`},
		{`"ROUTE_SHADOW_ONLY"`, `"other"`},
	} {
		modified := bytes.Replace(raw, []byte(edit[0]), []byte(edit[1]), 1)
		require(t, json.Valid(modified) && !bytes.Equal(modified, raw), "invalid control", edit)
		check(t, os.WriteFile(path, modified, 0600))
		status, display := read()
		require(t, status == "UNAVAILABLE" && len(display) == 0, "accepted changed bench", edit, status, string(display))
	}
}

func TestForwardBenchVectors723(t *testing.T) {
	t.Setenv("GOTMPDIR", "/tmp")
	bin := benchBinary704(t)
	started := time.Now()
	ctx, cancel := context.WithTimeout(t.Context(), 4*time.Second)
	defer cancel()
	fixture(t) // enforce the shared corpus digest even when run in isolation
	raw, err := os.ReadFile("../../testdata/wire_contracts.json")
	check(t, err)
	var vectors vectors723
	check(t, json.Unmarshal(raw, &vectors))
	checkLowVol723(t, matrixOperator{ctx, bin}, vectors)
	checkBench723(t, ctx, vectors)
	elapsed := time.Since(started)
	require(t, elapsed < 4*time.Second, "wire verification exceeded budget", elapsed)
	t.Logf("compiled operator and Cobalt vectors in %s", elapsed)
}
