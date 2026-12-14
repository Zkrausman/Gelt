package main

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"
)

func TestSmokeCommandPrintsOnlySanitizedSyntheticReceipt(t *testing.T) {
	t.Setenv("OPENAI_API_KEY", "synthetic-secret-sentinel")
	t.Setenv("OPENAI_BASE_URL", "https://secret.invalid/key=synthetic-secret-sentinel")
	var stdout, stderr bytes.Buffer
	if code := run(&stdout, &stderr, nil); code != 0 {
		t.Fatalf("command exit=%d stderr=%q", code, stderr.String())
	}
	if stderr.Len() != 0 || strings.Count(stdout.String(), "\n") != 1 {
		t.Fatalf("stdout=%q stderr=%q", stdout.String(), stderr.String())
	}
	var result map[string]any
	if err := json.Unmarshal(bytes.TrimSpace(stdout.Bytes()), &result); err != nil {
		t.Fatalf("receipt is not JSON: %v", err)
	}
	if result["scope"] != "mock_only_synthetic" || result["campaign_cap_microusd"] != float64(2_000_000) ||
		result["monthly_cap_microusd"] != float64(90_000_000) || result["settled_microusd"] != float64(2_000_000) ||
		result["accepted_fake_dispatches"] != float64(1) || result["second_attempt_denied_before_call"] != true ||
		result["fake_calls_total"] != float64(1) || result["proposal_returned"] != false || result["provider_hard_cap_verified"] != false {
		t.Fatalf("unexpected receipt: %+v", result)
	}
	for _, forbidden := range []string{"input_tokens", "output_tokens", "completed", "api_key", "api.openai.com", "robinhood", "synthetic-secret-sentinel", "secret.invalid"} {
		if strings.Contains(strings.ToLower(stdout.String()), forbidden) {
			t.Fatalf("receipt contains forbidden detail %q", forbidden)
		}
	}
}

func TestSmokeCommandRejectsArgumentsWithoutEchoingThem(t *testing.T) {
	var stdout, stderr bytes.Buffer
	if code := run(&stdout, &stderr, []string{"--endpoint", "https://secret.invalid/key=sentinel"}); code == 0 {
		t.Fatal("unexpected successful command with arguments")
	}
	if stdout.Len() != 0 || stderr.String() != "synthetic smoke failed\n" || strings.Contains(stderr.String(), "sentinel") {
		t.Fatalf("stdout=%q stderr=%q", stdout.String(), stderr.String())
	}
}
