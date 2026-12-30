//go:build linux

package shadow_e2e

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"gelt/internal/execsim"
)

type shadowReplay888 struct {
	ctx             context.Context
	dir, bin, paper string
}

func TestTier3BreakevenReplay(t *testing.T) {
	// Base32 names cannot contain compact calendar dates (no 0 or 1).
	dir := filepath.Join("/tmp", "gelt-replay-"+rand.Text())
	check(t, os.Mkdir(dir, 0700))
	t.Cleanup(func() { check(t, os.RemoveAll(dir)) })
	bin := filepath.Join(dir, "bin")
	check(t, os.Mkdir(bin, 0700))
	build := exec.CommandContext(t.Context(), "go", "build", "-p", "2", "-mod=readonly", "-buildvcs=false", "-o", bin, // #nosec G204 -- private output directory and fixed local packages
		"./cmd/gelt-execsim", "./cmd/gelt-shadow-fleet", "./cmd/gelt-books-fixture", "./cmd/gelt-barbell-paper")
	build.Dir = "../.."
	build.Env = []string{"GOENV=off", "GOWORK=off", "GOPROXY=off", "GOMAXPROCS=2"}
	for _, key := range []string{"PATH", "HOME", "GOPATH", "GOMODCACHE", "GOCACHE", "GOTMPDIR", "GOTOOLCHAIN", "CGO_ENABLED"} {
		if value, ok := os.LookupEnv(key); ok {
			build.Env = append(build.Env, key+"="+value)
		}
	}
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build offline commands: %v %s", err, out)
	}
	binaries, err := os.OpenRoot(bin)
	check(t, err)
	defer func() { check(t, binaries.Close()) }()
	for _, name := range []string{"gelt-execsim", "gelt-shadow-fleet", "gelt-books-fixture", "gelt-barbell-paper"} {
		check(t, binaries.Chmod(name, 0700))
	}
	paper, err := filepath.Abs("../../ops/paper")
	check(t, err)

	// One deadline covers fixture generation, all four workflows and refusals.
	start := time.Now()
	ctx, cancel := context.WithDeadline(t.Context(), start.Add(5*time.Second))
	defer cancel()
	// Share only the compiled binaries. Each workflow has its own private
	// working directory and TMPDIR, independent of the Go build cache.
	run := func(name string, workflow func(shadowReplay888, *testing.T)) {
		t.Run(name, func(t *testing.T) {
			work := filepath.Join(dir, name)
			check(t, os.Mkdir(work, 0700))
			workflow(shadowReplay888{ctx, work, bin, paper}, t)
		})
	}
	run("fees", shadowReplay888.fees)
	run("trend", shadowReplay888.trend)
	run("vintage", shadowReplay888.vintage)
	run("packet2", shadowReplay888.packet2)
	elapsed := time.Since(start)
	t.Logf("compiled offline replay %s", elapsed)
	require(t, ctx.Err() == nil && elapsed < 5*time.Second, "compiled replay exceeded five seconds")
}

// Child processes receive only the disposable working directory and local
// runtime settings. A rejection must produce no partial JSON or traceback.
func (r shadowReplay888) run(t *testing.T, refusal, name string, args ...string) []byte {
	t.Helper()
	exe := filepath.Join(r.bin, name)
	if strings.HasSuffix(name, ".py") {
		// Nested scripts use sys.executable. Always give Python an absolute argv[0].
		python, err := exec.LookPath("python3")
		check(t, err)
		exe, err = filepath.Abs(python)
		check(t, err)
		args = append([]string{"-IS", filepath.Join(r.paper, name)}, args...)
	}
	cmd := exec.CommandContext(r.ctx, exe, args...) // #nosec G204 -- fixed local programs and private synthetic inputs
	cmd.Dir = r.dir
	cmd.Env = []string{"TMPDIR=" + r.dir, "GOMAXPROCS=2", "TZ=UTC"}
	if name == "stage2_assemble.py" {
		cmd.Env = append(cmd.Env, "PATH=/usr/bin:/bin")
	}
	var diag bytes.Buffer
	cmd.Stderr = &diag
	out, err := cmd.Output()
	check(t, r.ctx.Err())
	if refusal == "" {
		if err != nil || diag.Len() != 0 || !json.Valid(out) {
			if name == "stage2_assemble.py" {
				if match := assemblyDiagnostic.FindSubmatch(diag.Bytes()); match != nil {
					t.Fatalf("Stage 2 assembly refused: %s", match[1])
				}
				t.Fatal("Stage 2 assembly failed without a recognized diagnostic")
			}
			t.Fatalf("%s failed: %v %q", name, err, diag.String())
		}
		return out
	}
	message := diag.String()
	if name == "gelt-shadow-fleet" {
		var logged struct{ Error string }
		check(t, json.Unmarshal(diag.Bytes(), &logged))
		message = logged.Error + "\n"
	}
	if cmd.ProcessState == nil || cmd.ProcessState.ExitCode() != 1 || len(out) != 0 || message != refusal+"\n" {
		t.Fatalf("%s did not refuse cleanly: %v stdout=%d stderr=%d bytes", name, err, len(out), diag.Len())
	}
	return out
}

func (r shadowReplay888) fees(t *testing.T) {
	const fixture = `{"schema":"gelt.synthetic.tier3_fee_audit.v1","tier3_locked":true,"synthetic":true,"profiles":[
{"id":"ten","asset":"crypto","unit_usd":"100000","lot_step":"0.0001","minimum_usd":"10","spread_bps":"4","maker_bps":"10","taker_bps":"25","contracts_per_unit":0,"contract_fee_usd":"0"},
{"id":"fifteen","asset":"crypto","unit_usd":"100000","lot_step":"0.00015","minimum_usd":"10","spread_bps":"4","maker_bps":"10","taker_bps":"25","contracts_per_unit":0,"contract_fee_usd":"0"}]}`
	run := func(data, refusal string) []byte {
		path := matrixWrite(t, r.dir, "profiles.json", []byte(data))
		return r.run(t, refusal, "gelt-execsim", "tier3-fee-audit", "--profiles", path)
	}
	var audit execsim.FeeAudit
	check(t, json.Unmarshal(run(fixture, ""), &audit))
	require(t, audit.Schema == "gelt.execsim.tier3_fee_audit.v1" && audit.Locked && audit.Synthetic &&
		audit.Route == "ROUTE_SHADOW_ONLY" && audit.Status == "NOT_QUALIFIED" && audit.AccountUSD == "500.00" &&
		audit.ReserveUSD == "50.00" && audit.BreakerUSD == "425.00" && audit.Floor == "0.000207247" &&
		len(audit.Comparisons) == 2 && len(audit.Comparisons[0].Rows) == 4 && len(audit.Comparisons[1].Rows) == 4, "fee receipt")
	row, dust := audit.Comparisons[0].Rows[3], audit.Comparisons[1].Rows[0]
	require(t, row.Status == "MODELED" && row.TargetUSD == "225" && row.Quantity == "0.0022" &&
		row.NotionalUSD == "220" && row.DustUSD == "5" && dust.TargetUSD == "100" &&
		dust.NotionalUSD == "90" && dust.DustUSD == "10", "lot rounding", row, dust)
	require(t, row.Maker != nil && *row.Maker == (execsim.FeeRoundTrip{
		FeesUSD: "0.44", SpreadUSD: "0.088", TotalUSD: "0.528", NetUSD: "219.78", BreakevenBPS: "24.024024024024"}) &&
		row.Taker != nil && *row.Taker == (execsim.FeeRoundTrip{
		FeesUSD: "1.1", SpreadUSD: "0.088", TotalUSD: "1.188", NetUSD: "219.45", BreakevenBPS: "54.135338345865"}), "maker/taker basis")
	const refused = "expected a locked, synthetic local fee profile fixture"
	run(strings.Replace(fixture, `"tier3_locked":true`, `"tier3_locked":false`, 1), refused)
	run(strings.Replace(fixture, `"minimum_usd":"10"`, `"minimum_usd":"9.999999999999"`, 1), refused)
}

func (r shadowReplay888) trend(t *testing.T) {
	series := filepath.Join(r.dir, "chains")
	check(t, os.Mkdir(series, 0700))
	// The reader authenticates the exact collector encoding, including field order.
	type quote struct {
		Symbol    string `json:"symbol"`
		Bid       string `json:"bid"`
		Ask       string `json:"ask"`
		Timestamp string `json:"timestamp"`
	}
	days := []string{"2025-02-07", "2025-02-10"}
	var last []byte
	for i, day := range days {
		var quotes []quote
		add := func(symbol, bid, ask string) {
			quotes = append(quotes, quote{symbol, bid, ask, day + "T00:00:00Z"})
		}
		ask := []string{"2", "2.1"}[i]
		add("IBIT250220C00100000", "1", "1.1") // 13 then 10 DTE, exit only.
		add("IBIT250224C00100000", "1.9", ask)
		add("IBIT250224C00105000", "1", "1.1")
		add("QQQ250307P00100000", "1", "1.1")
		add("QQQ250307P00105000", "1.9", ask)
		add("SPY250324C00100000", "1.9", ask)
		add("SPY250324C00105000", "1", "1.1")
		raw := matrixJSON(t, struct {
			Date   string  `json:"utc_date"`
			Feed   string  `json:"feed"`
			Quotes []quote `json:"quotes"`
		}{day, "indicative", quotes})
		matrixWrite(t, series, fmt.Sprintf("%x.json", sha256.Sum256(raw)), raw)
		last = raw
	}
	type prices struct {
		Samples int
		Viable  bool   `json:"shadow_viable"`
		Debit   string `json:"natural_debit_usd"`
		Close   string `json:"natural_close_usd"`
		Move    string `json:"min_underlying_move_usd"`
	}
	var report struct {
		Schema, Route, Qualification, Feed string
		Locked                             bool   `json:"tier3_locked"`
		Unlock                             string `json:"options_live_unlock_usd"`
		Sessions                           []struct {
			Date string `json:"utc_date"`
			Rows []struct {
				Root             string
				Bucket           string `json:"dte_bucket"`
				Session, Rolling prices
			}
		}
	}
	raw := r.run(t, "", "gelt-shadow-fleet", "options-calibration-trend", "--snapshots-dir", series)
	check(t, json.Unmarshal(raw, &report))
	require(t, report.Schema == "gelt.options.calibration-trend.v1" && report.Locked && report.Unlock == "2500.00" &&
		report.Route == "ROUTE_SHADOW_ONLY" && report.Qualification == "NOT_QUALIFIED" &&
		report.Feed == "indicative" && len(report.Sessions) == 2, "trend policy")
	first := prices{2, true, "1.000000000000000000", "0.800000000000000000", "0.200000000000000000"}
	second := prices{2, true, "1.100000000000000000", "0.800000000000000000", "0.300000000000000000"}
	for i, s := range report.Sessions {
		require(t, s.Date == days[i] && len(s.Rows) == 9, "session grid", s.Date)
		for j, row := range s.Rows {
			require(t, row.Root == []string{"IBIT", "QQQ", "SPY"}[j/3] && row.Bucket == []string{"14-21", "22-35", "36-45"}[j%3], "trend cell", row)
			if j/3 != j%3 { // One active DTE bucket per root along the grid diagonal.
				require(t, row.Session == (prices{}) && row.Rolling == (prices{}), "unexpected pair", row)
				continue
			}
			rolling := first
			rolling.Samples = 2 * (i + 1)
			require(t, row.Session == []prices{first, second}[i] && row.Rolling == rolling, "natural pair", row)
		}
	}
	// A valid quote change under the original content-addressed name must fail.
	changed := bytes.Replace(last, []byte(`"1.9"`), []byte(`"1.8"`), 1)
	require(t, !bytes.Equal(last, changed), "unchanged quote")
	matrixWrite(t, series, fmt.Sprintf("%x.json", sha256.Sum256(last)), changed)
	r.run(t, "options snapshot refused or unavailable", "gelt-shadow-fleet", "options-calibration-trend", "--snapshots-dir", series)
}

func (r shadowReplay888) vintage(t *testing.T) {
	const bundle = `{"cutoff_utc":"2025-09-11T00:00:00Z","holdout_materialized":false,
"cftc":[{"market":"BTC","trader_class":"leveraged_money","release_kind":"initial","contract_code":"133741","contract_size_btc":"5","report_date":"2025-09-02","published_utc":"2025-09-05T20:30:00Z","long":21,"short":11,"open_interest":80}],
"cpi":[{"series_id":"CPIAUCNS","date":"2025-07-01","realtime_start":"2025-08-12","release_kind":"initial","value":"300.10"}]}`
	run := func(data, refusal string) []byte {
		path := matrixWrite(t, r.dir, "bundle.json", []byte(data))
		return r.run(t, refusal, "gelt-books-fixture", "--verify-vintage-bundle", path)
	}
	const want = `{"schema":"gelt.vintage.coverage.v1","status":"NOT_QUALIFIED","route":"ROUTE_SHADOW_ONLY","tier3_locked":true,"evidence":"SUPPLIED_UNVERIFIED","cutoff_utc":"2025-09-11T00:00:00Z","holdout_materialized":false,"contract_code":"133741","contract_size_btc":"5","min_cftc_lag_days":3,"min_cpi_lag_days":42,"quarters":[{"quarter":"2025-Q3","cftc_reports":1,"cftc_publications":1,"last_net_share":"0.125","cpi_months":1,"cpi_prints":1,"last_cpi":"300.1","btc_opens":0,"btc_with_prior_report":0,"etf_opens":0,"etf_with_prior_print":0}]}`
	require(t, string(run(bundle, "")) == want+"\n", "vintage coverage")
	const refused = "invalid Batch 21 vintage bundle: cftc row 1"
	run(strings.Replace(bundle, "133741", "133742", 1), refused)
	run(strings.Replace(bundle, "2025-09-05T20:30:00Z", "2025-09-11T00:00:00Z", 1), refused)
}
