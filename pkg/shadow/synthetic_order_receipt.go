package shadow

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"reflect"
	"regexp"
	"time"
	"unicode/utf8"
)

const (
	SyntheticOrderJournalMaxBytes = 64 * 1024
	syntheticOrderMaxRecords      = 16
)

var ErrSyntheticOrderJournal = errors.New("invalid synthetic order journal")
var syntheticOrderID = regexp.MustCompile(`^SYNTH-[A-Z0-9-]{1,32}$`)
var syntheticInstrument = regexp.MustCompile(`^FICTION-[A-Z0-9-]{1,24}$`)

// SyntheticOrderRecord is a fictional receipt observation, not an executable
// instruction. Request, acknowledgment and fill fields are intentionally distinct.
type SyntheticOrderRecord struct {
	Synthetic  bool   `json:"synthetic"`
	Kind       string `json:"kind"`
	OrderID    string `json:"order_id"`
	EventID    string `json:"event_id"`
	RecordedAt string `json:"recorded_at"`
	Instrument string `json:"instrument,omitempty"`
	Side       string `json:"side,omitempty"`
	Quantity   *int64 `json:"quantity,omitempty"`
	LimitCents *int64 `json:"limit_cents,omitempty"`
	FillCents  *int64 `json:"fill_cents,omitempty"`
	FeeCents   *int64 `json:"fee_cents,omitempty"`
}

// SyntheticOrderReceipt contains only explicitly supplied fictional records and
// a local count of observed quantities. It makes no broker-status claim.
type SyntheticOrderReceipt struct {
	Source                 string                 `json:"source"`
	State                  string                 `json:"state"`
	RequestedQuantity      int64                  `json:"requested_quantity"`
	AcknowledgmentRecorded bool                   `json:"acknowledgment_recorded"`
	RecordedFillQuantity   int64                  `json:"recorded_fill_quantity"`
	Records                []SyntheticOrderRecord `json:"records"`
}

// ReplaySyntheticOrderJournal uses the existing supplied journal array decoder,
// then applies a closed fictional receipt grammar. No filesystem or network I/O.
func ReplaySyntheticOrderJournal(data []byte) (SyntheticOrderReceipt, error) {
	if len(data) > SyntheticOrderJournalMaxBytes || !utf8.Valid(data) {
		return SyntheticOrderReceipt{}, ErrSyntheticOrderJournal
	}
	raw, err := decodeJournalJSON[json.RawMessage](data, "synthetic receipt")
	if err != nil || len(raw) == 0 || len(raw) > syntheticOrderMaxRecords {
		return SyntheticOrderReceipt{}, ErrSyntheticOrderJournal
	}
	records := make([]SyntheticOrderRecord, 0, len(raw))
	for _, body := range raw {
		record, err := decodeSyntheticOrderRecord(body)
		if err != nil {
			return SyntheticOrderReceipt{}, err
		}
		records = append(records, record)
	}
	return validateSyntheticOrderRecords(records)
}

// Reject duplicate, unknown, null, or wrong-kind fields before typed decoding.
// The fixture grammar is flat, so no generic JSON tree or schema is needed.
func decodeSyntheticOrderRecord(data []byte) (SyntheticOrderRecord, error) {
	invalid := func() (SyntheticOrderRecord, error) { return SyntheticOrderRecord{}, ErrSyntheticOrderJournal }
	d := json.NewDecoder(bytes.NewReader(data))
	start, err := d.Token()
	if err != nil || start != json.Delim('{') {
		return invalid()
	}
	fields := map[string]json.RawMessage{}
	for d.More() {
		key, err := d.Token()
		name, ok := key.(string)
		if err != nil || !ok {
			return invalid()
		}
		if _, exists := fields[name]; exists {
			return invalid()
		}
		var value json.RawMessage
		if err := d.Decode(&value); err != nil || bytes.Equal(bytes.TrimSpace(value), []byte("null")) {
			return invalid()
		}
		fields[name] = value
	}
	end, err := d.Token()
	if err != nil || end != json.Delim('}') {
		return invalid()
	}
	if _, err := d.Token(); err != io.EOF {
		return invalid()
	}
	var record SyntheticOrderRecord
	if err := json.Unmarshal(data, &record); err != nil {
		return invalid()
	}
	required := []string{"synthetic", "kind", "order_id", "event_id", "recorded_at"}
	switch record.Kind {
	case "REQUEST":
		required = append(required, "instrument", "side", "quantity", "limit_cents")
	case "ACKNOWLEDGMENT":
	case "FILL":
		required = append(required, "quantity", "fill_cents")
		if _, ok := fields["fee_cents"]; ok {
			required = append(required, "fee_cents")
		}
	default:
		return invalid()
	}
	if len(fields) != len(required) {
		return invalid()
	}
	for _, name := range required {
		if _, ok := fields[name]; !ok {
			return invalid()
		}
	}
	return record, nil
}

func validateSyntheticOrderRecords(records []SyntheticOrderRecord) (SyntheticOrderReceipt, error) {
	invalid := func() (SyntheticOrderReceipt, error) { return SyntheticOrderReceipt{}, ErrSyntheticOrderJournal }
	if len(records) == 0 || len(records) > syntheticOrderMaxRecords {
		return invalid()
	}
	receipt := SyntheticOrderReceipt{Source: "SYNTHETIC-FIXTURE-ONLY", State: "REQUEST_RECORDED", Records: records}
	seen := map[string]bool{}
	var last time.Time
	for i, r := range records {
		stamp, err := time.Parse(time.RFC3339Nano, r.RecordedAt)
		if err != nil || stamp.IsZero() || stamp.UTC().Format(time.RFC3339Nano) != r.RecordedAt || (!last.IsZero() && stamp.Before(last)) || !r.Synthetic || !syntheticOrderID.MatchString(r.OrderID) || !syntheticOrderID.MatchString(r.EventID) || r.OrderID == r.EventID || seen[r.EventID] || r.OrderID != records[0].OrderID {
			return invalid()
		}
		seen[r.EventID] = true
		last = stamp
		switch r.Kind {
		case "REQUEST":
			if i != 0 || !syntheticInstrument.MatchString(r.Instrument) || (r.Side != "BUY" && r.Side != "SELL") || !boundedPositive(r.Quantity, 8) || !boundedPositive(r.LimitCents, 1000) || r.FillCents != nil || r.FeeCents != nil {
				return invalid()
			}
			receipt.RequestedQuantity = *r.Quantity
		case "ACKNOWLEDGMENT":
			if i != 1 || records[0].Kind != "REQUEST" || receipt.AcknowledgmentRecorded || r.Quantity != nil || r.LimitCents != nil || r.FillCents != nil || r.FeeCents != nil || r.Instrument != "" || r.Side != "" {
				return invalid()
			}
			receipt.AcknowledgmentRecorded = true
			receipt.State = "ACKNOWLEDGMENT_RECORDED"
		case "FILL":
			if !receipt.AcknowledgmentRecorded || !boundedPositive(r.Quantity, 8) || !boundedPositive(r.FillCents, 1000) || r.LimitCents != nil || r.Instrument != "" || r.Side != "" || (r.FeeCents != nil && (*r.FeeCents < 0 || *r.FeeCents > 1000)) {
				return invalid()
			}
			request := records[0]
			if (request.Side == "BUY" && *r.FillCents > *request.LimitCents) || (request.Side == "SELL" && *r.FillCents < *request.LimitCents) {
				return invalid()
			}
			if receipt.RecordedFillQuantity+*r.Quantity > receipt.RequestedQuantity {
				return invalid()
			}
			receipt.RecordedFillQuantity += *r.Quantity
			receipt.State = "PARTIAL_FILL_RECORDED"
			if receipt.RecordedFillQuantity == receipt.RequestedQuantity {
				receipt.State = "FULL_FILL_RECORDED"
			}
		default:
			return invalid()
		}
	}
	if records[0].Kind != "REQUEST" {
		return invalid()
	}
	return receipt, nil
}

func boundedPositive(value *int64, max int64) bool {
	return value != nil && *value > 0 && *value <= max
}

// RoundTripSyntheticOrderJournal returns canonical journal bytes and the replayed
// receipt. It never writes the operational shadow store, even on valid input.
func RoundTripSyntheticOrderJournal(data []byte) ([]byte, SyntheticOrderReceipt, error) {
	receipt, err := ReplaySyntheticOrderJournal(data)
	if err != nil {
		return nil, SyntheticOrderReceipt{}, err
	}
	canonical, err := json.MarshalIndent(receipt.Records, "", "  ")
	if err != nil {
		return nil, SyntheticOrderReceipt{}, ErrSyntheticOrderJournal
	}
	replayed, err := ReplaySyntheticOrderJournal(canonical)
	if err != nil || !reflect.DeepEqual(receipt, replayed) {
		return nil, SyntheticOrderReceipt{}, ErrSyntheticOrderJournal
	}
	return canonical, replayed, nil
}
