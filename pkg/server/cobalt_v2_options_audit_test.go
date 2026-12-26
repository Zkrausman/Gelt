package server

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"gelt/internal/options"
)

const auditSetting = "GELT_COBALT_OPTIONS_AUDIT"

// The compiled offline exporter is the positive control. SPY has an exact
// 50/3 bps quote, QQQ a zero spread and IBIT only a stale observation.
func publishAuditFixture(t *testing.T, binary string, verified bool) (string, string) {
	t.Helper()
	dir := clockFixtureDir(t)
	rows := []string{}
	terms := map[string]json.RawMessage{}
	for _, q := range [][4]string{
		{"IBIT250221C00100000", "1.01", "1.02", "2025-02-05"},
		{"QQQ250221C00100000", "1.25", "1.25", "2025-02-06"},
		{"SPY250221C00100000", "5.99", "6.00", "2025-02-06"},
		{"SPY250221C00102000", "5.09", "5.10", "2025-02-06"},
	} {
		rows = append(rows, fmt.Sprintf(`{"symbol":"%s","bid":"%s","ask":"%s","timestamp":"%sT00:00:00Z"}`, q[0], q[1], q[2], q[3]))
		terms[q[0]] = json.RawMessage(`{"multiplier":"100","deliverable_shares":"100","adjusted":false}`)
	}
	data := `{"utc_date":"2025-02-06","feed":"indicative","quotes":[` + strings.Join(rows, ",") + `]}`
	writeBench(t, filepath.Join(dir, fmt.Sprintf("%x.json", sha256.Sum256([]byte(data)))), data)
	if !verified {
		terms = nil
	}
	return exportAuditFixture(t, binary, dir, terms)
}

func exportAuditFixture(t *testing.T, binary, dir string, terms map[string]json.RawMessage) (string, string) {
	t.Helper()
	out := clockFixtureDir(t)
	path := filepath.Join(out, "audit.json")
	args := []string{"-op", "audit-options-corpus", "-dir", dir, "-out", path}
	if terms != nil {
		raw, err := json.Marshal(terms)
		mustCobalt(t, err)
		file := filepath.Join(out, "terms.json")
		writeBench(t, file, string(raw))
		args = append(args, "-contract-terms-file", file)
	}
	cmd := exec.CommandContext(t.Context(), binary, args...) // #nosec G204 -- local fixture executable and test-owned files.
	cmd.Dir, cmd.Env = out, []string{"HOME=" + out, "PATH=" + out}
	raw, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("offline audit: %v %s", err, raw)
	}
	saved, err := os.ReadFile(filepath.Clean(path))
	mustCobalt(t, err)
	if string(raw) != string(saved) || !strings.HasSuffix(string(raw), "\n") {
		t.Fatal("export differs from stdout")
	}
	return path, string(raw)
}

func auditState(t *testing.T, h http.Handler, want string) optionsAuditView {
	t.Helper()
	body := opsRequest(t, h, "GET", "/api/state?options_audit=private.json&qualification=PASS", 200)
	for _, bad := range []string{"SPY250221", "private.json", "debit_candidates", "unverified_contract_quotes", "50/3", "PASS", "drawdown_episodes", "peak_equity", "denominator"} {
		if strings.Contains(body, bad) {
			t.Fatalf("unexpected private field %q", bad)
		}
	}
	var doc struct {
		Audit optionsAuditView `json:"options_audit"`
	}
	mustCobalt(t, json.Unmarshal([]byte(body), &doc))
	v := doc.Audit
	if v.Status != want || !v.Tier3Locked || v.Route != "ROUTE_SHADOW_ONLY" || v.Qualification != "NOT_QUALIFIED" ||
		v.Feed != "indicative" || v.Disclaimer != "Indicative != OPRA" || v.Unlock != "2500.00" {
		t.Fatalf("unexpected audit: %+v", v)
	}
	if want == "UNAVAILABLE" && (v.Roots != nil || v.Terms != "" || v.Captures != 0) {
		t.Fatal("unavailable retained results")
	}
	return v
}

func TestCobaltOptionsAudit(t *testing.T) {
	binary := buildCobaltFixtureTool(t, "./cmd/gelt-shadow-fleet")
	path, raw := publishAuditFixture(t, binary, true)
	t.Setenv(auditSetting, "")
	off := NewCobaltConsole(CobaltFiles{})
	t.Setenv(auditSetting, path)
	on := NewCobaltConsole(CobaltFiles{}).(*console)
	t.Setenv(auditSetting, path+".missing")
	auditState(t, off, "UNAVAILABLE")
	auditState(t, NewCobaltConsole(CobaltFiles{}), "UNAVAILABLE")
	v := auditState(t, on, "AVAILABLE")
	spy, qqq, ibit := v.Roots["SPY"], v.Roots["QQQ"], v.Roots["IBIT"]
	if v.Terms != "VERIFIED_STANDARD_CONTRACTS" || v.Captures != 1 || len(v.Roots) != 3 ||
		spy.Median == nil || spy.P90 == nil || spy.Median.String() != "18.14" || spy.P90.String() != "19.61" ||
		spy.Debit != 1 || spy.Credit != 1 || qqq.Median == nil || qqq.Median.String() != "0.00" ||
		qqq.P90 == nil || qqq.P90.String() != "0.00" || ibit.Stale != 1 || ibit.Median != nil || ibit.P90 != nil {
		t.Fatalf("bad audit projection: %+v", v)
	}
	after, err := os.ReadFile(filepath.Clean(path))
	mustCobalt(t, err)
	if string(after) != raw {
		t.Fatal("changed audit")
	}
	page := opsRequest(t, on, "GET", "/", 200)
	for _, s := range []string{"Options Corpus Audit", "optionsAudit(s.options_audit)", "optionsAudit(null)", "s.forward_episodes", "episode-pill", "Eligible pairs"} {
		if !strings.Contains(page, s) {
			t.Errorf("missing %q", s)
		}
	}
	opsRequest(t, on, "POST", "/api/state", 405)
	opsRequest(t, on, "GET", "/api/options-audit", 404)
	hash := on.fingerprint()
	replacement, _ := publishAuditFixture(t, binary, false)
	mustCobalt(t, os.Rename(replacement, path))
	v = auditState(t, on, "AVAILABLE")
	if v.Terms != "UNVERIFIED_CONTRACT_TERMS" || v.Roots["SPY"].Debit != 0 || v.Roots["SPY"].Credit != 0 {
		t.Fatal("unverified candidates presented as eligible")
	}
	on.checked = time.Time{}
	if hash == on.fingerprint() {
		t.Fatal("refresh ignored replacement")
	}
	mustCobalt(t, os.Remove(path))
	auditState(t, on, "UNAVAILABLE")
	t.Run("split", func(t *testing.T) { checkSplitCaptures(t, binary) })
	t.Run("private", func(t *testing.T) { checkAuditFiles(t, raw) })
	t.Run("invalid", func(t *testing.T) { checkAuditSchema(t, raw) })
}

// A vertical requires both legs in the same capture. Even matching
// aggregate and root counts cannot pair two single-quote captures.
func checkSplitCaptures(t *testing.T, binary string) {
	dir := clockFixtureDir(t)
	terms := map[string]json.RawMessage{}
	for _, day := range []string{"2025-02-05", "2025-02-06"} {
		var rows []string
		for _, symbol := range []string{"QQQ250221C00100000", "SPY250221C00100000"} {
			rows = append(rows, fmt.Sprintf(`{"symbol":"%s","bid":"1.01","ask":"1.02","timestamp":"%sT00:00:00Z"}`, symbol, day))
			terms[symbol] = json.RawMessage(`{"multiplier":"100","deliverable_shares":"100","adjusted":false}`)
		}
		data := fmt.Sprintf(`{"utc_date":"%s","feed":"indicative","quotes":[%s]}`, day, strings.Join(rows, ","))
		writeBench(t, filepath.Join(dir, fmt.Sprintf("%x.json", sha256.Sum256([]byte(data)))), data)
	}
	path, raw := exportAuditFixture(t, binary, dir, terms)
	t.Setenv(auditSetting, path)
	h := NewCobaltConsole(CobaltFiles{})
	if v := auditState(t, h, "AVAILABLE"); v.Captures != 2 || v.Roots["SPY"].Debit != 0 {
		t.Fatal("expected two independent single-quote SPY captures")
	}
	var report options.CorpusAudit
	mustCobalt(t, json.Unmarshal([]byte(raw), &report))
	for _, stats := range []*options.CorpusStats{report.Roots["SPY"], &report.Aggregate} {
		stats.DebitCandidates, stats.EligibleDebitPairs = 1, 1
	}
	bad, err := json.Marshal(report)
	mustCobalt(t, err)
	writeBench(t, path, string(bad)+"\n")
	auditState(t, h, "UNAVAILABLE")
}

func checkAuditFiles(t *testing.T, raw string) {
	dir := clockFixtureDir(t)
	path := filepath.Join(dir, "audit.json")
	writeBench(t, path, raw)
	t.Setenv(auditSetting, path)
	h := NewCobaltConsole(CobaltFiles{})
	auditState(t, h, "AVAILABLE")
	link := filepath.Join(dir, "link")
	alias := filepath.Join(t.TempDir(), "alias")
	mustCobalt(t, os.Symlink(path, link))
	mustCobalt(t, os.Symlink(dir, alias))
	for _, bad := range []string{"audit.json", dir, dir + "/./audit.json", link, filepath.Join(alias, "audit.json")} {
		t.Setenv(auditSetting, bad)
		auditState(t, NewCobaltConsole(CobaltFiles{}), "UNAVAILABLE")
	}
	for _, mode := range []os.FileMode{0400, 0640, 0644, 0700} {
		mustCobalt(t, os.Chmod(path, mode))
		auditState(t, h, "UNAVAILABLE")
	}
	mustCobalt(t, os.Chmod(path, 0600))
	auditState(t, h, "AVAILABLE")
	mustCobalt(t, os.Link(path, filepath.Join(dir, "alias")))
	auditState(t, h, "UNAVAILABLE")
}

func checkAuditSchema(t *testing.T, raw string) {
	path := filepath.Join(clockFixtureDir(t), "audit.json")
	t.Setenv(auditSetting, path)
	h := NewCobaltConsole(CobaltFiles{})
	reject := func(bad string) {
		t.Helper()
		if bad == raw {
			t.Fatal("ineffective mutation")
		}
		writeBench(t, path, bad)
		auditState(t, h, "UNAVAILABLE")
	}
	for _, bad := range []string{"", strings.TrimSpace(raw), raw + " ", raw + "{}", strings.Repeat(" ", benchLimit+1), "{\xff}"} {
		reject(bad)
	}
	for _, m := range [][2]string{
		{`"tier3_locked":true`, `"tier3_locked":false`}, {"ROUTE_SHADOW_ONLY", "other"}, {"2500.00", "0.00"},
		{"indicative", "other"}, {"Indicative != OPRA", "anything"}, {"NOT_QUALIFIED", "PASS"},
		{"VERIFIED_STANDARD_CONTRACTS", "UNVERIFIED_CONTRACT_TERMS"}, {"IBIT", "OTHER"},
		{`"close_dte":2`, `"close_dte":1`}, {`"rejected_stale":1`, `"rejected_stale":-1`},
		{`"quotes":1`, `"quotes":1,"quotes":1`}, {`"quotes":1`, `"Quotes":1`}, {`"quotes":1`, `"quotes":1,"extra":0`},
		{`"eligible_debit_pairs":0,`, ""}, {`"eligible_credit_pairs":0`, `"eligible_credit_pairs":null`},
		{`"median_spread_drag_bps":null`, `"median_spread_drag_bps":0`},
		{`"median_spread_drag_bps":0`, `"median_spread_drag_bps":null`},
		{`"median_spread_drag_bps":0`, `"median_spread_drag_bps":"0"`},
		{`"p90_spread_drag_bps":0`, `"p90_spread_drag_bps":0.00`},
		{`"eligible_debit_pairs":1`, `"eligible_debit_pairs":2`},
		{`"p90_spread_drag_bps":0`, `"p90_spread_drag_bps":10000`},
	} {
		reject(strings.Replace(raw, m[0], m[1], 1))
	}
	var report options.CorpusAudit
	mustCobalt(t, json.Unmarshal([]byte(raw), &report))
	report.Aggregate.EligibleCreditPairs = 0
	bad, err := json.Marshal(report)
	mustCobalt(t, err)
	reject(string(bad) + "\n")
}

func TestCobaltForwardEpisodeSummary(t *testing.T) {
	f := newForwardInputs(t)
	fixed, inverse := f.publishSeries(t, 90, func(i int) int {
		if i == 89 {
			return 118
		}
		if i == 64 || i == 71 || i == 78 {
			return 100 + i - 5
		}
		return 100 + i
	})
	t.Setenv(fixedSetting, fixed)
	t.Setenv(inverseSetting, inverse)
	t.Setenv(auditSetting, "")
	h := NewCobaltConsole(CobaltFiles{}).(*console)
	read := func() forwardSummaries {
		t.Helper()
		var doc struct {
			Summaries forwardSummaries `json:"forward_episodes"`
		}
		body := opsRequest(t, h, "GET", "/api/state", 200)
		if strings.Contains(body, "drawdown_episodes") || strings.Contains(body, "peak_equity") || strings.Contains(body, "numerator") {
			t.Fatal("raw episode leaked")
		}
		mustCobalt(t, json.Unmarshal([]byte(body), &doc))
		return doc.Summaries
	}
	v := read()
	if v.Fixed == nil || v.InvVol == nil || v.Fixed.Count != 5 || v.InvVol.Count != 5 || v.Fixed.Worst == nil || v.InvVol.Worst == nil ||
		v.Fixed.Worst.String() != "18.47" || v.InvVol.Worst.String() != "12.44" {
		t.Fatalf("bad episode summaries: %+v %+v", v.Fixed, v.InvVol)
	}
	hash := h.fingerprint()
	raw, err := os.ReadFile(filepath.Clean(fixed))
	mustCobalt(t, err)
	var receipt barbellForwardReceipt
	mustCobalt(t, json.Unmarshal(raw, &receipt))
	write := func(r barbellForwardReceipt) {
		t.Helper()
		data, err := json.Marshal(r)
		mustCobalt(t, err)
		writeBench(t, fixed, string(data))
		if got := read(); got.Fixed != nil || got.InvVol == nil {
			t.Fatal("invalid or legacy history created a summary or hid sibling")
		}
	}
	legacy := receipt
	legacy.DrawdownEpisodes = nil
	write(legacy)
	h.checked = time.Time{}
	if hash == h.fingerprint() {
		t.Fatal("episode-only change did not trigger refresh")
	}
	legacy.DrawdownEpisodes = []barbellForwardEpisode{}
	write(legacy)
	receipt.DrawdownEpisodes[0].PeakToTroughSessions = 0
	write(receipt)
	empty, _ := f.publish(t, 2, 100)
	mustCobalt(t, os.Rename(empty, fixed))
	if summary := read().Fixed; summary == nil || summary.Count != 0 || summary.Worst != nil {
		t.Fatal("published empty episodes lost")
	}
	mustCobalt(t, os.Remove(fixed))
	if read().Fixed != nil {
		t.Fatal("withdrawn summary retained")
	}
}
