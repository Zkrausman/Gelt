package shadowfleet

import (
	"errors"
	"math/big"
	"os"
	"time"
)

// Cobalt's synthetic viewer labels Qty exclusively in BTC. Native units for
// every leg (including ETH) remain available in the Fleet extension.
func export(dir *os.Root, src source, states []State, end time.Time) error {
	for _, state := range states {
		if state.Mode != src.Mode {
			return errors.New("mixed fleet modes")
		}
	}
	switch src.Mode {
	case "live-forward":
		return atomic(dir, "fleet.forward.json", map[string]any{
			"Schema": "gelt.shadowfleet.forward.v1", "mode": src.Mode, "expected_bar_ts": end,
			"Source": src, "Fleet": states,
		})
	case "replay":
		return exportReplay(dir, src, states)
	default:
		return errors.New("unknown fleet mode")
	}
}

func exportReplay(dir *os.Root, src source, states []State) error {
	var rows, books, gaps []map[string]any
	for _, s := range states {
		reason := s.Freshness
		if s.Bars > 0 {
			reason += " through " + s.Last.Format(time.DateOnly)
		}
		if s.Freshness == "gap" {
			gaps = append(gaps, map[string]any{"Event": s.ID, "Count": 1})
		}
		rows = append(rows, map[string]any{"strategy_id": s.ID, "Stage": s.Mode, "Reason": reason})
		virtual := map[string]*big.Rat{}
		if s.Bars > 0 && s.Freshness != "halted" {
			cash, realized := new(big.Rat), new(big.Rat)
			for _, p := range s.Legs {
				cash.Add(cash, p.Cash)
				realized.Add(realized, p.Realized)
				if p.Symbol == "BTC/USD" {
					virtual["Qty"] = mul(p.Qty, big.NewRat(1e9, 1))
				}
			}
			virtual["Cash"] = mul(cash, big.NewRat(1e6, 1))
			virtual["Realized"] = mul(realized, big.NewRat(1e6, 1))
		}
		books = append(books, map[string]any{"Proof": map[string]string{"Strategy": s.ID, "ConfigSHA256": s.Config}, "Virtual": virtual})
	}
	return atomic(dir, "fleet.export.json", map[string]any{
		"Schema": "gelt.synthetic.replay.v1", "Source": src, "Fleet": states, "Gaps": gaps, "Transitions": nil, "Books": books,
		"Lifecycle": map[string]any{"Schema": "gelt.synthetic.lifecycle.v1", "global_stop": false, "Strategies": rows},
	})
}
