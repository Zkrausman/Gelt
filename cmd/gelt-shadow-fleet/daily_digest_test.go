package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"gelt/internal/etfshadow"
	"gelt/internal/money"
)

func digestFixture(t *testing.T, dir, name string, data []byte) string {
	t.Helper()
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, data, 0600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestDailyDigestCalendar(t *testing.T) {
	root := collectorScratch(t)
	// Thursday early close, then a market holiday and the weekend.
	at := time.Date(2025, 7, 3, 17, 0, 0, 0, time.UTC)
	dates, err := etfshadow.Sessions(at)
	if err != nil {
		t.Fatal(err)
	}
	tape := forwardFixture(t, len(dates))
	tape.AsOf = at
	ledger, err := forwardData(forwardJSON(t, tape), at)
	if err != nil {
		t.Fatal(err)
	}
	var doc etfForward
	if err = json.Unmarshal(ledger, &doc); err != nil {
		t.Fatal(err)
	}
	var equity string
	for _, b := range doc.Books {
		if b.Sleeve.String() == "225" && b.BPS == 5 {
			equity = b.Equity.Fixed(2)
		}
	}
	if !bytes.Contains(ledger, []byte("/")) || equity == "" {
		t.Fatal("missing exact quotient control")
	}
	path := digestFixture(t, filepath.Join(root, "etf-forward"), forwardName, ledger)
	for _, tc := range []struct {
		elapsed time.Duration
		want    string
	}{{-time.Second, "unavailable"}, {0, "current"}, {99*time.Hour - time.Second, "current"}, {99 * time.Hour, "stale"}} {
		d, err := readDigest(root, "", at.Add(tc.elapsed))
		if err != nil || d.ETF.Status != tc.want {
			t.Fatalf("%s: %+v %v", tc.elapsed, d.ETF, err)
		}
		if tc.want != "unavailable" && (d.ETF.Equity != equity || d.ETF.Date != "2025-07-03" || strings.Contains(d.markdown(), "/")) {
			t.Fatal(d.ETF)
		}
	}
	doc.Books[0].Target = "sensitive-payload"
	digestFixture(t, filepath.Dir(path), forwardName, forwardJSON(t, doc))
	d, err := readDigest(root, "", at)
	if err != nil || d.ETF.Status != "unavailable" || strings.Contains(d.markdown(), "sensitive") {
		t.Fatal("unsafe ledger projection")
	}
}

func TestDailyDigestInventory(t *testing.T) {
	root := collectorScratch(t)
	now := time.Date(2025, 7, 4, 22, 0, 0, 0, time.UTC)
	dir := filepath.Join(root, "options-snapshots")
	add := func(day, stamp string) {
		r := chainRecord{Date: day, Feed: "indicative"}
		for _, s := range []string{"IBIT", "QQQ", "SPY"} {
			r.Quotes = append(r.Quotes, chainQuote{s + "250718C00001000", "2", "3", stamp})
		}
		raw := forwardJSON(t, r)
		digestFixture(t, dir, fmt.Sprintf("%x.json", sha256.Sum256(raw)), raw)
	}
	add("2025-07-02", "2025-07-01T19:00:00Z")
	add("2025-07-03", "2025-07-03T16:59:00Z")
	add("2025-07-03", "2025-07-03T17:00:00Z")
	watch := digestFixture(t, root, "watch", []byte("# synthetic\nSPY250718C00001000\nSPY250718C00001000\nQQQ250703P00001000\n"))
	d, err := readDigest(root, watch, now)
	if err != nil || d.Watch == nil || *d.Watch != 1 || d.Options.Status != "current" || d.Options.Quotes != 6 || d.Options.LatestQuote != "2025-07-03" || d.Options.Freshness != "unavailable" || strings.Join(d.Options.Roots, ",") != "IBIT,QQQ,SPY" {
		t.Fatalf("%+v %v", d, err)
	}
	add("2025-07-04", "2025-07-02T19:00:00Z")
	d, err = readDigest(root, "", now)
	if err != nil || d.Watch != nil || d.Options.Status != "stale" || d.Options.Quotes != 3 || d.Options.Date != "2025-07-04" || d.Options.Freshness != "stale" || d.Options.LatestQuote != "2025-07-02" {
		t.Fatalf("%+v %v", d, err)
	}
	add("2025-07-04", "2025-07-04T22:01:00Z")
	if _, err := readDigest(root, "", now); err == nil {
		t.Fatal("accepted future quote")
	}
}

func TestDailyDigestRefusals(t *testing.T) {
	root := collectorScratch(t)
	invoke := func(path string, extra ...string) {
		t.Helper()
		var out bytes.Buffer
		args := append([]string{"--op=daily-digest", "-shadow-root", path}, extra...)
		if err := dailyDigest(args, &out, time.Time{}); err != errOperator || out.Len() != 0 {
			t.Fatalf("expected silent refusal: %v", err)
		}
	}
	for _, args := range [][]string{{"-op", "collect-options"}, {"-env-file", "sensitive"}, {"-format=html"}, {"-format=md", "--format=json"}, {"-mode", "replay"}, {"-out", root}, {"-watch-file", "relative"}, {"--", "extra"}} {
		invoke(root, args...)
	}
	for _, path := range []string{".", root + "/.", root + "/missing", "/"} {
		invoke(path)
	}
	for _, marker := range []string{".git", "HEAD"} {
		parent := collectorScratch(t)
		child := filepath.Join(parent, "nested")
		if err := os.Mkdir(child, 0700); err != nil {
			t.Fatal(err)
		}
		digestFixture(t, parent, marker, []byte("marker"))
		invoke(child)
	}
	link := filepath.Join(root, "alias")
	if err := os.Symlink(collectorScratch(t), link); err != nil {
		t.Fatal(err)
	}
	invoke(link)
	watch := digestFixture(t, root, "watch", []byte("\n"))
	if err := os.Link(watch, watch+"2"); err != nil {
		t.Fatal(err)
	}
	invoke(root, "-watch-file", watch)
	invoke(root, "-watch-file", digestFixture(t, root, "large", bytes.Repeat([]byte(" "), watchLimit+1)))
	for _, mode := range []os.FileMode{0644, 0400} {
		path := digestFixture(t, root, "loose", []byte("\n"))
		if err := os.Chmod(path, mode); err != nil {
			t.Fatal(err)
		}
		invoke(root, "-watch-file", path)
		if err := os.Chmod(path, 0600); err != nil {
			t.Fatal(err)
		}
	}
	dir := filepath.Join(root, "options-snapshots")
	digestFixture(t, dir, strings.Repeat("0", 64)+".json", []byte("{}"))
	invoke(root)
	if err := os.Chmod(root, 0755); err != nil { // #nosec G302 -- synthetic refusal fixture
		t.Fatal(err)
	}
	if r, err := digestRoot(root, root); err == nil {
		_ = r.Close()
		t.Fatal("public directory")
	}
}

func TestDailyDigestGeneration(t *testing.T) {
	now := time.Date(2025, 7, 4, 0, 0, 0, 0, time.UTC)
	gen := fmt.Sprintf("close-%d", now.Unix())
	for _, tc := range []struct {
		marker string
		swap   bool
	}{
		{"../" + gen, false}, {"/" + gen, false}, {gen + "x", false}, {gen, true},
	} {
		root := collectorScratch(t)
		parent := filepath.Join(root, "state", "forward")
		if err := os.MkdirAll(parent, 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(tc.marker, filepath.Join(parent, "current")); err != nil {
			t.Fatal(err)
		}
		if tc.swap {
			if err := os.Symlink(collectorScratch(t), filepath.Join(parent, gen)); err != nil {
				t.Fatal(err)
			}
		}
		if _, err := readDigest(root, "", now); err == nil {
			t.Fatalf("accepted unsafe generation %q", tc.marker)
		}
	}
}

func digestPair722(t *testing.T, n int) (string, time.Time, []byte) {
	t.Helper()
	v := forwardFixture(t, n)
	primary, companion, err := forwardRecords(forwardJSON(t, v), v.AsOf, true)
	if err != nil {
		t.Fatal(err)
	}
	root := collectorScratch(t)
	dir := filepath.Join(root, "etf-forward")
	digestFixture(t, dir, forwardName, primary)
	digestFixture(t, dir, lowVolName, companion)
	return root, v.AsOf, companion
}

func TestDigestLowVolCalendarAndAccounting(t *testing.T) {
	for _, n := range []int{120, 121, 122, 126, 127, 132} {
		root, now, raw := digestPair722(t, n)
		var ledger lowVolForward
		if err := json.Unmarshal(raw, &ledger); err != nil {
			t.Fatal(err)
		}
		for _, tc := range []struct {
			at   time.Time
			want string
		}{{now, "current"}, {now.AddDate(0, 0, 7), "stale"}} {
			d, err := readDigest(root, "", tc.at)
			l := d.LowVol
			if err != nil || l.Status != tc.want || l.Date != d.ETF.Date || l.Strategy != lowVolStrategy ||
				l.Qualification != "NOT_QUALIFIED" || l.Equity != ledger.Books[0].Equity.Fixed(2) {
				t.Fatalf("session %d: %+v %v", n, l, err)
			}
			if n == 126 && (l.Holding != "GLD" || l.Target != "QQQ") {
				t.Fatal("pending rotation lost")
			}
			if n == 127 && (l.Holding != "QQQ" || l.Target != "QQQ") {
				t.Fatal("executed rotation lost")
			}
			if n == 120 && (l.Holding != "CASH" || l.Equity != "225.00") {
				t.Fatal("initial cash lost")
			}
		}
	}
}

func TestDigestLowVolRejectsCorruptionLocally(t *testing.T) {
	root, now, raw := digestPair722(t, 127)
	dir := filepath.Join(root, "etf-forward")
	good, err := readDigest(root, "", now)
	if err != nil || good.LowVol.Status != "current" {
		t.Fatal(err, good.LowVol)
	}
	one := money.Int(1)
	for name, change := range map[string]func(*lowVolForward){
		"schema":    func(d *lowVolForward) { d.Schema = forwardSchema },
		"status":    func(d *lowVolForward) { d.Status = "QUALIFIED" },
		"strategy":  func(d *lowVolForward) { d.Strategy = "private-sentinel" },
		"route":     func(d *lowVolForward) { d.Route = "other" },
		"tier":      func(d *lowVolForward) { d.Tier3Locked = false },
		"split":     func(d *lowVolForward) { d.TapeSHA = strings.Repeat("d", 64) },
		"time":      func(d *lowVolForward) { d.AsOf = d.AsOf.Add(-time.Second) },
		"calendar":  func(d *lowVolForward) { d.Calendar = "unknown" },
		"missing":   func(d *lowVolForward) { d.Books = d.Books[:5] },
		"duplicate": func(d *lowVolForward) { d.Books[5] = d.Books[4] },
		"spy":       func(d *lowVolForward) { d.Books[5].SPYEquity = d.Books[5].SPYEquity.Add(one) },
		"mark": func(d *lowVolForward) {
			d.Books[4].Equity = d.Books[4].Equity.Add(money.MustParse("0.000000000000000001"))
		},
		"fees":     func(d *lowVolForward) { d.Books[5].Latest.Fees = money.Int(0) },
		"shares":   func(d *lowVolForward) { d.Books[1].Latest.Shares = money.Int(0) },
		"negative": func(d *lowVolForward) { d.Books[3].Latest.Cash = money.Int(-1) },
		"sale": func(d *lowVolForward) {
			b := &d.Books[2]
			b.Latest.Sold = money.Int(1000)
			b.Latest.Fees = b.Latest.Sold.Add(b.Latest.Bought).Mul(money.Int(b.BPS)).Quo(money.Int(10000))
		},
		"over cap": func(d *lowVolForward) {
			x := d.Books[0].Latest
			x.Bought = money.Int(225)
			x.Fees = x.Sold.Add(x.Bought).Mul(money.Int(5)).Quo(money.Int(10000))
		},
		"cross strategy": func(d *lowVolForward) {
			for i := range d.Books {
				b := &d.Books[i]
				b.Equity = b.Equity.Add(b.Latest.Shares)
			}
		},
	} {
		t.Run(name, func(t *testing.T) {
			var doc lowVolForward
			if err := json.Unmarshal(raw, &doc); err != nil {
				t.Fatal(err)
			}
			change(&doc)
			digestFixture(t, dir, lowVolName, forwardJSON(t, doc))
			got, err := readDigest(root, "", now)
			if err != nil || got.ETF != good.ETF || got.LowVol.Status != "unavailable" || got.LowVol.Date != "" || got.LowVol.Equity != "" ||
				got.LowVol.Strategy != "" || strings.Contains(got.markdown(), "private-sentinel") {
				t.Fatal(got, err)
			}
		})
	}
}

func TestDigestLowVolPrivateInputs(t *testing.T) {
	for _, kind := range []string{"absent", "symlink", "hardlink", "mode", "oversized", "truncated", "duplicate key"} {
		t.Run(kind, func(t *testing.T) {
			root, now, raw := digestPair722(t, 122)
			dir := filepath.Join(root, "etf-forward")
			dest := filepath.Join(dir, lowVolName)
			var err error
			switch kind {
			case "absent":
				err = os.Remove(dest)
			case "symlink":
				if err = os.Remove(dest); err == nil {
					err = os.Symlink(digestFixture(t, root, "other", raw), dest)
				}
			case "hardlink":
				err = os.Link(dest, filepath.Join(dir, "copy"))
			case "mode":
				err = os.Chmod(dest, 0400)
			case "oversized":
				err = os.Truncate(dest, forwardLimit+1)
			case "truncated":
				err = os.Truncate(dest, 17)
			case "duplicate key":
				digestFixture(t, dir, lowVolName, append([]byte(`{"status":"NOT_QUALIFIED",`), raw[1:]...))
			}
			if err != nil {
				t.Fatal(err)
			}
			d, err := readDigest(root, "", now)
			if err != nil || d.ETF.Status != "current" || d.LowVol.Status != "unavailable" {
				t.Fatal(d, err)
			}
		})
	}
}

func TestBarbellForwardDigest(t *testing.T) {
	root := collectorScratch(t)
	dir := filepath.Join(root, "barbell-forward")
	etf := forwardFixture(t, 2)
	now := etf.AsOf.AddDate(0, 0, 1)
	read := func(fixed, inverse string) morningDigest {
		t.Helper()
		d, err := readDigest(root, "", now)
		if err != nil || len(d.Qualification) != 6 || !d.Tier3Locked || d.Route != "ROUTE_SHADOW_ONLY" ||
			d.Barbell[0].Status != fixed || d.Barbell[1].Status != inverse {
			t.Fatalf("unexpected digest %+v %v", d, err)
		}
		for i, mode := range []string{"fixed", "invvol"} {
			b := d.Barbell[i]
			if b.Mode != mode || b.Status == "UNAVAILABLE" && string(forwardJSON(t, b)) !=
				`{"mode":"`+mode+`","status":"UNAVAILABLE"}` {
				t.Fatal(b)
			}
		}
		return d
	}
	const missing, valid = "UNAVAILABLE", "NOT_QUALIFIED"
	original := read(missing, missing)
	if !strings.Contains(original.markdown(), "Barbell Fixed — UNAVAILABLE\n- Barbell Bounded InvVol — UNAVAILABLE\n") {
		t.Fatal(original.markdown())
	}
	for i, name := range []string{fixedForwardName, inverseForwardName} {
		r, err := barbellRecord(forwardJSON(t, etf), forwardJSON(t, daily734(now.Truncate(24*time.Hour))), i == 1, now)
		if err != nil {
			t.Fatal(err)
		}
		if i == 0 {
			digestFixture(t, root, name, forwardJSON(t, r))
			read(valid, missing) // Legacy direct export.
		}
		digestFixture(t, dir, name, forwardJSON(t, r))
		d := read(valid, []string{missing, valid}[i])
		if d.Barbell[i].Mode != r.Mode || !strings.Contains(d.markdown(),
			"2025-01-04 · warmup · equity $500.00 · net $0.00 (0.000%) · maxDD 0.000000% · breaker ARMED") {
			t.Fatal(d.markdown())
		}
	}
	now = now.AddDate(0, 0, -1)
	read(missing, missing)
	now = now.AddDate(0, 0, 1)
	digestFixture(t, dir, fixedForwardName, []byte("{}"))
	read(missing, valid)
	if err := os.Chmod(filepath.Join(dir, inverseForwardName), 0400); err != nil {
		t.Fatal(err)
	}
	if d := read(missing, missing); !bytes.Equal(forwardJSON(t, d), forwardJSON(t, original)) || d.markdown() != original.markdown() {
		t.Fatal("invalid receipts changed unrelated summaries")
	}
	if err := os.Chmod(filepath.Join(dir, inverseForwardName), 0600); err != nil {
		t.Fatal(err)
	}
	read(missing, valid)
	info, err := os.Stat(dir)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(dir, info.Mode().Perm()&^0200); err != nil {
		t.Fatal(err)
	}
	read(missing, missing)
	if err := os.Chmod(dir, info.Mode().Perm()); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(dir, dir+"-saved"); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(root, dir); err != nil {
		t.Fatal(err)
	}
	read(missing, missing)
}

func TestDailyDigestBarbellEpisodes(t *testing.T) {
	root := collectorScratch(t)
	dir := filepath.Join(root, "barbell-forward")
	tape, frames, now := historyInputs736(t)
	etf := historyETF736(t, tape, 34, 125)
	for _, crash := range []bool{false, true} {
		want, breaker := "active", "ARMED"
		if crash {
			want, breaker = "breaker_halted", "TRIPPED"
			for i := 90; i < len(frames); i++ {
				b := &frames[i].Bars[0]
				b.O, b.H, b.L, b.C = "10", "10", "10", "10"
			}
		}
		var receipts [2]barbellReceipt
		for i, name := range []string{fixedForwardName, inverseForwardName} {
			r, err := barbellRecord(etf, forwardJSON(t, frames), i == 1, now)
			if err != nil || r.State != want || r.DrawdownEpisodes == "" || r.DrawdownEpisodes == "[]" {
				t.Fatal(r, err)
			}
			receipts[i] = r
			digestFixture(t, dir, name, forwardJSON(t, r))
		}
		run := func(format string) string {
			t.Helper()
			var out bytes.Buffer
			if err := dailyDigest([]string{"-op", "daily-digest", "-shadow-root", root, "-format", format}, &out, now); err != nil {
				t.Fatal(err)
			}
			if strings.Contains(out.String(), "drawdown_episodes") || strings.Contains(out.String(), root) ||
				!strings.Contains(out.String(), "ROUTE_SHADOW_ONLY") {
				t.Fatal(out.String())
			}
			return out.String()
		}
		raw, md := run("json"), run("md")
		var result struct {
			Locked bool           `json:"tier3_locked"`
			Books  []barbellClock `json:"barbell_forward"`
		}
		if err := json.Unmarshal([]byte(raw), &result); err != nil || !result.Locked || len(result.Books) != 2 ||
			!strings.Contains(md, "tier3_locked: true") || strings.Count(md, "breaker "+breaker) != 2 {
			t.Fatal(raw, md, err)
		}
		for i, r := range receipts {
			b := result.Books[i]
			equity, err := money.Parse(r.Equity.String())
			net := equity.Sub(money.Int(500))
			if err != nil || b.Mode != r.Mode || b.State != want || b.Breaker != breaker || b.Status != "NOT_QUALIFIED" ||
				b.Equity != r.Equity || b.MaxDDPct != r.MaxDDPct || b.NetUSD.String() != net.Fixed(2) ||
				b.NetReturnPct.String() != net.Mul(money.Int(100)).Quo(money.Int(500)).Fixed(3) ||
				!strings.Contains(md, "net $"+net.Fixed(2)) || !strings.Contains(md, "maxDD "+r.MaxDDPct.String()+"%") {
				t.Fatal(b, md, err)
			}
		}
	}
}

func TestDailyDigestCappedCorePins(t *testing.T) {
	want := map[string]string{
		"barbell500-225-225":                      "f8dc7ebcc28402ba84a7468745372b15ec39246bcbeff9ec971165ea3b401069",
		"barbell500-volcap-lowvol":                "0e1af1ad0391172aca2b0b14c32a26afb8a0bde81dd4b69a5d53b1b338cb403f",
		"barbell500-volcap-lowvol-invvol":         "2d5b913c232e38d5042af0bab3268f76b85b8277ef04c50f569c027407906d7d",
		"barbell500-volcap-lowvol-spyscale":       "7efd317b7b95d70df4b1e8171c09313b68fc3bc09b81264fc6dac5d437ababd4",
		"barbell500-120d-signedvar-volcap-invvol": "fde688217b9f845eb59d6daa74b16b901c9f19e7aed6c5654c64b443e460144b",
		"barbell500-lowvol-capped-core-invvol":    "7076aee92abdbd46189702bc5bbdf8ca880e18d16c7915c3f695f1d5860f5c18",
	}
	d, err := readDigest(collectorScratch(t), "", time.Date(2025, 7, 4, 0, 0, 0, 0, time.UTC))
	if err != nil || len(d.Qualification) != len(want) || !d.Tier3Locked || d.Route != "ROUTE_SHADOW_ONLY" {
		t.Fatal(d.Qualification, err)
	}
	md := d.markdown()
	for _, p := range d.Qualification {
		if p.SHA != want[p.Candidate] || p.Status != "NOT_QUALIFIED" ||
			!strings.Contains(md, p.Candidate+" · NOT_QUALIFIED · "+p.SHA) {
			t.Fatal("unverified candidate", p)
		}
		delete(want, p.Candidate)
	}
	if len(want) != 0 {
		t.Fatal("missing candidate", want)
	}
}
