package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"gelt/internal/barbell500"
	"gelt/internal/money"
)

func inventedTape(spot bool) barbell500.Tape {
	p := barbell500.Tape{Tier3Locked: true, Route: barbell500.Route, Source: "synthetic", Bars: map[string][][]string{}}
	start := time.Date(2020, 12, 28, 0, 0, 0, 0, time.UTC)
	symbols := []string{"GLD", "QQQ", "SMH", "SPY", "TLT", "XLE"}
	if spot {
		start = time.Date(2025, 7, 17, 0, 0, 0, 0, time.UTC)
		symbols = []string{"BTC/USD", "ETH/USD"}
	}
	last := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	for d := start; !d.After(last); d = d.AddDate(0, 0, 1) {
		if !spot && (d.Weekday() == time.Saturday || d.Weekday() == time.Sunday) {
			continue
		}
		p.Sessions = append(p.Sessions, d.Unix())
		for _, symbol := range symbols {
			open, closePrice := "100", "100"
			if symbol == "GLD" || symbol == "BTC/USD" {
				switch d.Format(time.DateOnly) {
				case "2026-06-30", "2026-07-02", "2026-07-09":
					closePrice = "110"
				case "2026-07-10":
					open = "70"
				case "2026-07-11":
					open = "150"
				case "2026-07-13":
					open = "140"
				case "2026-07-16":
					closePrice = "130" // new signals after recovery
				}
			}
			p.Bars[symbol] = append(p.Bars[symbol], []string{open, closePrice})
		}
	}
	return p
}

func TestQualifyBarbellCLI(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "private")
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	must(os.Mkdir(dir, 0700))
	root, err := os.OpenRoot(dir)
	must(err)
	defer func() { must(root.Close()) }()
	bin := filepath.Join(dir, "gelt-shadow-fleet")
	build := exec.CommandContext(t.Context(), "go", "build", "-p", "2", "-buildvcs=false", "-o", bin, "./cmd/gelt-shadow-fleet") // #nosec G204 -- fixed package, private test destination
	build.Dir = "../.."
	build.Env = append(os.Environ(), "GOPROXY=off", "GONOPROXY=none", "GOSUMDB=off", "GOTOOLCHAIN=local")
	if b, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build %v %s", err, b)
	}
	write := func(name string, raw []byte) string {
		t.Helper()
		must(root.WriteFile(name+".json", raw, 0600))
		return filepath.Join(dir, name+".json")
	}
	encode := func(v any) []byte { t.Helper(); b, err := json.Marshal(v); must(err); return b }
	manifest, err := os.ReadFile("manifests/candidates/qualification/barbell500-225-225.json")
	must(err)
	e, c := inventedTape(false), inventedTape(true)
	etf, crypto := encode(e), encode(c)
	args := []string{"-op", "qualify-barbell500-holdout", "-manifest", write("manifest", manifest), "-etf-tape", write("etf", etf), "-crypto-tape", write("crypto", crypto), "-out", filepath.Join(dir, "result.json")}
	call := func(a []string, success bool) []byte {
		t.Helper()
		cmd := exec.CommandContext(t.Context(), bin, a...) // #nosec G204 -- locally built test binary, invented private inputs
		cmd.Dir = dir
		cmd.Env = []string{"GOMAXPROCS=2"}
		var stdout, stderr bytes.Buffer
		cmd.Stdout, cmd.Stderr = &stdout, &stderr
		err := cmd.Run()
		if !success {
			if err == nil || stdout.Len() != 0 {
				t.Fatalf("accepted %v %s", a, stdout.String())
			}
			return nil
		}
		if err != nil || stderr.Len() != 0 {
			t.Fatalf("%v %s", err, stderr.String())
		}
		path := a[len(a)-1]
		b, err := os.ReadFile(path) // #nosec G304 -- test output below t.TempDir
		must(err)
		info, err := os.Lstat(path)
		must(err)
		if info.Mode() != 0600 || len(b) > 1<<20 || stdout.String() != fmt.Sprintf("{\"sha256\":\"%x\"}\n", sha256.Sum256(b)) {
			t.Fatal("receipt permissions, size or digest")
		}
		t.Log(stdout.String(), string(b))
		return b
	}
	for _, extra := range [][]string{{"-manifest", args[3]}, {"--op=qualify-barbell500-holdout"}, {"-out", args[9]}, {"-json=false"}, {"-enforce-breaker"}, {"--"}, {"positional"}, {"-stress", "2"}} {
		call(append(slices.Clone(args), extra...), false)
	}
	call(args[0:8], false)
	bad := slices.Clone(manifest)
	bad[len(bad)-1] = ' '
	write("manifest", bad)
	call(args, false)
	write("manifest", manifest)
	must(os.Chmod(args[3], 0644)) // #nosec G302 -- deliberate negative permission test
	call(args, false)
	must(os.Chmod(args[3], 0600))
	must(os.Symlink(args[3], filepath.Join(dir, "link.json")))
	must(os.Symlink(dir, filepath.Join(dir, "alias")))
	for _, v := range []struct {
		index int
		path  string
	}{
		{3, filepath.Join(dir, "link.json")}, {5, filepath.Join(dir, "alias", "etf.json")},
		{7, write("oversized", make([]byte, barbellLimit+1))}, {9, filepath.Join(dir, "link.json")},
		{3, write("large", make([]byte, 65537))},
	} {
		a := slices.Clone(args)
		a[v.index] = v.path
		call(a, false)
	}
	for _, name := range []string{".git", ".gelt-brk150-paper"} {
		sub := filepath.Join(t.TempDir(), name)
		must(os.Mkdir(sub, 0700))
		a := slices.Clone(args)
		a[9] = filepath.Join(sub, "out.json")
		call(a, false)
	}
	if _, err := os.Lstat(args[9]); !os.IsNotExist(err) {
		t.Fatal("published on failure")
	}
	raw := call(args, true)
	call(args, false)
	after, err := os.ReadFile(args[9]) // #nosec G304 -- test output
	must(err)
	if !bytes.Equal(raw, after) {
		t.Fatal("overwrote receipt")
	}
	var receipt qualificationReceipt
	must(json.Unmarshal(raw, &receipt))
	if receipt.Schema != "gelt.barbell500.holdout_qualification.v1" || !receipt.Tier3Locked || receipt.Route != "ROUTE_SHADOW_ONLY" ||
		receipt.Candidate != "barbell500-225-225" || receipt.Source != "synthetic" || receipt.MinHoldSessions != 1 ||
		receipt.ManifestSHA != fmt.Sprintf("%x", sha256.Sum256(manifest)) || receipt.ETFSHA != fmt.Sprintf("%x", sha256.Sum256(etf)) ||
		receipt.CryptoSHA != fmt.Sprintf("%x", sha256.Sum256(crypto)) || !bytes.Equal(encode(receipt), raw) {
		t.Fatal("receipt schema or pins")
	}
	if receipt.Gates != (barbell500.Gates{PositiveNet2x: true, NoDust: true}) {
		t.Fatal(receipt.Gates)
	}
	for i, r := range receipt.Windows[1].Runs {
		x := int64(i + 1)
		// $225 buys at $100 inclusive of fees. Subsequent
		// signals cannot re-enter after the two distinct exit opens.
		sale := func(price, buy, sell int64) money.Decimal {
			return money.Int(225 * price).Mul(money.Int(10000 - sell*x)).Quo(money.Int(100 * (10000 + buy*x)))
		}
		if r.Stress != x || !r.Halted || r.Dust != 0 || r.Sides != [2]int{2, 2} || r.Switches != r.Sides ||
			!slices.Equal(r.Hard, []string{"2026-07-10"}) || !slices.Equal(r.Peak, r.Hard) ||
			len(r.Flattened) != 2 || r.Flattened["BTC/USD"] != "2026-07-11" || r.Flattened["GLD"] != "2026-07-13" ||
			r.Final != money.Int(50).Add(sale(140, 5, 5)).Add(sale(150, 15, 25)) {
			t.Fatal(r)
		}
	}
	// Mutate every later open and close on both tapes. Compare only
	// the earlier window, since the top-level byte pins must change.
	for _, p := range []barbell500.Tape{e, c} {
		for i, ts := range p.Sessions {
			if ts >= 1782864000 {
				for _, rows := range p.Bars {
					rows[i] = []string{"101", "101"}
				}
			}
		}
	}
	write("etf", encode(e))
	write("crypto", encode(c))
	args[9] = filepath.Join(dir, "changed.json")
	var before, changed struct {
		Windows [2]json.RawMessage `json:"windows"`
	}
	must(json.Unmarshal(raw, &before))
	must(json.Unmarshal(call(args, true), &changed))
	if !bytes.Equal(before.Windows[0], changed.Windows[0]) || bytes.Equal(before.Windows[1], changed.Windows[1]) {
		t.Fatal("isolation")
	}

	// Exercise distinct venue labels on the same invented prices. The
	// receipt names the crypto venue and binds both original tape bytes.
	e.Source, c.Source = "alpaca", "coinbase"
	etf, crypto = encode(e), encode(c)
	write("etf", etf)
	write("crypto", crypto)
	args[9] = filepath.Join(dir, "distinct.json")
	var distinct qualificationReceipt
	must(json.Unmarshal(call(args, true), &distinct))
	if distinct.Source != "coinbase" || distinct.ETFSHA != fmt.Sprintf("%x", sha256.Sum256(etf)) ||
		distinct.CryptoSHA != fmt.Sprintf("%x", sha256.Sum256(crypto)) || !bytes.Equal(encode(distinct.Windows), encode(changed.Windows)) {
		t.Fatal("independent source labels changed results or lost byte provenance")
	}
}

func TestQualifyConjunctionCLI(t *testing.T) {
	const candidate = "barbell500-120d-signedvar-volcap-invvol"
	const pin = "fde688217b9f845eb59d6daa74b16b901c9f19e7aed6c5654c64b443e460144b"
	manifest, err := os.ReadFile("manifests/candidates/qualification/" + candidate + ".json")
	if err != nil || qualificationDigest(manifest) != pin || qualificationPin != "f8dc7ebcc28402ba84a7468745372b15ec39246bcbeff9ec971165ea3b401069" {
		t.Fatal("qualification pins", err)
	}
	e, c := inventedTape(false), inventedTape(true)
	for _, tape := range []barbell500.Tape{e, c} {
		for _, rows := range tape.Bars {
			for i := range rows {
				rows[i] = []string{"100", "100"}
			}
		}
	}
	j := slices.Index(c.Sessions, time.Date(2026, 7, 1, 0, 0, 0, 0, time.UTC).Unix())
	btc, eth := c.Bars["BTC/USD"], c.Bars["ETH/USD"]
	btc[j-1][1], btc[j][1] = "101", "90"
	eth[j-1][1], eth[j][1], eth[j+1][0] = "105", "140", "110"
	dir := collectorScratch(t)
	etf, crypto := forwardJSON(t, e), forwardJSON(t, c)
	mp := digestFixture(t, dir, "candidate.json", manifest)
	ep := digestFixture(t, dir, "etf.json", etf)
	cp := digestFixture(t, dir, "crypto.json", crypto)
	dst := filepath.Join(dir, "receipt.json")
	args := []string{"-op", "qualify-barbell", "-manifest", mp, "-etf-tape", ep, "-crypto-tape", cp, "-out", dst}
	reject := func(flags ...string) {
		t.Helper()
		var buf bytes.Buffer
		if err := operator(slices.Concat(args, flags), &buf); err == nil || buf.Len() != 0 {
			t.Fatal("accepted invalid qualification", flags)
		}
	}
	for _, flags := range [][]string{{"-strategy", "lowvol"}, {"-invvol"}, {"-stress", "2"}, {"-enforce-breaker"}, {"-manifest", mp}} {
		reject(flags...)
	}
	for _, bad := range [][]byte{
		append(slices.Clone(manifest), ' '),
		bytes.Replace(manifest, []byte(`"entry_bps": 25`), []byte(`"entry_bps": 15`), 1),
		bytes.Replace(manifest, []byte(`"gate_completed_daily_returns": 28`), []byte(`"gate_completed_daily_returns": 27`), 1),
	} {
		digestFixture(t, dir, "candidate.json", bad)
		reject()
	}
	digestFixture(t, dir, "candidate.json", manifest)
	if _, err := os.Lstat(dst); !os.IsNotExist(err) {
		t.Fatal("receipt on refusal", err)
	}
	var out bytes.Buffer
	if err := operator(args, &out); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(filepath.Clean(dst))
	var r qualificationReceipt
	if err != nil || json.Unmarshal(raw, &r) != nil || r.Candidate != candidate || r.ManifestSHA != pin ||
		r.ETFSHA != qualificationDigest(etf) || r.CryptoSHA != qualificationDigest(crypto) || r.Source != "synthetic" ||
		!r.Tier3Locked || r.Route != "ROUTE_SHADOW_ONLY" || r.MinHoldSessions != 1 ||
		out.String() != fmt.Sprintf("{\"sha256\":\"%x\"}\n", sha256.Sum256(raw)) {
		t.Fatal("receipt binding", r, err)
	}
	for i, run := range r.Windows[1].Runs {
		fee := int64(i+1) * 25
		want := money.Int(275).Add(money.Int(225 * 110).Mul(money.Int(10000 - fee)).Quo(money.Int(100 * (10000 + fee))))
		if run.Stress != int64(i+1) || run.Sides != [2]int{0, 2} || run.Final != want || run.Halted {
			t.Fatal("incorrect conjunction execution", run)
		}
	}
	// The alias and original operation must dispatch the same pinned
	// strategy without changing the receipt or allowing a second write.
	original := slices.Clone(args)
	original[1], original[9] = "qualify-barbell500-holdout", filepath.Join(dir, "original.json")
	var again bytes.Buffer
	if err := operator(original, &again); err != nil || !bytes.Equal(again.Bytes(), out.Bytes()) {
		t.Fatal("qualification alias changed receipt", err)
	}

	reject()
}

func TestQualifyCappedCoreCLI(t *testing.T) {
	const name = "barbell500-lowvol-capped-core-invvol"
	const pin = "7076aee92abdbd46189702bc5bbdf8ca880e18d16c7915c3f695f1d5860f5c18"
	manifest, err := os.ReadFile("manifests/candidates/qualification/" + name + ".json")
	if err != nil || qualificationDigest(manifest) != pin || cappedCorePin != pin || cappedCoreCandidate != name {
		t.Fatal("capped core pin", err)
	}
	e, c := inventedTape(false), inventedTape(true)
	for _, tape := range []barbell500.Tape{e, c} {
		for _, rows := range tape.Bars {
			for i := range rows {
				rows[i] = []string{"100", "100"}
			}
		}
	}
	// An equity winner at equality is vetoed. An exempt fund enters
	// the next morning despite flat SPY, off the 120d rotation clock.
	i := slices.Index(e.Sessions, time.Date(2026, 7, 1, 0, 0, 0, 0, time.UTC).Unix())
	e.Bars["QQQ"][i-1][1], e.Bars["TLT"][i][1], e.Bars["TLT"][i+2][0] = "110", "111", "120"
	etf, crypto := forwardJSON(t, e), forwardJSON(t, c)
	dir := collectorScratch(t)
	mp := digestFixture(t, dir, "candidate.json", manifest)
	ep := digestFixture(t, dir, "etf.json", etf)
	cp := digestFixture(t, dir, "crypto.json", crypto)
	dst := filepath.Join(dir, "result.json")
	args := []string{"-op", "qualify-barbell", "-manifest", mp, "-etf-tape", ep, "-crypto-tape", cp, "-out", dst}
	refuse := func(a []string) {
		t.Helper()
		var buf bytes.Buffer
		if err := operator(a, &buf); err == nil || buf.Len() != 0 {
			t.Fatal("accepted altered evidence or flags", a)
		}
	}
	for _, flags := range [][]string{
		{"-op", "daily-digest"}, {"-op", "qualify-barbell"}, {"-strategy", "lowvol-capped-core"},
		{"-invvol"}, {"-enforce-breaker=false"}, {"-lowvol=false"}, {"-json=false"}, {"-stress", "3"},
		{"-manifest", mp}, {"-mode", "replay"}, {"-env-file", "unused"}, {"--"},
	} {
		refuse(slices.Concat(args, flags))
	}
	for _, edit := range [][2]string{
		{`"spy_sessions": 200`, `"spy_sessions": 199`},
		{`"cap_usd": "225.00"`, `"cap_usd": "300.00"`},
		{`"gate_completed_daily_returns": 28`, `"gate_completed_daily_returns": 27`},
		{`"entry_bps": 25`, `"entry_bps": 15`},
		{`"equity_floor_usd": "425.00"`, `"equity_floor_usd": "400.00"`},
		{"NOT_QUALIFIED", "QUALIFIED"}, {"ROUTE_SHADOW_ONLY", "ROUTE_PAPER"},
		{`"tier3_locked": true`, `"tier3_locked": false`}, {"\n", " \n"},
	} {
		bad := bytes.Replace(manifest, []byte(edit[0]), []byte(edit[1]), 1)
		if bytes.Equal(bad, manifest) {
			t.Fatal("missing manifest field", edit[0])
		}
		digestFixture(t, dir, "candidate.json", bad)
		refuse(args)
	}
	digestFixture(t, dir, "candidate.json", manifest)
	if _, err := os.Lstat(dst); !os.IsNotExist(err) {
		t.Fatal("published on refusal", err)
	}
	stdout := runOperatorCLI(t, 0, args...)
	raw, err := os.ReadFile(filepath.Clean(dst))
	var r qualificationReceipt
	if err != nil || json.Unmarshal(raw, &r) != nil || r.Schema != "gelt.barbell500.holdout_qualification.v1" ||
		r.Candidate != name || r.ManifestSHA != pin || r.Source != "synthetic" || !r.Tier3Locked ||
		r.Route != "ROUTE_SHADOW_ONLY" || r.Status != "NOT_QUALIFIED" || !r.Gates.Passed ||
		r.MinHoldSessions != 1 || r.ETFSHA != qualificationDigest(etf) || r.CryptoSHA != qualificationDigest(crypto) ||
		string(stdout) != fmt.Sprintf("{\"sha256\":\"%x\"}\n", sha256.Sum256(raw)) {
		t.Fatal("unbound receipt or promoted status", r, err)
	}
	for k, run := range r.Windows[1].Runs {
		fee := 5 * int64(k+1)
		want := money.Int(275).Add(money.Int(225 * 120 * (10000 - fee)).Quo(money.Int(100 * (10000 + fee))))
		if run.Final != want || run.Sides != [2]int{2, 0} || run.Halted || run.Stress != int64(k+1) {
			t.Fatal("wrong frozen strategy", run)
		}
	}
	info, err := os.Lstat(dst)
	if err != nil || info.Mode() != 0600 {
		t.Fatal("receipt permissions", err)
	}
	refuse(args)
	after, err := os.ReadFile(filepath.Clean(dst))
	if err != nil || !bytes.Equal(after, raw) {
		t.Fatal("overwrote receipt", err)
	}
	t.Logf("synthetic capped-core receipt SHA-256 %s", qualificationDigest(raw))
}
