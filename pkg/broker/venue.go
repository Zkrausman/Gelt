package broker

import (
	"encoding/json"
	"errors"

	"gelt/internal/money"
)

// Readers expose one supplied snapshot. Symbols and USD values are normalized
// at the boundary. No reader refreshes data or establishes trading authority.
type MarketDataReader interface {
	ReadMarketData() (VenueMarketData, error)
}
type QuoteReader interface{ ReadQuote() (VenueQuote, error) }
type AccountReader interface{ ReadAccount() (VenueAccount, error) }

type VenueMarketData struct {
	Symbol string
	Close  money.Decimal
}
type VenueQuote struct {
	Symbol   string
	Bid, Ask money.Decimal
}
type VenueAccount struct {
	Currency string
	Cash     money.Decimal
}

type VenueFees struct {
	Maker money.Decimal `json:"maker"`
	Taker money.Decimal `json:"taker"`
}

// VenueCapabilities describes a fixture profile, never current provider terms.
type VenueCapabilities struct {
	SupportsCryptoSpot bool          `json:"supports_crypto_spot"`
	MakerTakerFeesBPS  VenueFees     `json:"maker_taker_fees_bps"`
	MinOrderNotional   money.Decimal `json:"min_order_notional"`
	LotStepSize        money.Decimal `json:"lot_step_size"`
	RateLimitRPM       int           `json:"rate_limit_rpm"`
}

// Tier3RealMoneyLocked has no backing field, even on a zero-value descriptor.
func (VenueCapabilities) Tier3RealMoneyLocked() bool { return true }

func (c VenueCapabilities) MarshalJSON() ([]byte, error) {
	type fields VenueCapabilities
	return json.Marshal(struct {
		fields
		Locked bool `json:"tier3_real_money_locked"`
	}{fields(c), c.Tier3RealMoneyLocked()})
}

var (
	ErrVenueUnavailable = errors.New("venue fixture unavailable")
	ErrVenueMissing     = errors.New("missing venue observation")
	ErrVenueInvalid     = errors.New("invalid venue observation")
	ErrVenueUnsupported = errors.New("unsupported venue instrument or currency")
)

// AlpacaVenue wraps the exact close, top of book and cash from supplied
// Alpaca observations. It retains neither account identifiers nor clients.
type AlpacaVenue struct{ venueSnapshot }

type AlpacaFixture struct {
	Pair     string
	Bar      CryptoBar
	Bid, Ask json.Number
	Account  PaperAccountSnapshot
}

// NewAlpacaVenue reads once from an in-memory fixture transport. Discard
// partial observations and do not propagate transport error text.
func NewAlpacaVenue(read func() (AlpacaFixture, error)) (AlpacaVenue, error) {
	if read == nil {
		return AlpacaVenue{}, ErrVenueUnavailable
	}
	f, err := read()
	if err != nil {
		return AlpacaVenue{}, ErrVenueUnavailable
	}
	return AlpacaVenue{venueSnapshot{
		product: f.Pair, expected: "BTC/USD", close: f.Bar.Close.String(),
		bid: f.Bid.String(), ask: f.Ask.String(), currency: f.Account.Currency, cash: f.Account.Cash,
	}}, nil
}

// CoinbaseFixture is a synthetic product ticker and available balance.
type CoinbaseFixture struct {
	ProductID, Close, BestBid, BestAsk string
	Currency, AvailableBalance         string
}

type MockCoinbaseVenue struct{ venueSnapshot }

// NewMockCoinbaseVenue reads once from an in-memory fixture transport.
func NewMockCoinbaseVenue(read func() (CoinbaseFixture, error)) (MockCoinbaseVenue, error) {
	if read == nil {
		return MockCoinbaseVenue{}, ErrVenueUnavailable
	}
	f, err := read()
	if err != nil {
		return MockCoinbaseVenue{}, ErrVenueUnavailable
	}
	return MockCoinbaseVenue{venueSnapshot{
		product: f.ProductID, expected: "BTC-USD", close: f.Close,
		bid: f.BestBid, ask: f.BestAsk, currency: f.Currency, cash: f.AvailableBalance,
	}}, nil
}

func (AlpacaVenue) Capabilities() VenueCapabilities {
	return VenueCapabilities{
		SupportsCryptoSpot: true, MakerTakerFeesBPS: VenueFees{money.Int(15), money.Int(25)},
		MinOrderNotional: money.Int(10), LotStepSize: money.MustParse("0.000000001"), RateLimitRPM: 200,
	}
}

func (MockCoinbaseVenue) Capabilities() VenueCapabilities {
	return VenueCapabilities{
		SupportsCryptoSpot: true, MakerTakerFeesBPS: VenueFees{money.Int(20), money.Int(40)},
		MinOrderNotional: money.Int(1), LotStepSize: money.MustParse("0.00000001"), RateLimitRPM: 100,
	}
}

type venueSnapshot struct {
	product, expected, close, bid, ask, currency, cash string
}

func venueValue(unit, expected, raw string) (money.Decimal, error) {
	if unit == "" || raw == "" {
		return money.Decimal{}, ErrVenueMissing
	}
	if unit != expected {
		return money.Decimal{}, ErrVenueUnsupported
	}
	value, err := money.Parse(raw)
	if err != nil || value.Sign() < 0 {
		return money.Decimal{}, ErrVenueInvalid
	}
	return value, nil
}

func (s venueSnapshot) price(raw string) (money.Decimal, error) {
	p, err := venueValue(s.product, s.expected, raw)
	if err == nil && p.IsZero() {
		return money.Decimal{}, ErrVenueInvalid
	}
	return p, err
}

func (s venueSnapshot) ReadMarketData() (VenueMarketData, error) {
	closePrice, err := s.price(s.close)
	if err != nil {
		return VenueMarketData{}, err
	}
	return VenueMarketData{"BTC/USD", closePrice}, nil
}

func (s venueSnapshot) ReadQuote() (VenueQuote, error) {
	bid, err := s.price(s.bid)
	if err != nil {
		return VenueQuote{}, err
	}
	ask, err := s.price(s.ask)
	if err != nil {
		return VenueQuote{}, err
	}
	if bid.Cmp(ask) > 0 {
		return VenueQuote{}, ErrVenueInvalid
	}
	return VenueQuote{"BTC/USD", bid, ask}, nil
}

func (s venueSnapshot) ReadAccount() (VenueAccount, error) {
	cash, err := venueValue(s.currency, "USD", s.cash)
	if err != nil {
		return VenueAccount{}, err
	}
	return VenueAccount{"USD", cash}, nil
}
