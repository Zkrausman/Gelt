package server

import (
	"archive/zip"
	"bytes"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"io"
	"net/url"
	"strings"
	"testing"
)

func cobaltDrillFixture(t *testing.T) CobaltFiles {
	t.Helper()
	const row = `{"strategy_id":"btc-breakout","Mode":"replay","Freshness":"current","bar_ts":"2026-11-30T00:00:00Z","Bars":180,"Equity":"31751/3","Drawdown":"1/16","Legs":[{"Symbol":"BTC/USD","Regime":"bull","Cash":"50/3","Qty":"0.1101","Realized":"-50/3"}]}`
	fleet := `{"Schema":"gelt.synthetic.replay.v1","Source":{"Mode":"replay"},"Fleet":[` + row + "," + strings.NewReplacer("btc-breakout", "eth-momentum", "BTC/USD", "ETH/USD").Replace(row) + "]}"
	var fills []string
	for i, v := range []string{"-120", "-54", "33", "-10", "0", "22", "15", "-8", "-19", "42", "36", "7", "11", "18", "58", "7", "105", "-50/3", "50/3"} {
		fills = append(fills, fmt.Sprintf(`{"At":"2026-11-%02dT14:30:00Z","Side":"buy","Symbol":"BTC/USD","Price":"%d.50","Qty":"0.0124","Fee":"2.85"},{"At":"2026-11-%02dT20:30:00Z","Side":"sell","Symbol":"BTC/USD","Price":"%d.25","Qty":"0.0124","Fee":"3.02","PnL":"%s"}`, i+1, 86230+i*243, i+1, 87600+i*205, v))
	}
	var grid []string
	for i, v := range []string{"-1.4", "2.35", "1.72", "1.91", "5.84", "3.46", "0", "2.65", "-0.83"} {
		grid = append(grid, fmt.Sprintf(`{"X":%d,"Y":%d,"Return":"%s"}`, i%3-1, i/3-1, v))
	}
	diag := `{"Schema":"gelt.cobalt.diagnostics.v1","Mode":"replay","Strategies":[{"strategy_id":"btc-breakout","bar_ts":"2026-11-30T00:00:00Z","Fills":[` + strings.Join(fills, ",") + `],"Neighbors":[` + strings.Join(grid, ",") + `]}]}`
	return CobaltFiles{Fleet: terminalFixture(t, fleet), Diagnostics: terminalFixture(t, diag)}
}

func TestCobaltDrill(t *testing.T) {
	files := cobaltDrillFixture(t)
	h := NewCobaltConsole(files)
	const path = "/strategies/btc-breakout"
	for _, p := range []string{"/strategies", "/strategies/", "/strategies/missing", path + "/", path + "/orders", "/strategies/missing/diagnostics.zip"} {
		opsRequest(t, h, "GET", p, 404)
	}
	for _, p := range []string{path, path + "/diagnostics.zip"} {
		for _, method := range []string{"HEAD", "POST", "PUT", "PATCH", "DELETE", "OPTIONS"} {
			opsRequest(t, h, method, p, 405)
		}
	}
	body := opsRequest(t, h, "GET", path, 200)
	for _, s := range []string{"REPLAY", "10583.67", "16.666666666666666667", "-16.666666666666666667", "0%", "Fill blotter", "</html>", "/strategies/btc-breakout/diagnostics.zip"} {
		if !strings.Contains(body, s) {
			t.Errorf("missing %s: %.200s", s, body[max(0, len(body)-200):])
		}
	}
	for _, s := range []string{"50/3", "NaN", "undefined", "ZgotmplZ"} {
		if strings.Contains(body, s) {
			t.Error(s)
		}
	}
	if body := opsRequest(t, h, "GET", "/strategies/eth-momentum", 200); !strings.Contains(body, "Fill history unavailable") {
		t.Fatal("missing strategy detail")
	}
}

func TestCobaltBundle(t *testing.T) {
	for _, prefix := range []string{"=", "+", "-", "@", "\t", "\r", "   ="} {
		id := prefix + "formula"
		files := cobaltDrillFixture(t)
		for _, path := range []*string{&files.Fleet, &files.Diagnostics} {
			raw, _ := readReport(*path, diagnosticLimit)
			q, _ := json.Marshal(id)
			*path = terminalFixture(t, strings.ReplaceAll(string(raw), `"btc-breakout"`, string(q)))
		}
		body := opsRequest(t, NewCobaltConsole(files), "GET", "/strategies/"+url.PathEscape(id)+"/diagnostics.zip", 200)
		z, err := zip.NewReader(bytes.NewReader([]byte(body)), int64(len(body)))
		if err != nil || len(z.File) != 2 || len(body) > diagnosticLimit {
			t.Fatal(err)
		}
		for _, f := range z.File {
			rd, err := f.Open()
			if err != nil {
				t.Fatal(err)
			}
			raw, err := io.ReadAll(io.LimitReader(rd, diagnosticLimit+1))
			_ = rd.Close()
			if err != nil || len(raw) > diagnosticLimit || bytes.Contains(raw, []byte("50/3")) || !bytes.Contains(raw, []byte("-16.666666666666666667")) {
				t.Fatal(err)
			}
			switch f.Name {
			case "strategy.json":
				var meta struct{ Strategy, Mode string }
				if json.Unmarshal(raw, &meta) != nil || meta.Strategy != "'"+id || meta.Mode != "REPLAY" {
					t.Fatalf("%q", meta)
				}
			case "fills.csv":
				rows, err := csv.NewReader(bytes.NewReader(raw)).ReadAll()
				if err != nil || len(rows) != 39 || rows[1][0] != "'"+id || rows[1][1] != "REPLAY" {
					t.Fatal(err)
				}
			default:
				t.Fatal(f.Name)
			}
		}
	}
}

func TestCobaltDiagnosticBounds(t *testing.T) {
	files := cobaltDrillFixture(t)
	diag, _ := readReport(files.Diagnostics, diagnosticLimit)
	const path = "/strategies/btc-breakout"
	for _, s := range []string{
		"", strings.Repeat(" ", diagnosticLimit+1),
		strings.Replace(string(diag), "replay", "live-forward", 1),
		strings.Replace(string(diag), "11-30", "11-29", 1),
		strings.Replace(string(diag), "11-01", "12-01", 1),
		strings.Replace(string(diag), `"Fee":"2.85"`, `"Fee":"1/0"`, 1),
		strings.Replace(string(diag), `"X":-1`, `"X":0`, 1),
		strings.Replace(string(diag), `"Fills":[`, `"Fills":[`+strings.Repeat("{},", 1001), 1),
	} {
		f := files
		f.Diagnostics = terminalFixture(t, s)
		body := opsRequest(t, NewCobaltConsole(f), "GET", path+"?diagnostics=private", 200)
		if !strings.Contains(body, "Fill history unavailable") || strings.Contains(body, "private") || strings.Contains(body, "5.84%") {
			t.Fatal("malformed or mismatched diagnostics leaked")
		}
	}
	raw, _ := readReport(files.Fleet, leaderboardLimit)
	files.Fleet = terminalFixture(t, strings.NewReplacer(`"Schema":"gelt.synthetic.replay.v1"`, `"Schema":"gelt.shadowfleet.forward.v1","mode":"live-forward"`, `"replay"`, `"live-forward"`).Replace(string(raw)))
	files.Diagnostics = terminalFixture(t, strings.Replace(string(diag), "replay", "live-forward", 1))
	body := opsRequest(t, NewCobaltConsole(files), "GET", path, 200)
	if !strings.Contains(body, "LIVE-FORWARD") || !strings.Contains(body, "5.84%") || strings.Contains(body, "REPLAY") {
		t.Fatal("missing forward mode")
	}
}

func TestCobaltDiagnosticPrecision(t *testing.T) {
	const path = "/strategies/btc-breakout"
	const tiny = "0.0000000000000000001"
	const price = "100.123456789012345678901"
	const fee = "0.0000000000000000002"
	const loss = "-0.0000000000000000003"
	const neighbor = "-0.0000000000000000004"
	files := cobaltDrillFixture(t)
	raw, _ := readReport(files.Diagnostics, diagnosticLimit)
	diag := strings.NewReplacer(`"0.0124"`, `"`+tiny+`"`, `"86230.50"`, `"`+price+`"`, `"2.85"`, `"2/10000000000000000000"`, `"-120"`, `"-3/10000000000000000000"`, `"-1.4"`, `"`+neighbor+`"`).Replace(string(raw))
	files.Diagnostics = terminalFixture(t, diag)
	h := NewCobaltConsole(files)
	check := func(name, body string) {
		t.Helper()
		for _, v := range []string{tiny, price, fee, loss} {
			if !strings.Contains(body, v) {
				t.Fatalf("%s lost %s", name, v)
			}
		}
		if name != "fills.csv" && !strings.Contains(body, neighbor) {
			t.Fatalf("%s lost neighbor", name)
		}
		if strings.Contains(body, "/10000000000000000000") {
			t.Fatal("raw fraction")
		}
	}
	check("page", opsRequest(t, h, "GET", path, 200))
	bundle := opsRequest(t, h, "GET", path+"/diagnostics.zip", 200)
	z, err := zip.NewReader(bytes.NewReader([]byte(bundle)), int64(len(bundle)))
	if err != nil || len(z.File) != 2 {
		t.Fatal(err)
	}
	for _, file := range z.File {
		r, err := file.Open()
		if err != nil {
			t.Fatal(err)
		}
		data, err := io.ReadAll(io.LimitReader(r, diagnosticLimit+1))
		_ = r.Close()
		if err != nil {
			t.Fatal(err)
		}
		check(file.Name, string(data))
	}
	files.Diagnostics = terminalFixture(t, strings.ReplaceAll(diag, tiny, "0."+strings.Repeat("0", 126)+"1"))
	if !strings.Contains(opsRequest(t, NewCobaltConsole(files), "GET", path, 200), "Fill history unavailable") {
		t.Fatal("overlong decimal accepted")
	}
}

func TestCompactDiagnostic(t *testing.T) {
	for in, want := range map[string]string{"0": "0", "100": "100", "-100.000": "-100", "0.000100": "0.0001"} {
		if got := compactDiagnostic(in); got != want {
			t.Fatalf("%q produced %q", in, got)
		}
	}
}

func TestDiagnosticNumerator(t *testing.T) {
	for _, value := range []string{"010/3", "-010/3", "00/1"} {
		if _, err := diagnosticNumber(value); err == nil {
			t.Fatalf("accepted ambiguous %q", value)
		}
	}
	v, err := diagnosticNumber("10/3")
	if err != nil || v.String() != "3.333333333333333333" {
		t.Fatal(v, err)
	}
}
