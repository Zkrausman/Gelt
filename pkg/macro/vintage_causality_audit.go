package macro

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"reflect"
	"time"
)

// VintageCausalityAudit is a synthetic regression receipt, never a data
// attestation. Exclusions are successful loads with an exact as-of match.
// Refusals must reject the entire document without partial coverage.
type VintageCausalityAudit struct {
	Schema           string           `json:"schema"`
	Evidence         string           `json:"evidence"`
	Status           string           `json:"status"`
	Route            string           `json:"route"`
	Locked           bool             `json:"tier3_locked"`
	Cutoff           string           `json:"cutoff_utc"`
	Holdout          bool             `json:"holdout_materialized"`
	Decision         VintageAlignment `json:"decision"`
	Controls         []string         `json:"controls"`
	Excluded         []string         `json:"excluded_at_decision"`
	Refused          []string         `json:"refused_whole_bundle"`
	Mutations        int              `json:"mutations"`
	Rejected         int              `json:"rejected"`
	RejectionPercent int              `json:"rejection_percent"`
}

const (
	auditDecision = "2025-06-02T18:00:00Z"
	auditBefore   = "2025-06-02T17:59:59Z"
	auditAfter    = "2025-06-02T18:00:01Z"
	auditPrior    = "2025-05-16T19:00:00Z"
	auditLast     = "2025-09-10T23:59:59.999999Z"
)

type auditFixture struct {
	survey, reports, prints []vintageRow
	surveyHold, panelHold   bool
}

func newAuditFixture() auditFixture {
	survey := func(obs, known string) vintageRow {
		return vintageRow{"obs_date": obs, "known_at_utc": known, "release_kind": "initial",
			"respondents": 20, "tightened": 4, "eased": 2, "stronger": 1, "weaker": 3}
	}
	report := func(obs, known string, long, short, interest int) vintageRow {
		return vintageRow{"market": "BTC", "trader_class": "leveraged_money", "release_kind": "initial",
			"contract_code": "133741", "contract_size_btc": "5", "report_date": obs, "published_utc": known,
			"long": long, "short": short, "open_interest": interest}
	}
	printRow := func(obs, known, value string) vintageRow {
		return vintageRow{"series_id": "CPIAUCNS", "date": obs, "realtime_start": known,
			"release_kind": "initial", "value": value}
	}
	return auditFixture{
		survey: []vintageRow{
			survey("2025-03-31", auditDecision),
			survey("2025-06-30", auditLast),
		},
		reports: []vintageRow{
			report("2025-05-13", auditPrior, 3, 1, 10),
			report("2025-05-20", auditBefore, 1, 2, 3),
			report("2025-05-23", auditDecision, 6, 1, 10),
			report("2025-05-27", auditAfter, 8, 1, 10),
		},
		prints: []vintageRow{
			printRow("2025-04-01", "2025-05-12", "300.0000000000000001"),
			printRow("2025-05-01", "2025-06-02", "301.5"),
			printRow("2025-08-01", "2025-09-10", "399"),
		},
	}
}

func (f auditFixture) encode() ([]byte, error) {
	return json.Marshal(map[string]any{
		"sloos": map[string]any{"schema": "gelt.sloos.vintage.v1", "cutoff_utc": VintageCutoff,
			"holdout_materialized": f.surveyHold, "releases": f.survey},
		"vintage": map[string]any{"cutoff_utc": VintageCutoff, "holdout_materialized": f.panelHold,
			"cftc": f.reports, "cpi": f.prints},
	})
}

type auditCase struct {
	name string
	edit func(*auditFixture)
	// A nil expectation requires a whole-bundle refusal.
	want *auditMatch
}

type auditMatch struct {
	published, share, realtime, level string
}

func auditCatalog() (controls, exclusions, refusals []auditCase) {
	// Independent expected values. Do not derive eligibility from the loader.
	mixed := &auditMatch{auditBefore, "-1/3", "2025-05-12", "300.0000000000000001"}
	fallback := &auditMatch{auditPrior, "0.2", "2025-05-12", "300.0000000000000001"}
	// A two-report prefix leaves room to move the selected publication
	// across the decision without also creating an out-of-order release.
	prefix := func(f *auditFixture) { f.reports = f.reports[:2] }
	controls = []auditCase{
		{"mixed_clocks", nil, mixed},
		{"cftc_prefix", prefix, mixed},
		{"cpi_previous_day", func(f *auditFixture) {
			f.prints = f.prints[:2]
			f.prints[1]["realtime_start"] = "2025-06-01"
		},
			&auditMatch{auditBefore, "-1/3", "2025-06-01", "301.5"}},
	}
	exclusions = []auditCase{
		{"cftc_at_decision", func(f *auditFixture) {
			prefix(f)
			f.reports[1]["published_utc"] = auditDecision
		}, fallback},
		{"cftc_after_decision", func(f *auditFixture) {
			prefix(f)
			f.reports[1]["published_utc"] = auditAfter
		}, fallback},
		{"cpi_same_day", func(f *auditFixture) { f.prints = f.prints[:2] }, mixed},
		{"cpi_next_day", func(f *auditFixture) { f.prints[1]["realtime_start"] = "2025-06-03" }, mixed},
		{"no_prior_releases", func(f *auditFixture) {
			f.reports = f.reports[2:]
			f.prints = f.prints[1:]
		}, &auditMatch{}},
	}
	refusals = []auditCase{
		{"survey_at_cutoff", func(f *auditFixture) { f.survey[1]["known_at_utc"] = "2025-09-11T00:00:00Z" }, nil},
		{"survey_after_cutoff", func(f *auditFixture) { f.survey[1]["known_at_utc"] = "2025-09-11T00:00:00.000001Z" }, nil},
		{"cftc_after_cutoff", func(f *auditFixture) { f.reports[3]["published_utc"] = "2025-09-11T00:00:01Z" }, nil},
		{"cpi_at_cutoff", func(f *auditFixture) { f.prints[2]["realtime_start"] = "2025-09-11" }, nil},
		{"survey_holdout", func(f *auditFixture) { f.surveyHold = true }, nil},
		{"panel_holdout", func(f *auditFixture) { f.panelHold = true }, nil},
		{"mixed_micro", func(f *auditFixture) { f.reports[3]["contract_code"] = "133742" }, nil},
		{"unknown_contract", func(f *auditFixture) { f.reports[3]["contract_code"] = "999999" }, nil},
		{"micro_size", func(f *auditFixture) { f.reports[3]["contract_size_btc"] = "0.1" }, nil},
		{"survey_negative_lag", func(f *auditFixture) { f.survey[0]["known_at_utc"] = "2025-03-30T18:00:00Z" }, nil},
		{"cftc_negative_lag", func(f *auditFixture) { f.reports[0]["published_utc"] = "2025-05-12T19:00:00Z" }, nil},
		{"cpi_negative_lag", func(f *auditFixture) { f.prints[0]["realtime_start"] = "2025-03-31" }, nil},
		{"duplicate_survey_quarter", func(f *auditFixture) { f.survey[1]["obs_date"] = "2025-03-31" }, nil},
		{"duplicate_report", func(f *auditFixture) { f.reports[3]["report_date"] = "2025-05-23" }, nil},
		{"duplicate_cpi_vintage", func(f *auditFixture) {
			f.prints[1]["date"] = "2025-04-01"
			f.prints[1]["realtime_start"] = "2025-05-13"
		}, nil},
		{"cpi_revision", func(f *auditFixture) { f.prints[1]["release_kind"] = "revision" }, nil},
	}
	return controls, exclusions, refusals
}

func (m auditMatch) matches(got CompositeVintage, f auditFixture) bool {
	if !got.Locked || got.Holdout || got.Cutoff != "2025-09-11T00:00:00Z" ||
		got.Evidence != "SUPPLIED_UNVERIFIED" || got.SLOOS.Evidence != got.Evidence ||
		got.Vintage.Evidence != got.Evidence || got.SLOOS.Denominators != "UNVERIFIED" ||
		len(got.Alignment) != 2 || len(got.SLOOS.Readings) != 2 {
		return false
	}
	// Verify the later rows survived validation, independently of what was
	// available at the first decision.
	reports, prints := 0, 0
	for _, q := range got.Vintage.Quarters {
		reports += q.CFTCPublications
		prints += q.CPIPrints
	}
	a, last := got.Alignment[0], got.Alignment[1]
	// At the second survey the last CFTC row and the May CPI must now
	// be visible, but the September 10 date-only CPI is still ineligible.
	lastReport := f.reports[len(f.reports)-1]
	lastShare := "0.7"
	if lastReport["report_date"] == "2025-05-20" {
		lastShare = "-1/3"
	}
	var mayPrint any
	for _, row := range f.prints {
		if row["date"] == "2025-05-01" {
			mayPrint = row["realtime_start"]
		}
	}
	return reports == len(f.reports) && prints == len(f.prints) &&
		a.Known.Format(time.RFC3339Nano) == auditDecision && last.Known.Format(time.RFC3339Nano) == auditLast &&
		a.Published == m.published && a.NetShare == m.share && a.Realtime == m.realtime && a.CPI == m.level &&
		last.Published == lastReport["published_utc"] && last.NetShare == lastShare &&
		last.Realtime == mayPrint && last.CPI == "301.5"
}

// AuditVintageCausality exercises the production composite parser on invented
// in-memory inputs. It takes no paths, prices, clocks or external configuration.
func AuditVintageCausality() (VintageCausalityAudit, error) {
	return auditVintageCausality(LoadCompositeVintage)
}

type auditLoader func(io.Reader) (CompositeVintage, error)

func (c auditCase) check(load auditLoader) (VintageAlignment, error) {
	f := newAuditFixture()
	if c.edit != nil {
		c.edit(&f)
	}
	raw, err := f.encode()
	if err != nil {
		return VintageAlignment{}, err
	}
	got, err := load(bytes.NewReader(raw))
	if c.want == nil {
		if (!errors.Is(err, errVintage) && !errors.Is(err, errComposite)) || !reflect.DeepEqual(got, CompositeVintage{}) {
			return VintageAlignment{}, fmt.Errorf("expected full vintage refusal: %s", c.name)
		}
		return VintageAlignment{}, nil
	}
	if err != nil || !c.want.matches(got, f) {
		return VintageAlignment{}, fmt.Errorf("unexpected vintage selection: %s", c.name)
	}
	return got.Alignment[0], nil
}

func auditVintageCausality(load auditLoader) (VintageCausalityAudit, error) {
	controls, exclusions, refusals := auditCatalog()
	out := VintageCausalityAudit{
		Schema: "gelt.vintage.causality.v1", Evidence: "SYNTHETIC", Status: "NOT_QUALIFIED",
		Route: "ROUTE_SHADOW_ONLY", Locked: true, Cutoff: VintageCutoff,
		Mutations: len(exclusions) + len(refusals),
	}
	for _, group := range []struct {
		cases  []auditCase
		passed *[]string
	}{
		{controls, &out.Controls},
		{exclusions, &out.Excluded},
		{refusals, &out.Refused},
	} {
		for _, c := range group.cases {
			decision, err := c.check(load)
			if err != nil {
				return VintageCausalityAudit{}, err
			}
			if c.name == "mixed_clocks" {
				out.Decision = decision
			}
			*group.passed = append(*group.passed, c.name)
		}
	}
	out.Rejected = len(out.Excluded) + len(out.Refused)
	if out.Decision.Known.IsZero() || len(out.Excluded) == 0 || len(out.Refused) == 0 || out.Rejected != out.Mutations {
		return VintageCausalityAudit{}, errors.New("incomplete vintage audit")
	}
	out.RejectionPercent = 100 * out.Rejected / out.Mutations
	return out, nil
}
