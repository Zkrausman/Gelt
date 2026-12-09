package broker

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"mime"
	"net/http"
	"regexp"
	"strconv"
	"unicode/utf8"

	"gelt/pkg/config"
)

const paperPositionsBodyLimit = 256 * 1024

var (
	paperPositionQuantity = regexp.MustCompile(`^-?(0|[1-9][0-9]*)$`)
	paperPositionAsset    = regexp.MustCompile(`^[a-z0-9_]{1,32}$`)
)

// PaperPosition is a validated Alpaca paper-account holding. M18 currently
// allows a new bounded option order only when this snapshot is empty; it does
// not estimate exposure from caller-supplied positions.
type PaperPosition struct {
	Symbol     string
	AssetClass string
	Quantity   int64
	Side       string
}

// PaperPositionReader is a read-only client fixed to the Alpaca paper API.
type PaperPositionReader struct {
	baseURL string
	client  *http.Client
}

// NewPaperPositionReader validates the endpoint without network I/O.
func NewPaperPositionReader(rawBaseURL string) (*PaperPositionReader, error) {
	baseURL, err := config.NormalizePaperAlpacaBaseURL(rawBaseURL)
	if err != nil {
		return nil, ErrPaperAccountConfig
	}
	return &PaperPositionReader{baseURL: baseURL, client: newAlpacaReadOnlyHTTPClient()}, nil
}

// ListPositions reads the complete, bounded account position list. Empty is
// represented only by an explicit JSON array; unavailable or malformed data
// fails closed.
func (r *PaperPositionReader) ListPositions(ctx context.Context, keyID, secret string) ([]PaperPosition, error) {
	if r == nil || r.client == nil || ctx == nil || !validPaperHeader(keyID) || !validPaperHeader(secret) {
		return nil, ErrPaperAccountConfig
	}
	base, err := config.NormalizePaperAlpacaBaseURL(r.baseURL)
	if err != nil || base != r.baseURL {
		return nil, ErrPaperAccountConfig
	}
	if ctx.Err() != nil {
		return nil, ErrPaperAccountUnavailable
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, r.baseURL+"/v2/positions", nil)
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
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return nil, ErrPaperAccountUnavailable
	}
	mediaType, _, mediaErr := mime.ParseMediaType(resp.Header.Get("Content-Type"))
	encoding := resp.Header.Values("Content-Encoding")
	if mediaErr != nil || mediaType != "application/json" || len(resp.Header.Values("Content-Type")) != 1 ||
		(len(encoding) != 0 && (len(encoding) != 1 || encoding[0] != "identity")) || resp.ContentLength > paperPositionsBodyLimit {
		return nil, ErrPaperAccountResponse
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, paperPositionsBodyLimit+1))
	if err != nil {
		return nil, ErrPaperAccountUnavailable
	}
	if len(body) > paperPositionsBodyLimit || !utf8.Valid(body) || !json.Valid(body) {
		return nil, ErrPaperAccountResponse
	}
	return decodePaperPositions(body)
}

func decodePaperPositions(data []byte) ([]PaperPosition, error) {
	invalid := func() ([]PaperPosition, error) { return nil, ErrPaperAccountResponse }
	trimmed := bytes.TrimSpace(data)
	if len(trimmed) < 2 || trimmed[0] != '[' || trimmed[len(trimmed)-1] != ']' {
		return invalid()
	}
	var records []json.RawMessage
	if err := json.Unmarshal(data, &records); err != nil || records == nil || len(records) > 1000 {
		return invalid()
	}
	positions := make([]PaperPosition, 0, len(records))
	for _, raw := range records {
		fields, err := orderObject(raw)
		if err != nil {
			return invalid()
		}
		symbol, assetClass, quantityText, side := orderString(fields, "symbol"), orderString(fields, "asset_class"), orderString(fields, "qty"), orderString(fields, "side")
		if symbol == "" || len(symbol) > 64 || !paperPositionAsset.MatchString(assetClass) ||
			!paperPositionQuantity.MatchString(quantityText) || (side != "long" && side != "short") {
			return invalid()
		}
		quantity, err := strconv.ParseInt(quantityText, 10, 64)
		if err != nil || quantity == 0 || quantity > 1_000_000 || quantity < -1_000_000 {
			return invalid()
		}
		if assetClass == "us_option" {
			if _, ok := parseOptionIdentity(symbol); !ok {
				return invalid()
			}
		}
		positions = append(positions, PaperPosition{Symbol: symbol, AssetClass: assetClass, Quantity: quantity, Side: side})
	}
	return positions, nil
}
