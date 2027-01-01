package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"gelt/internal/metrics"
	"golang.org/x/sys/unix"
)

const scoreFlag = "-scorecard"
const scoreJSON = `{
 "schema":"gelt.synthetic.scorecard.v1","tier3_locked":true,"initial_date":"2024-01-02",
 "bars":[
  {"date":"2024-01-02","net_equity_usd":"500","cash_usd":"500","fees_usd":"0","sides_count":0},
  {"date":"2024-01-03","net_equity_usd":"600","cash_usd":"60","fees_usd":"0.125","sides_count":1},
  {"date":"2024-01-04","net_equity_usd":"425","cash_usd":"85","fees_usd":"0.375","sides_count":2},
  {"date":"2024-01-05","net_equity_usd":"450","cash_usd":"45","fees_usd":"0","sides_count":0},
  {"date":"2024-01-08","net_equity_usd":"600","cash_usd":"225","fees_usd":"0.5","sides_count":1}
 ]
}`

func TestScorecardCLI(t *testing.T) {
	path := multiFile(t, scoreJSON)
	const want = `{"schema":"gelt.synthetic.scorecard_report.v1","tier3_locked":true,"net_return_pct":"20","max_drawdown_pct":"175/6","max_drawdown_sessions":2,"calmar_ratio":"24/35","total_fees_usd":"1","fee_drag_bps":"20","sides_count":4,"idle_cash_pct":"20","breaker_breaches":1}`
	for _, args := range [][]string{{scoreFlag, path}, {"--scorecard=" + path}} {
		var out bytes.Buffer
		if n, err := execute(args, &out); err != nil || n != 0 || out.String() != want+"\n" {
			t.Fatal(n, err, out.String())
		}
	}
	if _, err := execute([]string{scoreFlag, path}, brokenSequenceWriter{}); err == nil {
		t.Fatal("lost output error")
	}
	gain := strings.NewReplacer(`"425"`, `"600"`, `"450"`, `"600"`).Replace(scoreJSON)
	var out bytes.Buffer
	var got metrics.Scorecard
	if _, err := execute([]string{scoreFlag, multiFile(t, gain)}, &out); err != nil ||
		json.Unmarshal(out.Bytes(), &got) != nil || !bytes.Contains(out.Bytes(), []byte(`"calmar_ratio":null`)) ||
		got.MaxDrawdownPct != "0" || got.MaxDrawdownSessions != 0 || got.NetReturnPct != "20" ||
		got.BreakerBreaches != 0 || got.TotalFeesUSD != "1" || got.FeeDragBPS != "20" {
		t.Fatal(err, out.String())
	}
}

func TestScorecardCLIRefusals(t *testing.T) {
	path := multiFile(t, scoreJSON)
	dir := filepath.Dir(path)
	reject := func(args ...string) {
		t.Helper()
		var out bytes.Buffer
		if _, err := execute(args, &out); err == nil || out.Len() != 0 || strings.Contains(err.Error(), "private-value") {
			t.Fatal(args, err, out.String())
		}
	}
	for _, change := range [][2]string{
		{"true", "false"}, {"true", `false,"tier3_locked":true`},
		{"2024-01-02", "2024-01-01"}, {"2024-01-04", "2024-01-03"}, {"2024-01-05", "2024-01-01"},
		{"425", "-1"}, {"0.375", "-0.375"}, {`"sides_count":2`, `"sides_count":-2`},
		{`"85"`, `"-85"`}, {`"85"`, `"private-value"`},
	} {
		reject(scoreFlag, multiFile(t, strings.Replace(scoreJSON, change[0], change[1], 1)))
	}
	reject(scoreFlag, multiFile(t, scoreJSON+"{}"))
	reject(scoreFlag, multiFile(t, scoreJSON+strings.Repeat(" ", metrics.ScorecardLimit)))
	reject(scoreFlag)
	reject(scoreFlag + "=")
	reject(scoreFlag, path, "-state", dir)
	reject("-digest", scoreFlag, path)
	reject("--", scoreFlag, path)
	reject(scoreFlag, path, scoreFlag, path)
	reject(scoreFlag, "https://private-value/fixture.json")
	reject(scoreFlag, dir+"/sealed-holdout-private-value/../fixture.json")
	sealed := filepath.Join(dir, "Sealed-Holdout-private-value")
	if err := os.Mkdir(sealed, 0700); err != nil {
		t.Fatal(err)
	}
	for _, f := range []string{sealed + ".json", filepath.Join(sealed, "fixture.json"), filepath.Join(dir, "fixture.txt")} {
		if err := os.WriteFile(f, []byte(scoreJSON), 0600); err != nil {
			t.Fatal(err)
		}
		reject(scoreFlag, f)
	}
	alias := filepath.Join(dir, "alias")
	link := filepath.Join(dir, "link.json")
	fifo := filepath.Join(dir, "fifo.json")
	if os.Symlink(dir, alias) != nil || os.Symlink(path, link) != nil || unix.Mkfifo(fifo, 0600) != nil {
		t.Fatal("fixture setup")
	}
	reject(scoreFlag, filepath.Join(alias, "fixture.json"))
	reject(scoreFlag, link)
	reject(scoreFlag, fifo)
	t.Chdir(sealed)
	reject(scoreFlag, "fixture.json")
}
