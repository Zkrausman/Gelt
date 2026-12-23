package router

import (
	"errors"

	"gelt/internal/lifecycle"
	"gelt/internal/money"
	"gelt/internal/options"
)

// OptionPreview has no execution target. Only shadow observations can
// carry an option tape. Its synthetic balance never funds other sleeves.
type OptionPreview struct {
	Book     options.Book `json:"book"`
	LiveLock string       `json:"live_lock"`
}

var ErrOptionsCapital = errors.New("OPTIONS_BELOW_UNLOCK")

func optionGate(stage string, equity money.Decimal) error {
	if !equity.Valid() || equity.Sign() < 0 {
		return errors.New("invalid option equity")
	}
	switch stage {
	case "shadow_active":
		return nil
	case "live_allocated":
		if equity.Cmp(lifecycle.Small500().OptionsUnlock) < 0 {
			return errors.Join(lifecycle.ErrTier3, ErrOptionsCapital)
		}
		return lifecycle.ErrTier3
	default:
		return errors.New("options are shadow only")
	}
}

func previewOptions(s lifecycle.Snapshot, r lifecycle.Receipt, p position) (*OptionPreview, error) {
	// Snapshot cash is a reserve fraction. Use the same account reference as
	// the router sizing path, never the independently funded option tape.
	account := s.Capital.ReferenceEquity()
	if err := optionGate(r.To, account); err != nil {
		return nil, err
	}
	var tape options.Tape
	if err := lifecycle.DecodeSimulationInput(p.Options, &tape); err != nil {
		return nil, err
	}
	b, err := options.Replay(tape, s.Generated)
	if err != nil {
		return nil, err
	}
	if !s.Locked || r.From != "shadow_active" || !r.At.Equal(s.Generated) || len(p.Units) != 0 || p.ZeroBefore != "" || !s.Allocations[r.ID].IsZero() {
		return nil, errors.New("invalid shadow option sleeve")
	}
	return &OptionPreview{Book: b, LiveLock: lifecycle.Small500().OptionsLock(account)}, nil
}
