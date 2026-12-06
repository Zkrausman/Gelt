package config

import "testing"

// Paper endpoint syntax is a local validation fact, not proof of account mode
// or of an upstream MCP server's configuration.
func TestPaperURLRequiresExplicitEndpoint(t *testing.T) {
	const base = "https://paper-api.alpaca.markets"

	// Set only synthetic values in this test process. The pure validator must
	// not infer a missing argument from either configuration namespace.
	t.Setenv("APCA_API_BASE_URL", base)
	t.Setenv("ALPACA_PAPER_TRADE", "true")
	for _, raw := range []string{"", "true", "false", "paper", "all", "stock-data", "https://data.alpaca.markets"} {
		if got, err := NormalizePaperAlpacaBaseURL(raw); got != "" || err == nil {
			t.Fatalf("non-endpoint input unexpectedly accepted: %q", raw)
		}
	}

	// A contradictory synthetic declaration must not alter URL syntax
	// normalization. This is not a validation of the MCP declaration.
	t.Setenv("ALPACA_PAPER_TRADE", "false")
	if got, err := NormalizePaperAlpacaBaseURL(base); got != base || err != nil {
		t.Fatalf("explicit endpoint syntax unexpectedly rejected: %q, %v", got, err)
	}
}

func FuzzNormalizePaperAlpacaBaseURL(f *testing.F) {
	const canonical = "https://paper-api.alpaca.markets"
	allowed := map[string]bool{
		canonical: true, canonical + "/": true, canonical + "/v2": true, canonical + "/v2/": true,
	}
	for value := range allowed {
		f.Add(value)
	}
	for _, value := range []string{"", "true", canonical + "\x00", canonical + "/v2?mock=secret", "https://example.invalid"} {
		f.Add(value)
	}
	f.Fuzz(func(t *testing.T, raw string) {
		got, err := NormalizePaperAlpacaBaseURL(raw)
		if allowed[raw] {
			if err != nil || got != canonical {
				t.Fatal("allowlisted endpoint did not normalize")
			}
		} else if got != "" || err == nil || err.Error() != "invalid paper Alpaca base URL: expected https://paper-api.alpaca.markets with optional /v2" {
			t.Fatal("non-allowlisted input did not fail closed with a sanitized error")
		}
	})
}
