package shadow

import "fmt"

// RecordedStatusEntry preserves the presence of the journal P&L field, which
// ShadowTrade's float64 cannot distinguish from an absent or null value.
// An OPEN zero may be an unmarked entry, so it is conservatively unknown.
type RecordedStatusEntry struct {
	ShadowTrade
	RecordedPnLUSD *float64 `json:"pnl_usd"`
}

// LoadRecordedStatus uses the same atomic journal JSON replay reader as Load
// and GetPerformance, without acquiring a writer lock, migration or latching.
// This is a view of recorded rows, not a capital-integrity or promotion check.
func (s *Store) LoadRecordedStatus() ([]RecordedStatusEntry, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	entries, err := readJSON[RecordedStatusEntry](s.filePath, "shadow store")
	if err != nil {
		return nil, err
	}
	for i := range entries {
		e := &entries[i]
		if !isCanonicalIdentity(e.ID) || (e.Status != "OPEN" && e.Status != "CLOSED") {
			return nil, fmt.Errorf("untrusted shadow record identity or status")
		}
		if e.Status == "OPEN" && (!isCanonicalIdentity(e.PlanName) || !isCanonicalIdentity(e.Symbol)) {
			return nil, fmt.Errorf("untrusted open shadow record identity")
		}
		for _, prior := range entries[:i] {
			if sameIdentity(prior.ID, e.ID) || (prior.Status == "OPEN" && e.Status == "OPEN" && sameIdentity(prior.PlanName, e.PlanName) && sameIdentity(prior.Symbol, e.Symbol)) {
				return nil, fmt.Errorf("ambiguous shadow record identity")
			}
		}
		if e.RecordedPnLUSD != nil && *e.RecordedPnLUSD == 0 && (e.Status == "OPEN" || e.ExitPrice <= 0) {
			e.RecordedPnLUSD = nil
		}
	}
	return entries, nil
}
