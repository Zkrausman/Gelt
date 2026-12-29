package router

import (
	"errors"

	"gelt/internal/lifecycle"
)

func cappedCore(id string) bool {
	switch id {
	case "lowvol-capped-core", "barbell500-lowvol-capped-core-fixed", cappedLead:
		return true
	}
	return false
}

// A capped-core replay owns an ETF and crypto together. The single-leg
// capital tape cannot represent this exit or prove both legs were flat.
func (l *ledger) routeCappedCore(r lifecycle.Receipt, gate lifecycle.CappedCoreGate) error {
	s := l.Sleeves[r.ID]
	if s.Options != nil {
		return errors.New("capped core cannot own option tape")
	}
	// Never accept a generic allocation key as evidence of a new entry.
	s.ZeroBefore = ""
	s.ReceiptKey, s.Reason = r.Key, r.Reason
	s.CleanBars = gate.Healthy
	switch {
	case gate.Trip || gate.ExitKey != "" && s.funded():
		if err := l.FlattenSleeveToZero(r.ID); err != nil {
			return err
		}
		s = l.Sleeves[r.ID]
		s.ZeroBefore = ""
		s.Action, s.ReceiptKey, s.Reason = "FLATTEN_TO_ZERO", gate.ExitKey, gate.ExitReason
	case gate.Eligible:
		s.Action = "PAPER_ELIGIBLE"
	case gate.ExitKey != "":
		s.Action = "COOLDOWN"
	}
	// Eligibility carries no allocation, execution permission or order.
	l.Sleeves[r.ID] = s
	return nil
}
