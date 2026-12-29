package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
)

const makerSample = `{
  "schema":"gelt.synthetic.maker_fill.v1","tier3_locked":true,"synthetic":true,
  "etf_fee_bps":"5","crypto_maker_fee_bps":"15","crypto_taker_fee_bps":"25",
  "flat":{"spread_bps":"4","adverse_selection_bps":"1","missed_chase_bps":"6","timeout_chase_bps":"2","fill_probability":"0.75","timeout_fill_ratio":"0.25"},
  "trending":{"spread_bps":"4","adverse_selection_bps":"1","missed_chase_bps":"13","timeout_chase_bps":"5","fill_probability":"0.5","timeout_fill_ratio":"0.2"},
  "gap_open":{"spread_bps":"10","adverse_selection_bps":"25","missed_chase_bps":"40","timeout_chase_bps":"15","fill_probability":"0.1","timeout_fill_ratio":"0"},
  "high_vol_spike":{"spread_bps":"30","adverse_selection_bps":"80","missed_chase_bps":"95","timeout_chase_bps":"50","fill_probability":"0.6","timeout_fill_ratio":"0.35"}
}`

// A linked worktree can put Go build artifacts under a hidden .cache.
// Keep the positive fixture and all negative controls on an eligible path.
func makerTempDir(t *testing.T) string {
	t.Helper()
	t.Setenv("GOTMPDIR", "/tmp")
	return t.TempDir()
}

func writeMakerSample(t *testing.T, path, data string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(data), 0600); err != nil {
		t.Fatal(err)
	}
}

func makerOutput(t *testing.T, args ...string) string {
	t.Helper()
	var out, diag bytes.Buffer
	if err := run(append([]string{"-maker-fill-model"}, args...), nil, &out, &diag); err != nil || diag.Len() != 0 {
		t.Fatal(err, diag.String())
	}
	return out.String()
}

func TestMakerFillCLI(t *testing.T) {
	path := filepath.Join(makerTempDir(t), "sample.json")
	writeMakerSample(t, path, makerSample)
	first := makerOutput(t, path)
	if makerOutput(t, path) != first || strings.Contains(first, "/") {
		t.Fatal("unstable or rational output", first)
	}
	var report makerReport
	if err := json.Unmarshal([]byte(first), &report); err != nil || report.Schema != "gelt.execsim.maker_fill.v1" ||
		report.Status != "NOT_QUALIFIED" || report.Route != "ROUTE_SHADOW_ONLY" || !report.Locked || !report.Synthetic ||
		report.Floor.String() != "0.000207247" || report.Cap.String() != "225.00" || len(report.Regimes) != 4 {
		t.Fatal(err, first)
	}
	for i, name := range []string{"flat", "trending", "gap_open", "high_vol_spike"} {
		regime := report.Regimes[i]
		if regime.Name != name || len(regime.Rows) != 9 {
			t.Fatal(regime)
		}
		for j, row := range regime.Rows {
			if row.Asset != []string{"ETF", "BTC", "ETH"}[j/3] || row.Stress != j%3+1 {
				t.Fatal(row)
			}
		}
	}
	flat := report.Regimes[0].Rows[3]
	if flat.Threshold == nil || flat.Threshold.Probability.String() != "0.315789473684210526" ||
		flat.Threshold.Numerator.String() != "6.000000" || flat.Threshold.Denominator.String() != "19.000000" ||
		!flat.Beats || flat.Taker.BPS.String() != "27.0000000000000" ||
		flat.Rest.USD.String() != "0.42187500000000000" || flat.Timeout.BPS.String() != "25.2500000000000" {
		t.Fatal(flat, flat.Threshold)
	}
	trend := report.Regimes[1].Rows[3]
	if trend.Rest != trend.Taker || trend.Beats || trend.Threshold == nil || trend.Threshold.Probability.String() != "0.500000000000000000" {
		t.Fatal(trend)
	}
	gap := report.Regimes[2].Rows
	if gap[3].Threshold != nil || gap[4].Threshold == nil || gap[3].Beats ||
		strings.Count(first, `"breakeven":null`) != 14 {
		t.Fatal(gap)
	}
	md := makerOutput(t, path, "--markdown")
	if md != makerOutput(t, path, "--markdown") || strings.Count(md, "| BTC |") != 12 ||
		strings.Count(md, "| impossible |") != 14 {
		t.Fatal(md)
	}
	for _, token := range []string{"NOT_QUALIFIED", "ROUTE_SHADOW_ONLY", "tier3_locked: true", "synthetic: true",
		"0.000207247", "Modeled probabilities", "6.000000 ÷ 19.000000", "0.42187500000000000", "maker_timeout_cross"} {
		if !strings.Contains(md, token) {
			t.Fatal(token, md)
		}
	}
}

func rejectMaker(t *testing.T, args ...string) {
	t.Helper()
	var out, diag bytes.Buffer
	err := run(append([]string{"-maker-fill-model"}, args...), nil, &out, &diag)
	if err == nil || out.Len() != 0 || diag.Len() != 0 ||
		!errors.Is(err, errMakerFixture) && err.Error() != makerUsage {
		t.Fatal("expected sanitized failure without output", err, out.String(), diag.String())
	}
}

func TestMakerFillStrictFixture(t *testing.T) {
	path := filepath.Join(makerTempDir(t), "sample.json")
	for _, tc := range [][2]string{
		{"synthetic.maker_fill", "actual.maker_fill"},
		{`"tier3_locked":true`, `"tier3_locked":false`},
		{`"synthetic":true`, `"synthetic":false`},
		{`"synthetic":true`, `"synthetic":true,"synthetic":true`},
		{`"flat"`, `"FLAT"`},
		{`"gap_open"`, `"trending"`},
		{`"high_vol_spike"`, `"extra"`},
		{`"5"`, "null"},
		{`"15"`, "null"},
		{`"25"`, "null"},
		{`"25"`, `"24"`},
		{`"0.25"`, "null"},
		{`"0.75"`, "null"},
		{`"0.75"`, "0.75"},
		{`"0.75"`, `"3/4"`},
		{`"0.75"`, `"75e-2"`},
		{`"0.75"`, `"0.1234567"`},
		{`"0.25"`, `"1.01"`},
		{`"spread_bps":"4",`, ""},
		{`"spread_bps":"4",`, `"spread_bps":"4","spread_bps":"4",`},
		{`"30"`, `"30","account":"forbidden"`},
		{`"95"`, `"-1"`},
		{`"50"`, `"10001"`},
	} {
		data := strings.Replace(makerSample, tc[0], tc[1], 1)
		if data == makerSample {
			t.Fatal("unused mutation", tc)
		}
		writeMakerSample(t, path, data)
		rejectMaker(t, path)
	}
	for _, data := range []string{"", "null", makerSample + "{}", makerSample + "\xff", makerSample + strings.Repeat(" ", 16<<10)} {
		writeMakerSample(t, path, data)
		rejectMaker(t, path)
	}
}

func TestMakerFillFileBoundary(t *testing.T) {
	root := makerTempDir(t)
	path := filepath.Join(root, "sample.json")
	writeMakerSample(t, path, makerSample)
	for _, name := range []string{".hidden.json", "aHoLdOuTb.json", "sample.txt", "not:local.json"} {
		bad := filepath.Join(root, name)
		writeMakerSample(t, bad, makerSample)
		rejectMaker(t, bad)
	}
	for _, name := range []string{"preHOLDOUT", ".hidden", "dir.json"} {
		dir := filepath.Join(root, name)
		if err := os.Mkdir(dir, 0700); err != nil {
			t.Fatal(err)
		}
		writeMakerSample(t, filepath.Join(dir, "sample.json"), makerSample)
		if name == "dir.json" {
			rejectMaker(t, dir)
		} else {
			rejectMaker(t, filepath.Join(dir, "sample.json"))
		}
	}
	link := filepath.Join(root, "link.json")
	if err := os.Symlink(path, link); err != nil {
		t.Fatal(err)
	}
	rejectMaker(t, link)
	alias := filepath.Join(root, "alias")
	if err := os.Symlink(root, alias); err != nil {
		t.Fatal(err)
	}
	rejectMaker(t, filepath.Join(alias, "sample.json"))
	fifo := filepath.Join(root, "queue.json")
	if err := syscall.Mkfifo(fifo, 0600); err != nil {
		t.Fatal(err)
	}
	rejectMaker(t, fifo)
	rejectMaker(t, root+"/dir.json/../sample.json")
	rejectMaker(t, "https://example.invalid/sample.json")
	rejectMaker(t, "-")
	rejectMaker(t)
	rejectMaker(t, path, "--other")
	rejectMaker(t, path, "--markdown", "--markdown")
	if err := os.Link(path, filepath.Join(root, "hard.json")); err != nil {
		t.Fatal(err)
	}
	rejectMaker(t, path)
}

func TestMakerFillWriteFailure(t *testing.T) {
	path := filepath.Join(makerTempDir(t), "sample.json")
	writeMakerSample(t, path, makerSample)
	for _, args := range [][]string{{path}, {path, "--markdown"}} {
		if err := runMakerFill(args, makerBrokenWriter{}); !errors.Is(err, io.ErrClosedPipe) {
			t.Fatal(err)
		}
	}
}

type makerBrokenWriter struct{}

func (makerBrokenWriter) Write([]byte) (int, error) { return 0, io.ErrClosedPipe }

func TestMakerFillPartialWithoutCompleteFill(t *testing.T) {
	// Half the quantity can always fill by timeout even when the queue
	// never supplies enough to complete a resting order.
	data := strings.Replace(makerSample, `"fill_probability":"0.75","timeout_fill_ratio":"0.25"`,
		`"fill_probability":"0","timeout_fill_ratio":"0.5"`, 1)
	path := filepath.Join(makerTempDir(t), "partial.json")
	writeMakerSample(t, path, data)
	var report makerReport
	if err := json.Unmarshal([]byte(makerOutput(t, path)), &report); err != nil {
		t.Fatal(err)
	}
	btc := report.Regimes[0].Rows[3]
	// Rest misses at 33. Timeout pays half the passive 14 and half the crossed 29.
	if btc.MakerFee.String() != "15" || btc.Rest.BPS.String() != "33.0000000000000" ||
		btc.Timeout.BPS.String() != "21.5000000000000" || btc.Timeout.USD.String() != "0.48375000000000000" || btc.Beats {
		t.Fatal(btc)
	}
}
