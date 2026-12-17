package broker

import (
	"context"
	"encoding/json"
	"net/http"
	"time"
)

// CryptoShadowGuard can further restrict the fixed GETs. The application
// checks the approval window, lockout and approved account baseline.
type CryptoShadowGuard struct {
	Now    func() time.Time
	Check  func() error
	Accept func(PaperAccountSnapshot) bool
}

type shadowGET struct {
	next  http.RoundTripper
	check func() error
}

func (t shadowGET) RoundTrip(req *http.Request) (*http.Response, error) {
	if req.Method != http.MethodGet || t.next == nil || t.check == nil || t.check() != nil || req.Context().Err() != nil {
		return nil, ErrPaperAccountUnavailable
	}
	return t.next.RoundTrip(req)
}

func (g CryptoShadowGuard) wrap(client *http.Client) *http.Client {
	guarded := *client
	guarded.Transport = shadowGET{client.Transport, g.Check}
	return &guarded
}

// ReadCryptoBars checks authorization immediately before each public GET,
// including a subsequent page. The reader never receives credentials.
func (g CryptoShadowGuard) ReadCryptoBars(ctx context.Context, pair string, count int) (CryptoWindow, error) {
	// Use the same checked UTC clock at bar start, GET, receipt and completion.
	if g.Now == nil || g.Check == nil {
		return CryptoWindow{}, ErrOptionsReadConfig
	}
	r := observationReader{client: g.wrap(newAlpacaReadOnlyHTTPClient()), now: g.Now}
	return r.cryptoBars(ctx, pair, count)
}

// ReadFlatCryptoAccount requires positive evidence of an empty account.
// A single open order of any class disqualifies it. Never use the option
// adapter's asset filter, parse fractional positions as integers or trade.
func (r *PaperAccountReader) ReadFlatCryptoAccount(ctx context.Context, keyID, secret string, guard CryptoShadowGuard) (PaperAccountSnapshot, error) {
	if r == nil || r.client == nil || guard.Check == nil || guard.Accept == nil {
		return PaperAccountSnapshot{}, ErrPaperAccountConfig
	}
	reader := *r
	reader.client = guard.wrap(r.client)
	body, err := reader.readPaperGET(ctx, keyID, secret, "/v2/account")
	if err != nil {
		return PaperAccountSnapshot{}, err
	}
	account, err := decodeAccountFields(body, false)
	if err != nil {
		return PaperAccountSnapshot{}, err
	}
	// Do not let a later orders/positions outage obscure a contradiction
	// that must latch a halt on this account read.
	if !guard.Accept(account) {
		return PaperAccountSnapshot{}, ErrPaperAccountNotFlat
	}
	for _, path := range []string{"/v2/orders?status=open&limit=1", "/v2/positions"} {
		body, err = reader.readPaperGET(ctx, keyID, secret, path)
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
