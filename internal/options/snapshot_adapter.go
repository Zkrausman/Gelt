package options

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
	"time"

	"gelt/internal/money"
)

// Snapshot pairs collector bytes and basename with a caller-supplied observation
// clock. The collector records only the UTC date, not a capture instant.
type Snapshot struct {
	Name string
	Data []byte
	At   time.Time
}

type chainRecord struct {
	Date   string       `json:"utc_date"`
	Feed   string       `json:"feed"`
	Quotes []chainQuote `json:"quotes"`
}

type chainQuote struct {
	Symbol    string `json:"symbol"`
	Bid       string `json:"bid"`
	Ask       string `json:"ask"`
	Timestamp string `json:"timestamp"`
}

// Three chains of 50 pages with 100 rows each, plus the watched exit batch.
const maxSnapshotQuotes = 3*50*100 + 64

var snapshotPrice = regexp.MustCompile(`^[0-9]{1,16}(\.[0-9]{1,16})?$`)

type leg struct {
	Contract
	Quote
}

func decodeSnapshot(s Snapshot) ([]leg, error) {
	if s.At.Location() != time.UTC || len(s.Data) > 8<<20 || s.Name != fmt.Sprintf("%x.json", sha256.Sum256(s.Data)) {
		return nil, errFixture
	}
	var record chainRecord
	if err := json.Unmarshal(s.Data, &record); err != nil || record.Date != s.At.Format(time.DateOnly) ||
		record.Feed != "indicative" || len(record.Quotes) < 2 || len(record.Quotes) > maxSnapshotQuotes {
		return nil, errFixture
	}
	// collect-options hashes json.Marshal output. Require its exact encoding,
	// rejecting duplicate keys, case aliases, unknown fields and trailing data.
	canonical, err := json.Marshal(record)
	if err != nil || !bytes.Equal(s.Data, canonical) {
		return nil, errFixture
	}
	legs := make([]leg, len(record.Quotes))
	day := s.At.Truncate(24 * time.Hour)
	for i, q := range record.Quotes {
		c, err := ParseOCC(q.Symbol)
		if err != nil || strings.Contains(q.Symbol, " ") || (c.Root != "SPY" && c.Root != "QQQ" && c.Root != "IBIT") ||
			i > 0 && q.Symbol <= record.Quotes[i-1].Symbol || c.Expiry.Before(day.AddDate(0, 0, 1)) || c.Expiry.After(day.AddDate(0, 0, 45)) {
			return nil, errFixture
		}
		at, err := time.Parse(time.RFC3339Nano, q.Timestamp)
		if err != nil || at.UTC().Format(time.RFC3339Nano) != q.Timestamp || at.Before(day) || at.After(s.At) || s.At.Sub(at) > 15*time.Minute ||
			!snapshotPrice.MatchString(q.Bid) || !snapshotPrice.MatchString(q.Ask) {
			return nil, errFixture
		}
		bid, be := money.Parse(q.Bid)
		ask, ae := money.Parse(q.Ask)
		quote := Quote{OCC: q.Symbol, Bid: bid, Ask: ask, Available: 1}
		if be != nil || ae != nil || !quote.valid() {
			return nil, errFixture
		}
		legs[i] = leg{c, quote}
	}
	return legs, nil
}

// Watched quotes remain usable after the entry window closes.
func entryExpiry(expiry, at time.Time) bool {
	day := at.Truncate(24 * time.Hour)
	return !expiry.Before(day.AddDate(0, 0, 14)) && !expiry.After(day.AddDate(0, 0, 45))
}

// SnapshotTape simulates one paired contract with one assumed fill per leg.
// The caller supplies the entry root's spot and synthetic cash and fees.
// Select the first replayable adjacent strike pair in collector order using
// entry data alone. Never substitute contracts after seeing later quotes.
func SnapshotTape(days []Snapshot, root string, spot, cash, fee money.Decimal, closeDTE int) (Tape, error) {
	if len(days) < 2 || len(days) > 256 || closeDTE < 2 || closeDTE >= 45 || !spot.Valid() || spot.Sign() <= 0 || !cash.Valid() || cash.Sign() <= 0 || !fee.Valid() || fee.Sign() < 0 {
		return Tape{}, errFixture
	}
	t := Tape{Spot: spot, Cash: cash, Fee: fee, Contracts: 1, CloseDTE: closeDTE}
	total := 0
	var previous time.Time
	for i, s := range days {
		total += len(s.Data)
		day := s.At.Truncate(24 * time.Hour)
		if total > 128<<20 || !day.After(previous) {
			return Tape{}, errFixture
		}
		previous = day
		legs, err := decodeSnapshot(s)
		if err != nil {
			return Tape{}, err
		}
		if i == 0 {
			for j := 1; j < len(legs); j++ {
				long, short := legs[j-1], legs[j]
				if long.Root != root || short.Root != root || long.Right != short.Right || long.Expiry != short.Expiry ||
					!entryExpiry(long.Expiry, s.At) {
					continue
				}
				if long.Right == "P" {
					long, short = short, long
				}
				t.Frames = []Frame{{At: s.At, Long: long.Quote, Short: &short.Quote}}
				if _, err := Replay(t, s.At); err == nil {
					break
				}
				t.Frames = nil
			}
			if len(t.Frames) == 0 {
				return Tape{}, errFixture
			}
			continue
		}
		first := t.Frames[0]
		f := Frame{At: s.At, Close: i == len(days)-1}
		for j := range legs {
			switch legs[j].OCC {
			case first.Long.OCC:
				f.Long = legs[j].Quote
			case first.Short.OCC:
				f.Short = &legs[j].Quote
			}
		}
		if f.Long.OCC == "" || f.Short == nil {
			return Tape{}, errFixture
		}
		t.Frames = append(t.Frames, f)
	}
	book, err := Replay(t, days[len(days)-1].At)
	if err != nil || book.Remaining != 0 {
		return Tape{}, errFixture
	}
	return t, nil
}
