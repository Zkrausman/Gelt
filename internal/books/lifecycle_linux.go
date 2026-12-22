package books

import (
	"slices"
	"strings"
	"time"

	"gelt/pkg/rules"
)

const ManualPause = "manual pause"

type PauseCommand struct {
	Strategy, ConfigSHA256 string
	Generation             int
	At                     time.Time
}

// PauseStrategy uses the existing private owner journal authority. No account
// evaluation, new grant, clock advance, release or stage change occurs.
func (j Journal) PauseStrategy(x PauseCommand) (Transition, error) {
	x.At = x.At.UTC()
	key := digest(x)
	var receipt Transition
	err := j.update(func(s *State) error {
		if key == "" || x.At.IsZero() {
			return ErrHold
		}
		for _, t := range s.Transitions {
			if t.Source == ManualPause && t.Key == key {
				receipt = t
				// A previous rename may have succeeded before directory sync failed.
				return j.syncDir()
			}
		}
		b := s.Books[x.Strategy]
		if b == nil || b.Allocation == nil || b.Approval.ConfigSHA256 != x.ConfigSHA256 ||
			b.Allocation.Generation != x.Generation || b.Paused || s.Stopped || x.At.Before(s.Clock) {
			return ErrHold
		}
		b.Paused = true
		receipt = s.transition(b, b.Allocation.Stage, ManualPause, key, "", x.At, Metrics{})
		return nil
	})
	if err != nil {
		return Transition{}, ErrHold
	}
	return receipt, nil
}

// Only settled exits establish realized P/L and drawdown, in microdollars.
type Realized struct {
	Net      int64 `json:"net_micro_usd"`
	Drawdown int64 `json:"drawdown_micro_usd"`
}

type LifecycleRow struct {
	Strategy   string     `json:"strategy_id"`
	Revision   uint32     `json:"revision"`
	Stage      string     `json:"stage"`
	Generation int        `json:"generation"`
	Manual     bool       `json:"manual_pause"`
	Reason     string     `json:"reason"`
	Sample     *time.Time `json:"last_qualified_sample"`
	Freshness  string     `json:"sample_status"`
	Virtual    *Realized  `json:"virtual"`
	Paper      *Realized  `json:"synthetic_paper"`
	Hosted     *Realized  `json:"hosted"`
}

type LifecycleView struct {
	Schema  string         `json:"schema"`
	Stopped bool           `json:"global_stop"`
	Rows    []LifecycleRow `json:"strategies"`
}

// Lifecycle projects one verified snapshot. As-of time can age a sample,
// never create one. No raw packet, account, execution or caller text escapes.
func (j Journal) Lifecycle(asOf time.Time) (LifecycleView, error) {
	s, err := j.Read()
	if err != nil || asOf.IsZero() || asOf.Before(s.Clock) || len(s.Books) > 64 {
		return LifecycleView{}, ErrHold
	}
	view := LifecycleView{Schema: "gelt.synthetic.lifecycle.v1", Stopped: s.Stopped}
	for k, b := range s.Books {
		a := b.Allocation
		if a == nil {
			return LifecycleView{}, ErrHold
		}
		row := LifecycleRow{Strategy: k, Revision: 1, Stage: a.Stage, Generation: a.Generation, Manual: b.Paused, Reason: "unknown", Freshness: "unknown"}
		if k != Fixed {
			row.Revision = new(rules.Registry).Compile(b.Approval.Packet).Config.Revision
		}
		for _, t := range s.Transitions {
			if t.Strategy != k || t.Generation != a.Generation {
				continue
			}
			switch t.Source {
			case ManualPause:
				row.Reason = ManualPause
			case "backtest":
				row.Reason = "backtest gate passed"
			case Virtual:
				row.Reason = "virtual allocation approved"
			case SyntheticPaper:
				row.Reason = t.Breach
			}
		}
		for _, d := range s.Decisions {
			if d.Strategy != k || d.ConfigSHA256 != b.Approval.ConfigSHA256 {
				continue
			}
			switch d.Signal {
			case "LONG", "CASH", "HOLD":
				if d.Close.Sign() > 0 {
					row.Sample = &d.Slot
					row.Freshness = "historical"
					continue
				}
			}
			row.Freshness = "gap"
		}
		if row.Sample != nil && (!a.active(asOf) || asOf.Sub(*row.Sample) > a.Policy.MaxAge) {
			row.Freshness = "stale"
		}
		for _, e := range s.Settled {
			if e.Strategy != k {
				continue
			}
			switch e.Source {
			case Virtual:
				row.Virtual = &Realized{a.Shadow.Net, a.Shadow.Drawdown}
			case SyntheticPaper:
				row.Paper = &Realized{a.Paper.Net, a.Paper.Drawdown}
			}
		}
		view.Rows = append(view.Rows, row)
	}
	slices.SortFunc(view.Rows, func(a, b LifecycleRow) int { return strings.Compare(a.Strategy, b.Strategy) })
	return view, nil
}
