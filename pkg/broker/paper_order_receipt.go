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
		if p.Observation == nil {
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

// LoadPaperOrderReceipt reads one bounded canonical receipt without exposing
// filesystem or provider details to the caller.
func LoadPaperOrderReceipt(path string) (PaperOrderReceipt, error) {
	if path == "" {
		return PaperOrderReceipt{}, ErrPaperOrderJournal
	}
	file, err := os.Open(path) // #nosec G304 -- caller selects one local journal; regular/private mode, size, and canonical receipt are validated below.
	if err != nil {
		return PaperOrderReceipt{}, ErrPaperOrderJournal
	}
	info, err := file.Stat()
	if err != nil || !info.Mode().IsRegular() || info.Mode().Perm()&0077 != 0 || info.Size() < 0 || info.Size() > 64*1024 {
		_ = file.Close()
		return PaperOrderReceipt{}, ErrPaperOrderJournal
	}
	data, err := io.ReadAll(io.LimitReader(file, 64*1024+1))
	closeErr := file.Close()
	if err != nil || closeErr != nil || len(data) > 64*1024 {
		return PaperOrderReceipt{}, ErrPaperOrderJournal
	}
	_, receipt, err := RoundTripPaperOrderJournal(data)
	return receipt, err
}

// UpdatePaperOrderReceipt performs a bounded compare-and-replace. It rejects
// a stale writer, changed identity, or decreasing cumulative fill quantity.
func UpdatePaperOrderReceipt(path string, expected, next PaperOrderReceipt) error {
	if path == "" || validatePaperReceipt(expected) != nil || validatePaperReceipt(next) != nil || !validPaperReceiptProgress(expected, next) {
		return ErrPaperOrderJournal
	}
	lock, err := os.OpenFile(path+".update-lock", os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600) // #nosec G304 -- derived exclusively from the caller-selected journal path; exclusive creation fails closed.
	if err != nil {
		return ErrPaperOrderJournal
	}
	lockName := lock.Name()
	if err := lock.Close(); err != nil {
		_ = os.Remove(lockName)
		return ErrPaperOrderJournal
	}
	defer func() { _ = os.Remove(lockName) }()
	current, err := LoadPaperOrderReceipt(path)
	if err != nil || !reflect.DeepEqual(current, expected) {
		return ErrPaperOrderJournal
	}
	return writePaperOrderReceipt(path, next, true)
}

func validPaperReceiptProgress(old, next PaperOrderReceipt) bool {
	if old.CancelRequestAcknowledged && !next.CancelRequestAcknowledged {
		return false
	}
	if old.Request == nil {
		if next.Request != nil || old.Observation == nil || next.Observation == nil {
			return false
		}
		return old.Observation.OrderID == next.Observation.OrderID &&
			old.Observation.ClientOrderID == next.Observation.ClientOrderID &&
			old.Observation.Quantity == next.Observation.Quantity &&
			old.Observation.LimitPrice == next.Observation.LimitPrice &&
			equalPaperOrderLegs(old.Observation.Legs, next.Observation.Legs) &&
			next.Observation.FilledQuantity >= old.Observation.FilledQuantity &&
			(!paperTerminalOrderStatus(old.Observation.Status) || next.Observation.Status == old.Observation.Status)
	}
	if next.Request == nil || !reflect.DeepEqual(old.Request, next.Request) {
		return false
	}
	if old.Observation == nil {
		return next.Observation == nil || next.Observation.ClientOrderID == old.Request.ClientOrderID
	}
	return next.Observation != nil && next.Observation.OrderID == old.Observation.OrderID &&
		next.Observation.ClientOrderID == old.Observation.ClientOrderID &&
		next.Observation.FilledQuantity >= old.Observation.FilledQuantity &&
		(!paperTerminalOrderStatus(old.Observation.Status) || next.Observation.Status == old.Observation.Status)
}

func paperTerminalOrderStatus(status string) bool {
	return status == "filled" || status == "canceled" || status == "expired" || status == "rejected" || status == "replaced"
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
	if err := UpdatePaperOrderReceipt(path, newPaperReceipt(&r, nil), p); err != nil {
		return p, err
	}
	return p, nil
}

// ReconcileJournaled performs only the client-order-ID lookup and updates the
// existing intent receipt. It never submits or creates a replacement ID.
func (a *PaperOrderAdapter) ReconcileJournaled(ctx context.Context, path, clientOrderID string) (PaperOrderReceipt, error) {
	prior, err := LoadPaperOrderReceipt(path)
	if err != nil || prior.Request == nil || prior.Request.ClientOrderID != clientOrderID {
		return PaperOrderReceipt{}, ErrPaperOrderJournal
	}
	observed, err := a.GetByClientOrderID(ctx, clientOrderID)
	if err != nil {
		return PaperOrderReceipt{}, err
	}
	if observed.Observation == nil {
		return PaperOrderReceipt{}, ErrPaperOrderResponse
	}
	next := newPaperReceipt(prior.Request, observed.Observation)
	next.CancelRequestAcknowledged = prior.CancelRequestAcknowledged
	if prior.Observation != nil && prior.Observation.OrderID != next.Observation.OrderID {
		return PaperOrderReceipt{}, ErrPaperOrderResponse
	}
	if err := UpdatePaperOrderReceipt(path, prior, next); err != nil {
		return PaperOrderReceipt{}, err
	}
	return next, nil
}

// ObserveJournaled uses client-ID reconciliation for a request-only intent and
// GetStatus for an acknowledged order, then persists validated newer evidence.
func (a *PaperOrderAdapter) ObserveJournaled(ctx context.Context, path string) (PaperOrderReceipt, error) {
	prior, err := LoadPaperOrderReceipt(path)
	if err != nil || (prior.Request == nil && prior.Observation == nil) {
		return PaperOrderReceipt{}, ErrPaperOrderJournal
	}
	if prior.Request != nil && prior.Observation == nil {
		return a.ReconcileJournaled(ctx, path, prior.Request.ClientOrderID)
	}
	observed, err := a.GetStatus(ctx, prior.Observation.OrderID)
	if err != nil {
		return PaperOrderReceipt{}, err
	}
	if observed.Observation == nil {
		return PaperOrderReceipt{}, ErrPaperOrderResponse
	}
	next := newPaperReceipt(prior.Request, observed.Observation)
	next.CancelRequestAcknowledged = prior.CancelRequestAcknowledged
	if err := UpdatePaperOrderReceipt(path, prior, next); err != nil {
		return PaperOrderReceipt{}, err
	}
	return next, nil
}

// CancelJournaled cancels a previously journaled open order and records the
// cancel acknowledgement. A later ObserveJournaled call confirms terminal status.
func (a *PaperOrderAdapter) CancelJournaled(ctx context.Context, path string) (PaperOrderReceipt, error) {
	current, err := a.ObserveJournaled(ctx, path)
	if err != nil || current.Observation == nil {
		return PaperOrderReceipt{}, err
	}
	if !paperOpenStatus(current.Observation.Status) {
		return current, nil
	}
	if current.CancelRequestAcknowledged {
		return current, nil
	}
	ack, err := a.Cancel(ctx, current.Observation.OrderID)
	if err != nil {
		return PaperOrderReceipt{}, err
	}
	if ack.Observation == nil {
		return PaperOrderReceipt{}, ErrPaperOrderResponse
	}
	ack.Request = current.Request
	if err := UpdatePaperOrderReceipt(path, current, ack); err != nil {
		return PaperOrderReceipt{}, err
	}
	return ack, nil
}
