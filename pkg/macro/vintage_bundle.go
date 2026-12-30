package macro

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"gelt/internal/money"
)

const (
	VintageCutoff   = "2025-09-11T00:00:00Z"
	VintageMaxBytes = 8 << 20
)

var (
	errVintage     = errors.New("invalid Batch 21 vintage bundle")
	vintageInstant = regexp.MustCompile(`^[0-9]{4}-[0-9]{2}-[0-9]{2}T[0-9]{2}:[0-9]{2}:[0-9]{2}(\.[0-9]{1,6})?Z$`)
	vintageCount   = regexp.MustCompile(`^(0|[1-9][0-9]{0,17})$`)
	vintageLevel   = regexp.MustCompile(`^(0|[1-9][0-9]{0,15})(\.[0-9]{1,16})?$`)
)

// VintageQuarter counts references and publications separately. Values are
// the final prints published in the quarter, never a backfill to the reference.
type VintageQuarter struct {
	Quarter            string `json:"quarter"`
	CFTCReports        int    `json:"cftc_reports"`
	CFTCPublications   int    `json:"cftc_publications"`
	LastNetShare       string `json:"last_net_share,omitempty"`
	CPIMonths          int    `json:"cpi_months"`
	CPIPrints          int    `json:"cpi_prints"`
	LastCPI            string `json:"last_cpi,omitempty"`
	BTCOpens           int    `json:"btc_opens"`
	BTCWithPriorReport int    `json:"btc_with_prior_report"`
	LastBTCShareAtOpen string `json:"last_btc_share_at_open,omitempty"`
	ETFOpens           int    `json:"etf_opens"`
	ETFWithPriorPrint  int    `json:"etf_with_prior_print"`
	LastCPIAtOpen      string `json:"last_cpi_at_open,omitempty"`
}

// VintageSummary describes supplied release clocks, not source authenticity.
type VintageSummary struct {
	Schema         string           `json:"schema"`
	Status         string           `json:"status"`
	Route          string           `json:"route"`
	Locked         bool             `json:"tier3_locked"`
	Evidence       string           `json:"evidence"`
	Cutoff         string           `json:"cutoff_utc"`
	Holdout        bool             `json:"holdout_materialized"`
	ContractCode   string           `json:"contract_code"`
	ContractSize   string           `json:"contract_size_btc"`
	MinCFTCLagDays int              `json:"min_cftc_lag_days"`
	MinCPILagDays  int              `json:"min_cpi_lag_days"`
	Quarters       []VintageQuarter `json:"quarters"`
}

type vintageRelease struct {
	obs, known time.Time
	value      money.Decimal
}

type vintageBundle struct {
	cftc, cpi []vintageRelease
	btc, etf  []time.Time
}

// LoadVintageBundle validates the complete normalized vintage_ingest output
// before producing any coverage. Both optional opens panels must travel together.
func LoadVintageBundle(r io.Reader) (VintageSummary, error) {
	raw, err := io.ReadAll(io.LimitReader(r, VintageMaxBytes+1))
	if err != nil || len(raw) > VintageMaxBytes || !utf8.Valid(raw) {
		return VintageSummary{}, errVintage
	}
	d := json.NewDecoder(bytes.NewReader(raw))
	d.UseNumber()
	if !vintageToken(d, json.Delim('{')) {
		return VintageSummary{}, errVintage
	}
	var b vintageBundle
	seen := make(map[string]bool)
	for d.More() {
		key, err := d.Token()
		name, ok := key.(string)
		if err != nil || !ok || seen[name] {
			return VintageSummary{}, errVintage
		}
		seen[name] = true
		switch name {
		case "cutoff_utc":
			if !vintageToken(d, VintageCutoff) {
				return VintageSummary{}, errVintage
			}
		case "holdout_materialized":
			if !vintageToken(d, false) {
				return VintageSummary{}, errVintage
			}
		case "cftc", "cpi", "btc_opens", "etf_opens":
			if err := b.readRows(d, name); err != nil {
				return VintageSummary{}, err
			}
		default:
			return VintageSummary{}, errVintage
		}
	}
	if !vintageToken(d, json.Delim('}')) || !seen["cutoff_utc"] || !seen["holdout_materialized"] ||
		!seen["cftc"] || !seen["cpi"] || seen["btc_opens"] != seen["etf_opens"] {
		return VintageSummary{}, errVintage
	}
	if _, err := d.Token(); err != io.EOF {
		return VintageSummary{}, errVintage
	}
	return b.summary(), nil
}

func vintageToken(d *json.Decoder, want any) bool {
	got, err := d.Token()
	return err == nil && got == want
}

// Parse flat rows by exact key to reject duplicates (even escaped spellings),
// case aliases and type coercions. JSON numbers remain lexical tokens.
type vintageRow map[string]any

func (b *vintageBundle) readRows(d *json.Decoder, name string) error {
	if !vintageToken(d, json.Delim('[')) {
		return errVintage
	}
	n := 0
	for d.More() {
		n++
		if !vintageToken(d, json.Delim('{')) {
			return errVintage
		}
		row := vintageRow{}
		for d.More() {
			key, err := d.Token()
			k, ok := key.(string)
			if err != nil || !ok || row[k] != nil || len(row) >= 10 {
				return errVintage
			}
			value, err := d.Token()
			if err != nil {
				return errVintage
			}
			switch value.(type) {
			case string, json.Number:
				row[k] = value
			default:
				return errVintage
			}
		}
		if !vintageToken(d, json.Delim('}')) || !b.add(name, row) {
			return fmt.Errorf("%w: %s row %d", errVintage, name, n)
		}
	}
	if !vintageToken(d, json.Delim(']')) || n == 0 ||
		(name == "btc_opens" || name == "etf_opens") && (n < 2 || n > 10000) {
		return errVintage
	}
	return nil
}

func (r vintageRow) clock(key string, instant bool) time.Time {
	s, ok := r[key].(string)
	if !ok || len(s) < 10 || s[:10] >= VintageCutoff[:10] {
		return time.Time{}
	}
	layout := time.DateOnly
	if instant {
		if !vintageInstant.MatchString(s) {
			return time.Time{}
		}
		layout = time.RFC3339Nano
	}
	at, err := time.Parse(layout, s)
	if err != nil || at.Year() == 0 {
		return time.Time{}
	}
	return at
}

func (r vintageRow) level(key string) money.Decimal {
	s, _ := r[key].(string)
	if vintageLevel.MatchString(s) {
		if v, err := money.Parse(s); err == nil {
			return v
		}
	}
	return money.Decimal{}
}

func (r vintageRow) count(key string) (money.Decimal, bool) {
	s, ok := r[key].(string)
	if !ok {
		n, _ := r[key].(json.Number)
		s = n.String()
	}
	if !vintageCount.MatchString(s) {
		return money.Decimal{}, false
	}
	v, err := money.Parse(s)
	return v, err == nil
}

func (b *vintageBundle) add(name string, r vintageRow) bool {
	switch name {
	case "cftc":
		obs, known := r.clock("report_date", false), r.clock("published_utc", true)
		if len(r) != 10 || r["contract_code"] != "133741" || r["contract_size_btc"] != "5" ||
			r["market"] != "BTC" || r["trader_class"] != "leveraged_money" || r["release_kind"] != "initial" ||
			obs.IsZero() || !known.Truncate(24*time.Hour).After(obs) || known.Equal(known.Truncate(24*time.Hour)) {
			return false
		}
		long, l := r.count("long")
		short, s := r.count("short")
		oi, o := r.count("open_interest")
		if !l || !s || !o || oi.Sign() <= 0 || long.Cmp(oi) > 0 || short.Cmp(oi) > 0 {
			return false
		}
		return appendRelease(&b.cftc, vintageRelease{obs, known, long.Sub(short).Quo(oi)})
	case "cpi":
		obs, known := r.clock("date", false), r.clock("realtime_start", false)
		level := r.level("value")
		if len(r) != 5 || r["series_id"] != "CPIAUCNS" || r["release_kind"] != "initial" ||
			obs.IsZero() || obs.Day() != 1 || known.Before(obs.AddDate(0, 1, 0)) ||
			!known.Before(obs.AddDate(0, 2, 0)) || level.Sign() <= 0 {
			return false
		}
		return appendRelease(&b.cpi, vintageRelease{obs, known, level})
	default:
		return b.addOpen(name, r)
	}
}

func appendRelease(rows *[]vintageRelease, next vintageRelease) bool {
	if n := len(*rows); n != 0 {
		prev := (*rows)[n-1]
		if !next.obs.After(prev.obs) || !next.known.After(prev.known) {
			return false
		}
	}
	*rows = append(*rows, next)
	return true
}

func (b *vintageBundle) addOpen(name string, r vintageRow) bool {
	at := r.clock("open_utc", true)
	day := at.Truncate(24 * time.Hour)
	if at.IsZero() {
		return false
	}
	panel, maxGap := &b.btc, 24*time.Hour
	if name == "etf_opens" {
		panel, maxGap = &b.etf, 4*24*time.Hour
		if len(r) != 3 || r.level("GLD").Sign() <= 0 || r.level("XLE").Sign() <= 0 ||
			at.Weekday() == time.Saturday || at.Weekday() == time.Sunday ||
			at.Sub(day) != 810*time.Minute && at.Sub(day) != 870*time.Minute {
			return false
		}
	} else if len(r) != 2 || r.level("BTC").Sign() <= 0 || !at.Equal(day) {
		return false
	}
	if n := len(*panel); n > 0 {
		gap := day.Sub((*panel)[n-1].Truncate(24 * time.Hour))
		if gap <= 0 || gap > maxGap {
			return false
		}
	}
	*panel = append(*panel, at)
	return true
}

func (b vintageBundle) summary() VintageSummary {
	s := VintageSummary{Schema: "gelt.vintage.coverage.v1", Status: "NOT_QUALIFIED", Route: "ROUTE_SHADOW_ONLY",
		Locked: true, Evidence: "SUPPLIED_UNVERIFIED", Cutoff: VintageCutoff, ContractCode: "133741", ContractSize: "5"}
	quarters := make(map[string]*VintageQuarter)
	quarter := func(t time.Time) *VintageQuarter {
		key := fmt.Sprintf("%04d-Q%d", t.Year(), (t.Month()-1)/3+1)
		if quarters[key] == nil {
			quarters[key] = &VintageQuarter{Quarter: key}
		}
		return quarters[key]
	}
	lag := func(r vintageRelease, minimum *int) {
		days := int((r.known.Unix() - r.obs.Unix()) / 86400)
		if *minimum == 0 || days < *minimum {
			*minimum = days
		}
	}
	for _, r := range b.cftc {
		lag(r, &s.MinCFTCLagDays)
		quarter(r.obs).CFTCReports++
		q := quarter(r.known)
		q.CFTCPublications++
		q.LastNetShare = r.value.String()
	}
	for _, r := range b.cpi {
		lag(r, &s.MinCPILagDays)
		quarter(r.obs).CPIMonths++
		q := quarter(r.known)
		q.CPIPrints++
		q.LastCPI = r.value.String()
	}
	i := 0
	for _, at := range b.btc {
		q := quarter(at)
		q.BTCOpens++
		for i < len(b.cftc) && b.cftc[i].known.Before(at) {
			i++
		}
		if i > 0 {
			q.BTCWithPriorReport++
			q.LastBTCShareAtOpen = b.cftc[i-1].value.String()
		}
	}
	i = 0
	for _, at := range b.etf {
		q := quarter(at)
		q.ETFOpens++
		// A date-only print cannot be used on its own release day.
		for i < len(b.cpi) && b.cpi[i].known.Before(at.Truncate(24*time.Hour)) {
			i++
		}
		if i > 0 {
			q.ETFWithPriorPrint++
			q.LastCPIAtOpen = b.cpi[i-1].value.String()
		}
	}
	for _, q := range quarters {
		s.Quarters = append(s.Quarters, *q)
	}
	slices.SortFunc(s.Quarters, func(a, b VintageQuarter) int { return strings.Compare(a.Quarter, b.Quarter) })
	return s
}
