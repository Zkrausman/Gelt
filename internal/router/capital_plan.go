package router

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"time"

	"gelt/internal/lifecycle"
	"gelt/internal/money"
)

// A small-account route preview requires the complete synthetic book from
// genesis. Never infer ownership, a flat position or a fresh latch from a
// lifecycle stage. Historical closes are bound to their prior audit digests.
type capitalTape struct {
	Calendar string         `json:"calendar"`
	Closes   []capitalFrame `json:"closes"`
}

type capitalFrame struct {
	At      time.Time            `json:"at"`
	Marks   map[string]PaperMark `json:"marks"`
	Fills   map[string]PaperFill `json:"fills"`
	Digest  string               `json:"close_sha256,omitempty"`
	Through int                  `json:"through_seq,omitempty"`
}

func capitalPlan(sim lifecycle.Simulation, raw []byte) (Plan, error) {
	var tape capitalTape
	if lifecycle.DecodeSimulationInput(raw, &tape) != nil || tape.Calendar != Calendar || len(tape.Closes) == 0 {
		return Plan{}, errPaper
	}
	s := sim.Snapshot
	n := len(s.Stages)
	rows := slices.Clone(sim.Committed)
	for _, id := range slices.Sorted(maps.Keys(s.Stages)) {
		r := sim.Latest[id]
		if r.ID != id || r.To != s.Stages[id] {
			return Plan{}, errPaper
		}
		if r.Seq > len(sim.Committed) {
			rows = append(rows, r)
		}
	}
	slices.SortFunc(rows[len(sim.Committed):], func(a, b lifecycle.Receipt) int { return a.Seq - b.Seq })
	if len(rows) < n || len(tape.Closes) > len(rows) {
		return Plan{}, errPaper
	}
	var book PaperBook
	var close PaperClose
	var digest string
	offset := 0
	latest := map[string]lifecycle.Receipt{}
	for _, frame := range tape.Closes {
		if frame.Fills == nil || frame.At.IsZero() {
			return Plan{}, errPaper
		}
		s.Generated = frame.At
		// A same-bar safety change appends only the changed receipts.
		// Partition by observation time and optional journal boundary.
		// Never merge the committed prefix with a new observation.
		start := offset
		fresh := map[string]bool{}
		s.Recent = nil
		for offset < len(rows) {
			r := rows[offset]
			if !r.At.Equal(frame.At) || fresh[r.ID] || frame.Through != 0 && offset >= frame.Through ||
				offset > start && offset == len(sim.Committed) {
				break
			}
			if _, ok := sim.Latest[r.ID]; !ok || r.Seq != offset+1 {
				return Plan{}, errPaper
			}
			fresh[r.ID] = true
			latest[r.ID] = r
			s.Recent = append(s.Recent, r)
			offset++
		}
		if offset == start || frame.Through != 0 && frame.Through != offset || len(latest) != n {
			return Plan{}, errPaper
		}
		s.Stages = map[string]string{}
		for _, id := range slices.Sorted(maps.Keys(latest)) {
			r := latest[id]
			if frame.Marks[id].Symbol != sim.Symbols[id] {
				return Plan{}, errPaper
			}
			s.Stages[id] = r.To
			if !fresh[id] {
				// Only carry the verified stage and score. No grant or
				// promotion can be replayed by a sibling's safety receipt.
				r.From, r.At, r.Reason = r.To, frame.At, "NO_NEW_RECEIPT"
				s.Recent = append(s.Recent, r)
			}
		}
		// The private book consumes dense close slots. Journal sequence
		// numbers were verified separately before constructing this view.
		for j := range s.Recent {
			s.Recent[j].Seq = book.seq + j + 1
		}
		var err error
		s.Allocations, s.Cash, err = lifecycle.Concentrated(*s.Capital, latest)
		if err != nil {
			return Plan{}, errPaper
		}
		close, err = book.Advance(s, frame.Marks, func(i PaperIntent) PaperFill { return frame.Fills[i.ClientID] })
		if err != nil {
			return Plan{}, err
		}
		if len(close.Fills) != len(frame.Fills) {
			return Plan{}, errPaper
		}
		audit, err := json.Marshal([]any{digest, s, frame.Marks, close})
		if err != nil {
			return Plan{}, err
		}
		digest = fmt.Sprintf("%x", sha256.Sum256(audit))
		if (start < len(sim.Committed) || frame.Digest != "") && frame.Digest != digest {
			return Plan{}, errPaper
		}
	}
	if offset != len(rows) || !s.Generated.Equal(sim.Snapshot.Generated) || !maps.Equal(s.Allocations, sim.Snapshot.Allocations) ||
		s.Cash != sim.Snapshot.Cash {
		return Plan{}, errPaper
	}
	plan := Plan{Schema: "gelt.simulated.routes.v1", Locked: true, Floor: money.MustParse(OwnerBTCFloor),
		CloseDigest: digest, MockPaper: &close, Inventory: close.Inventory, Sleeves: map[string]Sleeve{}}
	for id, p := range close.Sleeves {
		r := sim.Latest[id]
		action := "HOLD"
		if p.Pending != nil {
			action = "PENDING"
		} else if p.Flatten {
			action = "EXIT_REQUIRED"
		}
		plan.Sleeves[id] = Sleeve{Action: action, Route: ShadowOnly, Halt: true, Weight: p.Weight, Positions: units{baseAsset(p.Symbol): p.Units}, ReceiptKey: r.Key, Reason: r.Reason}
	}
	return plan, nil
}
