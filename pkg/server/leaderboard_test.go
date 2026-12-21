package server

import (
	"math/big"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const boardFixture = "testdata/leaderboard.json"

func TestLeaderboardViewer(t *testing.T) {
	t.Setenv("GELT_LEADERBOARD_FILE", boardFixture)
	page := replayRequest(t, "testdata/replay.json", "GET", 200)
	for _, want := range []string{
		"Global Stop active", "Backtest leaderboard", "abcdef01", "2026-01-07T00:00:00Z", "8.00%",
		"16.667", "-8.33%", "4.000", "0.000", "beat</span>", "lose</span>",
		"bull 10.00% · n=2", "bear -2.00%", "chop Unavailable", "one missing hourly bar",
		"Too few samples &lt;script&gt;", "Curve unavailable", "Regime breakdown unavailable",
		`points="0,6 600,82 "`, `points="0,96 600,144 "`,
	} {
		if !strings.Contains(page, want) {
			t.Errorf("missing %q", want)
		}
	}
	for _, bad := range []string{"NaN", "undefined", "<script", "invented fixture", "ZgotmplZ", "<td>#3</td>"} {
		if strings.Contains(page, bad) {
			t.Errorf("unexpected %q", bad)
		}
	}
	rows := strings.Split(page, "<tbody>")[1:]
	if len(rows) != 3 {
		t.Fatal("expected three strategies")
	}
	for i, part := range rows {
		if !strings.Contains(part, []string{"<td>#1</td>", "<td>—</td>", "<td>#2</td>"}[i]) {
			t.Errorf("wrong rank at %d", i)
		}
	}
	for _, method := range []string{"HEAD", "POST", "PUT", "PATCH", "DELETE"} {
		replayRequest(t, "", method, 405)
	}
}

func TestLeaderboardFileStates(t *testing.T) {
	dir := t.TempDir()
	root, err := os.OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := root.Close(); err != nil {
			t.Error(err)
		}
	})
	path := filepath.Join(dir, "private.json")
	for _, file := range []string{"", path} {
		t.Setenv("GELT_LEADERBOARD_FILE", file)
		if page := replayRequest(t, "testdata/replay.json", "GET", 200); !strings.Contains(page, "No leaderboard available") || !strings.Contains(page, "Global Stop active") {
			t.Fatal("missing independent empty state")
		}
	}
	render := func(body string, status int) string {
		t.Helper()
		if err := root.WriteFile("private.json", []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
		page := replayRequest(t, "", "GET", status)
		if status != 200 && page != "Cannot display benchmark leaderboard.\n" {
			t.Fatal("unexpected error disclosure")
		}
		return page
	}
	empty := render(`{"schema_version":"gelt-benchmark-leaderboard/v1","rows":[],"data_gaps":[]}`, 200)
	if !strings.Contains(empty, "No ranked strategies") || !strings.Contains(empty, "No data gaps reported") {
		t.Fatal("empty leaderboard")
	}
	raw, err := os.ReadFile(boardFixture)
	if err != nil {
		t.Fatal(err)
	}
	valid := string(raw)
	for _, change := range [][2]string{
		{"v1", "v9"},
		{"abcdef01", "ABCDEF01"},
		{"data_gaps", "ignored"},
		{"oos_start", "ignored"},
		{"annualized_vol", "ignored"},
		{"sharpe", "ignored"},
		{"sample_count", "ignored"},
		{"SCORED", "NOT_PROVED"},
		{"beat", "invalid"},
		{"50/3", "1/0"},
		{"50/3", "NaN"},
		{"50/3", "1e99999"},
		{`"50/3"`, "12"},
		{"2026-01-02", "2026-01-01"},
		{"2026-01-07", "bad"},
		{"equity", "ignored"},
		{`"drawdown": "0"`, `"drawdown": null`},
	} {
		body := strings.Replace(valid, change[0], change[1], 1)
		if body == valid {
			t.Fatalf("fixture missing %q", change[0])
		}
		render(body, 422)
	}
	render(`{"schema_version":"gelt-benchmark-leaderboard/v1","rows":[],"data_gaps":[`+strings.Repeat(`"gap",`, 1024)+`"extra"]}`, 422)
	render("private{", 422)
	render(valid+"{}", 422)
	render(strings.Repeat("x", leaderboardLimit+1), 413)
	large := strings.NewReplacer(`"equity": "50/3"`, `"equity": "9007199254740992"`, `"16.5"`, `"9007199254740993"`, `"-0.01"`, `"0"`).Replace(valid)
	page := render(large, 200)
	if !strings.Contains(page, `points="0,82 600,6 "`) || !strings.Contains(page, `points="0,120 600,120 "`) || !strings.Contains(page, "No replay available") {
		t.Fatal("exact or flat chart scaling")
	}
}

func TestBenchmarkElapsedTimeAcrossCenturies(t *testing.T) {
	var points []benchmarkPoint
	for _, at := range []string{"1800-01-01T00:00:00Z", "2000-01-01T00:00:00Z", "2150-01-01T00:00:00Z", "2200-01-01T00:00:00Z"} {
		instant, ok := benchmarkTime(at)
		if !ok {
			t.Fatal(at)
		}
		var p benchmarkPoint
		p.instant = instant
		p.Equity.value = big.NewRat(1, 1)
		p.Drawdown.value = new(big.Rat)
		points = append(points, p)
	}
	if got := plotBenchmark(points).Equity; got != "0,44 299,44 525,44 600,44 " {
		t.Fatalf("elapsed positions: %s", got)
	}
}
