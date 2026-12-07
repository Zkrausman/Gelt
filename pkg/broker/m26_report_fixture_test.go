package broker

import (
	"bytes"
	"context"
	_ "embed"
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"testing"
)

//go:embed testdata/m26-mock-options-chain.json.fixture
var m26OptionsChainFixture []byte

type m26OptionsChainJSONFixture struct {
	Underlying       string `json:"underlying"`
	Expiry           string `json:"expiry"`
	Feed             string `json:"feed"`
	StrikeMin        string `json:"strike_min,omitempty"`
	StrikeMax        string `json:"strike_max,omitempty"`
	Type             string `json:"type,omitempty"`
	Records          int    `json:"records"`
	Pages            int    `json:"pages"`
	MissingSnapshots int    `json:"missing_snapshots"`
	Text             string `json:"text"`
}

// This mock-only end-to-end fixture exercises the real M25 paginated reader
// and emits the exact JSON shape consumed by the local report-directory view.
func TestM26MockMultipageOptionsChainJSONExceeds256KiB(t *testing.T) {
	const (
		underlying = "AAPL"
		expiry     = "2026-08-21"
		feed       = "opra"
		strikeMin  = "0.001"
		strikeMax  = "2.000"
	)
	steps := make([]optionFixtureStep, 20)
	for page := range steps {
		cursor := ""
		if page > 0 {
			cursor = fmt.Sprintf("m26-local-cursor-%02d", page)
		}
		entries := make([]string, 0, 100)
		for offset := 0; offset < 100; offset++ {
			strike := page*100 + offset + 1
			symbol := fmt.Sprintf("AAPL260821C%08d", strike)
			record := `{"latestQuote":{"bp":0,"ap":0.25,"bs":1,"as":2,"t":"2026-08-20T14:03:04.123456789Z"},` +
				`"latestTrade":{"p":0.10,"s":1,"t":"2026-08-20T14:03:04.123456789Z"},` +
				`"impliedVolatility":0.2,"greeks":{"delta":0.55,"gamma":0.01,"theta":-0.02,"vega":0.1,"rho":0.03}}`
			if strike == 1 {
				// A present contract with missing snapshot observations exercises
				// N/A rendering without treating it as a missing record or zero.
				record = `{}`
			}
			entries = append(entries, fmt.Sprintf("%q:%s", symbol, record))
		}
		next := "null"
		if page < len(steps)-1 {
			next = fmt.Sprintf("%q", fmt.Sprintf("m26-local-cursor-%02d", page+1))
		}
		body := `{"snapshots":{` + strings.Join(entries, ",") + `},"next_page_token":` + next + `}`
		steps[page] = optionFixtureStep{
			host: "data.alpaca.markets", path: optionsDataPath + "/" + underlying,
			query: filteredChainQuery(feed, cursor, strikeMin, strikeMax, "call"), body: body,
		}
	}
	reader, attempts := optionsFixture(t, steps)
	filters := OptionsChainFilters{StrikeMin: strikeMin, StrikeMax: strikeMax, Type: "call", MaxPages: 20}
	report, err := reader.ReadChainFiltered(context.Background(), optionTestKey, optionTestSecret, underlying, expiry, feed, filters)
	if err != nil || report.Records != 2000 || report.Pages != 20 || report.MissingSnapshots != 0 || attempts.Load() != 20 {
		t.Fatalf("mock M25 chain report mismatch: report=%+v err=%v attempts=%d", report, err, attempts.Load())
	}
	body, err := json.Marshal(m26OptionsChainJSONFixture{
		Underlying: underlying, Expiry: expiry, Feed: feed, StrikeMin: strikeMin, StrikeMax: strikeMax,
		Type: "call", Records: report.Records, Pages: report.Pages, MissingSnapshots: report.MissingSnapshots,
		Text: "EXPLICIT READ-ONLY MARKET-DATA LOOKUP — validated paper configuration; entitlement and freshness unverified\n" + report.Text,
	})
	if err != nil {
		t.Fatal(err)
	}
	body = append(body, '\n')
	if len(body) <= 256*1024 {
		t.Fatalf("mock M25 report is too small for large-file coverage: %d bytes", len(body))
	}
	if path := os.Getenv("GELT_M26_OPTIONS_CHAIN_FIXTURE_PATH"); path != "" {
		if err := os.WriteFile(path, body, 0600); err != nil {
			t.Fatal(err)
		}
		t.Logf("wrote mock-generated M25 JSON fixture: %d bytes", len(body))
	} else if !bytes.Equal(body, m26OptionsChainFixture) {
		t.Fatalf("checked-in mock M25 JSON fixture drifted; run with GELT_M26_OPTIONS_CHAIN_FIXTURE_PATH to regenerate it")
	}
}
