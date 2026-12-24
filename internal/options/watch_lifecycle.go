package options

import (
	"slices"
	"strings"
	"time"

	"gelt/internal/money"
)

const MaxWatchSymbols = 64

// WatchSymbols takes one current replay per vertical. Marks are history, not
// separate positions. A closed book retains its leg names for attribution.
func WatchSymbols(receipts ...SnapshotReplay) ([]string, error) {
	var symbols []string
	for _, receipt := range receipts {
		if len(receipt.Marks) == 0 || !receipt.Tier3Locked || receipt.Route != "ROUTE_SHADOW_ONLY" ||
			receipt.OptionsLiveUnlockUSD != "2500.00" || receipt.CloseDTE < 2 || receipt.CloseDTE >= 45 {
			return nil, errFixture
		}
		last := receipt.Marks[len(receipt.Marks)-1]
		book := last.Book
		if book.Remaining == 0 && !book.ExitPending {
			continue
		}
		if book.Remaining <= 0 || last.At.Location() != time.UTC || len(symbols)+2 > MaxWatchSymbols {
			return nil, errFixture
		}
		day := last.At.Truncate(24 * time.Hour)
		long, err := ParseOCC(book.Long)
		short, other := ParseOCC(book.Short)
		if err != nil || other != nil || strings.ContainsAny(book.Long+book.Short, " ") ||
			(long.Root != "SPY" && long.Root != "QQQ" && long.Root != "IBIT") ||
			long.Root != short.Root || long.Expiry != short.Expiry || long.Right != short.Right ||
			!long.Expiry.After(day) || long.Expiry.After(day.AddDate(0, 0, 45)) ||
			long.Right == "C" && long.Strike.Cmp(short.Strike) >= 0 ||
			long.Right == "P" && long.Strike.Cmp(short.Strike) <= 0 {
			return nil, errFixture
		}
		symbols = append(symbols, book.Long, book.Short)
	}
	slices.Sort(symbols)
	for i := 1; i < len(symbols); i++ {
		if symbols[i] == symbols[i-1] {
			return nil, errFixture
		}
	}
	return symbols, nil
}

// ForwardSnapshots keeps the last observation open unless the book is due
// to exit. ReplaySnapshots instead liquidates at the end of any finite tape.
// Rebuild from the first capture, so a watch file never supplies a position.
func ForwardSnapshots(records []Snapshot, root string, spot, cash, fee money.Decimal, closeDTE int) (SnapshotReplay, error) {
	if len(records) == 0 || len(records) > 256 || closeDTE < 2 || closeDTE >= 45 ||
		!spot.Valid() || spot.Sign() <= 0 || !cash.Valid() || cash.Sign() <= 0 || !fee.Valid() || fee.Sign() < 0 {
		return SnapshotReplay{}, errFixture
	}
	budget := money.Int(250)
	if cash.Cmp(budget) < 0 {
		budget = cash
	}
	available := budget.Sub(fee.Mul(money.Int(4)))
	if !available.Valid() || available.Sign() <= 0 {
		return SnapshotReplay{}, errFixture
	}
	tape := Tape{Spot: spot, Cash: cash, Fee: fee, Contracts: 1, CloseDTE: closeDTE}
	result := SnapshotReplay{Tier3Locked: true, Route: "ROUTE_SHADOW_ONLY", OptionsLiveUnlockUSD: "2500.00", CloseDTE: closeDTE}
	var book Book
	var previous time.Time
	remaining := 128 << 20
	for i, s := range records {
		if !s.At.After(previous) || len(s.Data) > remaining {
			return SnapshotReplay{}, errFixture
		}
		previous = s.At
		remaining -= len(s.Data)
		legs, err := decodeSnapshot(s)
		if err != nil {
			return SnapshotReplay{}, err
		}
		if i == 0 || book.Remaining != 0 {
			var frame Frame
			if i == 0 {
				frame, err = snapshotEntry(tape, legs, root, available, s.At)
				if err != nil {
					return SnapshotReplay{}, err
				}
			} else {
				frame.At = s.At
				for j := range legs {
					switch legs[j].OCC {
					case book.Long:
						frame.Long = legs[j].Quote
					case book.Short:
						frame.Short = &legs[j].Quote
					}
				}
				if frame.Long.OCC == "" || frame.Short == nil {
					return SnapshotReplay{}, errFixture
				}
			}
			tape.Frames = append(tape.Frames, frame)
			// Replay owns entry, natural marks, fees, forced exit and conservation.
			book, err = Replay(tape, s.At)
			if err != nil || book.ExitPending {
				return SnapshotReplay{}, errFixture
			}
		}
		// Continue authenticating later captures, never re-enter after close.
		result.Marks = append(result.Marks, SnapshotMark{s.Name, s.At, book})
	}
	return result, nil
}
