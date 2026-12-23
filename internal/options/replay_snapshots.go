package options

import (
	"time"

	"gelt/internal/money"
)

// SnapshotReplay is an offline receipt, never an order or a grant. The
// unlock reference is descriptive even when simulated cash exceeds it.
type SnapshotReplay struct {
	Tier3Locked          bool           `json:"tier3_locked"`
	Route                string         `json:"route"`
	OptionsLiveUnlockUSD string         `json:"options_live_unlock_usd"`
	CloseDTE             int            `json:"close_dte"`
	Marks                []SnapshotMark `json:"marks"`
}

type SnapshotMark struct {
	Name string    `json:"snapshot"`
	At   time.Time `json:"at"`
	Book Book      `json:"book"`
}

// ReplaySnapshots follows one long/short pair across strictly increasing
// observations. Unlike SnapshotTape, this accepts both daily captures.
// Entries require 14–45 DTE. Watched quotes remain valid down to 1 DTE.
// The first observation at or below closeDTE (minimum 2), or the final
// observation if earlier, closes at natural prices. Missing days infer no fills.
func ReplaySnapshots(records []Snapshot, root string, spot, cash, fee money.Decimal, closeDTE int) (SnapshotReplay, error) {
	if len(records) < 2 || len(records) > 256 || closeDTE < 2 || closeDTE >= 45 ||
		!spot.Valid() || spot.Sign() <= 0 || !cash.Valid() || cash.Sign() <= 0 || !fee.Valid() || fee.Sign() < 0 {
		return SnapshotReplay{}, errFixture
	}
	// Reserve all four leg fees up front, including a zero-credit exit.
	// Replay expenses them only on the actual entry and exit observations.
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
	total := 0
	for i, s := range records {
		if !s.At.After(previous) || len(s.Data) > (128<<20)-total {
			return SnapshotReplay{}, errFixture
		}
		previous = s.At
		total += len(s.Data)
		legs, err := decodeSnapshot(s)
		if err != nil {
			return SnapshotReplay{}, err
		}

		switch {
		case i == 0:
			first, err := snapshotEntry(tape, legs, root, available, s.At)
			if err != nil {
				return SnapshotReplay{}, err
			}
			tape.Frames = append(tape.Frames, first)
		case book.Remaining == 0:
			// Later snapshots must still verify, but the expired chain need
			// not keep listing a pair we already closed. Never re-enter.
			result.Marks = append(result.Marks, SnapshotMark{s.Name, s.At, book})
			continue
		default:
			f := Frame{At: s.At, Close: i == len(records)-1}
			for j := range legs {
				switch legs[j].OCC {
				case book.Long:
					f.Long = legs[j].Quote
				case book.Short:
					f.Short = &legs[j].Quote
				}
			}
			if f.Long.OCC == "" || f.Short == nil {
				return SnapshotReplay{}, errFixture
			}
			tape.Frames = append(tape.Frames, f)
		}
		// Replay the bounded prefix to keep one authority for natural fills,
		// marks, fees, forced exits and cash conservation.
		book, err = Replay(tape, s.At)
		if err != nil || book.ExitPending {
			return SnapshotReplay{}, errFixture
		}
		result.Marks = append(result.Marks, SnapshotMark{s.Name, s.At, book})
	}
	if book.Remaining != 0 || records[0].At.Truncate(24*time.Hour).Equal(previous.Truncate(24*time.Hour)) {
		return SnapshotReplay{}, errFixture
	}
	return result, nil
}

// Choose the first affordable adjacent vertical in collector order using
// only the entry snapshot. Replay checks valid width and strike orientation.
func snapshotEntry(tape Tape, legs []leg, root string, available money.Decimal, at time.Time) (Frame, error) {
	for j := 1; j < len(legs); j++ {
		long, short := legs[j-1], legs[j]
		if long.Root != root || short.Root != root || long.Right != short.Right || long.Expiry != short.Expiry ||
			!entryExpiry(long.Expiry, at) {
			continue
		}
		if long.Right == "P" {
			long, short = short, long
		}
		f := Frame{At: at, Long: long.Quote, Short: &short.Quote}
		tape.Frames = []Frame{f}
		b, err := Replay(tape, at)
		if err == nil && b.Debit.Cmp(available) <= 0 {
			return f, nil
		}
	}
	return Frame{}, errFixture
}
