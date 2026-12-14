package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"time"

	"gelt/internal/aismoke"
)

type fakeResponses struct {
	calls int
	body  []byte
}

func (f *fakeResponses) exchange(context.Context) ([]byte, error) {
	f.calls++
	return append([]byte(nil), f.body...), nil
}

type receipt struct {
	Scope                         string `json:"scope"`
	CampaignCapMicroUSD           int64  `json:"campaign_cap_microusd"`
	MonthlyCapMicroUSD            int64  `json:"monthly_cap_microusd"`
	SettledMicroUSD               int64  `json:"settled_microusd"`
	AcceptedFakeDispatches        int    `json:"accepted_fake_dispatches"`
	SecondAttemptDeniedBeforeCall bool   `json:"second_attempt_denied_before_call"`
	FakeCallsTotal                int    `json:"fake_calls_total"`
	ProposalReturned              bool   `json:"proposal_returned"`
	ProviderHardCapVerified       bool   `json:"provider_hard_cap_verified"`
}

func execute(stdout io.Writer, args []string) error {
	if len(args) != 0 {
		return errors.New("arguments are not supported")
	}
	dir, err := os.MkdirTemp("", "gelt-ai-smoke-")
	if err != nil {
		return errors.New("temporary ledger unavailable")
	}
	defer func() { _ = os.RemoveAll(dir) }()
	store, err := aismoke.OpenStore(filepath.Join(dir, "ledger.sqlite"))
	if err != nil {
		return errors.New("synthetic ledger unavailable")
	}
	defer func() { _ = store.Close() }()
	at := time.Date(2026, time.December, 14, 12, 0, 0, 0, time.UTC)
	fake := &fakeResponses{body: []byte(`{"status":"completed","usage":{"input_tokens":2000000,"output_tokens":0}}`)}
	outcome, err := aismoke.Run(context.Background(), store, "synthetic-boundary", aismoke.CampaignCapMicroUSD, at, fake.exchange)
	if err != nil || outcome.Disposition != aismoke.DispositionSettled || outcome.DispatchCount != 1 || outcome.ProposalReturned || fake.calls != 1 {
		return errors.New("synthetic campaign execution failed")
	}
	secondCalls := 0
	_, err = aismoke.Run(context.Background(), store, "synthetic-over-cap", 1, at, func(context.Context) ([]byte, error) {
		secondCalls++
		return nil, nil
	})
	if !errors.Is(err, aismoke.ErrCampaignCapExceeded) || secondCalls != 0 {
		return errors.New("campaign cap did not deny before fake dispatch")
	}
	snapshot, err := store.Snapshot(context.Background(), at)
	if err != nil || snapshot.CampaignSpentMicroUSD != aismoke.CampaignCapMicroUSD || snapshot.MonthlySpentMicroUSD != aismoke.CampaignCapMicroUSD ||
		snapshot.MonthlySpentMicroUSD >= aismoke.MonthlyCapMicroUSD || snapshot.MonthlyHeldMicroUSD != 0 || snapshot.CampaignHeldMicroUSD != 0 {
		return errors.New("synthetic campaign accounting mismatch")
	}
	result := receipt{
		Scope:                         "mock_only_synthetic",
		CampaignCapMicroUSD:           aismoke.CampaignCapMicroUSD,
		MonthlyCapMicroUSD:            aismoke.MonthlyCapMicroUSD,
		SettledMicroUSD:               snapshot.CampaignSpentMicroUSD,
		AcceptedFakeDispatches:        outcome.DispatchCount,
		SecondAttemptDeniedBeforeCall: true,
		FakeCallsTotal:                fake.calls + secondCalls,
		ProposalReturned:              outcome.ProposalReturned,
		ProviderHardCapVerified:       false,
	}
	if err := json.NewEncoder(stdout).Encode(result); err != nil {
		return errors.New("receipt write failed")
	}
	return nil
}

func run(stdout, stderr io.Writer, args []string) int {
	if err := execute(stdout, args); err != nil {
		_, _ = fmt.Fprintln(stderr, "synthetic smoke failed")
		return 1
	}
	return 0
}

func main() {
	if code := run(os.Stdout, os.Stderr, os.Args[1:]); code != 0 {
		os.Exit(code)
	}
}
