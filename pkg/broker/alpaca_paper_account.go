package broker

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net"
	"net/http"
	"regexp"
	"time"
	"unicode/utf8"

	"gelt/pkg/config"
)

var (
	ErrPaperAccountConfig      = errors.New("invalid paper account reader configuration")
	ErrPaperAccountUnavailable = errors.New("paper account read unavailable")
	ErrPaperAccountResponse    = errors.New("invalid paper account response")
	ErrPaperAccountNotFlat     = errors.New("paper account has open exposure")
)

const paperAccountBodyLimit = 64 * 1024

// PaperAccountSnapshot is a limited account observation. Monetary values are
// exact strings, not floats. Neither status nor flags are execution authority.
type PaperAccountSnapshot struct {
	ID                   string
	Status               string
	Currency             string
	Cash                 string
	Equity               string
	BuyingPower          string
	OptionsApprovedLevel int
	AccountBlocked       bool
	TradingBlocked       bool
}

// PaperAccountReader is read-only and does not retain credentials,
// read environment variables, or register a broker or telemetry integration.
type PaperAccountReader struct {
	baseURL string
	client  *http.Client
}

// NewPaperAccountReader validates the paper endpoint without network I/O.
// Caller-supplied credentials are accepted only by the explicit read method.
func NewPaperAccountReader(rawBaseURL string) (*PaperAccountReader, error) {
	baseURL, err := config.NormalizePaperAlpacaBaseURL(rawBaseURL)
	if err != nil {
		return nil, ErrPaperAccountConfig
	}
	return &PaperAccountReader{baseURL: baseURL, client: newAlpacaReadOnlyHTTPClient()}, nil
}

// newAlpacaReadOnlyHTTPClient is shared by named, read-only endpoint readers.
func newAlpacaReadOnlyHTTPClient() *http.Client {
	// Do not inherit a mutable default client or environment proxy. A fresh
	// connection also prevents automatic replay on a stale reused connection.
	transport := &http.Transport{
		DialContext:            (&net.Dialer{Timeout: 5 * time.Second}).DialContext,
		TLSClientConfig:        &tls.Config{MinVersion: tls.VersionTLS12},
		TLSHandshakeTimeout:    5 * time.Second,
		ResponseHeaderTimeout:  5 * time.Second,
		MaxResponseHeaderBytes: 64 * 1024,
		DisableKeepAlives:      true,
		DisableCompression:     true,
	}
	return &http.Client{
		Transport: transport,
		Timeout:   10 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return ErrPaperAccountUnavailable
		},
	}
}

func validPaperHeader(value string) bool {
	if len(value) == 0 || len(value) > 256 {
		return false
	}
	for i := 0; i < len(value); i++ {
		if value[i] < 0x21 || value[i] > 0x7e {
			return false
		}
	}
	return true
}

// ReadAccount makes exactly the named account read, never an order request.
// It returns no raw body or error text from the provider or transport.
func (r *PaperAccountReader) ReadAccount(ctx context.Context, keyID, secret string) (PaperAccountSnapshot, error) {
	body, err := r.readPaperGET(ctx, keyID, secret, "/v2/account")
	if err != nil {
		return PaperAccountSnapshot{}, err
	}
	return decodePaperAccount(body)
}

// ReadFlatCryptoAccount requires positive evidence of an empty account.
// A single open order of any class disqualifies it. Never use the option
// adapter's asset filter, parse fractional positions as integers or trade.
func (r *PaperAccountReader) ReadFlatCryptoAccount(ctx context.Context, keyID, secret string) (PaperAccountSnapshot, error) {
	body, err := r.readPaperGET(ctx, keyID, secret, "/v2/account")
	if err != nil {
		return PaperAccountSnapshot{}, err
	}
	account, err := decodeAccountFields(body, false)
	if err != nil {
		return PaperAccountSnapshot{}, err
	}
	for _, path := range []string{"/v2/orders?status=open&limit=1", "/v2/positions"} {
		body, err = r.readPaperGET(ctx, keyID, secret, path)
		if err != nil {
			return PaperAccountSnapshot{}, err
		}
		var entries []json.RawMessage
		if json.Unmarshal(body, &entries) != nil || entries == nil {
			return PaperAccountSnapshot{}, ErrPaperAccountResponse
		}
		if len(entries) != 0 {
			return PaperAccountSnapshot{}, ErrPaperAccountNotFlat
		}
	}
	return account, nil
}

func (r *PaperAccountReader) readPaperGET(ctx context.Context, keyID, secret, path string) ([]byte, error) {
	if r == nil || r.client == nil || ctx == nil || !validPaperHeader(keyID) || !validPaperHeader(secret) {
		return nil, ErrPaperAccountConfig
	}
	if baseURL, err := config.NormalizePaperAlpacaBaseURL(r.baseURL); err != nil || baseURL != r.baseURL {
		return nil, ErrPaperAccountConfig
	}
	if ctx.Err() != nil {
		return nil, ErrPaperAccountUnavailable
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, r.baseURL+path, nil)
	if err != nil {
		return nil, ErrPaperAccountConfig
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("APCA-API-KEY-ID", keyID)
	req.Header.Set("APCA-API-SECRET-KEY", secret)
	resp, err := r.client.Do(req)
	if err != nil {
		return nil, ErrPaperAccountUnavailable
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, ErrPaperAccountUnavailable
	}
	mediaType, _, err := mime.ParseMediaType(resp.Header.Get("Content-Type"))
	encoding := resp.Header.Values("Content-Encoding")
	if err != nil || mediaType != "application/json" || len(resp.Header.Values("Content-Type")) != 1 ||
		(len(encoding) != 0 && (len(encoding) != 1 || encoding[0] != "identity")) || resp.ContentLength > paperAccountBodyLimit {
		return nil, ErrPaperAccountResponse
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, paperAccountBodyLimit+1))
	if err != nil {
		return nil, ErrPaperAccountUnavailable
	}
	if len(body) > paperAccountBodyLimit {
		return nil, ErrPaperAccountResponse
	}
	return body, nil
}

var (
	paperAccountID = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)
	paperMoney     = regexp.MustCompile(`^-?(0|[1-9][0-9]*)(\.[0-9]+)?$`)
)

func knownPaperAccountStatus(value string) bool {
	switch value {
	case "INACTIVE", "PAPER_ONLY", "ONBOARDING", "SUBMISSION_FAILED", "SUBMITTED",
		"ACCOUNT_UPDATED", "APPROVAL_PENDING", "ACTIVE", "REJECTED", "ACCOUNT_CLOSED",
		"APPROVED", "ACCOUNT_CLOSED_PENDING", "ACTION_REQUIRED", "LIMITED":
		return true
	default:
		return false
	}
}

// Decode exact named top-level fields; reject duplicate names, null/missing
// required values, trailing data and unbounded or ambiguous decimal syntax.
// Unknown fields are not exposed and may evolve independently.
func decodePaperAccount(body []byte) (PaperAccountSnapshot, error) {
	return decodeAccountFields(body, true)
}

func decodeAccountFields(body []byte, requireOptions bool) (PaperAccountSnapshot, error) {
	if !utf8.Valid(body) || !json.Valid(body) {
		return PaperAccountSnapshot{}, ErrPaperAccountResponse
	}
	d := json.NewDecoder(bytes.NewReader(body))
	start, err := d.Token()
	if err != nil || start != json.Delim('{') {
		return PaperAccountSnapshot{}, ErrPaperAccountResponse
	}
	fields := make(map[string]json.RawMessage)
	for d.More() {
		token, err := d.Token()
		name, ok := token.(string)
		if err != nil || !ok {
			return PaperAccountSnapshot{}, ErrPaperAccountResponse
		}
		if _, exists := fields[name]; exists {
			return PaperAccountSnapshot{}, ErrPaperAccountResponse
		}
		var value json.RawMessage
		if err := d.Decode(&value); err != nil {
			return PaperAccountSnapshot{}, ErrPaperAccountResponse
		}
		fields[name] = value
	}
	end, err := d.Token()
	if err != nil || end != json.Delim('}') {
		return PaperAccountSnapshot{}, ErrPaperAccountResponse
	}
	stringField := func(name string) (string, bool) {
		var value *string
		if err := json.Unmarshal(fields[name], &value); err != nil || value == nil {
			return "", false
		}
		return *value, true
	}
	boolField := func(name string) (bool, bool) {
		var value *bool
		if err := json.Unmarshal(fields[name], &value); err != nil || value == nil {
			return false, false
		}
		return *value, true
	}
	var s PaperAccountSnapshot
	var ok bool
	if s.ID, ok = stringField("id"); !ok || !paperAccountID.MatchString(s.ID) || s.ID == "00000000-0000-0000-0000-000000000000" {
		return PaperAccountSnapshot{}, ErrPaperAccountResponse
	}
	if s.Status, ok = stringField("status"); !ok || !knownPaperAccountStatus(s.Status) {
		return PaperAccountSnapshot{}, ErrPaperAccountResponse
	}
	if s.Currency, ok = stringField("currency"); !ok || s.Currency != "USD" {
		return PaperAccountSnapshot{}, ErrPaperAccountResponse
	}
	for _, field := range []struct {
		name   string
		target *string
	}{{"cash", &s.Cash}, {"equity", &s.Equity}, {"buying_power", &s.BuyingPower}} {
		if *field.target, ok = stringField(field.name); !ok || len(*field.target) > 48 || !paperMoney.MatchString(*field.target) {
			return PaperAccountSnapshot{}, ErrPaperAccountResponse
		}
	}
	if s.AccountBlocked, ok = boolField("account_blocked"); !ok {
		return PaperAccountSnapshot{}, ErrPaperAccountResponse
	}
	if s.TradingBlocked, ok = boolField("trading_blocked"); !ok {
		return PaperAccountSnapshot{}, ErrPaperAccountResponse
	}
	if !requireOptions {
		return s, nil
	}
	var optionsLevel *int
	if err := json.Unmarshal(fields["options_approved_level"], &optionsLevel); err != nil || optionsLevel == nil || *optionsLevel < 0 || *optionsLevel > 3 {
		return PaperAccountSnapshot{}, ErrPaperAccountResponse
	}
	s.OptionsApprovedLevel = *optionsLevel
	return s, nil
}
