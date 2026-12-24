//go:build linux

package shadow_e2e

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"gelt/internal/etfshadow"
	"gelt/internal/money"
)

func digestTree714(t *testing.T, root string) string {
	t.Helper()
	h := sha256.New()
	dir, err := os.OpenRoot(root)
	check(t, err)
	defer func() { check(t, dir.Close()) }()
	check(t, fs.WalkDir(dir.FS(), ".", func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		if _, err = fmt.Fprintln(h, path, info.Mode(), info.ModTime()); err != nil {
			return err
		}
		if info.Mode().IsRegular() {
			data, err := dir.ReadFile(path)
			if err != nil {
				return err
			}
			h.Write(data)
		}
		return nil
	}))
	return fmt.Sprintf("%x", h.Sum(nil))
}

func digestCrypto714(t *testing.T, root string, day time.Time) string {
	t.Helper()
	generation := fmt.Sprintf("close-%d", day.Unix())
	parent := filepath.Join(root, "state", "forward")
	dir := filepath.Join(parent, generation)
	check(t, os.MkdirAll(dir, 0700))
	check(t, os.Symlink(generation, filepath.Join(parent, "current")))
	data := fmt.Sprintf(`{"Schema":"gelt.synthetic.replay.v1","Source":{"Mode":"replay"},"Fleet":[{"strategy_id":"private-sentinel","mode":"replay","Freshness":"current","bar_ts":%q,"Bars":3,"Equity":"1/3"}]}`, day.AddDate(0, 0, -1).Format(time.RFC3339))
	return matrixWrite(t, dir, "fleet.export.json", []byte(data))
}

func digestETF714(t *testing.T, root string, now time.Time) string {
	t.Helper()
	sessions, err := etfshadow.Sessions(now)
	status := "current"
	if err != nil {
		status = "unavailable"
		now = time.Date(2025, 7, 3, 18, 0, 0, 0, time.UTC)
		sessions, err = etfshadow.Sessions(now)
		check(t, err)
	}
	var books []string
	for _, cap := range []int64{225, 450} {
		for _, bps := range []int{5, 10, 15} {
			var d *etfshadow.Decision
			if i := (len(sessions) - 1) / 5 * 5; i >= 120 {
				d = &etfshadow.Decision{Signal: sessions[i], Cash: money.Int(cap)}
				if i+1 < len(sessions) {
					d.Execution = &sessions[i+1]
				}
			}
			raw, err := json.Marshal(d)
			check(t, err)
			books = append(books, fmt.Sprintf(`{"sleeve":%d,"bps":%d,"held":"","target":"","latest_decision":%s,"equity":%d,"spy_equity":%d}`, cap, bps, raw, cap, cap))
		}
	}
	data := fmt.Sprintf(`{"schema":"gelt.etf.forward.v1","tape_sha256":%q,"calendar":%q,"as_of":%q,"tier3_locked":true,"route":"ROUTE_SHADOW_ONLY","books":[%s]}`, strings.Repeat("a", 64), etfshadow.Calendar, now.Format(time.RFC3339Nano), strings.Join(books, ","))
	dir := filepath.Join(root, "etf-forward")
	check(t, os.Mkdir(dir, 0700))
	matrixWrite(t, dir, "etf.forward.json", []byte(data))
	return status
}

func TestDailyDigestCLI(t *testing.T) {
	t.Setenv("GOTMPDIR", "/tmp") // Keep fixture trees outside any repository.
	bin := benchBinary704(t)
	now := time.Now().UTC()
	day := now.Truncate(24 * time.Hour)
	empty, full, partial := matrixDir(t), matrixDir(t), matrixDir(t)
	digestCrypto714(t, full, day)
	digestCrypto714(t, partial, day.AddDate(0, 0, -3))
	etfStatus := digestETF714(t, full, now)
	var quotes []string
	expiry := day.AddDate(0, 0, 14).Format("060102")
	for _, symbol := range []string{"IBIT", "QQQ", "SPY"} {
		quotes = append(quotes, fmt.Sprintf(`{"symbol":"%s%sC00001000","bid":"1.12345","ask":"2","timestamp":%q}`, symbol, expiry, day.Format(time.RFC3339)))
	}
	raw := []byte(fmt.Sprintf(`{"utc_date":%q,"feed":"indicative","quotes":[%s]}`, day.Format(time.DateOnly), strings.Join(quotes, ",")))
	dir := filepath.Join(full, "options-snapshots")
	check(t, os.Mkdir(dir, 0700))
	matrixWrite(t, dir, fmt.Sprintf("%x.json", sha256.Sum256(raw)), raw)
	watch := matrixWrite(t, full, "watch", []byte("# private-sentinel\nSPY"+expiry+"C00001000\n"))
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	run := func(root, format string, refuse bool, extra ...string) []byte {
		t.Helper()
		args := append([]string{"-op", "daily-digest", "-shadow-root", root}, extra...)
		if format != "" {
			args = append(args, "-format", format)
		}
		cmd := exec.CommandContext(ctx, bin, args...) // #nosec G204 -- offline test binary and synthetic paths
		cmd.Env = []string{}
		var stdout, stderr bytes.Buffer
		cmd.Stdout, cmd.Stderr = &stdout, &stderr
		err := cmd.Run()
		if ctx.Err() != nil || (err != nil) != refuse || refuse && stdout.Len() != 0 || !refuse && stderr.Len() != 0 {
			t.Fatalf("digest exit %v, stdout %q, stderr %q", err, stdout.String(), stderr.String())
		}
		for _, private := range []string{root, watch, "private-sentinel", "1/3", "1.12345", "C00001000"} {
			if strings.Contains(stdout.String()+stderr.String(), private) {
				t.Fatal("unredacted output")
			}
		}
		return stdout.Bytes()
	}
	for _, root := range []string{full, partial, empty} {
		before := digestTree714(t, root)
		var extra []string
		crypto, etf, options := "unavailable", "unavailable", "unavailable"
		switch root {
		case full:
			crypto, etf, options = "current", etfStatus, etfStatus
			extra = []string{"-watch-file", watch}
		case partial:
			crypto = "stale"
		}
		data := run(root, "json", false, extra...)
		var d struct {
			Crypto, ETF, Options struct{ Status string }
			Qualification        []struct {
				SHA    string `json:"sha256"`
				Status string
			}
		}
		check(t, json.Unmarshal(data, &d))
		if d.Crypto.Status != crypto || d.ETF.Status != etf || d.Options.Status != options || len(d.Qualification) != 3 {
			t.Fatal(string(data))
		}
		md := string(run(root, "md", false, extra...))
		if len(strings.Split(strings.TrimSpace(md), "\n")) > 40 || !strings.Contains(md, "Crypto — "+crypto) || !strings.Contains(md, "ETF ($225, 5 bps) — "+etf) || !strings.Contains(md, "Options — "+options) {
			t.Fatal(md)
		}
		for _, p := range d.Qualification {
			if p.Status != "NOT_QUALIFIED" || len(p.SHA) != 64 || !strings.Contains(md, p.SHA) {
				t.Fatal(md)
			}
		}
		for _, s := range []string{"indicative ≠ OPRA", "2500.00", "ROUTE_SHADOW_ONLY", "tier3_locked", "NOT_QUALIFIED"} {
			if !strings.Contains(md, s) || !bytes.Contains(data, []byte(s)) {
				t.Fatal(s)
			}
		}
		if root == full {
			if !bytes.Equal(data, run(root, "", false, extra...)) {
				t.Fatal("noncanonical default")
			}
			for _, field := range []string{`"tier3_locked":true`, `"sleeve_count":1`, `"fresh_sleeves":1`, `"holding":"CASH"`, `"equity_usd":"225.00"`, `"active_watch_count":1`, `"quote_count":3`, `"roots":["IBIT","QQQ","SPY"]`, `"quote_freshness":"unavailable"`, `"options_live_unlock_usd":"2500.00"`} {
				if !bytes.Contains(data, []byte(field)) {
					t.Fatal(string(data))
				}
			}
			if !strings.Contains(md, "Active watch — 1") || !strings.Contains(md, "equity $225.00") || !strings.Contains(md, "3 quotes") {
				t.Fatal(md)
			}
		}
		if before != digestTree714(t, root) {
			t.Fatal("digest wrote to input tree")
		}
	}
	check(t, os.Symlink(full, filepath.Join(empty, "etf-forward")))
	run(empty, "md", true)
	run(filepath.Join(empty, "etf-forward"), "json", true)
	run(full, "json", true, "-op", "collect-options", "-watch-file", watch)
}

func TestDailyDigestLowVolCLI(t *testing.T) {
	t.Setenv("GOTMPDIR", "/tmp")
	bin := benchBinary704(t)
	root := matrixDir(t)
	dir := filepath.Join(root, "etf-forward")
	check(t, os.Mkdir(dir, 0700))
	digestCrypto714(t, root, time.Now().UTC().Truncate(24*time.Hour))
	path := matrixWrite(t, matrixDir(t), "synthetic.json", lowVolFixture718(t))
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	op := matrixOperator{ctx: ctx, bin: bin}
	publish := []string{"-op", "simulate-etf-shadow", "-tape", path, "-out", dir}
	op.run(t, publish...)
	var primary json.RawMessage
	checkDigest := func(want bool) {
		t.Helper()
		before := digestTree714(t, root)
		args := []string{"-op", "daily-digest", "-shadow-root", root}
		raw := op.run(t, args...)
		var d struct {
			ETF    json.RawMessage `json:"etf"`
			Crypto struct{ Status string }
			LowVol struct {
				Status, Strategy, Qualification, Holding, Target string
				Equity                                           string `json:"equity_usd"`
				Date                                             string `json:"latest_utc_date"`
			} `json:"etf_lowvol"`
		}
		check(t, json.Unmarshal(raw, &d))
		if primary == nil {
			primary = d.ETF
		}
		require(t, len(primary) > 0 && bytes.Equal(primary, d.ETF) && d.Crypto.Status == "current", "primary clocks changed")
		cmd := exec.CommandContext(ctx, bin, append(args, "-format", "md")...) // #nosec G204 -- offline test binary and fixture
		cmd.Env = []string{}
		md, err := cmd.Output()
		check(t, err)
		require(t, len(bytes.Split(bytes.TrimSpace(md), []byte("\n"))) <= 40 && !bytes.Contains(md, []byte(root)) && !bytes.Contains(raw, []byte(root)), "brief bounds")
		l := d.LowVol
		if want {
			require(t, l.Status == "stale" && l.Date == "2025-07-08" && l.Strategy == "macro6_lowvol_60" && l.Qualification == "NOT_QUALIFIED" && l.Holding == "GLD" && l.Target == "GLD" && l.Equity == "259.82", "low-vol projection", l)
			require(t, bytes.Contains(md, []byte("macro6_lowvol_60")) && bytes.Contains(md, []byte("$259.82")), "missing companion brief")
		} else {
			require(t, l.Status == "unavailable" && l.Equity == "" && l.Holding == "" && l.Strategy == "" && bytes.Contains(md, []byte("ETF low-vol ($225, 5 bps) — unavailable")), "unavailable companion", l)
		}
		require(t, before == digestTree714(t, root), "digest mutated shadow publications")
	}
	checkDigest(false)
	op.run(t, append(publish, "-lowvol")...)
	_, calendarErr := etfshadow.Sessions(time.Now().UTC())
	checkDigest(calendarErr == nil)
	// Advance only the primary. A byte-distinct valid tape with the same
	// session must invalidate the companion, even if all balances match.
	check(t, os.WriteFile(path, append(lowVolFixture718(t), '\n'), 0600))
	op.run(t, publish...)
	primary = nil
	checkDigest(false)
	matrixWrite(t, dir, "etf.lowvol.forward.json", []byte("{"))
	checkDigest(false)
}
