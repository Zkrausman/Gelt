package macro

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"
)

// Invented first prints. Later publications in Q2 must not alter April opens.
const vintageFixture = `{
"cutoff_utc":"2025-09-11T00:00:00Z","holdout_materialized":false,
"cftc":[
{"market":"BTC","contract_code":"133741","contract_size_btc":"5","report_date":"2024-03-29","published_utc":"2024-04-01T20:30:00.000001Z","release_kind":"initial","trader_class":"leveraged_money","long":"1","short":2,"open_interest":3},
{"market":"BTC","contract_code":"133741","contract_size_btc":"5","report_date":"2024-04-05","published_utc":"2024-04-08T20:30:00Z","release_kind":"initial","trader_class":"leveraged_money","long":9007199254740993,"short":"9007199254740992","open_interest":"10000000000000000"}],
"cpi":[
{"series_id":"CPIAUCNS","date":"2024-03-01","realtime_start":"2024-04-01","release_kind":"initial","value":"300.0000000000000001"},
{"series_id":"CPIAUCNS","date":"2024-04-01","realtime_start":"2024-05-09","release_kind":"initial","value":"301.20"}]`

const vintagePanels = `,
"btc_opens":[{"open_utc":"2024-04-01T00:00:00Z","BTC":"100"},{"open_utc":"2024-04-02T00:00:00Z","BTC":"105"}],
"etf_opens":[{"open_utc":"2024-04-01T13:30:00Z","GLD":"1","XLE":"2"},{"open_utc":"2024-04-02T13:30:00Z","GLD":"3","XLE":"4"}]`

func TestVintageCoverage(t *testing.T) {
	withPrices := vintageFixture + vintagePanels + "}"
	got, err := LoadVintageBundle(strings.NewReader(withPrices))
	if err != nil {
		t.Fatal(err)
	}
	want := []VintageQuarter{
		{Quarter: "2024-Q1", CFTCReports: 1, CPIMonths: 1},
		{Quarter: "2024-Q2", CFTCReports: 1, CFTCPublications: 2, LastNetShare: "0.0000000000000001",
			CPIMonths: 1, CPIPrints: 2, LastCPI: "301.2", BTCOpens: 2, BTCWithPriorReport: 1,
			LastBTCShareAtOpen: "-1/3", ETFOpens: 2, ETFWithPriorPrint: 1, LastCPIAtOpen: "300.0000000000000001"},
	}
	if !reflect.DeepEqual(got.Quarters, want) || got.MinCFTCLagDays != 3 || got.MinCPILagDays != 31 {
		t.Fatalf("wrong coverage or lookahead: %+v", got)
	}
	noPrices, err := LoadVintageBundle(strings.NewReader(vintageFixture + "}"))
	if err != nil || len(noPrices.Quarters) != 2 || noPrices.Quarters[1].LastCPI != "301.2" || noPrices.Quarters[1].BTCOpens != 0 {
		t.Fatalf("release-only bundle: %+v %v", noPrices, err)
	}
}

func TestVintageRefusals(t *testing.T) {
	base := vintageFixture + vintagePanels + "}"
	reject := func(raw string) {
		t.Helper()
		got, err := LoadVintageBundle(strings.NewReader(raw))
		if err == nil || !reflect.DeepEqual(got, VintageSummary{}) {
			t.Fatalf("accepted invalid bundle or leaked partial coverage: %+v", got)
		}
	}
	for _, tc := range [][2]string{
		{`"133741"`, `"133742"`}, {`"133741"`, `133741`}, {`"5"`, `"0.1"`},
		{`"contract_code":"133741",`, ""}, {"leveraged_money", "dealer"}, {"BTC", "ETH"},
		{`"short":2`, `"short":4`}, {`"long":"1"`, `"long":1.0`}, {`"long":"1"`, `"long":"-1"`},
		{`"open_interest":3`, `"open_interest":0`}, {`"short":2`, `"short":"01"`},
		{"2024-03-29", "2024-04-01"}, {"2024-04-05", "2024-03-28"}, {"2024-04-05", "2024-03-29"},
		{"2024-04-01T20:30:00.000001Z", "2024-04-09T20:30:00Z"},
		{"2024-04-08T20:30:00Z", "2024-04-01T20:30:00.000001Z"},
		{"20:30:00.000001Z", "20:30:00.0000001Z"}, {"20:30:00.000001Z", "20:30:00+00:00"},
		{"20:30:00.000001Z", "00:00:00Z"}, {"2024-04-08T20:30:00Z", VintageCutoff},
		{"2024-03-29", "2025-09-11"}, {"2024-05-09", "2025-09-12"},
		{"2024-03-01", "2024-03-02"}, {"2024-05-09", "2024-04-30"}, {"CPIAUCNS", "CPIAUCSL"},
		{`"date":"2024-04-01"`, `"date":"2024-03-01"`},
		{`"release_kind":"initial","value"`, `"release_kind":"revision","value"`},
		{`"301.20"`, `301.20`}, {`"301.20"`, `"0"`}, {`"301.20"`, `"1e3"`},
		{"2024-04-02T00:00:00Z", VintageCutoff}, {"2024-04-02T13:30:00Z", "2025-09-12T13:30:00Z"},
		{"2024-04-02T00:00:00Z", "2024-04-03T00:00:00Z"}, {"13:30:00Z", "13:30:01Z"},
		{`"BTC":"100"`, `"BTC":100`}, {`"GLD":"1"`, `"GLD":"0"`},
		{"false", "true"}, {"false", "null"}, {"false", "0"}, {`"holdout_materialized":false,`, ""},
		{VintageCutoff, "2025-09-12T00:00:00Z"}, {`"cpi":`, `"cpi":[],"cpi":`},
		{`"short":2`, `"sh\u006frt":1,"short":2`}, {"open_interest", "Open_interest"},
		{`"cftc":`, `"extra":1,"cftc":`}, {`"date":`, `"known_at_utc":"2026-01-01T00:00:00Z","date":`},
	} {
		t.Run(tc[0]+"_to_"+tc[1], func(t *testing.T) {
			raw := strings.Replace(base, tc[0], tc[1], 1)
			if raw == base || !json.Valid([]byte(raw)) {
				t.Fatal("bad test mutation")
			}
			reject(raw)
		})
	}
	reject(strings.ReplaceAll(base, "133741", "133742"))
	reject(base + "{}")
	reject(base[:len(base)-1])
	reject(vintageFixture + strings.Split(vintagePanels, ",\n\"etf_opens\"")[0] + "}")
	reject(strings.Replace(base, base[strings.Index(base, `"cftc":[`):strings.Index(base, `"cpi":[`)], `"cftc":[],`, 1))
	reject(strings.Repeat(" ", VintageMaxBytes) + base)
}

func TestVintageExclusiveCutoff(t *testing.T) {
	// Each mutation preserves valid lag and sequencing so the boundary
	// itself must exclude a late print, publication or open.
	last := strings.NewReplacer(
		"2024-04-05", "2025-09-09",
		"2024-04-08T20:30:00Z", "2025-09-10T23:59:59.999999Z",
		`"date":"2024-04-01"`, `"date":"2025-08-01"`,
		"2024-05-09", "2025-09-10",
	).Replace(vintageFixture)
	panels := strings.NewReplacer("2024-04-01", "2025-09-09", "2024-04-02", "2025-09-10").Replace(vintagePanels)
	s, err := LoadVintageBundle(strings.NewReader(last + panels + "}"))
	if err != nil {
		t.Fatal(err)
	}
	q := s.Quarters[len(s.Quarters)-1]
	if q.Quarter != "2025-Q3" || q.LastBTCShareAtOpen != "-1/3" || q.LastCPIAtOpen != "300.0000000000000001" {
		t.Fatalf("premature use of final releases: %+v", q)
	}
	for _, raw := range []string{
		strings.Replace(last, "2025-09-10T23:59:59.999999Z", "2025-09-11T00:00:00.000001Z", 1) + panels,
		strings.Replace(last, `"realtime_start":"2025-09-10"`, `"realtime_start":"2025-09-11"`, 1) + panels,
		last + strings.Replace(panels, "2025-09-10T13:30:00Z", "2025-09-11T13:30:00Z", 1),
		last + strings.NewReplacer("2025-09-09T00:", "2025-09-10T00:", "2025-09-10T00:", "2025-09-11T00:").Replace(panels),
	} {
		if _, err := LoadVintageBundle(strings.NewReader(raw + "}")); err == nil {
			t.Fatal("accepted a cutoff or later timestamp")
		}
	}
}
