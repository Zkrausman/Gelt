package macro

import (
	"encoding/csv"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"slices"
	"strings"
	"time"
)

type MacroState string

const (
	UnknownMacro MacroState = "UNKNOWN_MACRO"
	MacroStress  MacroState = "STRESS"
	MacroCalm    MacroState = "CALM"
)

// Observation distinguishes the measured date from the first public release.
type Observation struct {
	SeriesID            string
	ObsDate, KnownAtUTC time.Time
	Value               float64
}

// Lagged is an immutable offline series. Its zero value is missing.
type Lagged struct {
	rows     []Observation
	maxAge   time.Duration
	stressAt float64
}

type laggedRow struct {
	SeriesID string      `json:"series_id"`
	Date     string      `json:"obs_date"`
	Known    string      `json:"known_at_utc"`
	Value    json.Number `json:"value"`
}

// LoadLagged selects one required risk proxy from a CSV or JSON array.
// Values at or above stressAt indicate stress. maxAge is measured from obs_date.
func LoadLagged(r io.Reader, format, series string, maxAge time.Duration, stressAt float64) (*Lagged, error) {
	if strings.TrimSpace(series) == "" || maxAge <= 0 || math.IsNaN(stressAt) || math.IsInf(stressAt, 0) {
		return nil, errors.New("invalid lagged macro configuration")
	}
	rows, err := readLagged(r, format)
	if err != nil {
		return nil, err
	}
	l := &Lagged{maxAge: maxAge, stressAt: stressAt}
	seen := make(map[[2]time.Time]bool)
	for i, row := range rows {
		if strings.TrimSpace(row.SeriesID) == "" {
			return nil, fmt.Errorf("missing series at row %d", i+1)
		}
		if row.SeriesID != series {
			continue
		}
		date, dateErr := time.Parse(time.DateOnly, row.Date)
		known, timeErr := time.Parse(time.RFC3339Nano, row.Known)
		if timeErr != nil {
			known, timeErr = time.Parse("2006-01-02T15:04Z07:00", row.Known)
		}
		value, valueErr := row.Value.Float64()
		if dateErr != nil || timeErr != nil || valueErr != nil || math.IsNaN(value) || math.IsInf(value, 0) {
			return nil, fmt.Errorf("invalid macro observation at row %d", i+1)
		}
		key := [2]time.Time{date, known.UTC()}
		if seen[key] {
			return nil, fmt.Errorf("duplicate macro release at row %d", i+1)
		}
		seen[key] = true
		l.rows = append(l.rows, Observation{series, date, known.UTC(), value})
	}
	return l, nil
}

func readLagged(r io.Reader, format string) ([]laggedRow, error) {
	var rows []laggedRow
	switch format {
	case "json":
		dec := json.NewDecoder(r)
		if err := dec.Decode(&rows); err != nil {
			return nil, err
		}
		if dec.Decode(new(any)) != io.EOF {
			return nil, errors.New("trailing macro JSON")
		}
	case "csv":
		records, err := csv.NewReader(r).ReadAll()
		if err != nil {
			return nil, err
		}
		if len(records) == 0 || !slices.Equal(records[0], []string{"series_id", "obs_date", "known_at_utc", "value"}) {
			return nil, errors.New("invalid macro CSV header")
		}
		for _, record := range records[1:] {
			rows = append(rows, laggedRow{record[0], record[1], record[2], json.Number(record[3])})
		}
	default:
		return nil, errors.New("expected csv or json")
	}
	return rows, nil
}

// AsOf returns the latest eligible observation and its most recent known revision.
// A late revision of an older date cannot displace a newer observation.
func (l *Lagged) AsOf(decision time.Time) (Observation, MacroState) {
	if l == nil {
		return Observation{}, UnknownMacro
	}
	var latest Observation
	for _, row := range l.rows {
		if row.KnownAtUTC.After(decision) || row.ObsDate.After(decision) {
			continue
		}
		if latest.SeriesID == "" || row.ObsDate.After(latest.ObsDate) || (row.ObsDate.Equal(latest.ObsDate) && row.KnownAtUTC.After(latest.KnownAtUTC)) {
			latest = row
		}
	}
	if latest.SeriesID == "" || decision.Sub(latest.ObsDate) > l.maxAge {
		return Observation{}, UnknownMacro
	}
	if latest.Value >= l.stressAt {
		return latest, MacroStress
	}
	return latest, MacroCalm
}
