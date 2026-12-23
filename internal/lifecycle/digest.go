package lifecycle

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"gelt/internal/audit"
)

// DigestInputs contains only explicitly supplied offline exports.
type DigestInputs struct {
	Fleet, Lifecycle, Store, Research string
}

type DigestSection struct {
	Status string         `json:"status"`
	Mode   string         `json:"mode,omitempty"`
	Counts map[string]int `json:"counts,omitempty"`
}

type DigestReport struct {
	Schema    string        `json:"schema"`
	Period    string        `json:"period"`
	Start     time.Time     `json:"start_exclusive"`
	End       time.Time     `json:"end_inclusive"`
	Fleet     DigestSection `json:"shadowfleet"`
	Lifecycle DigestSection `json:"lifecycle"`
	Store     DigestSection `json:"store"`
	Research  DigestSection `json:"research"`
	Markdown  string        `json:"markdown"`
}

var errExport = errors.New("invalid offline digest export")

// Digest never opens a database, writes state, or looks up a default path.
func Digest(paths DigestInputs, period string, at time.Time) (DigestReport, error) {
	if (period != "daily" && period != "weekly") || at.IsZero() {
		return DigestReport{}, errors.New("digest requires daily or weekly period and as-of")
	}
	days := 1
	if period == "weekly" {
		days = 7
	}
	d := DigestReport{Schema: "gelt.lifecycle.digest.v1", Period: period, Start: at.UTC().AddDate(0, 0, -days), End: at.UTC()}
	var md strings.Builder
	fmt.Fprintf(&md, "# Offline %s digest\n\nUTC window (%s, %s]\n", period, d.Start.Format(time.RFC3339Nano), d.End.Format(time.RFC3339Nano))
	for _, source := range []struct {
		name, path string
		section    *DigestSection
		summarize  func([]byte) (DigestSection, error)
	}{
		{"Shadowfleet snapshot", paths.Fleet, &d.Fleet, d.fleetSummary},
		{"Lifecycle snapshot", paths.Lifecycle, &d.Lifecycle, d.lifecycleSummary},
		{"Store window", paths.Store, &d.Store, d.storeSummary},
		{"Research snapshot", paths.Research, &d.Research, researchSummary},
	} {
		section, err := readSection(source.path, source.summarize)
		if err != nil {
			return DigestReport{}, fmt.Errorf("%s: %w", source.name, errExport)
		}
		*source.section = section
		fmt.Fprintf(&md, "\n## %s\n\n%s", source.name, section.Status)
		if section.Mode != "" {
			fmt.Fprintf(&md, " (%s)", section.Mode)
		}
		md.WriteByte('\n')
		names := make([]string, 0, len(section.Counts))
		for name := range section.Counts {
			names = append(names, name)
		}
		slices.Sort(names)
		for _, name := range names {
			fmt.Fprintf(&md, "- %s: %d\n", strings.ReplaceAll(name, "_", " "), section.Counts[name])
		}
	}
	d.Markdown = md.String()
	return d, nil
}

func readSection(path string, summarize func([]byte) (DigestSection, error)) (DigestSection, error) {
	missing := DigestSection{Status: "unavailable"}
	if path == "" {
		return missing, nil
	}
	info, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) {
		return missing, nil
	}
	if err != nil || !info.Mode().IsRegular() {
		return missing, errExport
	}
	file, err := os.OpenInRoot(filepath.Dir(path), filepath.Base(path))
	if err != nil {
		return missing, errExport
	}
	defer func() { _ = file.Close() }()
	const limit = 64 << 20
	raw, err := io.ReadAll(io.LimitReader(file, limit+1))
	if err != nil || len(raw) > limit {
		return missing, errExport
	}
	return summarize(raw)
}

func (d *DigestReport) inWindow(t time.Time) bool {
	return t.After(d.Start) && !t.After(d.End)
}

func (d *DigestReport) fleetSummary(raw []byte) (DigestSection, error) {
	f, _, err := parseInputs(raw, nil)
	if err != nil || f.Expected.After(d.End) {
		return DigestSection{}, errExport
	}
	counts := map[string]int{"strategies": len(f.Fleet), "gap": 0, "halted": 0, "latest_bar_in_window": 0}
	for _, s := range f.Fleet {
		if s.Last.After(d.End) {
			return DigestSection{}, errExport
		}
		switch s.Freshness {
		case "current":
			if s.Last.IsZero() {
				return DigestSection{}, errExport
			}
		case "gap":
			counts["gap"]++
		case "halted":
			counts["halted"]++
		default:
			return DigestSection{}, errExport
		}
		if d.inWindow(s.Last) {
			counts["latest_bar_in_window"]++
		}
	}
	return DigestSection{"available", f.Source.Mode, counts}, nil
}

func (d *DigestReport) lifecycleSummary(raw []byte) (DigestSection, error) {
	var s Snapshot
	if decode(raw, &s, false) != nil || s.Schema != "gelt.lifecycle.snapshot.v1" || !s.Locked ||
		(s.Mode != "replay" && s.Mode != "live-forward") || s.Generated.IsZero() || s.Generated.After(d.End) || s.Stages == nil || s.Recent == nil {
		return DigestSection{}, errExport
	}
	counts := map[string]int{"strategies": len(s.Stages), "paused": 0, "demoted": 0, "recent_receipts_in_window": 0, "recent_transitions_in_window": 0}
	for id, stage := range s.Stages {
		if id == "" || stage == live || (next[stage] == "" && stage != retired) {
			return DigestSection{}, errExport
		}
		if stage == paused || stage == demoted {
			counts[stage]++
		}
	}
	// The snapshot holds only the last 20 receipts. Never claim complete history.
	for _, r := range s.Recent {
		if r.Schema != receiptSchema || r.Mode != s.Mode || r.At.IsZero() || r.At.After(s.Generated) || s.Stages[r.ID] == "" || r.From == "" || r.To == "" || r.From == live && (r.To != demoted || r.Mode != "replay") {
			return DigestSection{}, errExport
		}
		if d.inWindow(r.At) {
			counts["recent_receipts_in_window"]++
			if r.From != r.To {
				counts["recent_transitions_in_window"]++
			}
		}
	}
	return DigestSection{"available", s.Mode, counts}, nil
}

func (d *DigestReport) storeSummary(raw []byte) (DigestSection, error) {
	counts := map[string]int{"fills": 0, "alerts": 0, "lifecycle_receipts": 0, "redacted_alerts": 0}
	for len(raw) > 0 {
		var line []byte
		line, raw, _ = bytes.Cut(raw, []byte("\n"))
		var row struct {
			Table   string    `json:"table"`
			Time    time.Time `json:"ts_utc"`
			Bar     time.Time `json:"bar_ts"`
			Message *string   `json:"message"`
		}
		if decode(line, &row, false) != nil {
			return DigestSection{}, errExport
		}
		at := row.Time
		switch row.Table {
		case "strategies", "market_bars", "virtual_books", "equity_points":
			continue
		case "fills":
			at = row.Bar
		case "alerts":
			if row.Message == nil {
				return DigestSection{}, errExport
			}
		case "lifecycle_receipts":
		default:
			return DigestSection{}, errExport
		}
		if at.IsZero() {
			return DigestSection{}, errExport
		}
		if d.inWindow(at) {
			counts[row.Table]++
			// Suppress even text that passes Redact. Only a count leaves the reader.
			if row.Table == "alerts" && audit.Redact(*row.Message) != *row.Message {
				counts["redacted_alerts"]++
			}
		}
	}
	return DigestSection{"available", "", counts}, nil
}

func researchSummary(raw []byte) (DigestSection, error) {
	var f struct {
		Schema     string          `json:"schema"`
		Total      *int            `json:"total_count"`
		Duplicates *int            `json:"duplicate_count"`
		Stages     map[string]*int `json:"stage_counts"`
	}
	stages := []string{"discovered", "screened", "extracted", "compiled", "qualified", "rejected", "not_representable"}
	if decode(raw, &f, false) != nil || f.Schema != "gelt.research.funnel.v1" || f.Total == nil || f.Duplicates == nil ||
		*f.Duplicates < 0 || *f.Duplicates > *f.Total || len(f.Stages) != len(stages) {
		return DigestSection{}, errExport
	}
	remaining := *f.Total
	counts := map[string]int{"total": remaining, "duplicates": *f.Duplicates}
	for _, stage := range stages {
		n := f.Stages[stage]
		if n == nil || *n < 0 || *n > remaining {
			return DigestSection{}, errExport
		}
		counts[stage] = *n
		remaining -= *n
	}
	if remaining != 0 {
		return DigestSection{}, errExport
	}
	return DigestSection{"available", "", counts}, nil
}
