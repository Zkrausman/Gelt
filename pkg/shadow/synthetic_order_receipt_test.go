package shadow

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func syntheticReceiptFixture(t *testing.T) []byte {
	t.Helper()
	body, err := os.ReadFile(filepath.Join("testdata", "m13-synthetic-order-journal.json.fixture"))
	if err != nil {
		t.Fatal(err)
	}
	return body
}

func TestSyntheticOrderJournalRoundTrip(t *testing.T) {
	input := syntheticReceiptFixture(t)
	canonical, receipt, err := RoundTripSyntheticOrderJournal(input)
	if err != nil || !bytes.Equal(canonical, input) {
		t.Fatalf("canonical fixture mismatch: %v", err)
	}
	if receipt.Source != "SYNTHETIC-FIXTURE-ONLY" || receipt.State != "FULL_FILL_RECORDED" || receipt.RequestedQuantity != 2 || !receipt.AcknowledgmentRecorded || receipt.RecordedFillQuantity != 2 || len(receipt.Records) != 4 {
		t.Fatalf("unexpected synthetic receipt: %+v", receipt)
	}
	if receipt.Records[0].FillCents != nil || receipt.Records[1].Quantity != nil || receipt.Records[1].FillCents != nil || *receipt.Records[2].FillCents != 100 || *receipt.Records[3].FillCents != 110 || receipt.Records[2].FeeCents == nil || *receipt.Records[2].FeeCents != 0 || receipt.Records[3].FeeCents != nil {
		t.Fatal("requested, acknowledged, filled or unavailable fields were conflated")
	}
	for i := 0; i < 2; i++ {
		// The existing generic durable journal writer and reader are exercised
		// only on an isolated fictional receipt file, not a ShadowTrade store.
		path := filepath.Join(t.TempDir(), "synthetic-receipt.json")
		if err := marshalAndReplace(path, receipt.Records, durableReplace); err != nil {
			t.Fatal(err)
		}
		raw, err := os.ReadFile(path)
		if err != nil || !bytes.Equal(raw, canonical) {
			t.Fatalf("durable journal mismatch: %v", err)
		}
		fresh, err := readJSON[SyntheticOrderRecord](path, "synthetic receipt")
		if err != nil || !reflect.DeepEqual(fresh, receipt.Records) {
			t.Fatalf("fresh journal mismatch: %v", err)
		}
		got, err := ReplaySyntheticOrderJournal(raw)
		if err != nil || !reflect.DeepEqual(got, receipt) {
			t.Fatalf("reopened replay mismatch: %v", err)
		}
	}
}

func TestSyntheticOrderJournalDistinctStates(t *testing.T) {
	full, err := ReplaySyntheticOrderJournal(syntheticReceiptFixture(t))
	if err != nil {
		t.Fatal(err)
	}
	for i, want := range []struct {
		state string
		ack   bool
		fills int64
	}{{"REQUEST_RECORDED", false, 0}, {"ACKNOWLEDGMENT_RECORDED", true, 0}, {"PARTIAL_FILL_RECORDED", true, 1}, {"FULL_FILL_RECORDED", true, 2}} {
		body, err := json.Marshal(full.Records[:i+1])
		if err != nil {
			t.Fatal(err)
		}
		_, got, err := RoundTripSyntheticOrderJournal(body)
		if err != nil || got.State != want.state || got.AcknowledgmentRecorded != want.ack || got.RecordedFillQuantity != want.fills || len(got.Records) != i+1 {
			t.Fatalf("prefix %d: %+v %v", i+1, got, err)
		}
	}
}

func TestSyntheticOrderJournalInvalidRecords(t *testing.T) {
	input := string(syntheticReceiptFixture(t))
	for _, tc := range []struct{ name, body string }{
		{"empty", `[]`}, {"malformed", `[{`}, {"wrong root", `{}`},
		{"non synthetic", strings.Replace(input, `"synthetic": true`, `"synthetic": false`, 1)},
		{"real identity", strings.Replace(input, "FICTION-A", "AAPL", 1)},
		{"duplicate key", strings.Replace(input, `"quantity": 2,`, `"quantity": 2, "quantity": 2,`, 1)},
		{"case alias", strings.Replace(input, `"quantity": 2,`, `"Quantity": 2,`, 1)},
		{"missing", strings.Replace(input, `"limit_cents": 125`, `"extra": 125`, 1)},
		{"null required", strings.Replace(input, `"quantity": 2`, `"quantity": null`, 1)},
		{"null fee", strings.Replace(input, `"fee_cents": 0`, `"fee_cents": null`, 1)},
		{"request as fill", strings.Replace(input, `"limit_cents": 125`, `"fill_cents": 125`, 1)},
		{"ack with amount", strings.Replace(input, `"recorded_at": "2026-08-20T14:00:01Z"`, `"recorded_at": "2026-08-20T14:00:01Z", "quantity": 2`, 1)},
		{"zero fill", strings.Replace(input, `"fill_cents": 100`, `"fill_cents": 0`, 1)},
		{"fill higher than buy limit", strings.Replace(input, `"fill_cents": 100`, `"fill_cents": 126`, 1)},
		{"negative fee", strings.Replace(input, `"fee_cents": 0`, `"fee_cents": -1`, 1)},
		{"overfill", strings.Replace(input, `"quantity": 2`, `"quantity": 1`, 1)},
		{"fraction quantity", strings.Replace(input, `"quantity": 2`, `"quantity": 1.5`, 1)},
		{"other order", strings.Replace(input, `"order_id": "SYNTH-ORDER-A"`, `"order_id": "SYNTH-OTHER"`, 1)},
		{"duplicate event", strings.Replace(input, "SYNTH-FILL-B", "SYNTH-FILL-A", 1)},
		{"backward time", strings.Replace(input, "2026-08-20T14:00:03Z", "2026-08-20T13:00:00Z", 1)},
		{"noncanonical time", strings.Replace(input, "2026-08-20T14:00:03Z", "2026-08-20T14:00:03+00:00", 1)},
		{"oversize", strings.Repeat(" ", SyntheticOrderJournalMaxBytes+1)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			canonical, receipt, err := RoundTripSyntheticOrderJournal([]byte(tc.body))
			if err != ErrSyntheticOrderJournal || canonical != nil || !reflect.DeepEqual(receipt, SyntheticOrderReceipt{}) {
				t.Fatal("invalid record produced partial receipt")
			}
		})
	}
	full, err := ReplaySyntheticOrderJournal([]byte(input))
	if err != nil {
		t.Fatal(err)
	}
	for _, records := range [][]SyntheticOrderRecord{{full.Records[1]}, {full.Records[0], full.Records[2]}, {full.Records[0], full.Records[1], full.Records[1]}, {full.Records[0], full.Records[1], full.Records[2], full.Records[3], full.Records[2]}} {
		body, err := json.Marshal(records)
		if err != nil {
			t.Fatal(err)
		}
		if got, err := ReplaySyntheticOrderJournal(body); err != ErrSyntheticOrderJournal || !reflect.DeepEqual(got, SyntheticOrderReceipt{}) {
			t.Fatal("invalid event order accepted")
		}
	}
}

func TestSyntheticOrderJournalOppositeSideAndBounds(t *testing.T) {
	input := string(syntheticReceiptFixture(t))
	sell := strings.Replace(strings.Replace(input, `"side": "BUY"`, `"side": "SELL"`, 1), `"limit_cents": 125`, `"limit_cents": 100`, 1)
	if got, err := ReplaySyntheticOrderJournal([]byte(sell)); err != nil || got.State != "FULL_FILL_RECORDED" {
		t.Fatalf("synthetic sell consistency: %v", err)
	}
	if _, err := ReplaySyntheticOrderJournal([]byte(strings.Replace(sell, `"fill_cents": 100`, `"fill_cents": 99`, 1))); err != ErrSyntheticOrderJournal {
		t.Fatal("inconsistent fictional sell record accepted")
	}
	tooMany := []byte("[" + strings.Repeat(`{},`, syntheticOrderMaxRecords) + `{}]`)
	for _, body := range [][]byte{tooMany, {0xff}} {
		if got, err := ReplaySyntheticOrderJournal(body); err != ErrSyntheticOrderJournal || !reflect.DeepEqual(got, SyntheticOrderReceipt{}) {
			t.Fatal("invalid boundary accepted")
		}
	}
}
