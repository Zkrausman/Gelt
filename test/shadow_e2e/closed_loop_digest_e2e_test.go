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
	"runtime/debug"
	"slices"
	"testing"
	"time"

	"gelt/internal/money"
	optionbook "gelt/internal/options"
)

func TestClosedLoopDigestCLI(t *testing.T) {
	t.Setenv("GOTMPDIR", "/tmp")
	scratch := matrixDir(t)
	// Build once outside the shared execution deadline. optionsDriver
	// propagates -race and disables module downloads. Each child executes
	// main with a fixed virtual clock and a rejecting HTTP transport.
	bin := optionsDriver(t, scratch)
	info, ok := debug.ReadBuildInfo()
	require(t, ok, "missing build settings")
	race := slices.Contains(info.Settings, debug.BuildSetting{Key: "-race", Value: "true"})
	budget := 5 * time.Second
	if race {
		budget = 15 * time.Second
	}
	start := time.Now()
	ctx, cancel := context.WithDeadline(t.Context(), start.Add(budget))
	defer cancel()
	run := func(args ...string) []byte {
		t.Helper()
		cmd := exec.CommandContext(ctx, bin, append([]string{"-test.run=^TestClosedLoopDigestDriver$", "--"}, args...)...) // #nosec G204 -- compiled test driver and synthetic arguments
		cmd.Dir = scratch
		cmd.Env = []string{"GELT_DIGEST_TEST_CHILD=1", "TMPDIR=" + scratch, "GOMAXPROCS=2", "TZ=UTC"}
		var stderr bytes.Buffer
		cmd.Stderr = &stderr
		out, err := cmd.Output()
		if err != nil || stderr.Len() != 0 || ctx.Err() != nil {
			t.Fatalf("%s %v %v %s", args[1], err, ctx.Err(), stderr.Bytes())
		}
		checkMatrixLocks(t, out)
		return out
	}
	input, root, series := matrixDir(t), matrixDir(t), matrixDir(t)
	books := filepath.Join(root, "barbell-forward")
	check(t, os.Mkdir(books, 0700))
	holiday := time.Date(2025, 7, 4, 0, 0, 0, 0, time.UTC)
	tape := matrixForward(t)
	tape.AsOf = holiday
	for symbol, rows := range tape.Bars {
		tape.Bars[symbol] = rows[34:125]
	}
	frames := forwardFrames734(holiday)
	crash := &frames[94].Bars[0]
	crash.O, crash.H, crash.L, crash.C = "10", "10", "10", "10"
	etf := matrixWrite(t, input, "etf.json", matrixJSON(t, tape))
	crypto := matrixWrite(t, input, "daily.json", matrixJSON(t, frames))
	tapes := []string{"-etf-tape", etf, "-crypto-tape", crypto}
	type book struct {
		Equity string `json:"equity"`
		MaxDD  string `json:"max_dd_pct"`
		State  string `json:"state"`
	}
	var forward [2]book
	for i := range 2 {
		args := append([]string{"-op", "simulate-barbell-forward", "-json", "-out", books}, tapes...)
		if i == 1 {
			args = append(args, "-invvol")
		}
		check(t, json.Unmarshal(run(args...), &forward[i]))
		require(t, forward[i].State == "breaker_halted", "missing positive breaker control", forward[i])
	}
	// Two consecutive sessions and fully attested synthetic SPY contracts.
	for _, day := range []string{"2025-02-06", "2025-02-07"} {
		raw := fmt.Appendf(nil, `{"utc_date":"%[1]s","feed":"indicative","quotes":[{"symbol":"SPY250221C00100000","bid":"1","ask":"1.05","timestamp":"%[1]sT00:00:00Z"},{"symbol":"SPY250221C00101000","bid":"0.6","ask":"0.7","timestamp":"%[1]sT00:00:00Z"}]}`, day)
		matrixWrite(t, series, fmt.Sprintf("%x.json", sha256.Sum256(raw)), raw)
	}
	const term = `{"multiplier":"100","deliverable_shares":"100","adjusted":false}`
	terms := matrixWrite(t, input, "terms.json", []byte(`{"SPY250221C00100000":`+term+`,"SPY250221C00101000":`+term+`}`))
	publish := func(op, name string, args ...string) (string, []byte) {
		t.Helper()
		path := filepath.Join(root, name)
		raw := run(append([]string{"-op", op, "-out", path}, args...)...)
		info, err := os.Lstat(path)
		check(t, err)
		data, err := os.ReadFile(filepath.Clean(path))
		check(t, err)
		require(t, info.Mode() == 0600 && bytes.Equal(data, raw), "private publication mismatch", op)
		return path, raw
	}
	life, lraw := publish("eval-barbell-lifecycle", "lifecycle.json", append([]string{"-receipts", books}, tapes...)...)
	common := []string{"-dir", series, "-contract-terms-file", terms, "-close-dte", "14"}
	audit, araw := publish("audit-options-corpus", "audit.json", common...)
	compare, craw := publish("compare-options-strategies", "compare.json", append(common, "-root", "SPY", "-spot", "100", "-fee", "0.6500000000000001", "-cash", "250")...)
	var a optionbook.CorpusAudit
	var c optionbook.StrategyComparison
	check(t, json.Unmarshal(araw, &a))
	check(t, json.Unmarshal(craw, &c))
	args := []string{"-op", "daily-digest", "-shadow-root", root, "-barbell-lifecycle-file", life, "-options-audit-file", audit, "-options-compare-file", compare}
	digest := func() []byte {
		t.Helper()
		before := digestTree714(t, root)
		data := run(args...)
		require(t, digestTree714(t, root) == before, "digest modified receipts")
		check(t, inspectDisplay(data))
		return data
	}
	type summary struct {
		Barbell   []book `json:"barbell_forward"`
		Lifecycle struct {
			Status string
			Books  []struct{ Mode, State, Action string }
		} `json:"barbell_lifecycle"`
		Audit struct {
			Status    string
			Aggregate struct {
				Captures, Quotes int
				Debit            int    `json:"eligible_debit_pairs"`
				Credit           int    `json:"eligible_credit_pairs"`
				Median           string `json:"median_spread_drag_bps"`
				P90              string `json:"p90_spread_drag_bps"`
			}
		} `json:"options_audit"`
		Compare struct {
			Status string
			Stress []optionbook.FeeComparison `json:"fee_stress"`
		} `json:"options_compare"`
		Unlock        string `json:"options_live_unlock_usd"`
		Qualification []struct{ Status string }
	}
	var d summary
	raw := digest()
	check(t, json.Unmarshal(raw, &d))
	require(t, d.Unlock == "2500.00" && len(d.Qualification) == 4 && slices.Equal(d.Barbell, forward[:]) &&
		d.Lifecycle.Status == "NOT_QUALIFIED" && len(d.Lifecycle.Books) == 2 && d.Audit.Status == "NOT_QUALIFIED" &&
		d.Compare.Status == "NOT_QUALIFIED", "wrong digest", string(raw))
	for _, pin := range d.Qualification {
		require(t, pin.Status == "NOT_QUALIFIED", "qualification changed")
	}
	for i, b := range d.Lifecycle.Books {
		require(t, b.Mode == []string{"fixed", "invvol"}[i] && b.State == "DEMOTED" && b.Action == "DEMOTED_TO_SHADOW", "incorrect lifecycle", b)
	}
	s := d.Audit.Aggregate
	require(t, s.Captures == 2 && s.Quotes == 4 && s.Debit == 1 && s.Credit == 1 && s.Debit == a.Aggregate.EligibleDebitPairs &&
		s.Credit == a.Aggregate.EligibleCreditPairs && s.Median == a.Aggregate.MedianSpreadBPS.Fixed(2) && s.P90 == a.Aggregate.P90SpreadBPS.Fixed(2), "incorrect audit", s)
	require(t, len(d.Compare.Stress) == 3 && bytes.Equal(matrixJSON(t, d.Compare.Stress), matrixJSON(t, c.FeeStress)), "fee grid mismatch")
	for i, row := range d.Compare.Stress {
		fees := money.MustParse("0.6500000000000001").Mul(money.Int(int64(4 * (i + 1))))
		want := money.Int(235).Sub(fees)
		require(t, row.Credit != nil && row.Credit.Fees == fees && row.Debit.Fees == fees &&
			row.Debit.FinalEquity == want && row.Credit.FinalEquity == want, "inexact natural fill", row)
	}
	// Keep the JSON canonical while violating one invariant per source.
	for path, pair := range map[string][2][]byte{
		life:    {lraw, bytes.Replace(lraw, []byte(`"verified":true`), []byte(`"verified":false`), 1)},
		audit:   {araw, bytes.Replace(araw, []byte("2500.00"), []byte("0.00"), 1)},
		compare: {craw, bytes.Replace(craw, []byte(`"fee_multiplier":2`), []byte(`"fee_multiplier":4`), 1)},
	} {
		require(t, !bytes.Equal(pair[0], pair[1]) && json.Valid(pair[1]), "ineffective tamper control")
		matrixWrite(t, root, filepath.Base(path), pair[1])
	}
	bad := digest()
	for _, path := range []string{life, audit, compare} {
		check(t, os.Remove(path))
	}
	require(t, bytes.Equal(bad, digest()), "missing and tampered receipts disagree")
	var fields map[string]json.RawMessage
	check(t, json.Unmarshal(bad, &fields))
	for _, key := range []string{"barbell_lifecycle", "options_audit", "options_compare"} {
		require(t, string(fields[key]) == `{"status":"UNAVAILABLE"}`, "stale details survived refusal", key, string(bad))
	}
	elapsed := time.Since(start)
	t.Logf("compiled closed loop %s, race=%t, budget=%s", elapsed, race, budget)
	require(t, elapsed < budget, "closed-loop CLI budget exceeded", elapsed)
}
