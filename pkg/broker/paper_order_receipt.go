package broker

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"unicode/utf8"
)

const paperReceiptSource = "ALPACA-PAPER-OBSERVATION"

var ErrPaperOrderJournal = errors.New("paper order journal unavailable or invalid; reconcile by client order ID before retrying")

// PaperOrderReceipt shares M13 Part 1's summary vocabulary, not its fictional
// record grammar. Paper snapshots never enter the synthetic replay or shadow
// trade store. A request-only receipt has no broker acknowledgment.
type PaperOrderReceipt struct {
	Source                    string                 `json:"source"`
	State                     string                 `json:"state"`
	RequestedQuantity         int64                  `json:"requested_quantity"`
	AcknowledgmentRecorded    bool                   `json:"acknowledgment_recorded"`
	CancelRequestAcknowledged bool                   `json:"cancel_request_acknowledged,omitempty"`
	RecordedFillQuantity      int64                  `json:"recorded_fill_quantity"`
	Request                   *PaperOrderRequest     `json:"request,omitempty"`
	Observation               *PaperOrderObservation `json:"observation,omitempty"`
}

func newPaperReceipt(r *PaperOrderRequest, o *PaperOrderObservation) PaperOrderReceipt {
	p := PaperOrderReceipt{Source: paperReceiptSource, State: "REQUEST_RECORDED", Request: r, Observation: o}
	if r != nil {
		p.RequestedQuantity = r.Quantity
	}
	if o != nil {
		p.RequestedQuantity = o.Quantity
		p.RecordedFillQuantity = o.FilledQuantity
		p.AcknowledgmentRecorded = true
		p.State = "ACKNOWLEDGMENT_RECORDED"
		if o.FilledQuantity > 0 {
			p.State = "PARTIAL_FILL_RECORDED"
		}
		if o.FilledQuantity == o.Quantity {
			p.State = "FULL_FILL_RECORDED"
		}
		// Terminal outcomes remain visible separately in Observation.Status.
	}
	return p
}

func validatePaperReceipt(p PaperOrderReceipt) error {
	if p.Request == nil && p.Observation == nil {
		return ErrPaperOrderJournal
	}
	if p.Request != nil && ValidatePaperOrderRequest(*p.Request) != nil {
		return ErrPaperOrderJournal
	}
	if p.Observation != nil && !validPaperObservation(*p.Observation) {
		return ErrPaperOrderJournal
	}
	if p.Request != nil && p.Observation != nil {
		r, o := p.Request, p.Observation
		if r.ClientOrderID != o.ClientOrderID || r.Quantity != o.Quantity || r.LimitPrice != o.LimitPrice || !equalPaperOrderLegs(r.Legs, o.Legs) {
			return ErrPaperOrderJournal
		}
	}
	expected := newPaperReceipt(p.Request, p.Observation)
	if p.CancelRequestAcknowledged {
		if p.Request != nil || p.Observation == nil || !paperOpenStatus(p.Observation.Status) {
			return ErrPaperOrderJournal
		}
		expected.CancelRequestAcknowledged = true
	}
	if !reflect.DeepEqual(p, expected) {
		return ErrPaperOrderJournal
	}
	return nil
}

// RoundTripPaperOrderJournal validates and canonicalizes one receipt. The size
// limit is the original M13 limit; synthetic replay remains unchanged.
func RoundTripPaperOrderJournal(data []byte) ([]byte, PaperOrderReceipt, error) {
	var p PaperOrderReceipt
	if len(data) > 64*1024 || !utf8.Valid(data) || !json.Valid(data) {
		return nil, p, ErrPaperOrderJournal
	}
	d := json.NewDecoder(bytes.NewReader(data))
	d.DisallowUnknownFields()
	if d.Decode(&p) != nil || validatePaperReceipt(p) != nil {
		return nil, PaperOrderReceipt{}, ErrPaperOrderJournal
	}
	canonical, err := json.MarshalIndent(p, "", "  ")
	if err != nil {
		return nil, PaperOrderReceipt{}, ErrPaperOrderJournal
	}
	// Compare the exact JSON tree to canonical output. Strict duplicate names
	// and exact spelling are enforced recursively, including embedded legs.
	if !sameJournalJSON(data, canonical) {
		return nil, PaperOrderReceipt{}, ErrPaperOrderJournal
	}
	return canonical, p, nil
}

func sameJournalJSON(a, b []byte) bool {
	// Tokenize arbitrary objects and arrays with a bounded depth, rejecting
	// duplicate names before comparing values. UseNumber avoids rounding.
	decode := func(data []byte) (any, error) {
		d := json.NewDecoder(bytes.NewReader(data))
		d.UseNumber()
		v, err := journalValue(d, 0)
		if err != nil {
			return nil, err
		}
		if _, err = d.Token(); err != io.EOF {
			return nil, ErrPaperOrderJournal
		}
		return v, nil
	}
	x, err := decode(a)
	if err != nil {
		return false
	}
	y, err := decode(b)
	return err == nil && reflect.DeepEqual(x, y)
}
func journalValue(d *json.Decoder, depth int) (any, error) {
	if depth > 8 {
		return nil, ErrPaperOrderJournal
	}
	t, err := d.Token()
	if err != nil {
		return nil, err
	}
	switch t {
	case json.Delim('{'):
		m := map[string]any{}
		for d.More() {
			k, err := d.Token()
			name, ok := k.(string)
			if err != nil || !ok {
				return nil, ErrPaperOrderJournal
			}
			if _, ok = m[name]; ok {
				return nil, ErrPaperOrderJournal
			}
			v, err := journalValue(d, depth+1)
			if err != nil {
				return nil, err
			}
			m[name] = v
		}
		if t, err = d.Token(); err != nil || t != json.Delim('}') {
			return nil, ErrPaperOrderJournal
		}
		return m, nil
	case json.Delim('['):
		a := []any{}
		for d.More() {
			v, err := journalValue(d, depth+1)
			if err != nil {
				return nil, err
			}
			a = append(a, v)
		}
		if t, err = d.Token(); err != nil || t != json.Delim(']') {
			return nil, ErrPaperOrderJournal
		}
		return a, nil
	default:
		return t, nil
	}
}

// SavePaperOrderReceipt atomically creates a private, immutable receipt file.
// It refuses to replace an existing path, so concurrent observations cannot
// silently lose evidence. The parent directory must already exist and be
// controlled by the operator.
func SavePaperOrderReceipt(path string, p PaperOrderReceipt) error {
	return writePaperOrderReceipt(path, p, false)
}

func writePaperOrderReceipt(path string, p PaperOrderReceipt, replace bool) error {
	raw, err := json.Marshal(p)
	if err != nil {
		return ErrPaperOrderJournal
	}
	raw, _, err = RoundTripPaperOrderJournal(raw)
	if err != nil || path == "" {
		return ErrPaperOrderJournal
	}
	dir := filepath.Dir(path)
	f, err := os.CreateTemp(dir, ".paper-order-*")
	if err != nil {
		return ErrPaperOrderJournal
	}
	defer func() { _ = f.Close(); _ = os.Remove(f.Name()) }()
	if n, err := f.Write(raw); err != nil || n != len(raw) {
		return ErrPaperOrderJournal
	}
	if err = f.Sync(); err != nil {
		return ErrPaperOrderJournal
	}
	if err = f.Close(); err != nil {
		return ErrPaperOrderJournal
	}
	if replace {
		err = os.Rename(f.Name(), path)
	} else {
		err = os.Link(f.Name(), path)
	}
	if err != nil {
		return ErrPaperOrderJournal
	}
	d, err := os.Open(dir) // #nosec G304 -- caller-selected local journal directory, used only for fsync.
	if err != nil {
		return ErrPaperOrderJournal
	}
	defer func() { _ = d.Close() }()
	if d.Sync() != nil {
		return ErrPaperOrderJournal
	}
	return nil
}

// SubmitJournaled records the intent before any POST. Existing paths prevent
// repeated submission; after ambiguous failures the request receipt remains.
// An acknowledgment is written only after validated provider evidence.
func (a *PaperOrderAdapter) SubmitJournaled(ctx context.Context, path string, r PaperOrderRequest) (PaperOrderReceipt, error) {
	if ValidatePaperOrderRequest(r) != nil {
		return PaperOrderReceipt{}, ErrPaperOrderConfig
	}
	if err := a.validate(ctx); err != nil {
		return PaperOrderReceipt{}, err
	}
	p := newPaperReceipt(&r, nil)
	if err := SavePaperOrderReceipt(path, p); err != nil {
		return PaperOrderReceipt{}, err
	}
	p, err := a.Submit(ctx, r)
	if err != nil {
		return PaperOrderReceipt{}, err
	}
	if err := writePaperOrderReceipt(path, p, true); err != nil {
		return p, err
	}
	return p, nil
}
