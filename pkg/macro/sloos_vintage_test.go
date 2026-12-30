package macro

import (
	"encoding/json"
	"fmt"
	"reflect"
	"strings"
	"testing"
	"time"
)

const surveyCounts = `"respondents":20,"tightened":4,"eased":2,"stronger":1,"weaker":3`

func surveyRelease(obs, known string, veto bool) string {
	counts := surveyCounts
	if !veto {
		counts = strings.Replace(counts, `"tightened":4`, `"tightened":3`, 1)
	}
	return fmt.Sprintf(`{"obs_date":%q,"known_at_utc":%q,"release_kind":"initial",%s}`, obs, known, counts)
}

func surveyFixture(rows ...string) string {
	return `{"schema":"gelt.sloos.vintage.v1","cutoff_utc":"2025-09-11T00:00:00Z",
"holdout_materialized":false,"releases":[` + strings.Join(rows, ",") + `]}`
}

func surveyEpisodes() []string {
	return []string{
		surveyRelease("2021-03-31", "2021-05-03T18:00:00Z", true),
		surveyRelease("2021-09-30", "2021-11-01T18:00:00Z", false),
		surveyRelease("2021-12-31", "2022-02-01T18:00:00Z", true),
		surveyRelease("2022-03-31", "2022-05-02T18:00:00Z", false),
		surveyRelease("2022-06-30", "2022-08-01T18:00:00Z", true),
	}
}

func TestSLOOSEpisodes(t *testing.T) {
	rows := surveyEpisodes()
	for _, tc := range []struct {
		name      string
		rows      []string
		count     int
		year, met bool
	}{
		{"empty", nil, 0, false, false},
		{"observed resets", rows, 3, true, true},
		{"two starts", rows[:4], 2, true, false},
		{"gaps and 2022 continuation", []string{rows[0], rows[2], rows[4]}, 1, false, false},
		{"observation year is irrelevant", []string{rows[0], rows[1],
			surveyRelease("2022-12-31", "2023-02-01T18:00:00Z", true),
			surveyRelease("2023-03-31", "2023-05-01T18:00:00Z", false),
			surveyRelease("2023-06-30", "2023-08-01T18:00:00Z", true)}, 3, false, false},
		{"more than three", append(rows,
			surveyRelease("2024-03-31", "2024-05-01T18:00:00Z", false),
			surveyRelease("2025-06-30", "2025-09-10T23:59:59.999999Z", true)), 4, true, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := LoadSLOOSVintage(strings.NewReader(surveyFixture(tc.rows...)))
			if err != nil || len(got.Readings) != len(tc.rows) || got.Episodes != tc.count ||
				got.Has2022 != tc.year || got.ThresholdMet != tc.met || got.Evidence != "SUPPLIED_UNVERIFIED" ||
				got.Denominators != "UNVERIFIED" {
				t.Fatalf("unexpected survey result %+v, %v", got, err)
			}
		})
	}
}

func TestSLOOSExactIndices(t *testing.T) {
	for _, tc := range []struct {
		n, tight, ease, strong, weak string
		t, d                         string
		veto                         bool
	}{
		{"20", "3", "2", "1", "3", "5", "-10", false},
		{"20", "4", "2", "1", "2", "10", "-5", false},
		{"20", "2", "4", "3", "1", "-10", "10", false},
		{"3", "2", "1", "0", "1", "100/3", "-100/3", true},
		{"999999999999999999", "50000000000000000", "0", "0", "50000000000000000",
			"5000000000000000000/999999999999999999", "-5000000000000000000/999999999999999999", true},
	} {
		counts := fmt.Sprintf(`"respondents":%s,"tightened":%s,"eased":%s,"stronger":%s,"weaker":%s`,
			tc.n, tc.tight, tc.ease, tc.strong, tc.weak)
		raw := strings.Replace(surveyFixture(surveyEpisodes()[0]), surveyCounts, counts, 1)
		got, err := LoadSLOOSVintage(strings.NewReader(raw))
		if err != nil || len(got.Readings) != 1 {
			t.Fatal(got, err)
		}
		r := got.Readings[0]
		if r.T != tc.t || r.D != tc.d || r.Veto != tc.veto || r.Episode != tc.veto {
			t.Fatalf("wrong indices for %s: %+v", counts, r)
		}
	}
}

func TestSLOOSPublicationAfterObservationMidnight(t *testing.T) {
	for _, known := range []string{"2022-03-31T00:00:00.000001Z", "2022-03-31T18:00:00Z"} {
		raw := surveyFixture(surveyRelease("2022-03-31", known, true))
		got, err := LoadSLOOSVintage(strings.NewReader(raw))
		if err != nil || len(got.Readings) != 1 || got.Episodes != 1 || !got.Has2022 ||
			got.Readings[0].Known.Format(time.RFC3339Nano) != known {
			t.Fatalf("publication %s: %+v, %v", known, got, err)
		}
	}
}

func TestSLOOSRejectsMalformed(t *testing.T) {
	base := surveyFixture(surveyEpisodes()...)
	reject := func(raw string) {
		t.Helper()
		got, err := LoadSLOOSVintage(strings.NewReader(raw))
		if err == nil || !reflect.DeepEqual(got, SLOOSSummary{}) {
			t.Fatalf("partial or accepted survey: %+v", got)
		}
	}
	for _, pair := range [][2]string{
		{"vintage.v1", "vintage.v2"}, {VintageCutoff, "2025-09-12T00:00:00Z"},
		{"false", "true"}, {"false", "0"}, {"false", "null"},
		{`"holdout_materialized":false,`, ""}, {`"releases":`, `"releas\u0065s":[],"releases":`},
		{"initial", "revision"}, {"initial", "SEALED-HOLDOUT-test"},
		{"2021-05-03T18:00:00Z", "2021-03-31T00:00:00Z"}, {"2021-05-03", "2021-03-30"},
		{"2021-05-03", "2021-11-01"}, {"2021-05-03", "2021-12-01"},
		{"2021-03-31", "2021-02-29"}, {"2021-09-30", "2021-03-01"}, {"2021-03-31", "2021-07-01"},
		{"2022-08-01T18:00:00Z", VintageCutoff}, {"2022-08-01", "2025-09-12"},
		{"2022-06-30", "2025-09-11"}, {"18:00:00Z", "18:00:00+00:00"},
		{"18:00:00Z", "18:00:00.0000001Z"}, {`"respondents":20,`, ""},
		{`"respondents":20`, `"respondents":0`}, {`"respondents":20`, `"respondents":"20"`},
		{`"respondents":20`, `"respondents":1000000000000000000`},
		{`"tightened":4`, `"tightened":19`}, {`"stronger":1`, `"stronger":18`},
		{`"eased":2`, `"eased":-1`}, {`"eased":2`, `"eased":2.0`},
		{`"eased":2`, `"eased":2e0`}, {`"weaker":3`, `"weaker":true`},
		{`"weaker":3`, `"weaker":null`}, {`"weaker":3`, `"Weaker":3`},
		{`"weaker":3`, `"weaker":3,"weak\u0065r":3`},
		{`"weaker":3`, `"weaker":3,"demand_respondents":19`},
	} {
		raw := strings.Replace(base, pair[0], pair[1], 1)
		if raw == base || !json.Valid([]byte(raw)) {
			t.Fatal("bad mutation", pair)
		}
		reject(raw)
	}
	reject(base + "{}")
	reject(strings.Repeat(" ", sloosMaxBytes) + base)
	reject(strings.Replace(base, "initial", "\xff", 1))
}

func compositeFixture(survey, panels string) string {
	return `{"sloos":` + survey + `,"vintage":` + panels + `}`
}

func TestCompositeVintageAsOf(t *testing.T) {
	panels := vintageFixture + vintagePanels + "}"
	// Successive quarters can be published close together. A tied release
	// cannot enter even if the quarter summary already includes that value.
	raw := compositeFixture(surveyFixture(
		surveyRelease("2023-03-31", "2024-04-01T20:30:00.000001Z", true),
		surveyRelease("2023-06-30", "2024-04-01T20:30:00.000002Z", true),
		surveyRelease("2023-09-30", "2024-04-08T20:30:00Z", false),
		surveyRelease("2023-12-31", "2024-05-09T23:59:59Z", true),
		surveyRelease("2024-03-31", "2024-05-10T00:00:00Z", true),
	), panels)
	got, err := LoadCompositeVintage(strings.NewReader(raw))
	want, origErr := LoadVintageBundle(strings.NewReader(panels))
	if err != nil || origErr != nil || !reflect.DeepEqual(got.Vintage, want) || len(got.Alignment) != 5 ||
		got.Aligned != 1 || got.Aligned2022 || got.ThresholdMet || got.SLOOS.Episodes != 2 {
		t.Fatalf("wrong coverage: %+v %v %v", got, err, origErr)
	}
	for k, pair := range [][2]string{{"", ""}, {"-1/3", ""}, {"-1/3", "300.0000000000000001"},
		{"0.0000000000000001", "300.0000000000000001"}, {"0.0000000000000001", "301.2"}} {
		a := got.Alignment[k]
		if a.Known != got.SLOOS.Readings[k].Known || a.NetShare != pair[0] || a.CPI != pair[1] ||
			(a.Published == "") != (pair[0] == "") || (a.Realtime == "") != (pair[1] == "") {
			t.Fatalf("lookahead or missed prior value at %d: %+v", k, a)
		}
	}
}

func TestCompositeVintageRejectsWholeInput(t *testing.T) {
	survey := surveyFixture(surveyEpisodes()...)
	panels := vintageFixture + vintagePanels + "}"
	base := compositeFixture(survey, panels)
	got, err := LoadCompositeVintage(strings.NewReader(base))
	if err != nil || !got.SLOOS.ThresholdMet || got.ThresholdMet || got.Aligned != 0 {
		t.Fatalf("future panels must not count: %+v %v", got, err)
	}
	reject := func(raw string) {
		t.Helper()
		got, err := LoadCompositeVintage(strings.NewReader(raw))
		if err == nil || !reflect.DeepEqual(got, CompositeVintage{}) {
			t.Fatalf("accepted or leaked coverage: %+v", got)
		}
	}
	for _, change := range [][2]string{
		{`"133741"`, `"133742"`}, {`"5"`, `"0.1"`}, {`"contract_code":"133741",`, ""},
		{"CPIAUCNS", "CPIAUCSL"}, {"2024-05-09", "2025-09-11"},
		{"2024-04-08T20:30:00Z", VintageCutoff}, {"2024-04-02T13:30:00Z", VintageCutoff},
		{"false", "true"}, {VintageCutoff, "2025-09-12T00:00:00Z"},
		{`"cpi":`, `"cpi":[],"cpi":`}, {`"etf_opens":`, `"wrong":`},
		{`"GLD":`, `"SEALED-HOLDOUT-test":`},
	} {
		bad := strings.Replace(panels, change[0], change[1], 1)
		if bad == panels || !json.Valid([]byte(bad)) {
			t.Fatal(change)
		}
		reject(compositeFixture(survey, bad))
	}
	reject(compositeFixture(survey, strings.ReplaceAll(panels, "133741", "133742")))
	btcOnly, _, _ := strings.Cut(vintagePanels, ",\n\"etf_opens\"")
	reject(compositeFixture(survey, vintageFixture+btcOnly+"}"))
	reject(strings.Replace(base, `"sloos":`, `"slo\u006fs":null,"sloos":`, 1))
	reject(strings.Replace(base, `"vintage":`, `"other":`, 1))
	reject(strings.Replace(base, "false", "true", 1))
	reject(base + "[]")
	reject(base[:len(base)-1])
	reject(strings.Repeat(" ", VintageMaxBytes) + base)
}
