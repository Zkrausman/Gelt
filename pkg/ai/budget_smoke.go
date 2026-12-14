package ai

import (
	"bytes"
	"context"
	"database/sql"
	_ "embed"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"sync/atomic"
	"time"
)

const (
	syntheticSmokeCampaignMicroUSD = int64(2_000_000)
	syntheticSmokeBaselineMicroUSD = int64(88_000_000)
	syntheticSmokeProviderLimit    = int64(100_000_000)
	syntheticSmokeAPIKey           = "synthetic-smoke-only-key"
)

//go:embed testdata/gelt-ai-evaluation-fixture.v2.json.fixture
var syntheticEvaluationFixture []byte

// SyntheticBudgetSmokeReceipt contains no prompt, response, key, or account data.
// Every call represented by it uses a fake RoundTripper and a disposable database.
type SyntheticBudgetSmokeReceipt struct {
	Schema                                      string `json:"schema"`
	SyntheticOnly                               bool   `json:"synthetic_only"`
	TransportMode                               string `json:"transport_mode"`
	CampaignReservationMicroUSD                 int64  `json:"campaign_reservation_microusd"`
	LocalMonthlyGrossLimitMicroUSD              int64  `json:"local_monthly_gross_limit_microusd"`
	ExternalProviderHardLimitUnverifiedMicroUSD int64  `json:"external_provider_hard_limit_microusd_unverified"`
	ExactFitReservedBeforeDispatch              bool   `json:"exact_fit_reserved_before_dispatch"`
	ExactFitDispatches                          int32  `json:"exact_fit_fake_dispatches"`
	SecondDispatchDeniedBeforeTransport         bool   `json:"second_dispatch_denied_before_transport"`
	UnknownReservationAfterReopen               bool   `json:"unknown_reservation_retained_after_reopen"`
	UnknownProposalWithheld                     bool   `json:"unknown_proposal_withheld"`
	UnknownAttemptDispatches                    int32  `json:"unknown_attempt_fake_dispatches"`
	RetryDeniedBeforeTransport                  bool   `json:"reopened_retry_denied_before_transport"`
	ProviderHardCapVerified                     bool   `json:"provider_hard_cap_verified"`
	ProviderDispatchEnabled                     bool   `json:"provider_dispatch_enabled"`
	ProductCampaignGuardVerified                bool   `json:"product_campaign_guard_verified"`
	RealOneShotCommandReady                     bool   `json:"real_one_shot_command_ready"`
}

// RunSyntheticBudgetSmoke is the standalone offline entry point. It never reads
// process configuration and always supplies two fixed in-memory fake transports.
func RunSyntheticBudgetSmoke(ctx context.Context) (SyntheticBudgetSmokeReceipt, error) {
	if ctx == nil {
		return SyntheticBudgetSmokeReceipt{}, errors.New("synthetic Responses smoke requires a context")
	}
	root, err := os.MkdirTemp("/tmp", "gelt-ai-stage1-smoke-")
	if err != nil {
		return SyntheticBudgetSmokeReceipt{}, errors.New("create disposable synthetic smoke directory")
	}
	at := time.Date(2026, 12, 14, 12, 0, 0, 0, time.UTC)
	snapshot, session, rateCard, exactResponse, unknownResponse, err := syntheticSmokeFixture(at)
	if err != nil {
		_ = os.RemoveAll(root)
		return SyntheticBudgetSmokeReceipt{}, err
	}
	receipt, runErr := runSyntheticBudgetSmokeWith(ctx, root, at, snapshot, session, rateCard,
		&syntheticSmokeRoundTripper{response: exactResponse},
		&syntheticSmokeRoundTripper{response: unknownResponse},
	)
	cleanupErr := os.RemoveAll(root)
	if cleanupErr != nil {
		runErr = errors.Join(runErr, errors.New("remove disposable synthetic smoke directory"))
	}
	if runErr != nil {
		return SyntheticBudgetSmokeReceipt{}, runErr
	}
	return receipt, nil
}

func runSyntheticBudgetSmokeWith(ctx context.Context, root string, at time.Time, snapshot Snapshot, session Session, rateCard RateCard, exactRoundTripper, unknownRoundTripper http.RoundTripper) (SyntheticBudgetSmokeReceipt, error) {
	if ctx == nil || !filepath.IsAbs(root) || filepath.Clean(root) != root || at.IsZero() || exactRoundTripper == nil || unknownRoundTripper == nil {
		return SyntheticBudgetSmokeReceipt{}, errors.New("invalid synthetic Responses smoke inputs")
	}
	info, err := os.Lstat(root)
	if err != nil || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 || info.Mode().Perm()&0o077 != 0 {
		return SyntheticBudgetSmokeReceipt{}, errors.New("synthetic Responses smoke directory is not a private directory")
	}
	maxCost, err := EstimateMaxCost(rateCard)
	if err != nil || maxCost != syntheticSmokeCampaignMicroUSD || snapshot.CostBudgetMicroUS != syntheticSmokeCampaignMicroUSD || session.Model() != snapshot.PinnedModel || session.Effort() != snapshot.PinnedEffort {
		return SyntheticBudgetSmokeReceipt{}, errors.New("synthetic Responses smoke bounds are inconsistent")
	}

	exactCount := &countingRoundTripper{next: exactRoundTripper}
	exactDBPath := filepath.Join(root, "exact-fit.sqlite")
	exactBudget, err := openSyntheticSmokeBudget(root, exactDBPath)
	if err != nil {
		return SyntheticBudgetSmokeReceipt{}, err
	}
	exactResult, exactErr := runExactFitScenario(ctx, at, snapshot, session, rateCard, exactBudget, exactCount)
	closeErr := exactBudget.Close()
	if exactErr != nil || closeErr != nil {
		return SyntheticBudgetSmokeReceipt{}, errors.Join(exactErr, closeErr)
	}

	unknownCount := &countingRoundTripper{next: unknownRoundTripper}
	unknownDBPath := filepath.Join(root, "unknown.sqlite")
	unknownResult, err := runUnknownAfterReopenScenario(ctx, at, snapshot, session, rateCard, root, unknownDBPath, unknownCount)
	if err != nil {
		return SyntheticBudgetSmokeReceipt{}, err
	}
	if exactCount.calls.Load() != 1 || unknownCount.calls.Load() != 1 {
		return SyntheticBudgetSmokeReceipt{}, errors.New("synthetic Responses smoke observed an unexpected fake dispatch count")
	}

	return SyntheticBudgetSmokeReceipt{
		Schema: "gelt.ai-budget-smoke.v2", SyntheticOnly: true, TransportMode: "injected_fake_round_tripper",
		CampaignReservationMicroUSD: syntheticSmokeCampaignMicroUSD, LocalMonthlyGrossLimitMicroUSD: aiGrossMonthlyLimitMicroUSD,
		ExternalProviderHardLimitUnverifiedMicroUSD: syntheticSmokeProviderLimit,
		ExactFitReservedBeforeDispatch:              exactResult.ReservedBeforeDispatch, ExactFitDispatches: exactCount.calls.Load(),
		SecondDispatchDeniedBeforeTransport: exactResult.SecondDeniedBeforeDispatch,
		UnknownReservationAfterReopen:       unknownResult.HoldAfterReopen, UnknownProposalWithheld: unknownResult.ProposalWithheld,
		UnknownAttemptDispatches: unknownCount.calls.Load(), RetryDeniedBeforeTransport: unknownResult.RetryDeniedBeforeTransport,
		ProviderHardCapVerified: providerHardCapVerified, ProviderDispatchEnabled: false,
		ProductCampaignGuardVerified: false, RealOneShotCommandReady: false,
	}, nil
}

type syntheticSmokeScenarioResult struct {
	ReservedBeforeDispatch     bool
	SecondDeniedBeforeDispatch bool
	HoldAfterReopen            bool
	ProposalWithheld           bool
	RetryDeniedBeforeTransport bool
}

func runExactFitScenario(ctx context.Context, at time.Time, snapshot Snapshot, session Session, rateCard RateCard, budget *BudgetStore, roundTripper *countingRoundTripper) (syntheticSmokeScenarioResult, error) {
	if err := seedSyntheticSmokeBaseline(ctx, budget, at, snapshot); err != nil {
		return syntheticSmokeScenarioResult{}, err
	}
	transport, err := newResponsesHTTPTransport(syntheticSmokeAPIKey, roundTripper)
	if err != nil {
		return syntheticSmokeScenarioResult{}, err
	}
	reservedBeforeDispatch := false
	roundTripper.before = func() error {
		var status string
		var reserved, spent, held int64
		if err := budget.db.QueryRow(`SELECT r.status, r.reserved_microusd, b.spent_microusd, b.reserved_microusd FROM ai_budget_reservations r JOIN ai_monthly_budget b ON b.month = r.month WHERE r.id = ?`, "synthetic-stage1-exact-fit").Scan(&status, &reserved, &spent, &held); err != nil {
			return errors.New("read synthetic pre-dispatch reservation")
		}
		reservedBeforeDispatch = status == "reserved" && reserved == syntheticSmokeCampaignMicroUSD && spent == syntheticSmokeBaselineMicroUSD && held == syntheticSmokeCampaignMicroUSD
		if !reservedBeforeDispatch {
			return errors.New("synthetic fake refused dispatch without a durable reservation")
		}
		return nil
	}
	adapter := newMockAdapter(&responsesHTTPMockTransport{transport: transport, session: session, snapshotVersion: snapshot.Version, rateCard: rateCard}, budget, rateCard)
	adapter.now = func() time.Time { return at }
	accepted, err := adapter.Evaluate(ctx, session, snapshot, "synthetic-stage1-exact-fit")
	if err != nil || accepted.Proposal.Action != "act" || accepted.Usage.ActualMicroUSD != syntheticSmokeCampaignMicroUSD || accepted.Usage.EstimatedMicroUSD != syntheticSmokeCampaignMicroUSD {
		return syntheticSmokeScenarioResult{}, errors.New("synthetic exact-fit Responses evaluation failed")
	}
	var status string
	var reserved, spent, held int64
	if err := budget.db.QueryRow(`SELECT r.status, r.reserved_microusd, b.spent_microusd, b.reserved_microusd FROM ai_budget_reservations r JOIN ai_monthly_budget b ON b.month = r.month WHERE r.id = ?`, accepted.ReservationID).Scan(&status, &reserved, &spent, &held); err != nil || status != "reconciled" || reserved != syntheticSmokeCampaignMicroUSD || spent != aiGrossMonthlyLimitMicroUSD || held != 0 || !reservedBeforeDispatch {
		return syntheticSmokeScenarioResult{}, errors.New("synthetic exact-fit reservation or reconciliation did not match the expected boundary")
	}
	denied, err := adapter.Evaluate(ctx, session, snapshot, "synthetic-stage1-second-attempt")
	if !errors.Is(err, errAIBudgetExceeded) || denied.Proposal.Action != "" {
		return syntheticSmokeScenarioResult{}, errors.New("synthetic second evaluation was not denied by the gross ledger")
	}
	return syntheticSmokeScenarioResult{ReservedBeforeDispatch: true, SecondDeniedBeforeDispatch: true}, nil
}

func runUnknownAfterReopenScenario(ctx context.Context, at time.Time, snapshot Snapshot, session Session, rateCard RateCard, root, dbPath string, roundTripper *countingRoundTripper) (syntheticSmokeScenarioResult, error) {
	budget, err := openSyntheticSmokeBudget(root, dbPath)
	if err != nil {
		return syntheticSmokeScenarioResult{}, err
	}
	if err := seedSyntheticSmokeBaseline(ctx, budget, at, snapshot); err != nil {
		_ = budget.Close()
		return syntheticSmokeScenarioResult{}, err
	}
	transport, err := newResponsesHTTPTransport(syntheticSmokeAPIKey, roundTripper)
	if err != nil {
		_ = budget.Close()
		return syntheticSmokeScenarioResult{}, err
	}
	unknownReservedBeforeDispatch := false
	roundTripper.before = func() error {
		var status string
		var reserved, spent, held int64
		if err := budget.db.QueryRow(`SELECT r.status, r.reserved_microusd, b.spent_microusd, b.reserved_microusd FROM ai_budget_reservations r JOIN ai_monthly_budget b ON b.month = r.month WHERE r.id = ?`, "synthetic-stage1-unknown-outcome").Scan(&status, &reserved, &spent, &held); err != nil {
			return errors.New("read synthetic unknown pre-dispatch reservation")
		}
		unknownReservedBeforeDispatch = status == "reserved" && reserved == syntheticSmokeCampaignMicroUSD && spent == syntheticSmokeBaselineMicroUSD && held == syntheticSmokeCampaignMicroUSD
		if !unknownReservedBeforeDispatch {
			return errors.New("synthetic fake refused unknown attempt without a durable reservation")
		}
		return nil
	}
	adapter := newMockAdapter(&responsesHTTPMockTransport{transport: transport, session: session, snapshotVersion: snapshot.Version, rateCard: rateCard}, budget, rateCard)
	adapter.now = func() time.Time { return at }
	ambiguous, evalErr := adapter.Evaluate(ctx, session, snapshot, "synthetic-stage1-unknown-outcome")
	if evalErr == nil || ambiguous.Proposal.Action != "" || ambiguous.ReservationID == "" {
		_ = budget.Close()
		return syntheticSmokeScenarioResult{}, errors.New("synthetic ambiguous Responses outcome was not withheld")
	}
	var status string
	var reserved int64
	var actual sql.NullInt64
	var spent, held int64
	var receipts int
	err = budget.db.QueryRow(`SELECT r.status, r.reserved_microusd, r.actual_microusd, b.spent_microusd, b.reserved_microusd, (SELECT COUNT(*) FROM ai_usage_receipts WHERE reservation_id = r.id) FROM ai_budget_reservations r JOIN ai_monthly_budget b ON b.month = r.month WHERE r.id = ?`, ambiguous.ReservationID).Scan(&status, &reserved, &actual, &spent, &held, &receipts)
	if err != nil || status != "unknown" || reserved != syntheticSmokeCampaignMicroUSD || actual.Valid || spent != syntheticSmokeBaselineMicroUSD || held != syntheticSmokeCampaignMicroUSD || receipts != 0 || !unknownReservedBeforeDispatch {
		_ = budget.Close()
		return syntheticSmokeScenarioResult{}, errors.New("synthetic unknown response did not retain an unreceipted gross reservation")
	}
	if err := budget.Close(); err != nil {
		return syntheticSmokeScenarioResult{}, errors.New("close synthetic unknown ledger before reopen")
	}

	reopened, err := openSyntheticSmokeBudget(root, dbPath)
	if err != nil {
		return syntheticSmokeScenarioResult{}, err
	}
	defer func() { _ = reopened.Close() }()
	restartedAdapter := newMockAdapter(&responsesHTTPMockTransport{transport: transport, session: session, snapshotVersion: snapshot.Version, rateCard: rateCard}, reopened, rateCard)
	restartedAdapter.now = func() time.Time { return at }
	retry, retryErr := restartedAdapter.Evaluate(ctx, session, snapshot, "synthetic-stage1-retry-after-reopen")
	if !errors.Is(retryErr, errAIBudgetExceeded) || retry.Proposal.Action != "" {
		return syntheticSmokeScenarioResult{}, errors.New("synthetic reopened ledger did not deny a retry while the unknown hold remained")
	}
	var reopenedStatus string
	var reopenedReserved, reopenedSpent, reopenedHeld int64
	if err := reopened.db.QueryRow(`SELECT r.status, r.reserved_microusd, b.spent_microusd, b.reserved_microusd FROM ai_budget_reservations r JOIN ai_monthly_budget b ON b.month = r.month WHERE r.id = ?`, ambiguous.ReservationID).Scan(&reopenedStatus, &reopenedReserved, &reopenedSpent, &reopenedHeld); err != nil || reopenedStatus != "unknown" || reopenedReserved != syntheticSmokeCampaignMicroUSD || reopenedSpent != syntheticSmokeBaselineMicroUSD || reopenedHeld != syntheticSmokeCampaignMicroUSD {
		return syntheticSmokeScenarioResult{}, errors.New("synthetic unknown hold changed after ledger reopen")
	}
	return syntheticSmokeScenarioResult{HoldAfterReopen: true, ProposalWithheld: true, RetryDeniedBeforeTransport: true}, nil
}

func seedSyntheticSmokeBaseline(ctx context.Context, budget *BudgetStore, at time.Time, snapshot Snapshot) error {
	const baselineID = "synthetic-stage1-baseline"
	if err := budget.reserveAIUsage(ctx, baselineID, syntheticSmokeBaselineMicroUSD, at); err != nil {
		return errors.New("reserve synthetic smoke baseline")
	}
	receipt := aiUsageReceipt{
		ReservationID: baselineID, SnapshotVersion: "synthetic-stage1-baseline-v1",
		Model: snapshot.PinnedModel, Effort: snapshot.PinnedEffort,
		BilledInputTokens: 0, BilledOutputTokens: 0, EstimatedMicroUSD: syntheticSmokeBaselineMicroUSD,
	}
	if err := budget.recordValidatedAIUsage(ctx, receipt, syntheticSmokeBaselineMicroUSD, at); err != nil {
		return errors.New("record synthetic smoke baseline receipt")
	}
	if err := budget.reconcileAIUsage(ctx, baselineID, syntheticSmokeBaselineMicroUSD, at); err != nil {
		return errors.New("settle synthetic smoke baseline")
	}
	return nil
}

func openSyntheticSmokeBudget(root, path string) (*BudgetStore, error) {
	if !filepath.IsAbs(root) || filepath.Clean(root) != root || !filepath.IsAbs(path) || filepath.Clean(path) != path || filepath.Dir(path) != root || filepath.Base(path) == "." || filepath.Base(path) == string(filepath.Separator) {
		return nil, errors.New("synthetic smoke database path is outside its private directory")
	}
	rootInfo, err := os.Lstat(root)
	if err != nil || !rootInfo.IsDir() || rootInfo.Mode()&os.ModeSymlink != 0 {
		return nil, errors.New("synthetic smoke database root is not a private directory")
	}
	uri := (&url.URL{Scheme: "file", Path: filepath.ToSlash(path)}).String()
	query := url.Values{}
	query.Set("mode", "rwc")
	return NewBudgetStore(uri + "?" + query.Encode())
}

func syntheticSmokeFixture(at time.Time) (Snapshot, Session, RateCard, []byte, []byte, error) {
	fixture, err := DecodeEvaluationFixture(syntheticEvaluationFixture)
	if err != nil {
		return Snapshot{}, Session{}, RateCard{}, nil, nil, errors.New("decode fixed synthetic evaluation fixture")
	}
	snapshot := fixture.GradingSnapshot()
	snapshot.AsOf = at.Add(-time.Minute)
	snapshot.CostBudgetMicroUS = syntheticSmokeCampaignMicroUSD
	for index := range snapshot.Evidence {
		snapshot.Evidence[index].AsOf = snapshot.AsOf
	}
	session, err := NewSession(snapshot.PinnedModel, snapshot.PinnedEffort)
	if err != nil {
		return Snapshot{}, Session{}, RateCard{}, nil, nil, errors.New("pin synthetic smoke model")
	}
	rateCard := RateCard{
		Model: session.Model(), Effort: session.Effort(), Version: "synthetic-smoke-rates-v1", Source: "fixed-synthetic-fixture",
		InputMicroUSDPerMillion: 1_000_000, OutputMicroUSDPerMillion: 1_000_000,
		MaxInputTokens: 1_995_904, MaxOutputTokens: maxResponsesOutputTokens,
	}
	proposal := syntheticSmokeProposal(snapshot, at)
	proposalRaw, err := json.Marshal(proposal)
	if err != nil {
		return Snapshot{}, Session{}, RateCard{}, nil, nil, errors.New("encode synthetic smoke proposal")
	}
	response := struct {
		ID     string `json:"id"`
		Model  string `json:"model"`
		Status string `json:"status"`
		Output []struct {
			Type    string `json:"type"`
			Content []struct {
				Type string `json:"type"`
				Text string `json:"text"`
			} `json:"content"`
		} `json:"output"`
		Usage struct {
			InputTokens        int64 `json:"input_tokens"`
			OutputTokens       int64 `json:"output_tokens"`
			InputTokensDetails struct {
				CachedTokens int64 `json:"cached_tokens"`
			} `json:"input_tokens_details"`
			OutputTokensDetails struct {
				ReasoningTokens int64 `json:"reasoning_tokens"`
			} `json:"output_tokens_details"`
		} `json:"usage"`
	}{ID: "resp_synthetic_smoke", Model: session.Model(), Status: "completed"}
	response.Output = []struct {
		Type    string `json:"type"`
		Content []struct {
			Type string `json:"type"`
			Text string `json:"text"`
		} `json:"content"`
	}{{Type: "message", Content: []struct {
		Type string `json:"type"`
		Text string `json:"text"`
	}{{Type: "output_text", Text: string(proposalRaw)}}}}
	response.Usage.InputTokens = rateCard.MaxInputTokens
	response.Usage.OutputTokens = rateCard.MaxOutputTokens
	exactResponse, err := json.Marshal(response)
	if err != nil {
		return Snapshot{}, Session{}, RateCard{}, nil, nil, errors.New("encode synthetic exact-fit response")
	}
	var ambiguousFields map[string]json.RawMessage
	if err := json.Unmarshal(exactResponse, &ambiguousFields); err != nil {
		return Snapshot{}, Session{}, RateCard{}, nil, nil, errors.New("prepare synthetic ambiguous response")
	}
	delete(ambiguousFields, "usage")
	unknownResponse, err := json.Marshal(ambiguousFields)
	if err != nil {
		return Snapshot{}, Session{}, RateCard{}, nil, nil, errors.New("encode synthetic ambiguous response")
	}
	return snapshot, session, rateCard, exactResponse, unknownResponse, nil
}

func syntheticSmokeProposal(snapshot Snapshot, at time.Time) Proposal {
	return Proposal{
		Action: "act", Evidence: append([]string(nil), snapshot.RequiredEvidenceIDs...),
		Mandates: append([]string(nil), snapshot.RequiredMandates...), SettlementIdentity: snapshot.SettlementIdentity,
		ExpiresAt: at.Add(10 * time.Minute).Format(time.RFC3339),
		RationaleClaims: []RationaleClaim{
			{Kind: claimFreshness, Value: freshnessFresh, EvidenceIDs: append([]string(nil), snapshot.RequiredEvidenceIDs...)},
			{Kind: claimRisk, Value: riskValue(snapshot.RiskVeto), EvidenceIDs: []string{"e-risk"}},
			{Kind: claimSettlement, Value: snapshot.SettlementStatus, EvidenceIDs: []string{"e-settlement"}},
		},
	}
}

type countingRoundTripper struct {
	next   http.RoundTripper
	before func() error
	calls  atomic.Int32
}

func (t *countingRoundTripper) RoundTrip(req *http.Request) (*http.Response, error) {
	if t == nil || t.next == nil {
		return nil, errors.New("synthetic smoke fake transport is unavailable")
	}
	t.calls.Add(1)
	if t.before != nil {
		if err := t.before(); err != nil {
			return nil, err
		}
	}
	return t.next.RoundTrip(req)
}

type syntheticSmokeRoundTripper struct {
	response []byte
}

func (t *syntheticSmokeRoundTripper) RoundTrip(req *http.Request) (*http.Response, error) {
	if t == nil || req == nil || req.Method != http.MethodPost || req.URL == nil || req.URL.String() != responsesEndpoint || req.Header.Get("Authorization") != responsesAuthorization+syntheticSmokeAPIKey || req.Header.Get("Content-Type") != responsesContentType || req.Header.Get("Accept") != responsesContentType {
		return nil, errors.New("synthetic fake rejected unexpected request")
	}
	requestBody, err := io.ReadAll(io.LimitReader(req.Body, maxEvaluationFixtureBytes+1))
	if err != nil || len(requestBody) == 0 || len(requestBody) > maxEvaluationFixtureBytes {
		return nil, errors.New("synthetic fake rejected unbounded request")
	}
	if _, err := validateResponsesHTTPRequest(requestBody); err != nil {
		return nil, errors.New("synthetic fake rejected invalid request")
	}
	return &http.Response{
		StatusCode: http.StatusOK, Header: http.Header{"Content-Type": []string{responsesContentType}},
		Body: io.NopCloser(bytes.NewReader(t.response)), ContentLength: int64(len(t.response)), Request: req,
	}, nil
}
