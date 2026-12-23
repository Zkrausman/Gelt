// Package etfshadow simulates a fixed-universe, unlevered ETF shadow book.
package etfshadow

import (
	"errors"
	"time"
)

const Calendar = "NYSE-2025-2027-v1"

var errTape = errors.New("incomplete or invalid ETF session history")

// NYSE Group cash equity calendar, including the January 9 national day
// of mourning. See FLEET-670 for sources. Never extrapolate past coverage.
func Sessions(asOf time.Time) ([]time.Time, error) {
	ny, err := time.LoadLocation("America/New_York")
	if err != nil {
		return nil, err
	}
	year := asOf.In(ny).Year()
	if year < 2025 || year > 2027 {
		return nil, errTape
	}
	var dates []time.Time
	for day := time.Date(2025, 1, 1, 0, 0, 0, 0, ny); day.Before(asOf); day = day.AddDate(0, 0, 1) {
		if day.Weekday() == time.Saturday || day.Weekday() == time.Sunday {
			continue
		}
		hour := 16
		switch day.Format(time.DateOnly) {
		case "2025-01-01", "2025-01-09", "2025-01-20", "2025-02-17", "2025-04-18", "2025-05-26", "2025-06-19", "2025-07-04", "2025-09-01", "2025-11-27", "2025-12-25",
			"2026-01-01", "2026-01-19", "2026-02-16", "2026-04-03", "2026-05-25", "2026-06-19", "2026-07-03", "2026-09-07", "2026-11-26", "2026-12-25",
			"2027-01-01", "2027-01-18", "2027-02-15", "2027-03-26", "2027-05-31", "2027-06-18", "2027-07-05", "2027-09-06", "2027-11-25", "2027-12-24":
			continue
		case "2025-07-03", "2025-11-28", "2025-12-24", "2026-11-27", "2026-12-24", "2027-11-26":
			hour = 13
		}
		if !day.Add(time.Duration(hour) * time.Hour).After(asOf) {
			dates = append(dates, day.UTC())
		}
	}
	if len(dates) < 120 {
		return nil, errTape
	}
	return dates, nil
}
