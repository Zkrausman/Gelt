//go:build legacy_parked

package aistage1

import (
	"bytes"
	"context"
	"crypto/sha256"
	"crypto/tls"
	"io"
	"mime"
	"net"
	"net/http"
	"strings"
	"time"
)

const (
	endpoint         = "https://api.openai.com/v1/responses"
	exchangeTimeout  = 30 * time.Second
	maxResponseBytes = 64 * 1024
)

// Each approved invocation gets a fresh direct HTTP/1.1 connection. Disable
// reuse, HTTP/2 retry paths, replayable bodies, automatic decompression,
// redirects, environment proxies and alternate destinations.
func directTransport() http.RoundTripper {
	protocols := new(http.Protocols)
	protocols.SetHTTP1(true)
	return &http.Transport{
		Protocols:              protocols,
		DisableKeepAlives:      true,
		DisableCompression:     true,
		DialContext:            (&net.Dialer{Timeout: 8 * time.Second}).DialContext,
		TLSClientConfig:        &tls.Config{MinVersion: tls.VersionTLS12},
		TLSHandshakeTimeout:    8 * time.Second,
		ResponseHeaderTimeout:  20 * time.Second,
		MaxResponseHeaderBytes: 32 * 1024,
	}
}

func prepareRequest(ctx context.Context, a approval, body []byte, credential string) (*http.Request, error) {
	if err := a.verify(body); err != nil {
		return nil, err
	}
	if credential == "" || strings.IndexFunc(credential, func(r rune) bool { return r < 33 || r > 126 }) >= 0 ||
		sha256.Sum256([]byte(credential)) != a.keySHA256 {
		return nil, errDenied
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(body))
	if err != nil {
		return nil, errDenied
	}
	req.GetBody = nil
	req.Header.Set("Authorization", "Bearer "+credential)
	req.Header.Set("OpenAI-Project", a.project)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	return req, nil
}

// Preserve a complete bounded body on rejection for overrun accounting.
// The caller may never accept a rejected exchange as a settlement receipt.
func exchange(rt http.RoundTripper, req *http.Request) ([]byte, error) {
	resp, err := rt.RoundTrip(req)
	if err != nil || resp == nil || resp.Body == nil {
		if resp != nil && resp.Body != nil {
			_ = resp.Body.Close()
		}
		return nil, errPending
	}
	// A 101 body may be an upgraded connection outside the normal
	// HTTP read deadline. Never read or negotiate that protocol.
	if resp.StatusCode == http.StatusSwitchingProtocols || resp.ContentLength > maxResponseBytes {
		_ = resp.Body.Close()
		return nil, errPending
	}
	raw, readErr := io.ReadAll(io.LimitReader(resp.Body, maxResponseBytes+1))
	closeErr := resp.Body.Close()
	if readErr != nil || len(raw) == 0 || len(raw) > maxResponseBytes {
		return nil, errPending
	}
	media, _, mediaErr := mime.ParseMediaType(resp.Header.Get("Content-Type"))
	if closeErr != nil || resp.StatusCode != http.StatusOK || mediaErr != nil ||
		media != "application/json" || len(resp.Header.Values("Content-Type")) != 1 ||
		len(resp.Header.Values("Content-Encoding")) != 0 || len(resp.Trailer.Values("Content-Encoding")) != 0 ||
		resp.Uncompressed || req.Context().Err() != nil {
		return raw, errPending
	}
	return raw, nil
}

func validIdentifier(id, prefix string) bool {
	if !strings.HasPrefix(id, prefix) || len(id) <= len(prefix) || len(id) > 128 {
		return false
	}
	for _, c := range id[len(prefix):] {
		letterOrDigit := c >= '0' && c <= '9' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z'
		if !letterOrDigit && c != '-' && c != '_' {
			return false
		}
	}
	return true
}
