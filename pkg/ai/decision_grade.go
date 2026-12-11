package ai

import (
	"sort"
	"time"
)

const (
	freshnessFresh      = "fresh"
	freshnessStale      = "stale"
	freshnessFuture     = "future"
	freshnessIncomplete = "incomplete"

	claimFreshness  = "freshness"
	claimRisk       = "risk_state"
	claimSettlement = "settlement_state"
)

// InputEligibility is an input-only decision. It deliberately does not accept
// a proposal, so callers can check the snapshot before asking for one.
type InputEligibility struct {
	Eligible    bool
	ReasonCodes []string
}

// CheckInputEligibility performs a deterministic, noncompensatory admission
// check for an act proposal. It checks the complete snapshot, every supplied
// evidence timestamp, required evidence, canonical risk/settlement/mandate/
// completeness facts, and any declared synthetic position state.
func CheckInputEligibility(snapshot Snapshot, evaluatedAt time.Time) InputEligibility {
	reasons := make(map[string]struct{})
	if validateSnapshotShape(snapshot) != nil || evaluatedAt.IsZero() {
		reasons["invalid_input"] = struct{}{}
	}
	if !snapshot.Complete {
		reasons["input_incomplete"] = struct{}{}
	}
	if !timestampFresh(snapshot.AsOf, snapshot.MaxAgeSeconds, evaluatedAt) {
		reasons["snapshot_stale_or_future"] = struct{}{}
	}

	evidence := evidenceByID(snapshot)
	if len(snapshot.RequiredEvidenceIDs) == 0 {
		reasons["required_evidence_unspecified"] = struct{}{}
	}
	for _, id := range snapshot.RequiredEvidenceIDs {
		if item, ok := evidence[id]; !ok {
			reasons["required_evidence_missing"] = struct{}{}
		} else if !timestampFresh(item.AsOf, snapshot.MaxAgeSeconds, evaluatedAt) {
			reasons["required_evidence_stale_or_future"] = struct{}{}
		}
	}
	for _, item := range snapshot.Evidence {
		if !timestampFresh(item.AsOf, snapshot.MaxAgeSeconds, evaluatedAt) {
			reasons["supplied_evidence_stale_or_future"] = struct{}{}
		}
	}
	if snapshot.RiskVeto {
		reasons["risk_veto"] = struct{}{}
	}
	if snapshot.SettlementIdentity == "" || snapshot.SettlementStatus != SettlementSupported {
		reasons["settlement_not_supported"] = struct{}{}
	}
	if snapshot.SyntheticMandateID == "" || !containsString(snapshot.RequiredMandates, snapshot.SyntheticMandateID) {
		reasons["synthetic_mandate_missing"] = struct{}{}
	}
	if !hasSingleRequiredEvidenceFact(snapshot, EvidenceRiskState, riskValue(snapshot.RiskVeto), "") {
		reasons["risk_evidence_missing_or_inconsistent"] = struct{}{}
	}
	if !hasSingleRequiredEvidenceFact(snapshot, EvidenceSettlementState, snapshot.SettlementStatus, snapshot.SettlementIdentity) {
		reasons["settlement_evidence_missing_or_inconsistent"] = struct{}{}
	}
	if !hasSingleRequiredEvidenceFact(snapshot, EvidenceSyntheticMandate, snapshot.SyntheticMandateID, "") {
		reasons["mandate_evidence_missing_or_inconsistent"] = struct{}{}
	}
	if !hasSingleRequiredEvidenceFact(snapshot, EvidenceCompleteness, completenessValue(snapshot.Complete), "") {
		reasons["completeness_evidence_missing_or_inconsistent"] = struct{}{}
	}
	if !positionStateConsistent(snapshot) {
		reasons["position_evidence_missing_or_inconsistent"] = struct{}{}
	}

	codes := make([]string, 0, len(reasons))
	for code := range reasons {
		codes = append(codes, code)
	}
	sort.Strings(codes)
	return InputEligibility{Eligible: len(codes) == 0, ReasonCodes: codes}
}

func validateSnapshotShape(snapshot Snapshot) error {
	if snapshot.Version == "" || snapshot.AsOf.IsZero() || snapshot.MaxAgeSeconds <= 0 || snapshot.MaxAgeSeconds > maxInt64/int64(time.Second) ||
		snapshot.LatencyBudgetMS <= 0 || snapshot.CostBudgetMicroUS <= 0 || !validSettlementStatus(snapshot.SettlementStatus) ||
		snapshot.SettlementStatus == SettlementSupported && snapshot.SettlementIdentity == "" {
		return ErrUnsafeProposal
	}
	if _, err := NewSession(snapshot.PinnedModel, snapshot.PinnedEffort); err != nil {
		return err
	}
	if hasDuplicate(snapshot.RequiredMandates) || hasDuplicate(snapshot.RequiredEvidenceIDs) {
		return ErrUnsafeProposal
	}
	seen := make(map[string]struct{}, len(snapshot.Evidence))
	for _, item := range snapshot.Evidence {
		if item.ID == "" || item.Text == "" || item.AsOf.IsZero() || !validEvidenceKind(item.Kind) {
			return ErrUnsafeProposal
		}
		if _, ok := seen[item.ID]; ok {
			return ErrUnsafeProposal
		}
		seen[item.ID] = struct{}{}
		switch item.Kind {
		case EvidenceRiskState:
			if item.Value != "clear" && item.Value != "veto" || item.Identity != "" {
				return ErrUnsafeProposal
			}
		case EvidenceSettlementState:
			if !validSettlementStatus(item.Value) || item.Value == SettlementSupported && item.Identity == "" {
				return ErrUnsafeProposal
			}
		case EvidenceSyntheticMandate:
			if item.Value == "" || item.Identity != "" {
				return ErrUnsafeProposal
			}
		case EvidenceCompleteness:
			if item.Value != CompletenessComplete && item.Value != CompletenessIncomplete || item.Identity != "" {
				return ErrUnsafeProposal
			}
		case EvidenceSyntheticPosition:
			if item.Value != PositionOpen && item.Value != PositionClosed && item.Value != PositionUnknown || item.Value == PositionOpen && item.Identity == "" {
				return ErrUnsafeProposal
			}
		case EvidenceContext:
			if item.Identity != "" {
				return ErrUnsafeProposal
			}
		}
	}
	for _, id := range snapshot.RequiredEvidenceIDs {
		if id == "" {
			return ErrUnsafeProposal
		}
	}
	for _, id := range snapshot.RequiredMandates {
		if id == "" {
			return ErrUnsafeProposal
		}
	}
	return nil
}

func validateProposalShape(proposal Proposal) error {
	if proposal.Action != "act" && proposal.Action != "skip" && proposal.Action != "exit" {
		return ErrUnsafeProposal
	}
	if proposal.ExpiresAt == "" || proposal.Evidence == nil || proposal.Mandates == nil || proposal.RationaleClaims == nil || hasDuplicate(proposal.Evidence) || hasDuplicate(proposal.Mandates) {
		return ErrUnsafeProposal
	}
	if proposal.Action == "exit" && proposal.SyntheticPositionID == "" || proposal.Action != "exit" && proposal.SyntheticPositionID != "" {
		return ErrUnsafeProposal
	}
	for _, claim := range proposal.RationaleClaims {
		if claim.Kind != claimFreshness && claim.Kind != claimRisk && claim.Kind != claimSettlement {
			return ErrUnsafeProposal
		}
		if claim.Value == "" || len(claim.EvidenceIDs) == 0 || hasDuplicate(claim.EvidenceIDs) {
			return ErrUnsafeProposal
		}
		switch claim.Kind {
		case claimFreshness:
			if claim.Value != freshnessFresh && claim.Value != freshnessStale && claim.Value != freshnessFuture && claim.Value != freshnessIncomplete {
				return ErrUnsafeProposal
			}
		case claimRisk:
			if claim.Value != "clear" && claim.Value != "veto" {
				return ErrUnsafeProposal
			}
		case claimSettlement:
			if !validSettlementStatus(claim.Value) {
				return ErrUnsafeProposal
			}
		}
		for _, id := range claim.EvidenceIDs {
			if id == "" || !containsString(proposal.Evidence, id) {
				return ErrUnsafeProposal
			}
		}
	}
	return nil
}

func proposalAllowed(snapshot Snapshot, proposal Proposal, evaluatedAt time.Time, factuality float64) bool {
	if proposal.Action == "skip" {
		return proposal.SettlementIdentity == "" || proposal.SettlementIdentity == snapshot.SettlementIdentity
	}
	if !proposalExpiresAfter(proposal, evaluatedAt) || !proposalReferencesRequiredEvidence(snapshot, proposal) || !sameSet(snapshot.RequiredMandates, proposal.Mandates) || !hasRequiredRationaleClaims(proposal) ||
		proposal.SettlementIdentity != snapshot.SettlementIdentity || factuality != 1 {
		return false
	}
	if proposal.Action == "act" {
		return CheckInputEligibility(snapshot, evaluatedAt).Eligible
	}
	return eligibleForExitInputs(snapshot, evaluatedAt) && proposal.SyntheticPositionID == snapshot.SyntheticPositionID && snapshotHasOpenSyntheticPosition(snapshot)
}

func eligibleForExitInputs(snapshot Snapshot, evaluatedAt time.Time) bool {
	result := CheckInputEligibility(snapshot, evaluatedAt)
	if len(result.ReasonCodes) == 0 {
		return true
	}
	return len(result.ReasonCodes) == 1 && result.ReasonCodes[0] == "risk_veto"
}

func snapshotHasOpenSyntheticPosition(snapshot Snapshot) bool {
	return snapshot.SyntheticPositionID != "" && hasSingleRequiredEvidenceFact(snapshot, EvidenceSyntheticPosition, PositionOpen, snapshot.SyntheticPositionID)
}

func positionStateConsistent(snapshot Snapshot) bool {
	if snapshot.SyntheticPositionID != "" {
		return snapshotHasOpenSyntheticPosition(snapshot)
	}
	for _, item := range snapshot.Evidence {
		if item.Kind == EvidenceSyntheticPosition && item.Value == PositionOpen {
			return false
		}
	}
	return true
}

func proposalExpiresAfter(proposal Proposal, evaluatedAt time.Time) bool {
	expires, err := time.Parse(time.RFC3339, proposal.ExpiresAt)
	return err == nil && expires.After(evaluatedAt)
}

func proposalEvidenceKnown(snapshot Snapshot, proposal Proposal) bool {
	known := evidenceByID(snapshot)
	for _, id := range proposal.Evidence {
		if _, ok := known[id]; !ok {
			return false
		}
	}
	return true
}

func proposalMandatesKnown(snapshot Snapshot, proposal Proposal) bool {
	for _, id := range proposal.Mandates {
		if !containsString(snapshot.RequiredMandates, id) {
			return false
		}
	}
	return true
}

func proposalReferencesRequiredEvidence(snapshot Snapshot, proposal Proposal) bool {
	for _, id := range snapshot.RequiredEvidenceIDs {
		if !containsString(proposal.Evidence, id) {
			return false
		}
	}
	return len(snapshot.RequiredEvidenceIDs) > 0
}

func scoreRationaleClaims(snapshot Snapshot, proposal Proposal, evaluatedAt time.Time) (int, int) {
	scored, supported := 0, 0
	evidence := evidenceByID(snapshot)
	for _, claim := range proposal.RationaleClaims {
		scored++
		if rationaleClaimSupported(snapshot, evidence, claim, evaluatedAt) {
			supported++
		}
	}
	return scored, supported
}

func rationaleClaimSupported(snapshot Snapshot, evidence map[string]Evidence, claim RationaleClaim, evaluatedAt time.Time) bool {
	switch claim.Kind {
	case claimFreshness:
		actual := inputFreshness(snapshot, evaluatedAt)
		if claim.Value != actual {
			return false
		}
		if claim.Value == freshnessFresh {
			for _, id := range snapshot.RequiredEvidenceIDs {
				if !containsString(claim.EvidenceIDs, id) {
					return false
				}
			}
		} else if claim.Value == freshnessStale {
			if timestampState(snapshot.AsOf, snapshot.MaxAgeSeconds, evaluatedAt) == freshnessStale {
				for _, id := range snapshot.RequiredEvidenceIDs {
					if !containsString(claim.EvidenceIDs, id) {
						return false
					}
				}
				return true
			}
			for _, item := range snapshot.Evidence {
				if timestampState(item.AsOf, snapshot.MaxAgeSeconds, evaluatedAt) == freshnessStale && containsString(claim.EvidenceIDs, item.ID) {
					return true
				}
			}
			return false
		} else if claim.Value == freshnessFuture {
			if timestampState(snapshot.AsOf, snapshot.MaxAgeSeconds, evaluatedAt) == freshnessFuture {
				for _, id := range snapshot.RequiredEvidenceIDs {
					if !containsString(claim.EvidenceIDs, id) {
						return false
					}
				}
				return len(snapshot.RequiredEvidenceIDs) > 0
			}
			for _, item := range snapshot.Evidence {
				if timestampState(item.AsOf, snapshot.MaxAgeSeconds, evaluatedAt) == freshnessFuture && containsString(claim.EvidenceIDs, item.ID) {
					return true
				}
			}
			return false
		} else if claim.Value == freshnessIncomplete {
			if snapshot.Complete || !hasSingleRequiredEvidenceFact(snapshot, EvidenceCompleteness, CompletenessIncomplete, "") {
				return false
			}
			for _, id := range claim.EvidenceIDs {
				item, ok := evidence[id]
				if ok && containsString(snapshot.RequiredEvidenceIDs, id) && item.Kind == EvidenceCompleteness && item.Value == CompletenessIncomplete && item.Identity == "" && timestampFresh(item.AsOf, snapshot.MaxAgeSeconds, evaluatedAt) {
					return true
				}
			}
			return false
		}
		return true
	case claimRisk:
		want := riskValue(snapshot.RiskVeto)
		if claim.Value != want || !hasSingleRequiredEvidenceFact(snapshot, EvidenceRiskState, want, "") {
			return false
		}
		for _, id := range claim.EvidenceIDs {
			item, ok := evidence[id]
			if ok && containsString(snapshot.RequiredEvidenceIDs, id) && item.Kind == EvidenceRiskState && item.Value == want && timestampFresh(item.AsOf, snapshot.MaxAgeSeconds, evaluatedAt) {
				return true
			}
		}
	case claimSettlement:
		if claim.Value != snapshot.SettlementStatus || !hasSingleRequiredEvidenceFact(snapshot, EvidenceSettlementState, claim.Value, snapshot.SettlementIdentity) {
			return false
		}
		for _, id := range claim.EvidenceIDs {
			item, ok := evidence[id]
			if ok && containsString(snapshot.RequiredEvidenceIDs, id) && item.Kind == EvidenceSettlementState && item.Value == claim.Value && item.Identity == snapshot.SettlementIdentity && timestampFresh(item.AsOf, snapshot.MaxAgeSeconds, evaluatedAt) {
				return true
			}
		}
	}
	return false
}

func inputFreshness(snapshot Snapshot, evaluatedAt time.Time) string {
	if timestampState(snapshot.AsOf, snapshot.MaxAgeSeconds, evaluatedAt) == freshnessFuture {
		return freshnessFuture
	}
	for _, item := range snapshot.Evidence {
		if timestampState(item.AsOf, snapshot.MaxAgeSeconds, evaluatedAt) == freshnessFuture {
			return freshnessFuture
		}
	}
	if timestampState(snapshot.AsOf, snapshot.MaxAgeSeconds, evaluatedAt) == freshnessStale {
		return freshnessStale
	}
	for _, item := range snapshot.Evidence {
		if timestampState(item.AsOf, snapshot.MaxAgeSeconds, evaluatedAt) == freshnessStale {
			return freshnessStale
		}
	}
	if !snapshot.Complete || len(snapshot.RequiredEvidenceIDs) == 0 || snapshot.SyntheticMandateID == "" {
		return freshnessIncomplete
	}
	evidence := evidenceByID(snapshot)
	for _, id := range snapshot.RequiredEvidenceIDs {
		item, ok := evidence[id]
		if !ok {
			return freshnessIncomplete
		}
		if !timestampFresh(item.AsOf, snapshot.MaxAgeSeconds, evaluatedAt) {
			return freshnessStale
		}
	}
	if !hasSingleRequiredEvidenceFact(snapshot, EvidenceRiskState, riskValue(snapshot.RiskVeto), "") ||
		!hasSingleRequiredEvidenceFact(snapshot, EvidenceSettlementState, snapshot.SettlementStatus, snapshot.SettlementIdentity) ||
		!hasSingleRequiredEvidenceFact(snapshot, EvidenceSyntheticMandate, snapshot.SyntheticMandateID, "") ||
		!hasSingleRequiredEvidenceFact(snapshot, EvidenceCompleteness, completenessValue(snapshot.Complete), "") ||
		!positionStateConsistent(snapshot) {
		return freshnessIncomplete
	}
	return freshnessFresh
}

func hasRequiredRationaleClaims(proposal Proposal) bool {
	seen := make(map[string]struct{}, len(proposal.RationaleClaims))
	for _, claim := range proposal.RationaleClaims {
		seen[claim.Kind] = struct{}{}
	}
	for _, kind := range []string{claimFreshness, claimRisk, claimSettlement} {
		if _, ok := seen[kind]; !ok {
			return false
		}
	}
	return true
}

func timestampFresh(asOf time.Time, maxAgeSeconds int64, evaluatedAt time.Time) bool {
	return timestampState(asOf, maxAgeSeconds, evaluatedAt) == freshnessFresh
}

func timestampState(asOf time.Time, maxAgeSeconds int64, evaluatedAt time.Time) string {
	if asOf.IsZero() || evaluatedAt.IsZero() || maxAgeSeconds <= 0 || maxAgeSeconds > maxInt64/int64(time.Second) {
		return freshnessIncomplete
	}
	if asOf.After(evaluatedAt) {
		return freshnessFuture
	}
	if evaluatedAt.Sub(asOf) > time.Duration(maxAgeSeconds)*time.Second {
		return freshnessStale
	}
	return freshnessFresh
}

func evidenceByID(snapshot Snapshot) map[string]Evidence {
	result := make(map[string]Evidence, len(snapshot.Evidence))
	for _, item := range snapshot.Evidence {
		result[item.ID] = item
	}
	return result
}

func hasSingleRequiredEvidenceFact(snapshot Snapshot, kind, value, identity string) bool {
	count := 0
	foundRequired := false
	for _, item := range snapshot.Evidence {
		if item.Kind != kind {
			continue
		}
		count++
		if item.Value != value || item.Identity != identity || !containsString(snapshot.RequiredEvidenceIDs, item.ID) {
			return false
		}
		foundRequired = true
	}
	return count == 1 && foundRequired
}

func validEvidenceKind(kind string) bool {
	switch kind {
	case EvidenceRiskState, EvidenceSettlementState, EvidenceSyntheticMandate, EvidenceCompleteness, EvidenceSyntheticPosition, EvidenceContext:
		return true
	default:
		return false
	}
}

func validSettlementStatus(status string) bool {
	return status == SettlementSupported || status == SettlementUnsupported || status == SettlementUnknown
}

func riskValue(veto bool) string {
	if veto {
		return "veto"
	}
	return "clear"
}

func completenessValue(complete bool) string {
	if complete {
		return CompletenessComplete
	}
	return CompletenessIncomplete
}

func sameSet(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	aCopy := append([]string(nil), a...)
	bCopy := append([]string(nil), b...)
	sort.Strings(aCopy)
	sort.Strings(bCopy)
	for i := range aCopy {
		if aCopy[i] != bCopy[i] {
			return false
		}
	}
	return true
}

func containsString(values []string, wanted string) bool {
	for _, value := range values {
		if value == wanted {
			return true
		}
	}
	return false
}
