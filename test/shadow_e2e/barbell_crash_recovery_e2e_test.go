//go:build linux

package shadow_e2e

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"syscall"
	"testing"
	"testing/synctest"
	"time"

	"gelt/internal/barbell500"
	"gelt/internal/barbellpaper"
	"gelt/internal/etfshadow"
	"gelt/internal/journallock"
	"gelt/internal/money"
	"gelt/internal/shadowfleet"
)

func TestBarbellCrashRecovery(t *testing.T) {
	start := time.Now()
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	etf, frames := chaosTapes(t, chaosCutoff, 65)
	t.Run("journal", func(t *testing.T) { recoverJournal872(t, ctx, frames[57:]) })
	t.Run("off-hours", func(t *testing.T) {
		// Exclusive UTC bucket ends June 28 through July 5. The five
		// exchange closes are Jun 27, 30 and Jul 1, 2, 3 (early).
		paper := matrixDir(t)
		var latch []byte
		for day, step := range []struct {
			date            string
			remaining, hour int
			equity          string
		}{
			{"2025-06-28", 4, 15, "425.01"}, // Saturday, one cent clear
			{"2025-06-29", 4, 15, "425.00"}, // Sunday, latch
			{"2025-06-30", 4, 21, "500.00"}, // rebound after close
			{"2025-07-01", 3, 21, "500.00"},
			{"2025-07-02", 2, 21, "500.00"},
			{"2025-07-03", 1, 17, "500.00"}, // exactly the early close
			{"2025-07-04", 0, 15, "500.00"}, // Friday holiday
			{"2025-07-05", 0, 15, "500.00"},
		} {
			t.Log(step.date)
			end, err := time.Parse(time.DateOnly, step.date)
			check(t, err)
			at := end.Add(time.Duration(step.hour) * time.Hour)
			equity := step.equity
			raw := forward872(t, etf, frames[:58+day], end, step.remaining)
			account := account872(at, equity)
			fresh, err := barbellpaper.Reconcile(raw, account)
			check(t, err)
			require(t, fresh.Locked && fresh.Breaker == (day == 1), "unlatched control", fresh)
			// One unit below the floor is a shortfall. One above it
			// is unaccounted strategy inventory in this flat BTC sleeve.
			for _, qty := range []string{"0.000207246", "0.000207248"} {
				other := bytes.ReplaceAll(account, []byte("0.000207247"), []byte(qty))
				_, err = barbellpaper.Reconcile(raw, other)
				require(t, err != nil, "accepted mismatched BTC inventory", qty)
			}

			first := restartPaper872(t, ctx, paper, raw, account, equity, day > 0)
			path := filepath.Join(paper, "breaker-latch.json")
			switch day {
			case 0:
				_, err := os.Stat(path)
				require(t, errors.Is(err, os.ErrNotExist), "early latch", err)
			case 1:
				latch = read872(t, path)
				var record struct {
					Trigger struct {
						At     time.Time `json:"latched_at_utc"`
						Equity string    `json:"trigger_equity"`
						Reason string    `json:"reason"`
					}
				}
				check(t, json.Unmarshal(latch, &record))
				require(t, record.Trigger.At.Location() == time.UTC && record.Trigger.At.Equal(at) && record.Trigger.Equity == "425.00" && record.Trigger.Reason == "account_equity", string(latch))
			}
			again := forward872(t, etf, frames[:58+day], end, step.remaining)
			require(t, bytes.Equal(raw, again), "receipt changed on restart")
			second := restartPaper872(t, ctx, paper, again, account, equity, day > 0)
			require(t, bytes.Equal(first, second), "plan changed on restart")
			if day > 0 {
				chaosFile(t, path, latch)
			}
		}
	})
	elapsed := time.Since(start)
	t.Logf("recovery including fixtures: %s", elapsed)
	require(t, ctx.Err() == nil && elapsed < 5*time.Second, elapsed)
}

// Run the accumulating shadow book from inception. Adapt the exact result
// to the canonical Paper input in-process, without building a CLI in the test.
func forward872(t *testing.T, etf etfshadow.Tape, frames []shadowfleet.CoinbaseFrame, end time.Time, remaining int) []byte {
	t.Helper()
	dates, err := etfshadow.Sessions(end)
	check(t, err)
	require(t, len(dates) == len(etf.Bars["SPY"])-remaining, "unexpected NYSE close count", end)
	e := barbell500.ForwardETF{Sessions: dates, AsOf: end, Route: etf.Route, Tier3Locked: etf.Tier3Locked, Bars: map[string][]barbell500.ForwardBar{}}
	for symbol, rows := range etf.Bars {
		for _, r := range rows[:len(dates)] {
			e.Bars[symbol] = append(e.Bars[symbol], barbell500.ForwardBar{At: r.At, Open: r.Open, Close: r.Close})
		}
	}
	c := barbell500.Tape{Source: "synthetic", Route: barbell500.Route, Tier3Locked: true, Bars: map[string][][]string{}}
	for _, frame := range frames {
		c.Sessions = append(c.Sessions, frame.Bars[0].T.Unix())
		for _, b := range frame.Bars[:2] {
			c.Bars[b.Symbol] = append(c.Bars[b.Symbol], []string{b.O, b.C})
		}
	}
	f, err := barbell500.SimulateForward(e, c, true)
	check(t, err)
	require(t, f.AsOf.Location() == time.UTC && f.AsOf.Equal(end) && f.ETFBarsProcessed == len(dates) && f.BarsProcessed == len(frames) &&
		f.State == "active" && f.BreakerTrips == 0 && f.CryptoHeld == "BTC/USD" && f.ETFHeld == "", f)
	return fmt.Appendf(nil, `{"schema":"gelt.barbell.forward.v1","crypto_tape_sha256":%q,"etf_tape_sha256":%q,
		"strategy":"barbell500-volcap-lowvol-invvol","mode":"invvol","state":%q,"as_of":%q,
		"tier3_locked":%t,"route":%q,"status":"NOT_QUALIFIED","equity":%q,"reserve_cash":%q,
		"etf_cap":%q,"crypto_cap":%q,"max_dd_pct":%q,"breaker_trips":%d,"etf_held":%q,"crypto_held":%q,
		"bars_processed":%d,"etf_bars_processed":%d,"crypto_first_date":%q,"etf_first_date":%q}`,
		chaosSHA(matrixJSON(t, c)), chaosSHA(matrixJSON(t, e)), f.State, f.AsOf.Format(time.RFC3339),
		e.Tier3Locked && c.Tier3Locked, e.Route, f.Equity.Fixed(2), f.Reserve.Fixed(2), f.ETFCap.Fixed(2), f.CryptoCap.Fixed(2),
		f.MaxDDPct.Fixed(6), f.BreakerTrips, f.ETFHeld, f.CryptoHeld, f.BarsProcessed, f.ETFBarsProcessed,
		f.CryptoFirstDate.Format(time.RFC3339), f.ETFFirstDate.Format(time.RFC3339))
}

// Keep all $450 of basis in one deferred ETF and only the owner's BTC.
// The $50 cash reserve leaves no spendable cash, even before the latch.
func account872(at time.Time, equity string) []byte {
	mark := money.MustParse(equity).Sub(money.Int(50))
	return fmt.Appendf(nil, `{"at":%q,"equity":%q,"free_cash":"50.00","positions":[
		{"symbol":"BTC/USD","qty":%[3]q,"available":%[3]q,"price":"100000.000000000"},
		{"symbol":"GLD","qty":"1.000000000","available":"1.000000000","price":%[4]q}],
		"sleeve_budget":{"realized_pnl_usd":"0.00","fees_paid_usd":"0.00",
		"positions":[{"symbol":"GLD","qty":"1","cost_basis_usd":"450.00"}]}}`,
		at.Format(time.RFC3339), equity, barbellpaper.OwnerBTCFloor, mark.Fixed(9))
}

func restartPaper872(t *testing.T, ctx context.Context, dir string, raw, account []byte, equity string, halted bool) []byte {
	t.Helper()
	var output bytes.Buffer
	// Empty script. Only deferred intents are possible, with no transport calls.
	check(t, barbellpaper.Simulate(ctx, raw, account, []byte("[]"), dir, &output))
	var result struct {
		Plan barbellpaper.Plan
		Mock map[string]string `json:"mock_results"`
	}
	check(t, json.Unmarshal(output.Bytes(), &result))
	p := result.Plan
	require(t, barbellpaper.OwnerBTCFloor == "0.000207247" && p.Locked && p.Breaker == halted &&
		p.Sleeve != nil && p.Sleeve.VirtualEquity == equity && p.Remaining.String() == "50.00" &&
		len(result.Mock) == 0 && len(p.Intents) > 0, output.String())
	exit := p.Intents[0]
	require(t, exit.Symbol == "GLD" && exit.Priority && exit.Deferred == "NYSE_CLOSED" && exit.Order == nil, output.String())
	if halted {
		require(t, len(p.Intents) == 1, output.String())
	} else {
		require(t, len(p.Intents) == 2 && p.Intents[1].Symbol == "BTC/USD" && p.Intents[1].Order == nil &&
			p.Intents[1].Deferred == "CASH_OR_PRECISION", output.String())
	}
	return output.Bytes()
}

func read872(t *testing.T, path string) []byte {
	t.Helper()
	raw, err := os.ReadFile(filepath.Clean(path))
	check(t, err)
	return raw
}

const ledger872 = "btc-short-window.jsonl"

// Exercise a real descriptor lifetime without signalling a process. Only
// this child owns the temporary directory and exits without running defers.
func TestBarbellInterruptedWriter872(t *testing.T) {
	if os.Getenv("GELT_872_WRITER") != "1" {
		return
	}
	dir, err := os.MkdirTemp(".", "interrupted-")
	check(t, err)
	tail, err := io.ReadAll(os.Stdin)
	check(t, err)
	path := filepath.Join(dir, ledger872)
	check(t, journallock.WithPaperRunnerLock(path, func() error {
		assertLocked872(t, path)
		lease, err := os.Open(filepath.Clean(dir))
		check(t, err)
		check(t, syscall.Flock(int(lease.Fd()), syscall.LOCK_EX|syscall.LOCK_NB))
		matrixWrite(t, dir, ledger872+".paper-runner.lock.lock", fmt.Appendf(nil, "%d", os.Getpid()))
		matrixWrite(t, dir, ledger872, tail)
		matrixWrite(t, dir, "btc-short-window.json.tmp", []byte(`{"Bars":`))
		// The wrapper lock and the replay directory lease are distinct.
		// A second replay must refuse the busy directory before repair.
		synctest.Test(t, func(t *testing.T) {
			<-time.After(time.Until(chaosCutoff))
			_, err := shadowfleet.Run(t.Context(), shadowfleet.Options{
				Mode: "replay", Dir: dir, Manifests: os.Getenv("GELT_872_MANIFESTS"), Tape: os.Getenv("GELT_872_TAPE"),
			})
			require(t, errors.Is(err, syscall.EWOULDBLOCK), "replay did not respect the directory lock", err)
		})
		if t.Failed() {
			t.FailNow()
		}
		fmt.Print(filepath.Base(dir))
		runtime.KeepAlive(lease)
		os.Exit(72)
		return nil
	}))
}

func assertLocked872(t *testing.T, path string) {
	t.Helper()
	probe, err := os.Open(filepath.Clean(path + ".paper-runner.lock.lock"))
	check(t, err)
	err = syscall.Flock(int(probe.Fd()), syscall.LOCK_EX|syscall.LOCK_NB)
	check(t, probe.Close())
	require(t, errors.Is(err, syscall.EWOULDBLOCK), "missing exclusive runner lock", err)
}

func recoverJournal872(t *testing.T, ctx context.Context, frames []shadowfleet.CoinbaseFrame) {
	t.Helper()
	var bars []shadowfleet.Bar
	for _, frame := range frames {
		bars = append(bars, frame.Bars[0].Bar, frame.Bars[1].Bar)
	}
	tape := matrixJSON(t, bars)
	o := shadowfleet.Options{Mode: "replay", Manifests: "testdata/manifests", Dir: matrixDir(t),
		Tape: matrixWrite(t, matrixDir(t), "bars.json", tape), SHA256: chaosSHA(tape)}
	// replayAt also checks the current clock for incomplete bars.
	run := func() []shadowfleet.State {
		t.Helper()
		var states []shadowfleet.State
		synctest.Test(t, func(t *testing.T) {
			<-time.After(time.Until(chaosCutoff)) // virtual time only
			var err error
			states, err = shadowfleet.Run(t.Context(), o)
			check(t, err)
		})
		return states
	}
	states := run()
	clean := o.Dir
	ledger := read872(t, filepath.Join(clean, ledger872))
	lines := bytes.SplitAfter(ledger, []byte("\n"))
	require(t, len(lines) == len(frames)+1 && len(states) == 2 && bytes.Contains(lines[4], []byte(`"Side":"buy"`)), "missing committed shadow fill", string(ledger))
	// Four synced rows and half of the first fill. The child leaves
	// both the unterminated append and an unrenamed snapshot behind.
	torn := ledger[:len(bytes.Join(lines[:4], nil))+len(lines[4])/2]
	exe, err := os.Executable()
	check(t, err)
	cmd := exec.CommandContext(ctx, exe, "-test.run=^TestBarbellInterruptedWriter872$") // #nosec G204 -- this test binary only
	cmd.Dir, cmd.Stdin = matrixDir(t), bytes.NewReader(torn)
	manifests, err := filepath.Abs(o.Manifests)
	check(t, err)
	cmd.Env = []string{"GELT_872_WRITER=1", "GELT_872_MANIFESTS=" + manifests, "GELT_872_TAPE=" + o.Tape, "GOMAXPROCS=2", "GORACE=atexit_sleep_ms=0"}
	name, err := cmd.Output()
	require(t, err != nil && cmd.ProcessState != nil && cmd.ProcessState.ExitCode() == 72 && filepath.IsLocal(string(name)), err, string(name))
	o.Dir = filepath.Join(cmd.Dir, string(name))
	path := filepath.Join(o.Dir, ledger872)
	lock := path + ".paper-runner.lock.lock"
	chaosFile(t, lock, fmt.Appendf(nil, "%d", cmd.ProcessState.Pid()))
	chaosFile(t, path, torn)
	stage := filepath.Join(o.Dir, "btc-short-window.json.tmp")
	chaosFile(t, stage, []byte(`{"Bars":`))
	before, err := os.Stat(lock)
	check(t, err)
	for range 2 {
		check(t, journallock.WithPaperRunnerLock(path, func() error {
			assertLocked872(t, path)
			after, err := os.Stat(lock)
			check(t, err)
			require(t, os.SameFile(before, after), "runner replaced the lock inode")
			got := run()
			_, err = os.Stat(stage)
			require(t, errors.Is(err, os.ErrNotExist), "stale snapshot stage", err)
			require(t, bytes.Equal(matrixJSON(t, states), matrixJSON(t, got)), "restart diverged")
			for _, file := range []string{"fleet.source.json", ledger872, "btc-short-window.json", "eth-short-window.jsonl", "eth-short-window.json", "fleet.export.json"} {
				chaosFile(t, filepath.Join(o.Dir, file), read872(t, filepath.Join(clean, file)))
			}
			return nil
		}))
	}
	// A newline commits even a damaged row. Never silently truncate it.
	bad := append(bytes.Clone(torn), '\n')
	matrixWrite(t, o.Dir, ledger872, bad)
	got := run()
	chaosFile(t, path, bad)
	require(t, len(got) == 2 && got[0].ID == "btc-short-window" && got[0].Freshness == "halted" && got[1].Freshness == "current", got)
}
