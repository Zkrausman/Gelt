//go:build linux

package shadow_e2e

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"gelt/internal/etfshadow"
	"gelt/internal/money"
	"gelt/internal/shadowfleet"
)

type chaosCLI struct {
	ctx                  context.Context
	bin, driver, scratch string
	fixedClock           bool
}

// Run the standalone binary except where the operator requires an exact
// wall clock. The existing compiled driver calls main at July 5, 01:00 UTC.
func (c chaosCLI) run(t *testing.T, refusal string, args ...string) []byte {
	t.Helper()
	bin := c.bin
	env := []string{"TZ=UTC", "GOMAXPROCS=2", "TMPDIR=" + c.scratch}
	if args[1] == "eval-barbell-lifecycle" || c.fixedClock {
		bin = c.driver
		args = append([]string{"-test.run=^TestClosedLoopDigestDriver$", "--"}, args...)
		env = append(env, "GELT_DIGEST_TEST_CHILD=1", "GORACE=atexit_sleep_ms=0")
	}
	cmd := exec.CommandContext(c.ctx, bin, args...) // #nosec G204 -- private offline builds, synthetic fixtures
	cmd.Env, cmd.Dir = env, c.scratch
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	raw, err := cmd.Output()
	check(t, c.ctx.Err())
	if refusal == "" {
		if err != nil || stderr.Len() != 0 || !json.Valid(raw) {
			t.Fatalf("%v: %v stderr=%s stdout=%s", args, err, &stderr, raw)
		}
		return raw
	}
	var log struct{ Msg, Error string }
	if err == nil || cmd.ProcessState == nil || cmd.ProcessState.ExitCode() != 1 || len(raw) != 0 ||
		json.Unmarshal(stderr.Bytes(), &log) != nil || log.Msg != "offline operator stopped" || log.Error != refusal {
		t.Fatalf("expected refusal %q for %v: %v stdout=%s stderr=%s", refusal, args, err, raw, &stderr)
	}
	return nil
}

func chaosFile(t *testing.T, path string, want []byte) {
	t.Helper()
	info, err := os.Lstat(path)
	check(t, err)
	require(t, info.Mode() == 0600, "unsafe publication", path, info.Mode())
	got, err := os.ReadFile(filepath.Clean(path))
	check(t, err)
	require(t, bytes.Equal(got, want), "unexpected publication", path)
}

type chaosBook struct{ selector, stem, strategy string }

var chaosBooks = []chaosBook{
	{"lowvol", "barbell", "barbell500-volcap-lowvol"},
	{"120d", "barbell.120d", "barbell500-120d-volcap"},
	{"120d-signedvar", "barbell.120d.signedvar", "barbell500-120d-signedvar"},
	{"120d-conjunction", "barbell.120d.conjunction", "barbell500-120d-signedvar-volcap"},
}

type chaosPair struct {
	chaosCLI
	chaosBook
	etf, crypto, out string
}

func (c chaosCLI) pair(t *testing.T, b chaosBook, etf etfshadow.Tape, frames []shadowfleet.CoinbaseFrame) chaosPair {
	t.Helper()
	dir := matrixDir(t)
	return chaosPair{c, b, matrixWrite(t, dir, "etf.json", matrixJSON(t, etf)), matrixWrite(t, dir, "crypto.json", matrixJSON(t, frames)), matrixDir(t)}
}

func (p chaosPair) args(op, dir string) []string {
	return []string{"-op", op, dir, p.out, "-strategy", p.selector, "-crypto-tape", p.crypto, "-etf-tape", p.etf}
}

func (p chaosPair) forward(inverse bool) []string {
	args := append(p.args("simulate-barbell-forward", "-out"), "-json")
	if inverse {
		args = append(args, "-invvol")
	}
	return args
}

func (p chaosPair) path(inverse bool) string {
	stem := p.stem
	if inverse {
		stem += ".invvol"
	}
	return filepath.Join(p.out, stem+".forward.json")
}

type chaosReceipt struct {
	State, Equity, Mode, Strategy, Status string
	Trips                                 int    `json:"breaker_trips"`
	Held                                  string `json:"crypto_held"`
	Fund                                  string `json:"etf_held"`
	CryptoCap                             string `json:"crypto_cap"`
	ETFCap                                string `json:"etf_cap"`
	DD                                    string `json:"max_dd_pct"`
	Reserve                               string `json:"reserve_cash"`
	Episodes                              []struct {
		Peak   json.RawMessage `json:"peak_equity"`
		Trough json.RawMessage `json:"trough_equity"`
		Depth  json.RawMessage `json:"drawdown_pct"`
	} `json:"drawdown_episodes"`
}

func (p chaosPair) publish(t *testing.T, inverse bool) (chaosReceipt, []byte) {
	t.Helper()
	raw := bytes.TrimSuffix(p.run(t, "", p.forward(inverse)...), []byte("\n"))
	chaosFile(t, p.path(inverse), raw)
	checkMatrixLocks(t, raw)
	var r chaosReceipt
	check(t, json.Unmarshal(raw, &r))
	mode := "fixed"
	if inverse {
		mode = "invvol"
	}
	strategy := p.strategy + "-" + mode
	if p.selector == "lowvol" && !inverse {
		strategy = p.strategy
	}
	require(t, r.Mode == mode && r.Strategy == strategy && r.Status == "NOT_QUALIFIED" && r.Reserve == "50.00", "book identity", string(raw))
	return r, raw
}

func chaosTapes(t *testing.T, end time.Time, n int) (etfshadow.Tape, []shadowfleet.CoinbaseFrame) {
	t.Helper()
	dates, err := etfshadow.Sessions(end)
	check(t, err)
	// Short restart and parser probes only need a common warmup suffix.
	// Use the same start across the stale and up-to-date snapshots.
	if n == 6 {
		for dates[0].Before(time.Date(2025, 6, 23, 0, 0, 0, 0, time.UTC)) {
			dates = dates[1:]
		}
	}
	etf := etfshadow.Tape{Calendar: etfshadow.Calendar, AsOf: end, Tier3Locked: true, Route: etfshadow.Route, Bars: map[string][]etfshadow.Bar{}}
	for _, s := range etfshadow.Symbols() {
		for _, date := range dates {
			etf.Bars[s] = append(etf.Bars[s], etfshadow.Bar{At: date, Open: money.Int(100), Close: money.Int(100)})
		}
	}
	frames := forwardFrames734(end.AddDate(0, 0, -1))[96-n:]
	for i, f := range frames {
		b := &f.Bars[0]
		b.O, b.L, b.H, b.C = "225", "1", "500", fmt.Sprint(100+i)
	}
	return etf, frames
}

func chaosSHA(raw []byte) string { return fmt.Sprintf("%x", sha256.Sum256(raw)) }

func (p chaosPair) demotion(t *testing.T, receipts [2][]byte) {
	t.Helper()
	path := filepath.Join(matrixDir(t), "audit.json")
	args := append(p.args("eval-barbell-lifecycle", "-receipts"), "-out", path)
	raw := p.run(t, "", args...)
	chaosFile(t, path, raw)
	checkMatrixLocks(t, raw)
	var audit struct {
		Qualification string
		Books         []json.RawMessage
	}
	check(t, json.Unmarshal(raw, &audit))
	require(t, audit.Qualification == "NOT_QUALIFIED" && len(audit.Books) == 2, string(raw))
	for i, row := range audit.Books {
		checkMatrixLocks(t, row)
		var b struct {
			Mode, State, Action, Qualification string
			Verified                           bool
			Digest                             string `json:"receipt_sha256"`
			Transitions                        []struct{ Date, Reason, To string }
		}
		check(t, json.Unmarshal(row, &b))
		require(t, b.Digest == chaosSHA(receipts[i]) && b.Verified && b.Mode == []string{"fixed", "invvol"}[i] &&
			b.Qualification == "NOT_QUALIFIED" && b.State == "DEMOTED" && b.Action == "DEMOTED_TO_SHADOW" && len(b.Transitions) > 0, string(row))
		last := b.Transitions[len(b.Transitions)-1]
		require(t, last.Date == "2025-07-03" && last.Reason == "HARD_BREAKER" && last.To == "DEMOTED", string(row))
	}
}
