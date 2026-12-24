package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"gelt/internal/etfshadow"
	"gelt/internal/money"
)

func forwardFixture(t *testing.T, n int) etfshadow.Tape {
	t.Helper()
	dates, err := etfshadow.Sessions(time.Date(2025, 12, 31, 22, 0, 0, 0, time.UTC))
	if err != nil {
		t.Fatal(err)
	}
	v := etfshadow.Tape{AsOf: dates[n-1].Add(16 * time.Hour), Calendar: etfshadow.Calendar, Tier3Locked: true, Route: etfshadow.Route, Bars: map[string][]etfshadow.Bar{}}
	for _, s := range etfshadow.Symbols() {
		for i, at := range dates[:n] {
			c := money.Int(100)
			if s == "GLD" && i == 120 || s == "QQQ" && i == 125 {
				c = money.Int(130)
			}
			if s == "SPY" && i == 125 {
				c = money.MustParse("112.125")
			}
			v.Bars[s] = append(v.Bars[s], etfshadow.Bar{At: at, Open: money.Int(103), Close: c})
		}
	}
	return v
}

func forwardJSON(t *testing.T, v any) []byte {
	t.Helper()
	data, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func runForward(t *testing.T, path, out string, now time.Time, extra ...string) (string, error) {
	t.Helper()
	var buf bytes.Buffer
	tr := collectTransport(func(*http.Request) (*http.Response, error) { t.Fatal("network attempted"); return nil, nil })
	err := operatorAt(append([]string{"-op", "simulate-etf-shadow", "-tape", path, "-out", out}, extra...), &buf, tr, now)
	return buf.String(), err
}

func TestETFForwardLedger(t *testing.T) {
	v := forwardFixture(t, 126)
	input := collectorPath(t)
	output := collectorScratch(t)
	path := filepath.Join(output, forwardName)
	raw := forwardJSON(t, v)
	if err := os.WriteFile(input, raw, 0600); err != nil {
		t.Fatal(err)
	}
	receipt, err := runForward(t, input, path, v.AsOf)
	if err != nil {
		t.Fatal(err)
	}
	root, err := os.OpenRoot(output)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = root.Close() }()
	data, err := readPrivate(root, forwardName, forwardLimit)
	if err != nil || receipt != fmt.Sprintf("{\"sha256\":\"%x\"}\n", sha256.Sum256(data)) {
		t.Fatal("private ledger receipt")
	}
	var ledger etfForward
	if json.Unmarshal(data, &ledger) != nil || ledger.Schema != forwardSchema || ledger.TapeSHA != fmt.Sprintf("%x", sha256.Sum256(raw)) ||
		!ledger.Tier3Locked || ledger.Route != etfshadow.Route || !ledger.AsOf.Equal(v.AsOf) || len(ledger.Books) != 6 {
		t.Fatal("invalid ledger")
	}
	for i, b := range ledger.Books {
		cap, bps := money.Int(int64(225*(1+i/3))), int64(5*(i%3+1))
		shares := cap.Quo(money.Int(103).Mul(money.Int(1).Add(money.Int(bps).Quo(money.Int(10000)))))
		if b.Sleeve != cap || b.BPS != bps || b.Held != "GLD" || b.Target != "QQQ" ||
			b.Latest == nil || b.Latest.Execution != nil || b.Latest.Shares != shares ||
			b.Equity != shares.Mul(money.Int(100)) || b.SPYEquity != cap.Mul(money.MustParse("112.125")).Quo(money.Int(103)) {
			t.Fatal("pending decision or accounting", b)
		}
	}
	before, err := root.Stat(forwardName)
	if err != nil {
		t.Fatal(err)
	}
	again, err := runForward(t, input, output, v.AsOf.AddDate(0, 2, 0))
	if err != nil || again != receipt {
		t.Fatal("non-deterministic receipt")
	}
	after, err := root.Stat(forwardName)
	if err != nil || !os.SameFile(before, after) {
		t.Fatal("identical replay replaced file")
	}
	second := collectorScratch(t)
	other, err := runForward(t, input, second, v.AsOf.AddDate(0, 1, 0))
	if err != nil || other != receipt {
		t.Fatal("fresh destination changed bytes")
	}
	// A collector wrapper's cached results are never authoritative.
	next := forwardFixture(t, 127)
	wrapped := forwardJSON(t, etfSnapshot{etfOrigin, "iex", "all", "1Day", next, []etfshadow.Book{{Equity: money.Int(999)}}})
	snapshot := filepath.Join(collectorScratch(t), fmt.Sprintf("%x.json", sha256.Sum256(wrapped)))
	if os.WriteFile(snapshot, wrapped, 0600) != nil {
		t.Fatal("fixture")
	}
	old, err := root.Open(forwardName)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = old.Close() }()
	if _, err = runForward(t, snapshot, path, next.AsOf); err != nil {
		t.Fatal(err)
	}
	previous, err := io.ReadAll(old)
	if err != nil || !bytes.Equal(previous, data) {
		t.Fatal("old inode modified")
	}
	updated, err := readPrivate(root, forwardName, forwardLimit)
	if err != nil || json.Unmarshal(updated, &ledger) != nil || len(ledger.Books) != 6 || ledger.Books[0].Held != "QQQ" || ledger.Books[0].Latest.Execution == nil {
		t.Fatal("replacement")
	}
	files, err := os.ReadDir(output)
	if err != nil || len(files) != 1 {
		t.Fatal("temporary debris")
	}
}

func TestETFForwardRefusals(t *testing.T) {
	v := forwardFixture(t, 120)
	raw := forwardJSON(t, v)
	path, dir := collectorPath(t), collectorScratch(t)
	if os.WriteFile(path, raw, 0600) != nil {
		t.Fatal("fixture")
	}
	receipt, err := runForward(t, path, dir, v.AsOf)
	if err != nil {
		t.Fatal(err)
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = root.Close() }()
	original, err := readForward(root, forwardName)
	if err != nil || !bytes.Contains(original, []byte(`"latest_decision":null`)) {
		t.Fatal("warmup")
	}
	bad := [][]byte{
		nil, []byte("{"), append(bytes.Clone(raw), '0'),
		bytes.Replace(raw, []byte(etfshadow.Route), []byte("ROUTE_OTHER"), 1),
		bytes.Replace(raw, []byte("true"), []byte("false"), 1),
		bytes.Replace(raw, []byte(`"route":`), []byte(`"route":"bad","route":`), 1),
		bytes.Replace(raw, []byte(`"route":`), []byte(`"Route":`), 1),
		bytes.Replace(raw, []byte(`"o":103`), []byte(`"o":0`), 1),
		forwardJSON(t, etfSnapshot{etfOrigin, "sip", "all", "1Day", v, []etfshadow.Book{}}),
	}
	v.Bars["XLE"] = v.Bars["XLE"][:119]
	bad = append(bad, forwardJSON(t, v))
	for i, b := range bad {
		if os.WriteFile(path, b, 0600) != nil {
			t.Fatal("fixture")
		}
		if r, e := runForward(t, path, dir, v.AsOf); e == nil || r != "" {
			t.Fatal("accepted bad tape", i)
		}
	}
	if os.WriteFile(path, raw, 0600) != nil {
		t.Fatal("fixture")
	}
	if _, e := runForward(t, path, dir, v.AsOf.Add(-time.Second)); e == nil {
		t.Fatal("future tape")
	}
	for _, extra := range [][]string{{"--env-file", "unused"}, {"--as-of", "now"}, {"--base-url", "unused"}, {"--out", dir}, {"--tape", path}} {
		if _, e := runForward(t, path, dir, v.AsOf, extra...); e != errOperator {
			t.Fatal("accepted extra flags")
		}
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if simulateETF(ctx, path, dir, io.Discard, v.AsOf, false) == nil {
		t.Fatal("canceled publication")
	}
	current, e := readForward(root, forwardName)
	if e != nil || !bytes.Equal(current, original) || receipt == "" {
		t.Fatal("prior ledger changed")
	}
}

func TestETFForwardPrivatePaths(t *testing.T) {
	v := forwardFixture(t, 126)
	raw := forwardJSON(t, v)
	path, dir := collectorPath(t), collectorScratch(t)
	write := func(p string, data []byte) {
		t.Helper()
		if os.WriteFile(p, data, 0600) != nil {
			t.Fatal("fixture")
		}
	}
	write(path, raw)
	refuse := func(in, out string) {
		t.Helper()
		if r, e := runForward(t, in, out, v.AsOf); e == nil || r != "" {
			t.Fatal("unsafe path accepted")
		}
	}
	link := filepath.Join(collectorScratch(t), "link.json")
	alias := filepath.Join(collectorScratch(t), "alias")
	if os.Symlink(path, link) != nil || os.Symlink(dir, alias) != nil {
		t.Fatal("symlink")
	}
	refuse(link, dir)
	refuse(path, alias)
	refuse(path, "relative")
	refuse("relative.json", dir)
	refuse(path, dir+"/../"+filepath.Base(dir))
	refuse(path, filepath.Join(dir, "other.json"))
	wrong := filepath.Join(collectorScratch(t), strings.Repeat("0", 64)+".json")
	write(wrong, raw)
	refuse(wrong, dir)
	wide := collectorPath(t)
	write(wide, raw)
	if os.Chmod(wide, 0400) != nil {
		t.Fatal("mode")
	}
	refuse(wide, dir)
	big := collectorPath(t)
	write(big, raw)
	if os.Truncate(big, snapshotLimit+1) != nil {
		t.Fatal("size")
	}
	refuse(big, dir)
	ledger := filepath.Join(dir, forwardName)
	if os.Symlink(path, ledger) != nil {
		t.Fatal("link")
	}
	refuse(path, dir)
	unsafe := collectorScratch(t)
	write(filepath.Join(unsafe, forwardName), []byte("{}"))
	refuse(path, unsafe)
	same := filepath.Join(collectorScratch(t), forwardName)
	write(same, raw)
	refuse(same, same)
	hard := filepath.Join(collectorScratch(t), forwardName)
	if os.Link(path, hard) != nil {
		t.Fatal("hardlink")
	}
	refuse(path, collectorScratch(t))
}

func TestETFForwardRootAndOutputGuards(t *testing.T) {
	v := forwardFixture(t, 126)
	path := collectorPath(t)
	if os.WriteFile(path, forwardJSON(t, v), 0600) != nil {
		t.Fatal("fixture")
	}
	for _, kind := range []string{"git", "root mode", "output mode", "output size", "hardlink", "reserved"} {
		t.Run(kind, func(t *testing.T) {
			dir := collectorScratch(t)
			output := filepath.Join(dir, forwardName)
			var err error
			switch kind {
			case "git":
				err = os.WriteFile(filepath.Join(dir, ".git"), []byte("fixture"), 0600)
			case "root mode":
				err = os.Chmod(dir, 0600)
			case "reserved":
				dir = filepath.Join(dir, "forward")
				err = os.Mkdir(dir, 0700)
			default:
				if os.WriteFile(output, []byte("fixture"), 0600) != nil {
					t.Fatal("fixture")
				}
				switch kind {
				case "output mode":
					err = os.Chmod(output, 0400)
				case "output size":
					err = os.Truncate(output, forwardLimit+1)
				case "hardlink":
					err = os.Link(output, filepath.Join(dir, "other"))
				}
			}
			if err != nil {
				t.Fatal(err)
			}
			if receipt, err := runForward(t, path, dir, v.AsOf); err == nil || receipt != "" {
				t.Fatal("unsafe publication")
			}
		})
	}
}

func TestETFForwardFirstCommit(t *testing.T) {
	root, err := os.OpenRoot(collectorScratch(t))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = root.Close() }()
	dir, err := root.Open(".")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = dir.Close() }()
	const tmp = ".etf-test"
	if root.WriteFile(tmp, []byte("first"), 0600) != nil || commitForward(dir, tmp, forwardName, true) != nil {
		t.Fatal("first commit")
	}
	// Inspect the immediate post-commit state before any caller cleanup.
	if _, err := root.Lstat(tmp); !os.IsNotExist(err) {
		t.Fatal("temporary name still present")
	}
	if data, err := readPrivate(root, forwardName, forwardLimit); err != nil || string(data) != "first" {
		t.Fatal("not a single private file")
	}
	if root.WriteFile(tmp, []byte("competing"), 0600) != nil || !os.IsExist(commitForward(dir, tmp, forwardName, true)) {
		t.Fatal("lost no-replace guard")
	}
	if data, err := readPrivate(root, forwardName, forwardLimit); err != nil || string(data) != "first" {
		t.Fatal("existing ledger replaced")
	}
}

func TestETFCompanionReplacement(t *testing.T) {
	dir := collectorScratch(t)
	path := collectorPath(t)
	publish := func(n int, flags ...string) string {
		t.Helper()
		v := forwardFixture(t, n)
		raw := forwardJSON(t, etfSnapshot{etfOrigin, "iex", "all", "1Day", v, []etfshadow.Book{{Equity: money.Int(99)}}})
		if err := os.WriteFile(path, raw, 0600); err != nil {
			t.Fatal(err)
		}
		receipt, err := runForward(t, path, filepath.Join(dir, forwardName), v.AsOf, flags...)
		if err != nil {
			t.Fatal(err)
		}
		return receipt
	}
	root := watchTestRoot(t, dir)
	if got := publish(126, "-lowvol=false"); strings.Contains(got, "lowvol") {
		t.Fatal(got)
	}
	if _, err := root.Lstat(lowVolName); !os.IsNotExist(err) {
		t.Fatal("disabled companion")
	}
	first := publish(126, "--lowvol=true")
	initial, err := readForward(root, lowVolName)
	if err != nil {
		t.Fatal(err)
	}
	var doc lowVolForward
	if json.Unmarshal(initial, &doc) != nil || doc.Books[0].Held != "GLD" || doc.Books[0].Target != "QQQ" ||
		doc.Books[0].Latest == nil || doc.Books[0].Latest.Execution != nil {
		t.Fatal("incorrect pending companion")
	}
	f, err := root.Open(lowVolName)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = f.Close() }()
	original, err := f.Stat()
	if err != nil {
		t.Fatal(err)
	}
	if publish(126, "-lowvol") != first {
		t.Fatal("receipt changed")
	}
	if after, err := root.Stat(lowVolName); err != nil || !os.SameFile(original, after) {
		t.Fatal("replaced unchanged companion")
	}
	if publish(127, "-lowvol") == first {
		t.Fatal("unchanged receipt after new session")
	}
	current, err := readForward(root, lowVolName)
	if err != nil || json.Unmarshal(current, &doc) != nil || doc.Books[0].Held != "QQQ" || doc.Books[0].Latest.Execution == nil {
		t.Fatal("no rotation")
	}
	if old, err := io.ReadAll(f); err != nil || !bytes.Equal(old, initial) {
		t.Fatal("overwrote prior inode")
	}
	if files, err := os.ReadDir(dir); err != nil || len(files) != 2 {
		t.Fatal("temporary debris")
	}
}

func TestETFCompanionRefusals(t *testing.T) {
	v := forwardFixture(t, 126)
	path := collectorPath(t)
	raw := forwardJSON(t, v)
	if err := os.WriteFile(path, raw, 0600); err != nil {
		t.Fatal(err)
	}
	main, extra, err := forwardRecords(raw, v.AsOf, true)
	if err != nil {
		t.Fatal(err)
	}
	for _, kind := range []string{"symlink", "hardlink", "mode", "schema", "status", "locked", "oversized", "wrong-primary"} {
		t.Run(kind, func(t *testing.T) {
			dir := collectorScratch(t)
			dest := filepath.Join(dir, lowVolName)
			data := extra
			switch kind {
			case "schema":
				data = main
			case "status":
				data = bytes.Replace(extra, []byte(lowVolStatus), []byte("QUALIFIED"), 1)
			case "locked":
				data = bytes.Replace(extra, []byte(`"tier3_locked":true`), []byte(`"tier3_locked":false`), 1)
			case "wrong-primary":
				dest = filepath.Join(dir, forwardName)
			case "oversized":
				data = bytes.Repeat([]byte("x"), forwardLimit+1)
			}
			if kind == "symlink" || kind == "hardlink" {
				target := collectorPath(t)
				if err := os.WriteFile(target, data, 0600); err != nil {
					t.Fatal(err)
				}
				link := os.Link
				if kind == "symlink" {
					link = os.Symlink
				}
				if err := link(target, dest); err != nil {
					t.Fatal(err)
				}
			} else if err := os.WriteFile(dest, data, 0600); err != nil {
				t.Fatal(err)
			}
			if kind == "mode" {
				if err := os.Chmod(dest, 0400); err != nil {
					t.Fatal(err)
				}
			}
			info, err := os.Lstat(dest)
			if err != nil {
				t.Fatal(err)
			}
			if receipt, err := runForward(t, path, dir, v.AsOf, "-lowvol"); err == nil || receipt != "" {
				t.Fatal("unsafe write")
			}
			if files, err := os.ReadDir(dir); err != nil || len(files) != 1 {
				t.Fatal("partial publication or temporary debris")
			}
			if after, err := os.Lstat(dest); err != nil || !os.SameFile(info, after) {
				t.Fatal("unsafe destination changed")
			}
		})
	}
	dir := collectorScratch(t)
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if writeForward(ctx, dir, main, extra) == nil {
		t.Fatal("published after cancellation")
	}
	if files, err := os.ReadDir(dir); err != nil || len(files) != 0 {
		t.Fatal("cancelled output")
	}
}
