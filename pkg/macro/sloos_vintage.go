package macro

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"time"
	"unicode/utf8"

	"gelt/internal/money"
)

const sloosMaxBytes = 1 << 20

var errComposite = errors.New("invalid Batch 21 composite vintage")

// SLOOSReading records exact indices from the supplied common count. A
// recurring quotient is a reduced fraction, as in VintageQuarter.
type SLOOSReading struct {
	Observation string    `json:"obs_date"`
	Known       time.Time `json:"known_at_utc"`
	T           string    `json:"T"`
	D           string    `json:"D"`
	Veto        bool      `json:"veto"`
	Episode     bool      `json:"episode_start"`
}

// SLOOSSummary measures the episode threshold only. The v1 schema cannot
// establish whether the two survey questions had the same respondents.
type SLOOSSummary struct {
	Evidence     string         `json:"evidence"`
	Denominators string         `json:"question_denominators"`
	Readings     []SLOOSReading `json:"readings"`
	Episodes     int            `json:"veto_episode_count"`
	Has2022      bool           `json:"has_2022_episode"`
	ThresholdMet bool           `json:"episode_threshold_met"`
}

// VintageAlignment is an as-of join at a survey publication. A missing
// prior release leaves its clock and value absent.
type VintageAlignment struct {
	Known     time.Time `json:"known_at_utc"`
	Published string    `json:"published_utc,omitempty"`
	NetShare  string    `json:"net_share,omitempty"`
	Realtime  string    `json:"realtime_start,omitempty"`
	CPI       string    `json:"cpi,omitempty"`
}

// CompositeVintage separates survey evidence from the subset of episode
// starts that also have prior publications from both other series.
type CompositeVintage struct {
	Schema       string             `json:"schema"`
	Status       string             `json:"status"`
	Route        string             `json:"route"`
	Locked       bool               `json:"tier3_locked"`
	Cutoff       string             `json:"cutoff_utc"`
	Holdout      bool               `json:"holdout_materialized"`
	Evidence     string             `json:"evidence"`
	SLOOS        SLOOSSummary       `json:"sloos"`
	Vintage      VintageSummary     `json:"vintage"`
	Alignment    []VintageAlignment `json:"alignment"`
	Aligned      int                `json:"aligned_episode_count"`
	Aligned2022  bool               `json:"has_aligned_2022_episode"`
	ThresholdMet bool               `json:"aligned_episode_threshold_met"`
}

// Read one bounded object without losing duplicate or escaped keys. Each
// caller consumes all required fields and rejects any remaining names.
func vintageFields(r io.Reader, limit int64) (map[string]json.RawMessage, error) {
	raw, err := io.ReadAll(io.LimitReader(r, limit+1))
	if err != nil || int64(len(raw)) > limit || !utf8.Valid(raw) {
		return nil, errComposite
	}
	d := json.NewDecoder(bytes.NewReader(raw))
	d.UseNumber()
	if !vintageToken(d, json.Delim('{')) {
		return nil, errComposite
	}
	fields := make(map[string]json.RawMessage)
	for d.More() {
		key, err := d.Token()
		name, ok := key.(string)
		var value json.RawMessage
		if err != nil || !ok || fields[name] != nil || len(fields) == 6 || d.Decode(&value) != nil {
			return nil, errComposite
		}
		fields[name] = value
	}
	if !vintageToken(d, json.Delim('}')) {
		return nil, errComposite
	}
	if _, err := d.Token(); err != io.EOF {
		return nil, errComposite
	}
	return fields, nil
}

func vintageHeader(fields map[string]json.RawMessage) bool {
	var cutoff string
	return json.Unmarshal(fields["cutoff_utc"], &cutoff) == nil && cutoff == VintageCutoff &&
		string(fields["holdout_materialized"]) == "false"
}

// LoadSLOOSVintage accepts the original gelt.sloos.vintage.v1 envelope.
// Never expose partial episode counts on a late invalid row.
func LoadSLOOSVintage(r io.Reader) (SLOOSSummary, error) {
	fields, err := vintageFields(r, sloosMaxBytes)
	var schema string
	if err != nil || len(fields) != 4 || !vintageHeader(fields) ||
		json.Unmarshal(fields["schema"], &schema) != nil || schema != "gelt.sloos.vintage.v1" {
		return SLOOSSummary{}, errComposite
	}
	d := json.NewDecoder(bytes.NewReader(fields["releases"]))
	d.UseNumber()
	if !vintageToken(d, json.Delim('[')) {
		return SLOOSSummary{}, errComposite
	}
	s := SLOOSSummary{Evidence: "SUPPLIED_UNVERIFIED", Denominators: "UNVERIFIED", Readings: []SLOOSReading{}}
	var prevQuarter int
	var prev SLOOSReading
	for d.More() {
		row, ok := readSurveyRow(d)
		obs, known := row.clock("obs_date", false), row.clock("known_at_utc", true)
		quarter := obs.Year()*4 + int(obs.Month()-1)/3
		t, demand, valid := surveyIndices(row)
		if !ok || !valid || row["release_kind"] != "initial" || obs.IsZero() ||
			!known.Truncate(24*time.Hour).After(obs) || quarter <= prevQuarter || !known.After(prev.Known) {
			return SLOOSSummary{}, fmt.Errorf("%w: sloos row %d", errComposite, len(s.Readings)+1)
		}
		veto := t.Cmp(money.Int(5)) > 0 && demand.Cmp(money.Int(-5)) < 0
		// Only an observed false veto resets a run, regardless of gaps.
		reading := SLOOSReading{Observation: obs.Format(time.DateOnly), Known: known,
			T: t.String(), D: demand.String(), Veto: veto, Episode: veto && !prev.Veto}
		if reading.Episode {
			s.Episodes++
			s.Has2022 = s.Has2022 || known.Year() == 2022
		}
		s.Readings = append(s.Readings, reading)
		prevQuarter, prev = quarter, reading
	}
	if !vintageToken(d, json.Delim(']')) {
		return SLOOSSummary{}, errComposite
	}
	s.ThresholdMet = s.Episodes >= 3 && s.Has2022
	return s, nil
}

func readSurveyRow(d *json.Decoder) (vintageRow, bool) {
	if !vintageToken(d, json.Delim('{')) {
		return nil, false
	}
	row := vintageRow{}
	for d.More() {
		key, err := d.Token()
		name, ok := key.(string)
		if err != nil || !ok || row[name] != nil || len(row) == 8 {
			return nil, false
		}
		value, err := d.Token()
		if err != nil || value == nil {
			return nil, false
		}
		row[name] = value
	}
	return row, len(row) == 8 && vintageToken(d, json.Delim('}'))
}

func surveyIndices(row vintageRow) (money.Decimal, money.Decimal, bool) {
	var counts [5]money.Decimal
	for i, key := range [...]string{"respondents", "tightened", "eased", "stronger", "weaker"} {
		_, numeric := row[key].(json.Number)
		v, ok := row.count(key)
		if !numeric || !ok {
			return money.Decimal{}, money.Decimal{}, false
		}
		counts[i] = v
	}
	n, tight, ease, strong, weak := counts[0], counts[1], counts[2], counts[3], counts[4]
	if n.Sign() <= 0 || tight.Add(ease).Cmp(n) > 0 || strong.Add(weak).Cmp(n) > 0 {
		return money.Decimal{}, money.Decimal{}, false
	}
	index := func(a, b money.Decimal) money.Decimal { return a.Sub(b).Mul(money.Int(100)).Quo(n) }
	return index(tight, ease), index(strong, weak), true
}

// LoadCompositeVintage validates both complete input bundles before aligning
// anything, including releases after the last survey and optional opens.
func LoadCompositeVintage(r io.Reader) (CompositeVintage, error) {
	fields, err := vintageFields(r, VintageMaxBytes)
	if err != nil || len(fields) != 2 {
		return CompositeVintage{}, errComposite
	}
	s, err := LoadSLOOSVintage(bytes.NewReader(fields["sloos"]))
	if err != nil {
		return CompositeVintage{}, err
	}
	panels, err := vintageFields(bytes.NewReader(fields["vintage"]), VintageMaxBytes)
	if err != nil || !vintageHeader(panels) || (len(panels) != 4 && len(panels) != 6) {
		return CompositeVintage{}, errComposite
	}
	// Use the normalized bundle's existing row validation and retain its
	// ordered releases for the join, before quarterly aggregation loses clocks.
	var b vintageBundle
	names := []string{"cftc", "cpi"}
	if len(panels) == 6 {
		names = append(names, "btc_opens", "etf_opens")
	}
	for _, name := range names {
		d := json.NewDecoder(bytes.NewReader(panels[name]))
		d.UseNumber()
		if err := b.readRows(d, name); err != nil {
			return CompositeVintage{}, err
		}
	}
	v := b.summary()
	out := CompositeVintage{Schema: "gelt.composite.vintage.v1", Status: v.Status, Route: v.Route,
		Locked: v.Locked, Cutoff: v.Cutoff, Holdout: v.Holdout, Evidence: v.Evidence, SLOOS: s, Vintage: v,
		Alignment: make([]VintageAlignment, 0, len(s.Readings))}
	i, j := 0, 0
	for _, reading := range s.Readings {
		at := reading.Known
		a := VintageAlignment{Known: at}
		for i < len(b.cftc) && b.cftc[i].known.Before(at) {
			i++
		}
		if i > 0 {
			a.Published = b.cftc[i-1].known.Format(time.RFC3339Nano)
			a.NetShare = b.cftc[i-1].value.String()
		}
		// ALFRED supplies a date only. Do not assume an intraday release.
		for j < len(b.cpi) && b.cpi[j].known.Before(at.Truncate(24*time.Hour)) {
			j++
		}
		if j > 0 {
			a.Realtime = b.cpi[j-1].known.Format(time.DateOnly)
			a.CPI = b.cpi[j-1].value.String()
		}
		if reading.Episode && i > 0 && j > 0 {
			out.Aligned++
			out.Aligned2022 = out.Aligned2022 || at.Year() == 2022
		}
		out.Alignment = append(out.Alignment, a)
	}
	out.ThresholdMet = out.Aligned >= 3 && out.Aligned2022
	return out, nil
}
