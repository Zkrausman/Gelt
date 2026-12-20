package books

import (
	"time"

	"gelt/internal/brk150/inventory"
	"gelt/pkg/rules"
)

const (
	Candidate      = "candidate"
	Gated          = "backtest-gated"
	Shadow         = "shadow"
	Allocated      = "paper-allocated"
	Paused         = "paused"
	Virtual        = "virtual"
	SyntheticPaper = "synthetic-paper"
)

// Policy is pinned at provisioning, in microdollars and basis points.
// Capital is the return/drawdown denominator. Reserve is a gross buy limit.
type Policy struct {
	Version, ConfigSHA256, ReceiptID                                         string
	Start, End                                                               time.Time
	MaxAge                                                                   time.Duration
	Capital, Reserve                                                         int64
	MinTrips                                                                 int
	MinReturnBP, ReferenceReturnBP, MaxDriftBP, MaxDrawdownBP, MaxSlippageBP int64
}

func (p Policy) valid(a Approval, cap int64) bool {
	if !id.MatchString(p.Version) || p.ConfigSHA256 != a.ConfigSHA256 || p.ReceiptID != a.Proof.ReceiptID ||
		p.Start.IsZero() || !p.End.After(p.Start) || p.MaxAge <= 0 || p.MaxAge > p.End.Sub(p.Start) ||
		p.Capital != a.Initial || p.Reserve < Ticket || p.Reserve > p.Capital || p.Reserve > cap || p.Reserve%Ticket != 0 ||
		p.MinTrips < 1 || p.MinReturnBP < 0 || p.ReferenceReturnBP < p.MinReturnBP || p.ReferenceReturnBP > 10000 ||
		p.MaxDriftBP < 0 || p.MaxDriftBP > 10000 || p.MaxDrawdownBP < 0 || p.MaxDrawdownBP > 10000 || p.MaxSlippageBP < 0 || p.MaxSlippageBP > 10000 {
		return false
	}
	return a.Strategy == Fixed || !p.End.After(new(rules.Registry).Compile(a.Packet).Config.ExpiresAt)
}

type Allocation struct {
	Policy          Policy
	Stage           string
	Generation      int
	QualifiedAt     time.Time
	AwaitingVirtual bool
	Reserved        int64
	Shadow, Paper   Metrics
}

type Evaluation struct {
	Strategy, ConfigSHA256, Source string
	Generation                     int
	At                             time.Time
	Position                       inventory.Position
}

type Transition struct {
	Strategy, ConfigSHA256, From, To, Source string
	Generation                               int
	At                                       time.Time
	PolicySHA256, MetricsSHA256, Key, Breach string
	Reserved                                 int64
	Metrics                                  Metrics
}

func (s *State) reserved() int64 {
	var total int64
	for _, b := range s.Books {
		if b.Allocation != nil {
			total += b.Allocation.Reserved
		}
	}
	return total
}

func (a *Allocation) active(at time.Time) bool {
	return !at.Before(a.Policy.Start) && at.Before(a.Policy.End)
}

func (a *Allocation) admit(at time.Time, side string) bool {
	if a.Stage != Allocated || !a.active(at) {
		return false
	}
	if side != "buy" {
		return true
	}
	last := a.QualifiedAt
	if a.Paper.Trips >= a.Policy.MinTrips {
		last = a.Paper.LastClosed
	}
	return !a.Paper.Incomplete && a.Reserved >= Ticket && !last.IsZero() && !at.Before(last) && at.Sub(last) <= a.Policy.MaxAge
}

func (s *State) transition(b *Book, to, source, key, breach string, at time.Time, m Metrics) Transition {
	a := b.Allocation
	a.Generation++
	t := Transition{Strategy: b.Approval.Strategy, ConfigSHA256: b.Approval.ConfigSHA256, From: a.Stage, To: to,
		Generation: a.Generation, At: at, Source: source, PolicySHA256: digest(a.Policy), MetricsSHA256: digest(struct {
			Proof   Evidence
			Metrics Metrics
		}{b.Approval.Proof, m}), Metrics: m, Key: key, Breach: breach, Reserved: a.Reserved}
	a.Stage = to
	s.Transitions = append(s.Transitions, t)
	return t
}

// Evaluate advances at most one generation. A duplicate returns the original
// receipt, never an admission. Callers supply no scores or routing switch.
func (j Journal) Evaluate(x Evaluation) (Transition, string, error) {
	x.At = x.At.UTC()
	key := digest(x)
	var result Transition
	var reason string
	err := j.update(func(s *State) error {
		for _, t := range s.Transitions {
			if t.Key == key {
				result = t
				return nil
			}
		}
		b := s.Books[x.Strategy]
		if key == "" || b == nil || b.Allocation == nil || b.Approval.ConfigSHA256 != x.ConfigSHA256 {
			reason = "unmatched version"
			return nil
		}
		a := b.Allocation
		if x.At.Before(s.Clock) {
			reason = "stale clock"
			return nil
		}
		s.Clock = x.At
		switch {
		case s.Stopped || s.Conflict || b.Paused || !a.active(x.At) || s.window(x.At) == "":
			reason = "inactive"
		case s.pending() != nil:
			reason = "unresolved order"
		case !position(x.Position, s.Account, s.managed()):
			s.Conflict = true
			reason = "account mismatch"
		case x.Generation != a.Generation:
			reason = "generation mismatch"
		case (a.Stage == Candidate || a.Stage == Gated) && x.Source == "backtest":
			to := Gated
			if a.Stage == Gated {
				to = Shadow
			}
			result = s.transition(b, to, x.Source, key, "", x.At, Metrics{})
		case a.Stage == Shadow && x.Source == Virtual:
			m := a.Shadow
			switch {
			case !b.Approval.Paper:
				reason = "shadow only"
			case a.AwaitingVirtual || b.Virtual.Qty != 0 || m.Incomplete:
				reason = "incomplete evidence"
			case m.Trips < a.Policy.MinTrips:
				reason = "undersampled"
			case x.At.Sub(m.LastClosed) > a.Policy.MaxAge:
				reason = "stale evidence"
			case m.breach(a.Policy) != "":
				reason = m.breach(a.Policy)
			case s.Committed+s.reserved()+a.Policy.Reserve > s.Cap:
				reason = "account cap"
			default:
				a.QualifiedAt = m.LastClosed
				a.Reserved = a.Policy.Reserve
				result = s.transition(b, Allocated, Virtual, key, "", x.At, m)
			}
		case a.Stage == Allocated && x.Source == SyntheticPaper:
			switch {
			case b.Paper.Qty != 0 || a.Paper.Incomplete:
				reason = "incomplete evidence"
			case a.Paper.Trips < a.Policy.MinTrips:
				reason = "undersampled"
			case x.At.Sub(a.Paper.LastClosed) > a.Policy.MaxAge:
				reason = "stale evidence"
			default:
				reason = "no advancement beyond Paper"
			}
		default:
			reason = "unsupported stage or source"
		}
		return nil
	})
	if err != nil {
		return Transition{}, "journal unavailable", err
	}
	if reason != "" {
		return Transition{}, reason, ErrHold
	}
	return result, "", nil
}
