package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"gelt/internal/money"
	"gelt/internal/observer"
)

type driftGroup struct {
	symbol     string
	count      int
	price, fee string
}

// Exercise the actual audit producer with only synthetic, in-memory pairs.
func producerJSON(t *testing.T, groups ...driftGroup) string {
	t.Helper()
	var shadow, paper bytes.Buffer
	for _, g := range groups {
		for i := range g.count {
			identity := fmt.Sprintf(`"idempotency_key":"synthetic-%s-%d","symbol":%q,"side":"buy"`, g.symbol, i, g.symbol)
			fmt.Fprintf(&shadow, "{%s,\"fill_price\":\"100\",\"fee_bps\":\"0\"}\n", identity)
			fmt.Fprintf(&paper, "{%s,\"fill_price\":%q,\"fee_bps\":%q}\n", identity, g.price, g.fee)
		}
	}
	shadow.WriteString(`{"idempotency_key":"unused","symbol":"BTC/USD","side":"sell","fill_price":"100","fee_bps":"0"}`)
	audit, err := observer.CompareShadowVsPaperFills(shadow.Bytes(), paper.Bytes(), money.Decimal{})
	if err != nil || audit.UnmatchedShadow != 1 {
		t.Fatalf("synthetic audit %v %v", audit, err)
	}
	data, err := json.Marshal(audit)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func saveDrift(t *testing.T, raw string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "audit.json")
	if err := os.WriteFile(path, []byte(raw), 0600); err != nil {
		t.Fatal(err)
	}
	return path
}

func invokeFloors(t *testing.T, data string, current ...string) []floorJSON {
	t.Helper()
	var stdout, diag bytes.Buffer
	args := append([]string{"--recalibrate-floors", saveDrift(t, data)}, current...)
	if err := run(args, nil, &stdout, &diag); err != nil || diag.Len() != 0 || strings.Contains(stdout.String(), "synthetic-") {
		t.Fatalf("run %v output %s diag %s", err, stdout.String(), diag.String())
	}
	var result struct {
		Schema string      `json:"schema"`
		Max    string      `json:"max_floor_bps"`
		Floors []floorJSON `json:"floors"`
	}
	if err := json.Unmarshal(stdout.Bytes(), &result); err != nil || result.Schema != "gelt.execsim.spread_floors.v1" ||
		result.Max != "200" || len(result.Floors) != 6 {
		t.Fatalf("wire receipt %s err %v", stdout.String(), err)
	}
	var replay bytes.Buffer
	if err := run(args, nil, &replay, &diag); err != nil || !bytes.Equal(stdout.Bytes(), replay.Bytes()) {
		t.Fatalf("replay differed: %v %s", err, replay.String())
	}
	return result.Floors
}

func TestRecalibrateCLIProducer(t *testing.T) {
	raw := producerJSON(t, driftGroup{"BTC/USD", 14, "101", "0"},
		driftGroup{"ETH/USD", 15, "99.82", "0"}, driftGroup{"SOL/USD", 15, "100", "11.25"},
		driftGroup{"AVAX/USD", 15, "105", "0"}, driftGroup{"LTC/USD", 15, "100", "10"},
		driftGroup{"LINK/USD", 15, "100", "0"})
	rows := invokeFloors(t, raw)
	for i, want := range []struct {
		symbol, current, next, action, median string
		count                                 int
	}{
		{"BTC/USD", "20", "20", "HOLD_INSUFFICIENT_SAMPLES", "100.0000000000000", 14},
		{"ETH/USD", "20", "38", "RAISED_FLOOR", "18.0000000000000", 15},
		{"SOL/USD", "35", "47", "RAISED_FLOOR", "11.2500000000000", 15},
		{"AVAX/USD", "35", "200", "CAPPED_HALT_RECOMMENDED", "500.0000000000000", 15},
		{"LTC/USD", "35", "35", "HOLD_WITHIN_THRESHOLD", "10.0000000000000", 15},
		{"LINK/USD", "35", "35", "HOLD_WITHIN_THRESHOLD", "0.0000000000000", 15},
	} {
		d := rows[i]
		if d.Symbol != want.symbol || d.Current.String() != want.current || d.New.String() != want.next || d.Action != want.action ||
			d.Matched != want.count || d.Median == nil || d.Median.String() != want.median {
			t.Fatalf("got %+v want %+v", d, want)
		}
	}
}

func TestRecalibrateCLILocalMedian(t *testing.T) {
	raw := producerJSON(t, driftGroup{"BTC/USD", 15, "100.11", "0"}, driftGroup{"ETH/USD", 16, "100", "0"})
	if strings.Contains(raw, "spread_floor_adjustment_bps") {
		t.Fatal("expected a healthy global audit")
	}
	rows := invokeFloors(t, raw)
	if rows[0].New.String() != "31" || rows[1].New.String() != "20" || rows[2].Median != nil {
		t.Fatalf("global median replaced symbol evidence: %+v", rows)
	}
	raw = producerJSON(t, driftGroup{"BTC/USD", 14, "101", "0"}, driftGroup{"ETH/USD", 1, "101", "0"})
	rows = invokeFloors(t, raw)
	if rows[0].Matched != 14 || rows[1].Matched != 1 || rows[0].New.String() != "20" || rows[1].New.String() != "20" {
		t.Fatalf("pooled matches: %+v", rows)
	}
}

func refuseFloors(t *testing.T, args ...string) {
	t.Helper()
	var stdout, diag bytes.Buffer
	if err := run(append([]string{"--recalibrate-floors"}, args...), nil, &stdout, &diag); err == nil || stdout.Len() != 0 {
		t.Fatalf("expected refusal without output, err %v got %s", err, stdout.String())
	}
}

func TestRecalibrateCLIRefusesCorruption(t *testing.T) {
	raw := producerJSON(t, driftGroup{"BTC/USD", 15, "100.15", "0"})
	for _, edit := range [][2]string{
		{`"fail_closed":false`, `"fail_closed":true`},
		{`"fail_closed":false,`, ""},
		{`"fail_closed":false`, `"FAIL_CLOSED":false`},
		{`"matched":15`, `"matched":14,"matched":15`},
		{`"matched":15`, `"matched":16`},
		{`"unmatched_shadow":1`, `"unmatched_shadow":-1`},
		{`"unmatched_shadow":1`, `"unmatched_shadow":null`},
		{`"symbol":"BTC/USD"`, `"symbol":"ETH/USD","symbol":"BTC/USD"`},
		{`"symbol":"BTC/USD"`, `"symbol":"ETH/USD"`},
		{`"symbol":"BTC/USD"`, `"symbol":"XRP/USD"`},
		{`"side":"buy"`, `"side":"buy","matched":false`},
		{`"side":"buy"`, `"side":"buy","bar_utc":""`},
		{`"synthetic-BTC/USD-1"`, `"synthetic-BTC/USD-0"`},
		{`"fee_bps":"0.000000000000",`, ""},
		{`"fee_bps":"0.000000000000"`, `"fee_bps":0`},
		{`"fee_bps":"0.000000000000"`, `"fee_bps":"NaN"`},
		{`"abs_slippage_bps":"15.000000000000"`, `"abs_slippage_bps":"0"`},
		{`"BTC/USD":"15.000000000000"`, `"BTC/USD":"0","BTC\u002fUSD":"15.000000000000"`},
		{`"BTC/USD":"15.000000000000"`, `"ETH/USD":"15.000000000000"`},
	} {
		corrupt := strings.Replace(raw, edit[0], edit[1], 1)
		if corrupt == raw {
			t.Fatalf("fixture missing %q", edit[0])
		}
		t.Run(edit[1], func(t *testing.T) { refuseFloors(t, saveDrift(t, corrupt)) })
	}
	for _, bad := range []string{"", "{", raw + "{}", raw + "\xff", strings.Repeat(" ", floorReportLimit+1),
		`{"fail_closed":false,"matched":0,"unmatched_shadow":16,"threshold_bps":"10","median_abs_drift_bps":"0","fills":[]}`} {
		refuseFloors(t, saveDrift(t, bad))
	}
}

func TestRecalibrateCLIFileBoundary(t *testing.T) {
	path := saveDrift(t, producerJSON(t, driftGroup{"BTC/USD", 1, "100", "0"}))
	link := path + ".link"
	if err := os.Symlink(path, link); err != nil {
		t.Fatal(err)
	}
	refuseFloors(t)
	refuseFloors(t, "")
	refuseFloors(t, "-")
	refuseFloors(t, path, "extra")
	refuseFloors(t, filepath.Dir(path))
	refuseFloors(t, path+".missing")
	refuseFloors(t, link)
}

func TestRecalibrateCLICarryForward(t *testing.T) {
	const flag = "--current-floor-bps"
	first := invokeFloors(t, producerJSON(t, driftGroup{"BTC/USD", 15, "100", "30"}))
	if first[0].New.String() != "50" {
		t.Fatalf("first recommendation %+v", first[0])
	}
	zero := producerJSON(t, driftGroup{"BTC/USD", 15, "100", "0"})
	current := "BTC/USD=" + first[0].New.String()
	next := invokeFloors(t, zero, flag, current, flag, "LINK/USD=87")
	if next[0].Current.String() != "50" || next[0].New.String() != "50" || next[0].Action != "HOLD_WITHIN_THRESHOLD" ||
		next[5].Current.String() != "87" || next[5].New.String() != "87" || next[5].Action != "HOLD_INSUFFICIENT_SAMPLES" {
		t.Fatalf("lost existing floor %+v", next)
	}
	raised := invokeFloors(t, producerJSON(t, driftGroup{"BTC/USD", 15, "100", "11.1"}), flag, current)
	if raised[0].New.String() != "62" {
		t.Fatalf("did not add to the existing floor %+v", raised[0])
	}
	path := saveDrift(t, zero)
	for _, invalid := range []string{"BTC/USD=201", "BTC/USD=19", "LTC/USD=34", "DOGE/USD=50",
		"BTC/USD=0", "BTC/USD=2e1", "BTC/USD=50.1", "BTC/USD=+50", "BTC/USD=050", "BTC/USD"} {
		refuseFloors(t, path, flag, invalid)
	}
	refuseFloors(t, path, flag, current, flag, "BTC/USD=20")
	refuseFloors(t, path, "--unknown", current)
	refuseFloors(t, path, flag)
}
