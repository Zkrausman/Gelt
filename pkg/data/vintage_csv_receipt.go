package data

import (
	"bytes"
	"crypto/sha256"
	"encoding/csv"
	"fmt"
	"io"
)

// VintageCSVPosition uses physical lines and byte columns, both one-based.
type VintageCSVPosition struct {
	Line   int `json:"line"`
	Column int `json:"column"`
}

// VintageCSVRecord covers [ByteStart, ByteEnd) in the original input,
// including the record terminator. Fields are ordered by source column.
type VintageCSVRecord struct {
	ByteStart int64                `json:"byte_start"`
	ByteEnd   int64                `json:"byte_end"`
	Fields    []VintageCSVPosition `json:"fields"`
	ErrorAt   *VintageCSVPosition  `json:"error_at,omitempty"`
}

// VintageCSVReceipt describes CSV structure only. It contains no decoded
// field values and does not certify the vintage or authorize trading.
type VintageCSVReceipt struct {
	Schema       string             `json:"schema"`
	Tier3Locked  bool               `json:"tier3_locked"`
	SourceSHA256 string             `json:"source_sha256"`
	SourceBytes  int64              `json:"source_bytes"`
	Accepted     bool               `json:"accepted"`
	Refusal      string             `json:"refusal,omitempty"`
	Records      []VintageCSVRecord `json:"records"`
}

// InputOffset also advances over blank lines skipped by encoding/csv.
// Exclude only complete empty physical lines before this record. Never
// trim whitespace or touch newlines inside a quoted field.
func vintageRecordStart(raw []byte, start, end int64) int64 {
	for start < end {
		switch {
		case raw[start] == '\n':
			start++
		case start+1 < end && raw[start] == '\r' && raw[start+1] == '\n':
			start += 2
		default:
			return start
		}
	}
	return start
}

// A strict quote error omits the bad field from Read's partial result.
// Recover just its opening position on the already refused record. This
// diagnostic reader cannot accept a row or advance the strict reader.
func (row *VintageCSVRecord) locateBadField(raw []byte, firstLine int) {
	r := csv.NewReader(bytes.NewReader(raw[row.ByteStart:row.ByteEnd]))
	r.LazyQuotes = true
	fields, err := r.Read()
	if err == nil && len(fields) > len(row.Fields) {
		line, col := r.FieldPos(len(row.Fields))
		row.Fields = append(row.Fields, VintageCSVPosition{firstLine + line - 1, col})
	}
}

// AuditVintageCSV uses the first nonblank record's width for the entire
// source. Stop at the first refusal, retaining the accepted prefix and
// the original span and coordinates of the failing record.
func AuditVintageCSV(raw []byte) VintageCSVReceipt {
	out := VintageCSVReceipt{
		Schema: "gelt.vintage.csv.v1", Tier3Locked: true,
		SourceSHA256: fmt.Sprintf("%x", sha256.Sum256(raw)), SourceBytes: int64(len(raw)),
		Records: []VintageCSVRecord{},
	}
	r := csv.NewReader(bytes.NewReader(raw))
	for {
		start := r.InputOffset()
		fields, err := r.Read()
		if err == io.EOF {
			out.Accepted = len(out.Records) > 0
			if !out.Accepted {
				out.Refusal = "EMPTY_CSV"
			}
			return out
		}
		end := r.InputOffset()
		row := VintageCSVRecord{
			ByteStart: vintageRecordStart(raw, start, end), ByteEnd: end,
			Fields: make([]VintageCSVPosition, len(fields)),
		}
		for i := range fields {
			line, column := r.FieldPos(i)
			row.Fields[i] = VintageCSVPosition{line, column}
		}
		if err != nil {
			out.Refusal = "INVALID_CSV"
			if e, ok := err.(*csv.ParseError); ok {
				row.ErrorAt = &VintageCSVPosition{e.Line, e.Column}
				switch e.Err {
				case csv.ErrFieldCount:
					out.Refusal = "FIELD_COUNT"
				case csv.ErrQuote, csv.ErrBareQuote:
					out.Refusal = "INVALID_QUOTE"
					row.locateBadField(raw, e.StartLine)
				}
			}
		}
		out.Records = append(out.Records, row)
		if err != nil {
			return out
		}
	}
}
