package config

import (
	"strings"
	"testing"
)

func TestNormalizePaperAlpacaBaseURL(t *testing.T) {
	const base = "https://paper-api.alpaca.markets"
	for _, suffix := range []string{"", "/", "/v2", "/v2/"} {
		t.Run("accept"+suffix, func(t *testing.T) {
			got, err := NormalizePaperAlpacaBaseURL(base + suffix)
			if err != nil || got != base {
				t.Fatalf("got %q, %v; want %q, nil", got, err, base)
			}
		})
	}
	rejected := []string{
		"", "http://paper-api.alpaca.markets", "https://api.alpaca.markets",
		base + ".example.invalid", "https://example.invalid@" + "paper-api.alpaca.markets",
		base + "@example.invalid", base + ":443", base + "/v20", base + "/v2/v2",
		base + "/%76%32", base + "/v2/../", base + "//v2",
		base + "?", base + "?token=synthetic-secret", base + "#", base + "#fragment",
		" " + base, base + "\n", "//paper-api.alpaca.markets",
		"https://PAPER-api.alpaca.markets", "https://paper-api.alpaca.markets.",
	}
	for _, raw := range rejected {
		t.Run(raw, func(t *testing.T) {
			got, err := NormalizePaperAlpacaBaseURL(raw)
			if got != "" || err == nil {
				t.Fatalf("got %q, %v; want empty result and error", got, err)
			}
			if strings.Contains(err.Error(), "synthetic-secret") {
				t.Fatal("error exposes configuration input")
			}
		})
	}
}
