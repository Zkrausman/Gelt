package broker

import (
	"context"
	"strings"
	"testing"
)

// Real ReadChain through the retained fixed-host local TLS httptest harness.
// The explicit selection used by the CLI must never accept a path or a default.
func TestOptionsLookupFixedSelectionAndBoundedReport(t *testing.T) {
	reader, attempts := optionsFixture(t, []optionFixtureStep{
		chainStep("", chainPage(optionTestCall, optionTestSnapshot, `"private-fixture-cursor"`)),
		chainStep("private-fixture-cursor", chainPage(optionTestPut, `{}`, "null")),
	})
	if ValidateOptionsChainSelection(optionTestRoot, optionTestDate, "indicative") != nil {
		t.Fatal("valid selection rejected")
	}
	if ValidateOptionsChainSelection("AAPL/PRIVATE", optionTestDate, "indicative") == nil || ValidateOptionsChainSelection(optionTestRoot, optionTestDate, "") == nil {
		t.Fatal("invalid selection accepted")
	}
	got, err := reader.ReadChain(context.Background(), optionTestKey, optionTestSecret, optionTestRoot, optionTestDate, "indicative")
	if err != nil || attempts.Load() != 2 || got.Pages != 2 || got.Records != 2 {
		t.Fatalf("synthetic TLS chain: %v", err)
	}
	for _, secret := range []string{optionTestKey, optionTestSecret, "private-fixture-cursor"} {
		if strings.Contains(got.Text, secret) {
			t.Fatal("private value reached display")
		}
	}
	if !strings.Contains(got.Text, "quote=N/A") || !strings.Contains(got.Text, "quote bid=0 ask=0.25") {
		t.Fatal("missing or recorded values changed")
	}
}
