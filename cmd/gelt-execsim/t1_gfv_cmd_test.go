package main

import (
	"bytes"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"gelt/internal/guard"
)

const t1JSON = `{
 "synthetic":true,"tier3_locked":true,"as_of":"2025-02-18T15:00:00Z",
 "opening_settled_usd":"500","nyse_holidays":["2025-02-17"],
 "trades":[
  {"id":"a","at":"2025-02-14T14:30:00Z","asset":"ETF","symbol":"AAA","side":"BUY","qty":"1","net_usd":"400"},
  {"id":"s","at":"2025-02-14T15:00:00Z","asset":"ETF","symbol":"AAA","side":"SELL","qty":"1","net_usd":"401","buy_id":"a"},
  {"id":"b","at":"2025-02-14T15:00:00.000000001Z","asset":"ETF","symbol":"BBB","side":"BUY","qty":"1","net_usd":"250.01"},
  {"id":"x","at":"2025-02-14T15:01:00Z","asset":"CRYPTO_SPOT","symbol":"BTC/USD","side":"SELL","qty":"0.01","net_usd":"900"},
  {"id":"z","at":"2025-02-18T14:30:00Z","asset":"ETF","symbol":"BBB","side":"SELL","qty":"1","net_usd":"260","buy_id":"b"}
 ]
}`

func TestT1AuditCLI(t *testing.T) {
	if os.Getenv("GELT_T1_TEST_CHILD") == "1" {
		os.Args = append([]string{"gelt-execsim"}, os.Args[3:]...)
		main()
		os.Exit(0)
	}
	bin, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(makerTempDir(t), "trades.json")
	invoke := func(data string, code int) []byte {
		t.Helper()
		writeMakerSample(t, path, data)
		cmd := exec.Command(bin, "-test.run=^TestT1AuditCLI$", "--", "t1-gfv-audit", path) // #nosec G204 -- own test binary
		cmd.Env = []string{"GELT_T1_TEST_CHILD=1"}
		raw, err := cmd.Output()
		if cmd.ProcessState == nil || cmd.ProcessState.ExitCode() != code {
			t.Fatalf("want exit %d got %v, %s", code, err, raw)
		}
		return raw
	}
	var clean guard.T1Report
	raw := invoke(t1JSON, 0)
	if !bytes.Equal(raw, invoke(t1JSON, 0)) || json.Unmarshal(raw, &clean) != nil ||
		!clean.Tier3Locked || !clean.Synthetic || clean.Settled != "250.99" || clean.Unsettled != "260" ||
		len(clean.Sales) != 2 || clean.Sales[0].SettlementDate != "2025-02-18" ||
		len(clean.Findings) != 0 || len(clean.CryptoIDs) != 1 || clean.CryptoIDs[0] != "x" ||
		len(clean.Lots) != 2 || clean.Lots[1].Settled != "100" || len(clean.Lots[1].Funding) != 1 ||
		clean.Lots[1].Funding[0] != (guard.T1Funding{SaleID: "s", SettlementDate: "2025-02-18", USD: "150.01"}) {
		t.Fatal(string(raw))
	}
	early := strings.Replace(t1JSON, "2025-02-18T14:30:00Z", "2025-02-14T15:02:00Z", 1)
	for _, input := range []string{early, strings.Replace(early, `"500"`, `"400"`, 1)} {
		raw = invoke(input, 1)
		var r guard.T1Report
		if json.Unmarshal(raw, &r) != nil || len(r.Findings) != 1 || r.Findings[0].Kind != "GFV" ||
			r.Findings[0].SaleID != "z" || r.Findings[0].BuyID != "b" ||
			len(r.Findings[0].FundingSaleIDs) != 1 || r.Findings[0].FundingSaleIDs[0] != "s" ||
			r.Unsettled != "0" || r.Sales[1].SettlementDate != "2025-02-18" {
			t.Fatal(string(raw))
		}
	}
	if raw := invoke(strings.Replace(t1JSON, `"tier3_locked":true`, `"tier3_locked":false`, 1), 1); len(raw) != 0 {
		t.Fatalf("unlocked input returned %s", raw)
	}
}

func TestT1AuditCLIRefusals(t *testing.T) {
	dir := makerTempDir(t)
	path := filepath.Join(dir, "fixture.json")
	reject := func(args ...string) {
		t.Helper()
		var out, diag bytes.Buffer
		err := run(append([]string{"t1-gfv-audit"}, args...), nil, &out, &diag)
		if err == nil || out.Len() != 0 || diag.Len() != 0 || strings.Contains(err.Error(), dir) {
			t.Fatalf("unexpected output %s %s %v", out.String(), diag.String(), err)
		}
	}
	for _, tc := range [][2]string{
		{`"synthetic":true`, `"synthetic":false`},
		{`"tier3_locked":true`, `"tier3_locked":false,"tier3_locked":true`},
		{`"tier3_locked"`, `"Tier3_locked"`},
		{`"nyse_holidays":["2025-02-17"]`, `"nyse_holidays":null`},
		{`"id":"x"`, `"id":"s"`},
		{`"id":"s"`, `"id":"other","id":"s"`},
		{`"id":"b"`, `"id":"b","unknown":true`},
		{"15:00:00.000000001Z", "15:00:00Z"},
		{"15:00:00.000000001Z", "14:59:59Z"},
		{`"401"`, `401`},
		{`"250.01"`, `"501.00000000000000001"`},
		{`"buy_id":"a"`, `"buy_id":"b"`},
		{`"CRYPTO_SPOT"`, `"ETF"`},
		{t1JSON, t1JSON + "{}"},
	} {
		data := strings.Replace(t1JSON, tc[0], tc[1], 1)
		if data == t1JSON {
			t.Fatal("unchanged mutation", tc)
		}
		writeMakerSample(t, path, data)
		reject(path)
	}
	writeMakerSample(t, path, t1JSON)
	reject()
	reject(path, path)
	reject("https://example.invalid/test.json")
	blocked := filepath.Join(dir, "sealed-holdout-synthetic.json")
	writeMakerSample(t, blocked, t1JSON)
	reject(blocked)
	alias := filepath.Join(dir, "alias.json")
	if err := os.Symlink(blocked, alias); err != nil {
		t.Fatal(err)
	}
	reject(alias)
	parent := filepath.Join(dir, "SEALED-HOLDOUT-synthetic")
	if err := os.Mkdir(parent, 0700); err != nil {
		t.Fatal(err)
	}
	writeMakerSample(t, filepath.Join(parent, "ledger.json"), t1JSON)
	t.Chdir(parent)
	reject("ledger.json")
}
