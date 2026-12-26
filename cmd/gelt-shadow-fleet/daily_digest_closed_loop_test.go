//go:build linux

package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"gelt/internal/money"
	"gelt/internal/options"
)

// The compiled shadow_e2e child uses real main dispatch and a virtual UTC
// clock. No clock override or test transport exists in the production CLI.
func TestClosedLoopDigestDriver(t *testing.T) {
	if os.Getenv("GELT_DIGEST_TEST_CHILD") != "1" {
		return
	}
	if len(os.Args) < 5 || os.Args[2] != "--" || os.Args[3] != "-op" ||
		!slices.Contains([]string{barbellForwardOp, barbellLifecycleOp, optionsAuditOp, optionsCompareOp, "daily-digest"}, os.Args[4]) {
		t.Fatal("expected one offline digest-chain operation")
	}
	http.DefaultTransport = collectTransport(func(*http.Request) (*http.Response, error) {
		panic("unexpected HTTP call in the offline chain")
	})
	os.Args = append([]string{"gelt-shadow-fleet"}, os.Args[3:]...)
	synctest.Test(t, func(t *testing.T) {
		at := time.Date(2025, 7, 5, 1, 0, 0, 0, time.UTC)
		<-time.After(time.Until(at))
		if !time.Now().Equal(at) {
			t.Fatal("unexpected fixture clock")
		}
		main()
	})
	if !t.Failed() {
		os.Exit(0)
	}
}

func receiptFixtures763(t *testing.T, verified bool) (string, []string, time.Time) {
	t.Helper()
	args, now := lifecyclePair(t, true)
	root := args[2]
	files := collectorScratch(t)
	life, audit, compare := filepath.Join(files, "life.json"), filepath.Join(files, "audit.json"), filepath.Join(files, "compare.json")
	if err := evalBarbellLifecycle(append(args, "-out", life), io.Discard, now); err != nil {
		t.Fatal(err)
	}
	flags, terms := compareFlags(t)
	auditArgs := []string{"-op", optionsAuditOp, "-dir", flags[2], "-out", audit}
	if verified {
		flags = append(flags, "-contract-terms-file", terms)
		auditArgs = append(auditArgs, "-contract-terms-file", terms)
	}
	if err := auditOptionsCorpus(auditArgs, io.Discard); err != nil {
		t.Fatal(err)
	}
	if err := compareOptionsStrategies(append(flags, "-out", compare), io.Discard); err != nil {
		t.Fatal(err)
	}
	return root, []string{"-barbell-lifecycle-file", life, "-options-audit-file", audit, "-options-compare-file", compare}, now
}

func digest763(t *testing.T, root string, now time.Time, flags ...string) morningDigest {
	t.Helper()
	var buf bytes.Buffer
	var d morningDigest
	if err := dailyDigest(append([]string{"-op", "daily-digest", "-shadow-root", root}, flags...), &buf, now); err != nil {
		t.Fatal(err)
	}
	if json.Unmarshal(buf.Bytes(), &d) != nil || !d.Tier3Locked || d.Route != "ROUTE_SHADOW_ONLY" || d.Unlock != "2500.00" ||
		len(d.Qualification) != 4 || strings.Contains(buf.String(), root) || strings.Contains(buf.String(), "SPY250221") || strings.Contains(buf.String(), "receipt_sha256") ||
		strings.Contains(buf.String(), "crypto_tape_sha256") || strings.Contains(buf.String(), `"snapshot":`) {
		t.Fatal(buf.String())
	}
	return d
}

func TestClosedLoopReceiptIsolation(t *testing.T) {
	root, flags, now := receiptFixtures763(t, true)
	good := digest763(t, root, now, flags...)
	if good.Lifecycle.Status != "NOT_QUALIFIED" || good.Audit.Status != "NOT_QUALIFIED" || good.Comparison.Status != "NOT_QUALIFIED" ||
		len(good.Lifecycle.Books) != 2 || good.Lifecycle.Books[0].State != "DEMOTED" || good.Audit.Aggregate == nil || good.Audit.Aggregate.Quotes != 4 ||
		len(good.Comparison.Stress) != 3 || good.Comparison.Stress[2].Credit == nil || good.Comparison.Stress[2].Credit.FinalEquity != money.MustParse("227.2") {
		t.Fatal(good)
	}
	var md bytes.Buffer
	if err := dailyDigest(append([]string{"-op", "daily-digest", "-shadow-root", root, "-format", "md"}, flags...), &md, now); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"fixed DEMOTED", "invvol DEMOTED", "2 captures", "3× fees", "debit $227.2 / credit $227.2"} {
		if !strings.Contains(md.String(), want) {
			t.Fatal(md.String())
		}
	}
	missing := digest763(t, root, now)
	if missing.Lifecycle.Status != "UNAVAILABLE" || missing.Audit.Status != "UNAVAILABLE" || missing.Comparison.Status != "UNAVAILABLE" {
		t.Fatal(missing)
	}
	if got := digest763(t, root, now.AddDate(0, 0, 1), flags...); got.Lifecycle.Status != "UNAVAILABLE" || got.Audit.Status != good.Audit.Status || got.Comparison.Status != good.Comparison.Status {
		t.Fatal(got)
	}
	for i := 0; i < 3; i++ {
		t.Run(flags[2*i], func(t *testing.T) {
			expected := good
			switch i {
			case 0:
				expected.Lifecycle = missing.Lifecycle
			case 1:
				expected.Audit = missing.Audit
			case 2:
				expected.Comparison = missing.Comparison
			}
			refuse := func(path string) {
				t.Helper()
				a := slices.Clone(flags)
				a[2*i+1] = path
				got := digest763(t, root, now, a...)
				if !bytes.Equal(forwardJSON(t, got), forwardJSON(t, expected)) {
					t.Fatal("refusal affected wrong section", path, got)
				}
			}
			raw, err := os.ReadFile(filepath.Clean(flags[2*i+1]))
			if err != nil {
				t.Fatal(err)
			}
			dir := collectorScratch(t)
			path := filepath.Join(dir, "input.json")
			refuse(path)
			refuse("relative.json")
			refuse(filepath.Join(dir, "absent") + "/../input.json")
			for _, bad := range [][]byte{nil, raw[:len(raw)-1], append(bytes.Clone(raw), '\n'), bytes.Repeat([]byte(" "), forwardLimit+1),
				bytes.Replace(raw, []byte(`"tier3_locked":true`), []byte(`"tier3_locked":true,"tier3_locked":true`), 1),
				bytes.Replace(raw, []byte("ROUTE_SHADOW_ONLY"), []byte("ROUTE_PAPER"), 1),
				bytes.Replace(raw, []byte("NOT_QUALIFIED"), []byte("QUALIFIED"), 1),
				bytes.Replace(raw, []byte("{"), []byte(`{"extra":1,`), 1)} {
				refuse(digestFixture(t, dir, "input.json", bad))
			}
			digestFixture(t, dir, "input.json", raw)
			if err := os.Chmod(path, 0400); err != nil {
				t.Fatal(err)
			}
			refuse(path)
			if err := os.Chmod(path, 0600); err != nil {
				t.Fatal(err)
			}
			alias := filepath.Join(collectorScratch(t), "alias")
			if err := os.Symlink(path, alias); err != nil {
				t.Fatal(err)
			}
			refuse(alias)
			if err := os.Symlink(dir, alias+"Dir"); err != nil {
				t.Fatal(err)
			}
			refuse(filepath.Join(alias+"Dir", "input.json"))
			info, err := os.Stat(dir)
			if err != nil {
				t.Fatal(err)
			}
			if err := os.Chmod(dir, info.Mode().Perm()&^0200); err != nil {
				t.Fatal(err)
			}
			refuse(path)
			if err := os.Chmod(dir, info.Mode().Perm()); err != nil {
				t.Fatal(err)
			}
			if err := os.Link(path, path+".copy"); err != nil {
				t.Fatal(err)
			}
			refuse(path)
		})
	}
	if err := dailyDigest(append([]string{"-op", "daily-digest", "-shadow-root", root}, slices.Concat(flags, flags[:2])...), io.Discard, now); err == nil {
		t.Fatal("duplicate flag accepted")
	}
}

func TestClosedLoopMultiRootPercentiles(t *testing.T) {
	const stamp = "2025-02-06T00:00:00Z"
	root, dir := collectorScratch(t), privateReplayDir(t)
	for _, ask := range []string{"1", "2"} {
		record := chainRecord{"2025-02-06", "indicative", []chainQuote{
			{"QQQ250221C00100000", "1", ask, stamp}, {"QQQ250221C00105000", "1", ask, stamp},
			{"SPY250221C00100000", "1", ask, stamp}, {"SPY250221C00105000", "1", ask, stamp},
		}}
		raw := forwardJSON(t, record)
		input := privateReplayDir(t)
		digestFixture(t, input, fmt.Sprintf("%x.json", sha256.Sum256(raw)), raw)
		var out bytes.Buffer
		if err := auditOptionsCorpus([]string{"-op", optionsAuditOp, "-dir", input}, &out); err != nil {
			t.Fatal(err)
		}
		check := func(data []byte, want string) {
			t.Helper()
			path := digestFixture(t, dir, "audit.json", data)
			got := digest763(t, root, time.Date(2025, 2, 7, 0, 0, 0, 0, time.UTC), "-options-audit-file", path)
			if got.Audit.Status != want {
				t.Errorf("ask %s: got %s, want %s for %s", ask, got.Audit.Status, want, data)
			}
		}
		check(out.Bytes(), "NOT_QUALIFIED")
		var audit options.CorpusAudit
		if err := json.Unmarshal(out.Bytes(), &audit); err != nil {
			t.Fatal(err)
		}
		if ask == "1" {
			audit.Aggregate.P90SpreadBPS = new(money.Int(9999))
		} else {
			audit.Aggregate.MedianSpreadBPS = new(money.Int(0))
		}
		check(append(forwardJSON(t, audit), '\n'), "UNAVAILABLE")
	}
}

func TestClosedLoopSemanticRefusals(t *testing.T) {
	root, flags, now := receiptFixtures763(t, true)
	raw := func(i int) []byte {
		data, err := os.ReadFile(filepath.Clean(flags[i]))
		if err != nil {
			t.Fatal(err)
		}
		return data
	}
	replace := func(index int, report any) morningDigest {
		path := digestFixture(t, collectorScratch(t), "edited.json", append(forwardJSON(t, report), '\n'))
		return digest763(t, root, now, flags[index-1], path)
	}
	for _, edit := range []func(*barbellAudit){
		func(r *barbellAudit) { r.Books[0].Verified = false },
		func(r *barbellAudit) { r.Books[1].Tier3Locked = false },
		func(r *barbellAudit) { r.Books[0].ReceiptSHA = strings.Repeat("e", 64) },
		func(r *barbellAudit) { r.Books[0].Transitions[0].Reason = "PEAK_RECOVERED" },
		func(r *barbellAudit) { r.Books[0].Transitions = nil },
		func(r *barbellAudit) { r.Books[1].Action = "PROMOTE" },
		func(r *barbellAudit) { r.Books[1].Mode = "fixed" },
	} {
		var r barbellAudit
		if err := json.Unmarshal(raw(1), &r); err != nil {
			t.Fatal(err)
		}
		edit(&r)
		if replace(1, r).Lifecycle.Status != "UNAVAILABLE" {
			t.Fatal(r)
		}
	}
	for _, edit := range []func(*options.CorpusAudit){
		func(r *options.CorpusAudit) { r.Roots["SPY"] = nil },
		func(r *options.CorpusAudit) { r.Aggregate.Quotes++ },
		func(r *options.CorpusAudit) { r.Aggregate.EligibleCreditPairs++ },
		func(r *options.CorpusAudit) { r.OptionsLiveUnlockUSD = "0.00" },
		func(r *options.CorpusAudit) { r.Aggregate.MedianSpreadBPS = nil },
		func(r *options.CorpusAudit) { r.Aggregate.MedianSpreadBPS = new(money.Int(1)) },
		func(r *options.CorpusAudit) { r.Roots["QQQ"].RejectedZero = -1 },
		func(r *options.CorpusAudit) { r.ContractTermsStatus = "UNVERIFIED_CONTRACT_TERMS" },
	} {
		var r options.CorpusAudit
		if err := json.Unmarshal(raw(3), &r); err != nil {
			t.Fatal(err)
		}
		edit(&r)
		if replace(3, r).Audit.Status != "UNAVAILABLE" {
			t.Fatal(r)
		}
	}
	for _, edit := range []func(*options.StrategyComparison){
		func(r *options.StrategyComparison) { r.FeeStress[1].Fee = r.FeeStress[0].Fee },
		func(r *options.StrategyComparison) { r.FeeStress[2].Credit = nil },
		func(r *options.StrategyComparison) { r.FeeStress[0].Debit.FinalEquity = money.Int(251) },
		func(r *options.StrategyComparison) { r.FeeStress[0].Debit.Cycles["SPY"] = 2 },
		func(r *options.StrategyComparison) { r.FeeStress[0].Credit.Fees = money.Int(0) },
		func(r *options.StrategyComparison) { r.Observations[1] = r.Observations[0] },
		func(r *options.StrategyComparison) { r.ContractTermsStatus = "UNVERIFIED_CONTRACT_TERMS" },
		func(r *options.StrategyComparison) { r.Feed = "opra" },
	} {
		var r options.StrategyComparison
		if err := json.Unmarshal(raw(5), &r); err != nil {
			t.Fatal(err)
		}
		edit(&r)
		if replace(5, r).Comparison.Status != "UNAVAILABLE" {
			t.Fatal(r)
		}
	}
	root, flags, now = receiptFixtures763(t, false)
	d := digest763(t, root, now, flags...)
	if d.Audit.Terms != "UNVERIFIED_CONTRACT_TERMS" || d.Audit.Aggregate.EligibleCreditPairs != 0 ||
		d.Comparison.Terms != d.Audit.Terms || len(d.Comparison.Stress) != 3 || d.Comparison.Stress[0].Credit != nil {
		t.Fatal(d)
	}
}
