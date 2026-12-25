//go:build linux

package chaos_soak

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"slices"
	"testing"
	"time"

	"gelt/internal/barbell500"
	"gelt/internal/money"
	"gelt/internal/shadowfleet"
)

// Both breakout signals survive the crash. Only the combined account
// breaker can sell them at the very next open. All prices are synthetic.
func crash742(peakOnly bool) (barbell500.Tape, barbell500.Tape) {
	etf, crypto := flat699()
	btc := crypto.Bars["BTC/USD"]
	if peakOnly {
		// At 3x the BTC units are 225 / 90.675. A $600 high falls
		// to exactly $510, still well above the absolute floor.
		btc[55][1] = "105"
		btc[56] = []string{"90", "105"}
		btc[57] = []string{"130.975", "105"}
		btc[58] = []string{"94.705", "105"}
		btc[59] = []string{"135", "105"}
	} else {
		// Monday fills both sleeves at 90. At 1x Tuesday's values
		// are $225 GLD and $150 BTC plus the untouched $50 reserve.
		monday := slices.Index(etf.Sessions, time.Date(2023, 5, 8, 0, 0, 0, 0, time.UTC).Unix())
		gld := etf.Bars["GLD"]
		gld[monday-1][1] = "105"
		gld[monday] = []string{"90", "105"}
		gld[monday+1] = []string{"90.045", "105"}
		gld[monday+2] = []string{"99", "105"}
		btc[63][1] = "105"
		btc[64] = []string{"90", "105"}
		btc[65] = []string{"60.15", "105"}
		btc[66] = []string{"108", "105"}
	}
	// More executable breakouts across the remainder of the full
	// calendar must never generate new sides after recovery.
	for i := 160; i+2 < len(btc); i += 83 {
		crypto.Bars["ETH/USD"][i][1] = "105"
		crypto.Bars["ETH/USD"][i+1][1] = "95"
	}
	return etf, crypto
}

// Independently reconstruct gross holdings, all four possible charges,
// carried cash and liquidation proceeds from the synthetic opens.
func checkCrash742(t *testing.T, run barbell500.Run, peakOnly bool) {
	t.Helper()
	d := money.MustParse
	breach, sale := "2023-05-09", "2023-05-10"
	held := map[string]string{"GLD": sale, "BTC/USD": sale}
	sides := [2]int{2, 2}
	gap := [2]string{"90.045", "60.15"}
	exit := [2]string{"99", "108"}
	wantHard := []string{breach}
	if peakOnly {
		breach, sale = "2023-05-02", "2023-05-03"
		held = map[string]string{"BTC/USD": sale}
		sides = [2]int{0, 2}
		gap[1], exit[1] = "94.705", "135"
		wantHard = nil
	}
	if !run.Halted || run.Dust != 0 || run.Sides != sides || run.Switches != sides ||
		!slices.Equal(run.Hard, wantHard) || !slices.Equal(run.Peak, []string{breach}) ||
		!reflect.DeepEqual(run.Flattened, held) {
		t.Fatalf("wrong breach or re-entry at %dx: %+v", run.Stress, run)
	}
	peak, trough, cash := money.Int(500), money.Int(50), money.Int(50)
	var grossChange money.Decimal
	for j, bps := range []int64{5, 25} {
		if sides[j] == 0 {
			if !run.Fees[j].IsZero() {
				t.Fatal("idle sleeve charged fees")
			}
			cash = cash.Add(money.Int(225))
			trough = trough.Add(money.Int(225))
			continue
		}
		rate := money.Int(bps * run.Stress).Quo(money.Int(10000))
		gross := money.Int(225).Quo(money.Int(1).Add(rate))
		units := gross.Quo(money.Int(90))
		if peakOnly {
			peak = money.Int(275).Add(units.Mul(d("130.975")))
		}
		trough = trough.Add(units.Mul(d(gap[j])))
		proceeds := units.Mul(d(exit[j]))
		cash = cash.Add(proceeds.Sub(proceeds.Mul(rate)))
		grossChange = grossChange.Add(proceeds.Sub(gross))
		if run.Fees[j] != gross.Add(proceeds).Mul(rate) {
			t.Fatalf("sleeve %d at %dx: incorrect round-trip fees %v", j, run.Stress, run.Fees)
		}
	}
	dd := peak.Sub(trough).Quo(peak)
	if run.MaxDD != dd || run.Final != cash || cash.Cmp(money.Int(500)) <= 0 ||
		run.Final.Add(run.Fees[0]).Add(run.Fees[1]) != money.Int(500).Add(grossChange) {
		t.Fatalf("peak %s trough %s expected %s after recovery: %+v", peak, trough, cash, run)
	}
	if peakOnly && (trough.Cmp(money.Int(425)) <= 0 || run.Stress == 3 && dd != d("0.15")) ||
		!peakOnly && run.Stress == 1 && (trough != money.Int(425) || dd != d("0.15")) {
		t.Fatalf("fixture missed boundary: high %s low %s dd %s", peak, trough, dd)
	}
}

func TestInvVolCrashRecovery742(t *testing.T) {
	t.Parallel()
	replay := func(peakOnly bool) barbell500.Result {
		t.Helper()
		e, c := crash742(peakOnly)
		got, err := barbell500.ReplayWithInvVol(e, c, barbell500.EnforceBreaker)
		check(t, err)
		if !got.Tier3Locked || got.Route != "ROUTE_SHADOW_ONLY" || got.Source != "synthetic" ||
			got.MinHoldSessions != 1 || len(got.Runs) != 3 {
			t.Fatalf("invalid result: %+v", got)
		}
		for i, r := range got.Runs {
			if r.Stress != int64(i+1) {
				t.Fatalf("missing stress %dx", i+1)
			}
			checkCrash742(t, r, peakOnly)
		}
		return got
	}
	first := replay(false)
	replay(true)
	// A malformed late row invalidates the whole result even though
	// all tiers would have halted months before it.
	e, c := crash742(false)
	c.Bars["BTC/USD"][len(c.Sessions)-1][0] = "0"
	if got, err := barbell500.ReplayWithInvVol(e, c, barbell500.EnforceBreaker); err == nil ||
		!reflect.DeepEqual(got, barbell500.Result{}) {
		t.Fatalf("invalid restart returned a partial result: %+v %v", got, err)
	}
	if restarted := replay(false); !reflect.DeepEqual(first, restarted) {
		t.Fatal("fresh replay after fault differs from uninterrupted control")
	}
}

func forwardBinary742(t *testing.T) string {
	t.Helper()
	bin := filepath.Join(t.TempDir(), "gelt-shadow-fleet")
	build := exec.CommandContext(t.Context(), "go", "build", "-p", "2", "-buildvcs=false",
		"-mod=readonly", "-ldflags=-s -w", "-o", bin, "./cmd/gelt-shadow-fleet") // #nosec G204 -- local package and test-only output
	build.Dir = "../.."
	build.Env = []string{"GOPROXY=off", "GOWORK=off", "GOENV=off", "GOTOOLCHAIN=local", "GOMAXPROCS=2"}
	for _, key := range []string{"PATH", "HOME", "GOCACHE", "GOMODCACHE", "GOPATH", "GOTMPDIR"} {
		if value := os.Getenv(key); value != "" {
			build.Env = append(build.Env, key+"="+value)
		}
	}
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("offline build: %v: %s", err, out)
	}
	return bin
}

func forwardTapes742(t *testing.T) ([]byte, []byte, []shadowfleet.CoinbaseFrame) {
	t.Helper()
	holiday := time.Date(2025, 7, 4, 0, 0, 0, 0, time.UTC)
	etf := shadow687(t)
	etf.AsOf = holiday
	for s, rows := range etf.Bars {
		n := 0
		for i, row := range rows {
			if !row.At.Before(holiday) {
				break
			}
			if s == "GLD" {
				p := money.Int(int64(100 + i))
				rows[i].Open, rows[i].Close = p, p
			}
			n++
		}
		if n != 125 {
			t.Fatal("expected 125 sessions through July 3")
		}
		etf.Bars[s] = rows[:n]
	}
	full := encode663(t, etf)
	for s, rows := range etf.Bars {
		etf.Bars[s] = rows[len(rows)-60:]
	}
	var frames []shadowfleet.CoinbaseFrame
	for i := range 91 {
		end := holiday.AddDate(0, 0, i-89)
		frame := shadowfleet.CoinbaseFrame{At: end}
		for _, symbol := range []string{"BTC/USD", "ETH/USD", "SOL/USD", "AVAX/USD", "LINK/USD", "LTC/USD"} {
			p := "100"
			if symbol == "BTC/USD" {
				p = fmt.Sprint(100 + i)
			}
			frame.Bars = append(frame.Bars, shadowfleet.CoinbaseBar{
				Bar:       shadowfleet.Bar{Symbol: symbol, T: end.AddDate(0, 0, -1), O: p, H: p, L: p, C: p, V: "1"},
				Timeframe: "1d", Closed: true, Provenance: "coinbase-exchange received_at=" + end.Add(time.Minute).Format(time.RFC3339),
			})
		}
		frames = append(frames, frame)
	}
	return full, encode663(t, etf), frames
}

type receipt742 struct {
	Schema      string    `json:"schema"`
	Route       string    `json:"route"`
	Status      string    `json:"status"`
	Locked      bool      `json:"tier3_locked"`
	State       string    `json:"state"`
	Mode        string    `json:"mode"`
	AsOf        time.Time `json:"as_of"`
	ETF         int       `json:"etf_bars_processed"`
	Crypto      int       `json:"bars_processed"`
	ETFStart    time.Time `json:"etf_first_date"`
	CryptoStart time.Time `json:"crypto_first_date"`
	ETFSHA      string    `json:"etf_tape_sha256"`
	CryptoSHA   string    `json:"crypto_tape_sha256"`
	Reserve     string    `json:"reserve_cash"`
}

// Each call starts a fresh process. Validate that a proposed tape is
// independently publishable before attempting a destructive replacement.
func TestInvVolForwardFaults742(t *testing.T) {
	t.Parallel()
	bin := forwardBinary742(t)
	full, suffix, frames := forwardTapes742(t)
	makeDir := func() string {
		t.Helper()
		dir, err := os.MkdirTemp(t.TempDir(), "private-")
		check(t, err)
		return dir
	}
	const name = "barbell.invvol.forward.json"
	input, out := makeDir(), makeDir()
	ep, cp := filepath.Join(input, "macro.json"), filepath.Join(input, "daily.json")
	run := func(dir string, etf []byte, days []shadowfleet.CoinbaseFrame, prior []byte) []byte {
		t.Helper()
		crypto := encode663(t, days)
		check(t, os.WriteFile(ep, etf, 0600))
		check(t, os.WriteFile(cp, crypto, 0600))
		cmd := exec.CommandContext(t.Context(), bin, "-op", "simulate-barbell-forward", "-invvol",
			"-crypto-tape", cp, "-etf-tape", ep, "-out", dir, "-json") // #nosec G204 -- private synthetic fixtures and test-built CLI
		cmd.Env = []string{"TZ=UTC", "GOMAXPROCS=2"}
		raw, err := cmd.Output()
		saved := fixtureBytes(t, dir, name)
		files, readErr := os.ReadDir(dir)
		check(t, readErr)
		if len(files) != 1 || files[0].Name() != name {
			t.Fatal("unexpected files after publication", files)
		}
		if prior != nil {
			var exit *exec.ExitError
			if !errors.As(err, &exit) || exit.ExitCode() != 1 || len(raw) != 0 ||
				!bytes.Contains(exit.Stderr, []byte("unsafe or invalid collector tape")) || !bytes.Equal(saved, prior) {
				t.Fatalf("expected refusal and unchanged receipt: %v stdout=%q saved=%q", err, raw, saved)
			}
			return saved
		}
		check(t, err)
		var r receipt742
		check(t, json.Unmarshal(saved, &r))
		if !bytes.Equal(bytes.TrimSpace(raw), saved) || !r.Locked || r.Route != "ROUTE_SHADOW_ONLY" ||
			r.Status != "NOT_QUALIFIED" || r.Mode != "invvol" || r.Schema != "gelt.barbell.forward.v1" ||
			r.State != "active" || r.Reserve != "50.00" || r.Crypto != len(days) ||
			!r.CryptoStart.Equal(days[0].Bars[0].T) || !r.AsOf.Equal(days[len(days)-1].At) ||
			r.CryptoSHA != fmt.Sprintf("%x", sha256.Sum256(crypto)) || r.ETFSHA != fmt.Sprintf("%x", sha256.Sum256(etf)) {
			t.Fatalf("unexpected active control: %+v", r)
		}
		return saved
	}
	before := run(out, full, frames[:90], nil)
	var old receipt742
	check(t, json.Unmarshal(before, &old))
	if old.ETF != 125 || !old.ETFStart.Equal(time.Date(2025, 1, 2, 0, 0, 0, 0, time.UTC)) ||
		!bytes.Contains(before, []byte(`"etf_held":"GLD"`)) || !bytes.Contains(before, []byte(`"crypto_held":"BTC/USD"`)) {
		t.Fatalf("control must hold both sleeves: %s", before)
	}
	for _, tc := range []struct {
		etf  []byte
		days []shadowfleet.CoinbaseFrame
	}{
		{suffix, frames[:90]}, {full, frames[1:90]},
		{suffix, frames}, {full, frames[1:]},
	} {
		control := run(makeDir(), tc.etf, tc.days, nil)
		var candidate receipt742
		check(t, json.Unmarshal(control, &candidate))
		shortETF := candidate.ETF == 60 && candidate.ETFStart.After(old.ETFStart)
		shortCrypto := candidate.CryptoStart.After(old.CryptoStart)
		if candidate.AsOf.Before(old.AsOf) || shortETF != bytes.Equal(tc.etf, suffix) ||
			shortCrypto != tc.days[0].At.After(frames[0].At) || shortETF == shortCrypto {
			t.Fatalf("fault did not shorten coverage: %+v", candidate)
		}
		run(out, tc.etf, tc.days, before)
	}
	// Each malformed prior blocks a legitimate day-91 extension. Restore
	// the known bytes explicitly to model recovery from a good checkpoint.
	for _, bad := range [][]byte{
		{}, before[:len(before)/2], before[:len(before)-1],
		bytes.Replace(before, []byte(`"tier3_locked":true`), []byte(`"tier3_locked":false`), 1),
		bytes.Replace(before, []byte("ROUTE_SHADOW_ONLY"), []byte("INVALID"), 1),
		bytes.Replace(before, []byte(`"etf_bars_processed":125`), []byte(`"etf_bars_processed":124`), 1),
		bytes.Replace(before, []byte("2025-01-02T00:00:00Z"), []byte("2025-01-02T00:00:01Z"), 1),
		append([]byte(`{"tier3_locked":true,`), before[1:]...),
	} {
		if bytes.Equal(bad, before) {
			t.Fatal("receipt mutation had no effect")
		}
		check(t, os.WriteFile(filepath.Join(out, name), bad, 0600))
		run(out, full, frames, bad)
		check(t, os.WriteFile(filepath.Join(out, name), before, 0600))
	}
	if !bytes.Equal(run(out, full, frames[:90], nil), before) {
		t.Fatal("replaying the restored checkpoint changed its bytes")
	}
	extended := run(out, full, frames, nil)
	if !bytes.Equal(extended, run(makeDir(), full, frames, nil)) || bytes.Equal(extended, before) {
		t.Fatal("holiday extension differs from clean replay")
	}
	run(out, full, frames[:90], extended)
}
