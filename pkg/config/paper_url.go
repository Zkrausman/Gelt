package config

import "errors"

const paperAlpacaBaseURL = "https://paper-api.alpaca.markets"

// NormalizePaperAlpacaBaseURL validates a paper-only endpoint and returns its
// canonical, unversioned base URL. It performs no environment or network I/O.
func NormalizePaperAlpacaBaseURL(raw string) (string, error) {
	// An exact allowlist also rejects ambiguous authorities, ports, userinfo,
	// escaped paths, query strings, fragments, whitespace, and lookalike hosts.
	switch raw {
	case paperAlpacaBaseURL, paperAlpacaBaseURL + "/", paperAlpacaBaseURL + "/v2", paperAlpacaBaseURL + "/v2/":
		return paperAlpacaBaseURL, nil
	default:
		// Never echo potentially sensitive configuration input.
		return "", errors.New("invalid paper Alpaca base URL: expected https://paper-api.alpaca.markets with optional /v2")
	}
}
