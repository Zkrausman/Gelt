package options

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"gelt/internal/money"
)

// SpreadLimits applies to entry quotes only. Percent is in percentage
// points and Width is in dollars per share, before the 100 multiplier.
type SpreadLimits struct {
	Percent money.Decimal
	Width   money.Decimal
}

func DefaultSpreadLimits() SpreadLimits {
	return SpreadLimits{Percent: money.Int(25), Width: money.MustParse("0.50")}
}

func (limits SpreadLimits) Valid() bool {
	return limits.Percent.Valid() && limits.Percent.Sign() > 0 && limits.Percent.Cmp(money.Int(100)) <= 0 &&
		limits.Width.Valid() && limits.Width.Sign() > 0
}

// SpreadRejection identifies the original adjacent pair, in trade order.
// Leg is present for a quote-specific refusal. No prices are synthesized.
type SpreadRejection struct {
	Long   string `json:"long"`
	Short  string `json:"short"`
	Leg    string `json:"leg,omitempty"`
	Reason string `json:"reason"`
}

type entryLeg struct {
	leg
	reason string
}

func (limits SpreadLimits) quality(q Quote, quoted, observed time.Time) string {
	switch {
	case quoted.After(observed):
		return "future_quote"
	case observed.Sub(quoted) > 15*time.Minute:
		return "stale_quote"
	case q.Bid.Sign() <= 0:
		return "zero_bid"
	case q.Ask.Sign() <= 0:
		return "zero_ask"
	case q.Bid.Cmp(q.Ask) > 0:
		return "inverted_quote"
	}
	width := q.Ask.Sub(q.Bid)
	// Cross multiply positive asks to compare even repeating ratios exactly.
	if width.Mul(money.Int(100)).Cmp(q.Ask.Mul(limits.Percent)) > 0 {
		return "relative_spread"
	}
	if width.Cmp(limits.Width) > 0 {
		return "absolute_spread"
	}
	return ""
}

// At entry, preserve the original collector order, including unusable
// rows. Removing a bad row would create a new, nonadjacent vertical.
// Authenticate the whole capture before considering any pair. Structural
// errors are fatal. A bad market on a well-formed row vetoes both adjacent
// candidates. Subsequent captures always use the strict decodeSnapshot.
func (limits SpreadLimits) entryChain(s Snapshot) ([]entryLeg, error) {
	if s.At.Location() != time.UTC || len(s.Data) > 8<<20 || s.Name != fmt.Sprintf("%x.json", sha256.Sum256(s.Data)) {
		return nil, errFixture
	}
	var record chainRecord
	if json.Unmarshal(s.Data, &record) != nil || record.Feed != "indicative" || record.Date != s.At.Format(time.DateOnly) ||
		len(record.Quotes) < 2 || len(record.Quotes) > maxSnapshotQuotes {
		return nil, errFixture
	}
	canonical, err := json.Marshal(record)
	if err != nil || !bytes.Equal(canonical, s.Data) {
		return nil, errFixture
	}
	day := s.At.Truncate(24 * time.Hour)
	legs := make([]entryLeg, len(record.Quotes))
	for i, row := range record.Quotes {
		c, err := ParseOCC(row.Symbol)
		if err != nil || strings.Contains(row.Symbol, " ") || (c.Root != "SPY" && c.Root != "QQQ" && c.Root != "IBIT") ||
			i > 0 && row.Symbol <= record.Quotes[i-1].Symbol || !c.Expiry.After(day) || c.Expiry.After(day.AddDate(0, 0, 45)) {
			return nil, errFixture
		}
		at, err := time.Parse(time.RFC3339Nano, row.Timestamp)
		if err != nil || at.UTC().Format(time.RFC3339Nano) != row.Timestamp || at.Before(day) ||
			!snapshotPrice.MatchString(row.Bid) || !snapshotPrice.MatchString(row.Ask) {
			return nil, errFixture
		}
		bid, be := money.Parse(row.Bid)
		ask, ae := money.Parse(row.Ask)
		if be != nil || ae != nil {
			return nil, errFixture
		}
		q := Quote{OCC: row.Symbol, Bid: bid, Ask: ask, Available: 1}
		legs[i] = entryLeg{leg{c, q}, limits.quality(q, at, s.At)}
	}
	return legs, nil
}

func assessSpread(long, short entryLeg, tape Tape, at time.Time) (Frame, SpreadRejection) {
	refusal := SpreadRejection{Long: long.OCC, Short: short.OCC}
	reject := func(reason string) (Frame, SpreadRejection) {
		refusal.Reason = reason
		return Frame{}, refusal
	}
	if !entryExpiry(long.Expiry, at) || !long.Expiry.After(at.Truncate(24*time.Hour).AddDate(0, 0, tape.CloseDTE)) {
		return reject("entry_dte")
	}
	for _, l := range [...]entryLeg{long, short} {
		if l.reason != "" {
			refusal.Leg = l.OCC
			return reject(l.reason)
		}
	}
	width, err := long.width(short.Contract, tape.Spot)
	if err != nil {
		return reject("invalid_vertical")
	}
	debit := long.Ask.Sub(short.Bid).Mul(money.Int(100))
	if debit.Sign() <= 0 {
		return reject("nonpositive_debit")
	}
	cost := debit.Add(tape.Fee.Mul(money.Int(4)))
	if !cost.Valid() || cost.Cmp(money.Int(250)) > 0 || cost.Cmp(tape.Cash) > 0 {
		return reject("unfunded")
	}
	// Compare maximum reward net of the natural entry premium with
	// the all-in capital at risk. The four fees are on the cost side.
	netPayoff := width.Mul(money.Int(100)).Sub(debit)
	if netPayoff.Cmp(cost) <= 0 {
		return reject("insufficient_payoff")
	}
	frame := Frame{At: at, Long: long.Quote, Short: &short.Quote}
	tape.Frames = []Frame{frame}
	if _, err := Replay(tape, at); err != nil {
		return reject("invalid_mark")
	}
	return frame, SpreadRejection{}
}

func filteredEntry(legs []entryLeg, root string, tape Tape, at time.Time) (Frame, []SpreadRejection) {
	var selected Frame
	var rejected []SpreadRejection
	for i := 1; i < len(legs); i++ {
		long, short := legs[i-1], legs[i]
		if long.Root != root || short.Root != root || long.Right != short.Right || long.Expiry != short.Expiry {
			continue
		}
		if long.Right == "P" {
			long, short = short, long
		}
		frame, refusal := assessSpread(long, short, tape, at)
		if refusal.Reason != "" {
			rejected = append(rejected, refusal)
		} else if selected.Short == nil {
			selected = frame
		}
	}
	return selected, rejected
}

// FilteredForwardSnapshots applies entry limits to the first observation
// only. An empty marks array means no position was opened. It never stands
// for missing exit evidence, which invalidates the entire result.
func FilteredForwardSnapshots(records []Snapshot, root string, spot, cash, fee money.Decimal, closeDTE int, limits SpreadLimits) (SnapshotReplay, []SpreadRejection, error) {
	if len(records) == 0 || len(records) > 256 || closeDTE < 2 || closeDTE >= 45 || !limits.Valid() ||
		(root != "SPY" && root != "QQQ" && root != "IBIT") || !spot.Valid() || spot.Sign() <= 0 ||
		!cash.Valid() || cash.Sign() <= 0 || !fee.Valid() || fee.Sign() < 0 {
		return SnapshotReplay{}, nil, errFixture
	}
	first := records[0]
	chain, err := limits.entryChain(first)
	if err != nil {
		return SnapshotReplay{}, nil, err
	}
	tape := Tape{Spot: spot, Cash: cash, Fee: fee, Contracts: 1, CloseDTE: closeDTE}
	entry, refusals := filteredEntry(chain, root, tape, first.At)
	result := SnapshotReplay{Tier3Locked: true, Route: "ROUTE_SHADOW_ONLY", OptionsLiveUnlockUSD: "2500.00",
		CloseDTE: closeDTE, Marks: []SnapshotMark{}}
	var book Book
	var previous time.Time
	remaining := 128 << 20
	for i, s := range records {
		if len(s.Data) > remaining || !s.At.After(previous) {
			return SnapshotReplay{}, nil, errFixture
		}
		previous = s.At
		remaining -= len(s.Data)
		frame := entry
		if i > 0 {
			legs, err := decodeSnapshot(s)
			if err != nil {
				return SnapshotReplay{}, nil, err
			}
			frame = Frame{At: s.At}
			for j := range legs {
				switch legs[j].OCC {
				case book.Long:
					frame.Long = legs[j].Quote
				case book.Short:
					frame.Short = &legs[j].Quote
				}
			}
		}
		if entry.Short == nil {
			continue
		}
		if i == 0 || book.Remaining != 0 {
			if frame.Short == nil || frame.Long.OCC == "" {
				return SnapshotReplay{}, nil, errFixture
			}
			tape.Frames = append(tape.Frames, frame)
			book, err = Replay(tape, s.At)
			if err != nil || book.ExitPending {
				return SnapshotReplay{}, nil, errFixture
			}
		}
		result.Marks = append(result.Marks, SnapshotMark{Name: s.Name, At: s.At, Book: book})
	}
	return result, refusals, nil
}
