package broker

import (
	"strings"
	"testing"
)

func TestReplayOptionsChainFixture(t *testing.T) {
	pages := [][]byte{
		[]byte(chainPage(optionTestPut, `{"latestQuote":null,"greeks":{}}`, `"private-cursor-two"`)),
		[]byte(chainPage(optionTestCall, optionTestSnapshot, "null")),
	}
	got, err := ReplayOptionsChainFixture(optionTestRoot, optionTestDate, "indicative", pages)
	if err != nil || got.Pages != 2 || got.Records != 2 || got.MissingSnapshots != 0 {
		t.Fatalf("fixture result: %+v, %v", got, err)
	}
	for _, want := range []string{
		"OFFLINE FIXTURE ONLY", "live lookup, source and page linkage unverified", "declared underlying=AAPL expiry=2026-08-21",
		"Requested feed: indicative (entitlement and freshness unverified)", "Returned records: 2 | completed pages: 2",
		"quote bid=0 ask=0.25 bid-size=0 ask-size=2", "2026-08-20T14:03:04.123456789Z", "trade price=0.10 size=1",
		"IV=0.123456789012345678", "delta=0 gamma=1e-8 theta=-0.125 vega=N/A rho=N/A", "quote=N/A | trade=N/A | IV=N/A",
	} {
		if !strings.Contains(got.Text, want) {
			t.Errorf("missing %q", want)
		}
	}
	if strings.Index(got.Text, optionTestCall) >= strings.Index(got.Text, optionTestPut) || strings.Contains(got.Text, "private-cursor-two") || strings.Contains(got.Text, optionTestSecret) {
		t.Fatal("fixture ordering or redaction failed")
	}
}

func TestReplayOptionsChainFixtureFailures(t *testing.T) {
	first := chainPage(optionTestCall, `{}`, `"p2"`)
	second := chainPage(optionTestPut, `{}`, `"p3"`)
	last := chainPage(optionTestOther, `{}`, `null`)
	for _, tc := range []struct {
		name  string
		pages []string
		want  error
	}{
		{"absent", nil, ErrOptionsReadConfig},
		{"malformed", []string{`[{`}, ErrOptionsReadResponse},
		{"missing-token", []string{`{"snapshots":{}}`}, ErrOptionsReadResponse},
		{"duplicate JSON member", []string{`{"snapshots":{},"snapshots":{},"next_page_token":null}`}, ErrOptionsReadResponse},
		{"missing terminal", []string{first}, ErrOptionsReadResponse},
		{"late malformed", []string{first, `[{`}, ErrOptionsReadResponse},
		{"extra after terminal", []string{last, last}, ErrOptionsReadResponse},
		{"nonterminal empty", []string{`{"snapshots":{},"next_page_token":"p2"}`, last}, ErrOptionsReadResponse},
		{"invalid cursor", []string{chainPage(optionTestCall, `{}`, `" "`), last}, ErrOptionsReadResponse},
		{"repeated cursor", []string{first, chainPage(optionTestPut, `{}`, `"p2"`), last}, ErrOptionsReadResponse},
		{"duplicate symbol", []string{first, chainPage(optionTestCall, `{}`, `null`)}, ErrOptionsReadResponse},
		{"wrong underlying", []string{chainPage("SPY260821C00200000", `{}`, `null`)}, ErrOptionsReadResponse},
		{"wrong expiry", []string{chainPage("AAPL260828C00200000", `{}`, `null`)}, ErrOptionsReadResponse},
		{"bad quote", []string{chainPage(optionTestCall, `{"latestQuote":{"bp":2,"ap":1,"t":"2026-08-20T14:03:04Z"}}`, `null`)}, ErrOptionsReadResponse},
		{"cap", []string{first, second, chainPage(optionTestOther, `{}`, `"p4"`)}, ErrOptionsReadPageLimit},
		{"too many pages", []string{first, second, last, last}, ErrOptionsReadPageLimit},
		{"oversize", []string{strings.Repeat(" ", optionsBodyLimit+1)}, ErrOptionsReadResponse},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var pages [][]byte
			for _, page := range tc.pages {
				pages = append(pages, []byte(page))
			}
			got, err := ReplayOptionsChainFixture(optionTestRoot, optionTestDate, "indicative", pages)
			assertOptionError(t, got, err, tc.want)
		})
	}
	for _, input := range [][3]string{{"aapl", optionTestDate, "indicative"}, {optionTestRoot, "2026-02-29", "indicative"}, {optionTestRoot, optionTestDate, "invalid"}} {
		got, err := ReplayOptionsChainFixture(input[0], input[1], input[2], [][]byte{[]byte(last)})
		assertOptionError(t, got, err, ErrOptionsReadConfig)
	}
	got, err := ReplayOptionsChainFixture(optionTestRoot, optionTestDate, "opra", [][]byte{[]byte(first), []byte(second), []byte(last)})
	if err != nil || got.Records != 3 || got.Pages != 3 {
		t.Fatalf("complete cap boundary failed: %+v %v", got, err)
	}
	got, err = ReplayOptionsChainFixture(optionTestRoot, optionTestDate, "opra", [][]byte{[]byte(`{"snapshots":{},"next_page_token":null}`)})
	if err != nil || got.Pages != 1 || got.Records != 0 || !strings.Contains(got.Text, "No records returned") {
		t.Fatalf("empty terminal page failed: %+v %v", got, err)
	}
}
