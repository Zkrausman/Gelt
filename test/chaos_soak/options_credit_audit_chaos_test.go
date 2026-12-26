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
	"testing"
	"time"

	"gelt/internal/money"
	"gelt/internal/options"
)

func private757(t *testing.T) string {
	t.Helper()
	dir, err := os.MkdirTemp(t.TempDir(), "private-")
	check(t, err)
	return dir
}

func cli757(t *testing.T, bin string, success bool, args ...string) []byte {
	t.Helper()
	cmd := exec.CommandContext(t.Context(), bin, args...) // #nosec G204 -- locally built CLI and synthetic paths
	cmd.Env = []string{"TZ=UTC", "GOMAXPROCS=2"}
	out, err := cmd.Output()
	if success {
		check(t, err)
		if !json.Valid(out) {
			t.Fatal("missing JSON receipt")
		}
	} else {
		var exit *exec.ExitError
		if !errors.As(err, &exit) || exit.ExitCode() != 1 || len(out) != 0 {
			t.Fatalf("expected refusal, got %v %q", err, out)
		}
	}
	return out
}

// Rehash after each mutation so malformed quotes reach the parser.
func snapshot757(t *testing.T, day int, quotes ...portfolioQuote) options.Snapshot {
	t.Helper()
	at := time.Date(2025, 2, day, 0, 0, 0, 0, time.UTC)
	for i := range quotes {
		if quotes[i].Timestamp == "" {
			quotes[i].Timestamp = at.Format(time.RFC3339)
		}
	}
	data := encode663(t, struct {
		Date   string           `json:"utc_date"`
		Feed   string           `json:"feed"`
		Quotes []portfolioQuote `json:"quotes"`
	}{at.Format(time.DateOnly), "indicative", quotes})
	return options.Snapshot{Name: fmt.Sprintf("%x.json", sha256.Sum256(data)), At: at, Data: data}
}

const standard757 = `{"multiplier":"100","deliverable_shares":"100","adjusted":false}`

func TestReceiptChaos757(t *testing.T) {
	bin := forwardBinary742(t)
	t.Run("credit restart", func(t *testing.T) { creditRestart757(t, bin) })
	t.Run("audit faults", func(t *testing.T) { auditFaults757(t, bin) })
	t.Run("Cobalt episodes", func(t *testing.T) { episodeChaos757(t, bin) })
}

func creditRestart757(t *testing.T, bin string) {
	dir := private757(t)
	path := filepath.Join(private757(t), "terms.json")
	terms := map[string]json.RawMessage{}
	day := func(date int, bid, ask string) options.Snapshot {
		prefix := "SPY250221C0010"
		if date > 7 {
			prefix = "SPY250228C0010"
		}
		short, wing := prefix+"0000", prefix+"1000"
		terms[short], terms[wing] = json.RawMessage(standard757), json.RawMessage(standard757)
		return snapshot757(t, date, portfolioQuote{short, bid, ask, ""}, portfolioQuote{wing, "0.6", "0.7", ""})
	}
	tape := []options.Snapshot{
		day(6, "1", "1.05"), day(7, "0.65", "0.70"), day(8, "1", "1.05"),
		day(9, "1", "1.05"), day(10, "1.55", "1.70"), day(11, "0.65", "0.70"),
	}
	rawTerms := encode663(t, terms)
	check(t, os.WriteFile(path, rawTerms, 0600))
	for _, s := range tape {
		check(t, os.WriteFile(filepath.Join(dir, s.Name), s.Data, 0600))
	}
	args := []string{"-op", "replay-options-snapshots", "-dir", dir, "-kind=credit", "-rolling",
		"-root=SPY", "-spot=100", "-cash=102.60", "-fee=0.65", "-close-dte=14", "-contract-terms-file", path}
	control := cli757(t, bin, true, args...)
	var good options.RollingCreditPortfolioReplay
	check(t, json.Unmarshal(control, &good))
	if !good.Tier3Locked || good.Route != "ROUTE_SHADOW_ONLY" || good.Status != "NOT_QUALIFIED" ||
		good.Cycles["SPY"] != 2 || len(good.Marks) != 6 || len(good.Marks[2].Positions) != 0 ||
		good.Marks[5].Cash != money.MustParse("137.4") || good.Marks[5].Fees != money.MustParse("5.2") {
		t.Fatal(string(control))
	}
	// A torn capture at either entry, either exit or the cooldown must
	// fail without a partial receipt. Restart from restored bytes only.
	for _, s := range tape {
		name := filepath.Join(dir, s.Name)
		check(t, os.Truncate(name, int64(len(s.Data)/2)))
		cli757(t, bin, false, args...)
		check(t, os.WriteFile(name, s.Data, 0600))
		if !bytes.Equal(cli757(t, bin, true, args...), control) {
			t.Fatal("restart changed rolling receipt", s.Name)
		}
	}
	// A $110 mark is legal on day 10. It cannot settle a $100-wide
	// obligation on day 11. Check the last verified ledger as well as CLI.
	bad := day(11, "1.55", "1.70")
	last := tape[5]
	check(t, os.Remove(filepath.Join(dir, last.Name)))
	check(t, os.WriteFile(filepath.Join(dir, bad.Name), bad.Data, 0600))
	cli757(t, bin, false, args...)
	parsed, err := options.ParseContractTerms(rawTerms)
	check(t, err)
	tape[5] = bad
	got, err := parsed.ReplayRollingCreditPortfolio(tape, map[string]money.Decimal{"SPY": money.Int(100)},
		[]string{"SPY"}, money.MustParse("102.6"), money.MustParse("0.65"), 14, 1)
	if err == nil || got.Cycles["SPY"] != 1 || !reflect.DeepEqual(got.Marks, good.Marks[:5]) {
		t.Fatal("failed exit changed committed history", err, got)
	}
	m := got.Marks[4]
	if len(m.Positions) != 1 || m.Positions[0].Book.NaturalClose != money.Int(110) ||
		m.Positions[0].Book.Remaining != 1 || m.GrossWidthCollateral != money.MustParse("102.6") ||
		m.FreeCash != money.MustParse("17.4") || m.NetRisk != money.MustParse("72.6") {
		t.Fatal("lost collateral", m)
	}
	check(t, os.Remove(filepath.Join(dir, bad.Name)))
	check(t, os.WriteFile(filepath.Join(dir, last.Name), last.Data, 0600))
	if !bytes.Equal(cli757(t, bin, true, args...), control) {
		t.Fatal("restart after refused exit changed the receipt")
	}
}

func auditFaults757(t *testing.T, bin string) {
	dir, out := private757(t), private757(t)
	path := filepath.Join(out, "audit.json")
	terms := filepath.Join(private757(t), "terms.json")
	const short, wing = "SPY250221C00100000", "SPY250221C00101000"
	makeDay := func(stamp string) options.Snapshot {
		return snapshot757(t, 6, portfolioQuote{"IBIT250221C00040000", "0", "1", ""},
			portfolioQuote{"IBIT250221C00041000", "2", "1", ""},
			portfolioQuote{"QQQ250221C00100000", "1", "1.1", stamp},
			portfolioQuote{short, "1", "1.05", ""}, portfolioQuote{wing, "0.6", "0.7", ""})
	}
	good := makeDay("2025-02-05T19:00:00Z")
	capture := filepath.Join(dir, good.Name)
	check(t, os.WriteFile(capture, good.Data, 0600))
	args := []string{"-op", "audit-options-corpus", "-dir", dir, "-out", path}
	run := func(verified int, extra ...string) []byte {
		t.Helper()
		raw := cli757(t, bin, true, append(args, extra...)...)
		var r options.CorpusAudit
		check(t, json.Unmarshal(raw, &r))
		a := r.Aggregate
		if !bytes.Equal(raw, fixtureBytes(t, out, "audit.json")) || !r.Tier3Locked || r.Qualification != "NOT_QUALIFIED" ||
			a.Quotes != 5 || a.RejectedZero != 1 || a.RejectedCrossed != 1 || a.RejectedStale != 1 || r.Roots["QQQ"].RejectedStale != 1 ||
			a.DebitCandidates != 1 || a.CreditCandidates != 1 || a.EligibleDebitPairs != verified || a.EligibleCreditPairs != verified ||
			r.ContractTermsStatus != "UNVERIFIED_CONTRACT_TERMS" {
			t.Fatal(string(raw))
		}
		return raw
	}
	run(0)
	for _, adjusted := range []bool{true, false} {
		row := fmt.Sprintf(`{"multiplier":"100","deliverable_shares":"100","adjusted":%t}`, adjusted)
		check(t, os.WriteFile(terms, []byte(fmt.Sprintf(`{%q:%s,%q:%s}`, short, standard757, wing, row)), 0600))
		want := 1
		if adjusted {
			want = 0
		}
		run(want, "-contract-terms-file", terms)
	}
	prior := fixtureBytes(t, out, "audit.json")
	refuse := func() {
		t.Helper()
		cli757(t, bin, false, args...)
		if !bytes.Equal(prior, fixtureBytes(t, out, "audit.json")) {
			t.Fatal("bad audit overwrote prior receipt")
		}
	}
	// Remove the control first. A duplicate observation would otherwise
	// mask the timestamp failure before quote validation.
	backup := filepath.Join(private757(t), good.Name)
	check(t, os.Rename(capture, backup))
	for _, stamp := range []string{"2025-02-06T00:00:00.000000001Z", "bad-clock"} {
		s := makeDay(stamp)
		name := filepath.Join(dir, s.Name)
		check(t, os.WriteFile(name, s.Data, 0600))
		refuse()
		check(t, os.Remove(name))
	}
	check(t, os.Symlink(backup, capture))
	refuse()
	check(t, os.Remove(capture))
	check(t, os.Rename(backup, capture))
	check(t, os.Truncate(capture, (8<<20)+1))
	refuse()
	check(t, os.WriteFile(capture, bytes.Replace(good.Data, []byte("1.05"), []byte("1.06"), 1), 0600))
	refuse()
	check(t, os.WriteFile(capture, good.Data, 0600))
	if !bytes.Equal(run(1, "-contract-terms-file", terms), prior) {
		t.Fatal("restored audit did not reproduce the receipt")
	}
}
