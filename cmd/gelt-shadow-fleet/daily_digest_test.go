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
