package server

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"gelt/internal/money"
	"gelt/internal/observer"
)

const driftSetting = "GELT_COBALT_DRIFT_REPORT"

// Use the audit producer itself, including its comparison before wire rounding.
func driftFixture(t *testing.T, threshold string, fees ...string) string {
	t.Helper()
	var shadow, paper strings.Builder
	for i, fee := range fees {
		row := `{"idempotency_key":"private-fill-` + string(rune('a'+i)) + `","symbol":"BTC/USD","side":"buy","fill_price":"100","fee_bps":"`
		shadow.WriteString(row + "0\"}\n")
		paper.WriteString(row + fee + "\"}\n")
	}
	report, err := observer.CompareShadowVsPaperFills([]byte(shadow.String()), []byte(paper.String()), money.MustParse(threshold))
	mustCobalt(t, err)
	raw, err := json.Marshal(report)
	mustCobalt(t, err)
	return string(raw) + "\n"
}

func driftState(t *testing.T, h http.Handler) venueDriftView {
	t.Helper()
	body := opsRequest(t, h, "GET", "/api/state?venue_drift=private-marker&fail_closed=false", 200)
	for _, private := range []string{"private-", "50/3", "spread_floor_adjustment", "idempotency_key", "recommend_action", "BTC/USD"} {
		if strings.Contains(body, private) {
			t.Fatalf("leaked %q", private)
		}
	}
	var s consoleState
	mustCobalt(t, json.Unmarshal([]byte(body), &s))
	if !s.Forward.Tier3Locked || s.Forward.Route != "ROUTE_SHADOW_ONLY" || s.Forward.OwnerFloor != "0.000207247" {
		t.Fatal("forward lock changed")
	}
	return s.VenueDrift
}

func TestCobaltDriftBoundary(t *testing.T) {
	path := filepath.Join(clockFixtureDir(t), "private-drift.json")
	t.Setenv(driftSetting, "")
	off := NewCobaltConsole(CobaltFiles{})
	t.Setenv(driftSetting, path)
	c := NewCobaltConsole(CobaltFiles{}).(*console)
	t.Setenv(driftSetting, "")
	if v := driftState(t, off); v.Status != "unavailable" || v.Median != nil || v.RecommendedAction != "" {
		t.Fatal(v)
	}
	// Walk the same epsilon both ways. The last significant digit can
	// disappear in the audit display while the action must still survive.
	last := c.fingerprint()
	for _, tc := range []struct{ fee, status, shown string }{
		{"0", "healthy", "0.000000000000"},
		{"9.999999999999", "healthy", "9.999999999999"},
		{"10", "healthy", "10.000000000000"},
		{"10.0000000000001", "slippage_drift", "10.000000000000"},
		{"10.000000000001", "slippage_drift", "10.000000000001"},
		{"10.0000000000001", "slippage_drift", "10.000000000000"},
		{"10", "healthy", "10.000000000000"},
		{"9.999999999999", "healthy", "9.999999999999"},
	} {
		raw := driftFixture(t, "0", tc.fee)
		writeBench(t, path, raw)
		v := driftState(t, c)
		if v.Status != tc.status || v.FailClosed || v.Median == nil || v.Median.String() != tc.shown ||
			(v.RecommendedAction == "DEMOTE_SLIPPAGE_DRIFT") != (tc.status == "slippage_drift") {
			t.Fatal(tc, v)
		}
		c.checked = time.Time{}
		if next := c.fingerprint(); next == last {
			t.Fatal("drift-only change did not invalidate stream")
		} else {
			last = next
		}
		if string(readDriftReport(path)) != raw {
			t.Fatal("publication changed")
		}
	}
	opsRequest(t, c, "POST", "/api/state", 405)
	opsRequest(t, c, "GET", "/api/venue_drift", 404)
	opsRequest(t, c, "GET", "/api/demote", 404)
	mustCobalt(t, os.Remove(path))
	if v := driftState(t, c); !v.FailClosed || v.Median != nil {
		t.Fatal("withdrawal retained success", v)
	}
}

func TestCobaltDriftCustomThreshold(t *testing.T) {
	path := filepath.Join(clockFixtureDir(t), "audit.json")
	for _, tc := range []struct{ raw, status string }{
		{driftFixture(t, "20", "11"), "above_limit"},
		{driftFixture(t, "5", "6"), "slippage_drift"},
		{driftFixture(t, "0", "0", "0.000000000001"), "healthy"},
		{driftFixture(t, "0", "2", "15", "28", "30"), "slippage_drift"},
	} {
		writeBench(t, path, tc.raw)
		if v := venueDrift(path); v.Status != tc.status || v.Median == nil || v.FailClosed {
			t.Fatal(v)
		}
	}
}

func TestCobaltDriftInvalid(t *testing.T) {
	path := filepath.Join(clockFixtureDir(t), "audit.json")
	t.Setenv(driftSetting, path)
	h := NewCobaltConsole(CobaltFiles{})
	raw := driftFixture(t, "0", "0")
	alert := driftFixture(t, "0", "11")
	closed, err := observer.CompareShadowVsPaperFills(nil, nil, money.Int(0))
	if err == nil {
		t.Fatal("invalid synthetic audit succeeded")
	}
	failure, err := json.Marshal(closed)
	mustCobalt(t, err)
	replace := func(body, from, to string) string {
		t.Helper()
		next := strings.Replace(body, from, to, 1)
		if next == body {
			t.Fatal(from)
		}
		return next
	}
	median := `"median_abs_drift_bps":"0.000000000000"`
	for _, bad := range []string{
		"", "null", "{}", "{", raw + "{}", raw + "\xff", string(failure),
		replace(raw, median+",", ""), replace(raw, median, median+","+median),
		replace(raw, median, `"median_abs_drift_bps":null`), replace(raw, median, `"median_abs_drift_bps":0`),
		replace(raw, median, `"median_abs_drift_bps":"50/3"`), replace(raw, median, `"median_abs_drift_bps":"-1"`),
		replace(raw, median, `"median_abs_drift_bps":"-0.000000000000"`),
		replace(raw, median, `"median_abs_drift_bps":"1e1"`), replace(raw, median, `"median_abs_drift_bps":"1"`),
		replace(raw, "fail_closed", "Fail_closed"), replace(raw, `"fail_closed":false,`, ""),
		replace(raw, "false", "null"), replace(raw, "false", "true"), replace(raw, "false", `false,"tier3_locked":false`),
		replace(raw, `"matched":1`, `"matched":0`), replace(raw, `"unmatched_shadow":0`, `"unmatched_shadow":-1`),
		replace(raw, `"fee_bps":"0.000000000000"`, `"fee_bps":"50/3"`),
		replace(raw, `"fee_bps":"0.000000000000","abs_fee_bps":"0.000000000000"`,
			`"fee_bps":"11.000000000000","abs_fee_bps":"11.000000000000"`),
		replace(alert, "recommend_action", "recommended_action"), replace(alert, "DEMOTE_SLIPPAGE_DRIFT", "private-marker"),
		replace(alert, "SLIPPAGE_DRIFT", "private-marker"), replace(alert, `"BTC/USD":"0.000000000000"`, `"BTC/USD":"50/3"`),
	} {
		writeBench(t, path, bad)
		if v := driftState(t, h); v.Status != "fail_closed" || !v.FailClosed || v.Median != nil || v.RecommendedAction != "" {
			t.Fatal(bad, v)
		}
	}
}

func TestCobaltDriftComponentRounding(t *testing.T) {
	path := filepath.Join(clockFixtureDir(t), "audit.json")
	// Two 0.6-unit inputs round up separately, while their sum rounds to
	// one unit. Reverse the pair to exercise the signed negative case.
	a := []byte(`{"idempotency_key":"synthetic","symbol":"BTC/USD","side":"buy","fill_price":"100","fee_bps":"0","decision_price":"100"}`)
	b := []byte(`{"idempotency_key":"synthetic","symbol":"BTC/USD","side":"buy","fill_price":"100.000000000000006","fee_bps":"0.0000000000006","decision_price":"100"}`)
	for range 2 {
		report, err := observer.CompareShadowVsPaperFills(a, b, money.Int(10))
		mustCobalt(t, err)
		raw, err := json.Marshal(report)
		mustCobalt(t, err)
		writeBench(t, path, string(raw))
		v := venueDrift(path)
		if v.Status != "healthy" || v.Median == nil || v.Median.String() != "0.000000000001" {
			t.Fatal(v)
		}
		// Change both fee fields together. The sum now misses by two units.
		bad := strings.ReplaceAll(string(raw), `fee_bps":"0.000000000001"`, `fee_bps":"0.000000000002"`)
		bad = strings.ReplaceAll(bad, `fee_bps":"-0.000000000001"`, `fee_bps":"-0.000000000002"`)
		writeBench(t, path, bad)
		if v := venueDrift(path); !v.FailClosed || v.Median != nil {
			t.Fatal("inconsistent slippage", v)
		}
		a, b = b, a
	}
}

func TestCobaltDriftConfinement(t *testing.T) {
	dir := clockFixtureDir(t)
	path := filepath.Join(dir, "audit.json")
	raw := driftFixture(t, "0", "2")
	exact := raw + strings.Repeat(" ", 256*1024-len(raw))
	writeBench(t, path, exact)
	if venueDrift(path).Status != "healthy" {
		t.Fatal("rejected boundary")
	}
	reject := func(p string) {
		t.Helper()
		if len(readDriftReport(p)) != 0 || !venueDrift(p).FailClosed {
			t.Fatal("unsafe publication", p)
		}
	}
	writeBench(t, path, exact+" ")
	reject(path)
	writeBench(t, path, raw)
	reject("audit.json")
	reject(dir + "/./audit.json")
	reject(dir + "/../" + filepath.Base(dir) + "/audit.json")
	reject(dir)
	link := filepath.Join(dir, "other.json")
	mustCobalt(t, os.Symlink(path, link))
	reject(link)
	mustCobalt(t, os.Remove(link))
	mustCobalt(t, os.Link(path, link))
	reject(path)
	mustCobalt(t, os.Remove(link))
	mustCobalt(t, syscall.Mkfifo(link, 0600))
	reject(link)
	mustCobalt(t, os.Chmod(path, 0644)) // #nosec G302 -- deliberately unsafe synthetic publication.
	reject(path)
	mustCobalt(t, os.Chmod(path, 0600))
	mustCobalt(t, os.Chmod(dir, 0755)) // #nosec G302 -- exercise private directory gate.
	reject(path)
	mustCobalt(t, os.Chmod(dir, 0700)) // #nosec G302 -- restore private directory.
	mustCobalt(t, os.Rename(dir, dir+"-real"))
	mustCobalt(t, os.Symlink(dir+"-real", dir))
	reject(path)
}
