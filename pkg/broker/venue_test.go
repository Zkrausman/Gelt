package broker

import (
	"encoding/json"
	"errors"
	"reflect"
	"testing"

	"gelt/internal/money"
)

type readVenue interface {
	MarketDataReader
	QuoteReader
	AccountReader
	Capabilities() VenueCapabilities
}

func TestVenueCompliance(t *testing.T) {
	const bid = "90000.000000000000000001"
	const ask = "90000.000000000000000002"
	const cash = "9007199254740993.000000001"
	for _, tc := range []struct {
		name, product string
		profile       VenueCapabilities
		wrap          func(CoinbaseFixture, error) (readVenue, error)
	}{
		{"alpaca", "BTC/USD", VenueCapabilities{
			SupportsCryptoSpot: true, MakerTakerFeesBPS: VenueFees{Maker: money.Int(15), Taker: money.Int(25)},
			MinOrderNotional: money.Int(10), LotStepSize: money.MustParse("0.000000001"), RateLimitRPM: 200,
		}, func(f CoinbaseFixture, failure error) (readVenue, error) {
			return NewAlpacaVenue(func() (AlpacaFixture, error) {
				return AlpacaFixture{
					Pair: f.ProductID, Bar: CryptoBar{Close: json.Number(f.Close)},
					Bid: json.Number(f.BestBid), Ask: json.Number(f.BestAsk),
					Account: PaperAccountSnapshot{Currency: f.Currency, Cash: f.AvailableBalance},
				}, failure
			})
		}},
		{"coinbase", "BTC-USD", VenueCapabilities{
			SupportsCryptoSpot: true, MakerTakerFeesBPS: VenueFees{Maker: money.Int(20), Taker: money.Int(40)},
			MinOrderNotional: money.Int(1), LotStepSize: money.MustParse("0.00000001"), RateLimitRPM: 100,
		}, func(f CoinbaseFixture, failure error) (readVenue, error) {
			return NewMockCoinbaseVenue(func() (CoinbaseFixture, error) { return f, failure })
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := CoinbaseFixture{ProductID: tc.product, Close: bid + "0", BestBid: bid, BestAsk: ask, Currency: "USD", AvailableBalance: cash}
			failed, failure := tc.wrap(f, errors.New("synthetic transport failure"))
			if failure != ErrVenueUnavailable {
				t.Fatalf("transport error = %v", failure)
			}
			checkVenueErrors(t, failed, ErrVenueMissing)
			wrap := func(f CoinbaseFixture) readVenue {
				t.Helper()
				v, err := tc.wrap(f, nil)
				if err != nil {
					t.Fatal(err)
				}
				return v
			}
			v := wrap(f)
			// Include pointer receivers so an added write method cannot hide behind the interfaces.
			if reflect.PointerTo(reflect.TypeOf(v)).NumMethod() != reflect.TypeFor[readVenue]().NumMethod() {
				t.Fatal("unexpected exported adapter method")
			}
			m, err := v.ReadMarketData()
			if err != nil || m != (VenueMarketData{Symbol: "BTC/USD", Close: money.MustParse(bid)}) {
				t.Fatal(m, err)
			}
			q, err := v.ReadQuote()
			if err != nil || q != (VenueQuote{Symbol: "BTC/USD", Bid: money.MustParse(bid), Ask: money.MustParse(ask)}) {
				t.Fatal(q, err)
			}
			a, err := v.ReadAccount()
			if err != nil || a != (VenueAccount{Currency: "USD", Cash: money.MustParse(cash)}) {
				t.Fatal(a, err)
			}
			c := v.Capabilities()
			if c != tc.profile || !c.Tier3RealMoneyLocked() {
				t.Fatal(c)
			}
			c.RateLimitRPM = 0
			if err := json.Unmarshal([]byte(`{"tier3_real_money_locked":false}`), &c); err != nil {
				t.Fatal(err)
			}
			if !c.Tier3RealMoneyLocked() || v.Capabilities() != tc.profile {
				t.Fatal("mutable policy")
			}
			raw, err := json.Marshal(v.Capabilities())
			if err != nil {
				t.Fatal(err)
			}
			var fields map[string]json.RawMessage
			if err = json.Unmarshal(raw, &fields); err != nil || string(fields["tier3_real_money_locked"]) != "true" {
				t.Fatal(string(raw), err)
			}
			for _, k := range []string{"supports_crypto_spot", "maker_taker_fees_bps", "min_order_notional", "lot_step_size", "rate_limit_rpm"} {
				if fields[k] == nil {
					t.Errorf("missing %s", k)
				}
			}
			for _, bad := range []struct {
				value string
				want  error
			}{
				{"", ErrVenueMissing}, {"NaN", ErrVenueInvalid}, {"-1", ErrVenueInvalid},
			} {
				b := f
				b.Close, b.BestAsk, b.AvailableBalance = bad.value, bad.value, bad.value
				checkVenueErrors(t, wrap(b), bad.want)
			}
			b := f
			b.ProductID, b.Currency = "ETH/USD", "EUR"
			checkVenueErrors(t, wrap(b), ErrVenueUnsupported)
			b = f
			b.BestBid, b.BestAsk = ask, bid
			if quote, e := wrap(b).ReadQuote(); !errors.Is(e, ErrVenueInvalid) || quote != (VenueQuote{}) {
				t.Fatal(quote, e)
			}
			b.Close, b.AvailableBalance = "0", "0"
			if _, e := wrap(b).ReadMarketData(); !errors.Is(e, ErrVenueInvalid) {
				t.Fatal(e)
			}
			if account, e := wrap(b).ReadAccount(); e != nil || !account.Cash.IsZero() {
				t.Fatal(account, e)
			}
		})
	}
}

func checkVenueErrors(t *testing.T, v readVenue, want error) {
	t.Helper()
	m, me := v.ReadMarketData()
	q, qe := v.ReadQuote()
	a, ae := v.ReadAccount()
	if !errors.Is(me, want) || !errors.Is(qe, want) || !errors.Is(ae, want) || m != (VenueMarketData{}) || q != (VenueQuote{}) || a != (VenueAccount{}) {
		t.Fatalf("want empty observations and %v, got %v %v %v %v %v %v", want, m, me, q, qe, a, ae)
	}
}
