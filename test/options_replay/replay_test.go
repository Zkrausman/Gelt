package replay

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"

	"gelt/internal/money"
	"gelt/internal/options"
	"gelt/pkg/backtest"
	"gelt/pkg/pricing"
	"gelt/pkg/risk"
)

const (
	maxReplayFixtureBytes        = 4 << 20
	representativeFixturePath    = "testdata/representative-spy-option-chain.synthetic.json.fixture"
	syntheticStaleTradeThreshold = 5 * time.Minute // A fixture-case boundary, not a market freshness policy.
)

var (
	ErrReplayFixtureInvalid  = errors.New("invalid offline options replay fixture")
	ErrReplayFixtureTooLarge = errors.New("offline options replay fixture exceeds size limit")
	optionSymbolPattern      = regexp.MustCompile(`^([A-Z]{1,6})([0-9]{6})([CP])([0-9]{8})$`)
)

type replayFixture struct {
	SchemaVersion *int                 `json:"schema_version"`
	Provenance    *replayProvenance    `json:"provenance"`
	Market        *replayMarket        `json:"market"`
	Observations  *[]replayObservation `json:"observations"`
	Positions     *[]replayPosition    `json:"positions"`
}

type replayProvenance struct {
	Kind                 string `json:"kind"`
	RedistributionStatus string `json:"redistribution_status"`
}

type replayMarket struct {
	Underlying    string        `json:"underlying"`
	AsOf          string        `json:"as_of"`
	Expiration    string        `json:"expiration"`
	Spot          *float64      `json:"spot"`
	Rate          *float64      `json:"rate"`
	DividendYield *float64      `json:"dividend_yield"`
	CurrentEquity *float64      `json:"current_equity_usd"`
	PeakEquity    *float64      `json:"peak_equity_usd"`
	RiskLimits    *replayLimits `json:"risk_limits"`
}

type replayLimits struct {
	MaxGrossOptionMarketValueUSD           *float64 `json:"max_gross_option_market_value_usd"`
	MaxGrossDeltaAdjustedExposureUSD       *float64 `json:"max_gross_delta_adjusted_exposure_usd"`
	MaxAbsoluteNetDeltaAdjustedExposureUSD *float64 `json:"max_absolute_net_delta_adjusted_exposure_usd"`
	MaxDrawdownPct                         *float64 `json:"max_drawdown_pct"`
}

type replayObservation struct {
	ID                        string             `json:"id"`
	Symbol                    string             `json:"symbol"`
	OptionType                pricing.OptionType `json:"option_type"`
	Strike                    *float64           `json:"strike"`
	Multiplier                *int64             `json:"multiplier"`
	Bid                       *float64           `json:"bid"`
	Ask                       *float64           `json:"ask"`
	QuoteAt                   *string            `json:"quote_at"`
	TradePrice                *float64           `json:"trade_price"`
	TradeAt                   *string            `json:"trade_at"`
	ModelVolatilityAssumption *float64           `json:"model_volatility_assumption"`
}

type replayPosition struct {
	ID            string   `json:"id"`
	ObservationID string   `json:"observation_id"`
	Quantity      *int64   `json:"quantity"`
	EntryPremium  *float64 `json:"entry_premium"`
	EntryAt       *string  `json:"entry_at"`
}

func parseReplayFixture(data []byte) (replayFixture, error) {
	if len(data) > maxReplayFixtureBytes {
		return replayFixture{}, ErrReplayFixtureTooLarge
	}
	if err := rejectDuplicateJSONKeys(data); err != nil {
		return replayFixture{}, ErrReplayFixtureInvalid
	}
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	var fixture replayFixture
	if err := decoder.Decode(&fixture); err != nil {
		return replayFixture{}, ErrReplayFixtureInvalid
	}
	if err := decoder.Decode(new(any)); err != io.EOF {
		return replayFixture{}, ErrReplayFixtureInvalid
	}
	if err := fixture.validate(); err != nil {
		return replayFixture{}, ErrReplayFixtureInvalid
	}
	return fixture, nil
}

func rejectDuplicateJSONKeys(data []byte) error {
	decoder := json.NewDecoder(bytes.NewReader(data))
	if err := consumeFixtureJSONValue(decoder, reflect.TypeOf(replayFixture{})); err != nil {
		return err
	}
	if _, err := decoder.Token(); err != io.EOF {
		return ErrReplayFixtureInvalid
	}
	return nil
}

func consumeFixtureJSONValue(decoder *json.Decoder, valueType reflect.Type) error {
	for valueType.Kind() == reflect.Pointer {
		valueType = valueType.Elem()
	}
	token, err := decoder.Token()
	if err != nil {
		return err
	}
	if token == nil {
		return nil
	}
	delim, isDelim := token.(json.Delim)
	switch valueType.Kind() {
	case reflect.Struct:
		if !isDelim || delim != '{' {
			return consumeAnyJSONValue(decoder, token)
		}
		fields := make(map[string]reflect.Type, valueType.NumField())
		for index := 0; index < valueType.NumField(); index++ {
			field := valueType.Field(index)
			name := strings.Split(field.Tag.Get("json"), ",")[0]
			if name == "-" {
				continue
			}
			if name == "" {
				name = field.Name
			}
			fields[name] = field.Type
		}
		seen := make(map[string]struct{}, len(fields))
		for decoder.More() {
			keyToken, err := decoder.Token()
			if err != nil {
				return err
			}
			key, ok := keyToken.(string)
			if !ok {
				return ErrReplayFixtureInvalid
			}
			fieldType, known := fields[key]
			if !known {
				return ErrReplayFixtureInvalid
			}
			if _, exists := seen[key]; exists {
				return ErrReplayFixtureInvalid
			}
			seen[key] = struct{}{}
			if err := consumeFixtureJSONValue(decoder, fieldType); err != nil {
				return err
			}
		}
		end, err := decoder.Token()
		if err != nil || end != json.Delim('}') {
			return ErrReplayFixtureInvalid
		}
	case reflect.Slice, reflect.Array:
		if !isDelim || delim != '[' {
			return consumeAnyJSONValue(decoder, token)
		}
		for decoder.More() {
			if err := consumeFixtureJSONValue(decoder, valueType.Elem()); err != nil {
				return err
			}
		}
		end, err := decoder.Token()
		if err != nil || end != json.Delim(']') {
			return ErrReplayFixtureInvalid
		}
	default:
		return consumeAnyJSONValue(decoder, token)
	}
	return nil
}

func consumeAnyJSONValue(decoder *json.Decoder, token json.Token) error {
	delim, ok := token.(json.Delim)
	if !ok {
		return nil
	}
	switch delim {
	case '{':
		seen := make(map[string]struct{})
		for decoder.More() {
			keyToken, err := decoder.Token()
			if err != nil {
				return err
			}
			key, isString := keyToken.(string)
			if !isString {
				return ErrReplayFixtureInvalid
			}
			if _, exists := seen[key]; exists {
				return ErrReplayFixtureInvalid
			}
			seen[key] = struct{}{}
			valueToken, err := decoder.Token()
			if err != nil {
				return err
			}
			if err := consumeAnyJSONValue(decoder, valueToken); err != nil {
				return err
			}
		}
		end, err := decoder.Token()
		if err != nil || end != json.Delim('}') {
			return ErrReplayFixtureInvalid
		}
	case '[':
		for decoder.More() {
			valueToken, err := decoder.Token()
			if err != nil {
				return err
			}
			if err := consumeAnyJSONValue(decoder, valueToken); err != nil {
				return err
			}
		}
		end, err := decoder.Token()
		if err != nil || end != json.Delim(']') {
			return ErrReplayFixtureInvalid
		}
	default:
		return ErrReplayFixtureInvalid
	}
	return nil
}

func (f replayFixture) validate() error {
	if f.SchemaVersion == nil || *f.SchemaVersion != 1 || f.Provenance == nil || f.Market == nil || f.Observations == nil || len(*f.Observations) == 0 {
		return ErrReplayFixtureInvalid
	}
	switch {
	case f.Provenance.Kind == "representative_synthetic" && f.Provenance.RedistributionStatus == "not_applicable_constructed":
	case f.Provenance.Kind == "local_recorded_capture" && f.Provenance.RedistributionStatus == "local_only_not_reviewed":
	default:
		return ErrReplayFixtureInvalid
	}
	m := f.Market
	if m.Underlying == "" || !rootPattern.MatchString(m.Underlying) || m.Spot == nil || m.Rate == nil || m.DividendYield == nil {
		return ErrReplayFixtureInvalid
	}
	asOf, ok := canonicalUTC(m.AsOf)
	if !ok {
		return ErrReplayFixtureInvalid
	}
	expiration, ok := canonicalUTC(m.Expiration)
	if !ok || !expiration.After(asOf) {
		return ErrReplayFixtureInvalid
	}
	if !finite(*m.Spot) || *m.Spot < 0.01 || *m.Spot > 1e6 || !finite(*m.Rate) || *m.Rate < -1 || *m.Rate > 1 ||
		!finite(*m.DividendYield) || *m.DividendYield < 0 || *m.DividendYield > 1 {
		return ErrReplayFixtureInvalid
	}
	if f.Provenance.Kind == "representative_synthetic" &&
		(m.CurrentEquity == nil || m.PeakEquity == nil || m.RiskLimits == nil || f.Positions == nil || len(*f.Positions) == 0) {
		return ErrReplayFixtureInvalid
	}
	if m.CurrentEquity != nil && (!finite(*m.CurrentEquity) || *m.CurrentEquity <= 0) ||
		m.PeakEquity != nil && (!finite(*m.PeakEquity) || *m.PeakEquity <= 0) {
		return ErrReplayFixtureInvalid
	}
	if m.CurrentEquity != nil && m.PeakEquity != nil && *m.CurrentEquity > *m.PeakEquity {
		return ErrReplayFixtureInvalid
	}
	if m.RiskLimits != nil {
		for _, value := range []*float64{m.RiskLimits.MaxGrossOptionMarketValueUSD, m.RiskLimits.MaxGrossDeltaAdjustedExposureUSD,
			m.RiskLimits.MaxAbsoluteNetDeltaAdjustedExposureUSD, m.RiskLimits.MaxDrawdownPct} {
			if value == nil || !finite(*value) || *value < 0 {
				return ErrReplayFixtureInvalid
			}
		}
	}
	observations := make(map[string]replayObservation, len(*f.Observations))
	symbols := make(map[string]struct{}, len(*f.Observations))
	for _, observation := range *f.Observations {
		if observation.ID == "" || observation.Strike == nil || observation.Multiplier == nil ||
			!finite(*observation.Strike) || *observation.Strike <= 0 || *observation.Multiplier <= 0 ||
			(observation.OptionType != pricing.Call && observation.OptionType != pricing.Put) {
			return ErrReplayFixtureInvalid
		}
		if _, exists := observations[observation.ID]; exists {
			return ErrReplayFixtureInvalid
		}
		if _, exists := symbols[observation.Symbol]; exists {
			return ErrReplayFixtureInvalid
		}
		if !symbolMatchesFixture(observation, m.Underlying, expiration) {
			return ErrReplayFixtureInvalid
		}
		observations[observation.ID] = observation
		symbols[observation.Symbol] = struct{}{}
		if observation.Bid != nil && (!finite(*observation.Bid) || *observation.Bid < 0) ||
			observation.Ask != nil && (!finite(*observation.Ask) || *observation.Ask < 0) {
			return ErrReplayFixtureInvalid
		}
		if observation.Bid != nil && observation.Ask != nil && *observation.Ask < *observation.Bid {
			return ErrReplayFixtureInvalid
		}
		if observation.QuoteAt != nil {
			quoteAt, valid := canonicalUTC(*observation.QuoteAt)
			if !valid || quoteAt.After(asOf) {
				return ErrReplayFixtureInvalid
			}
		}
		if (observation.TradePrice == nil) != (observation.TradeAt == nil) {
			return ErrReplayFixtureInvalid
		}
		if observation.TradePrice != nil && (!finite(*observation.TradePrice) || *observation.TradePrice < 0) {
			return ErrReplayFixtureInvalid
		}
		if observation.TradeAt != nil {
			tradeAt, valid := canonicalUTC(*observation.TradeAt)
			if !valid || tradeAt.After(asOf) {
				return ErrReplayFixtureInvalid
			}
		}
		if observation.ModelVolatilityAssumption != nil &&
			(!finite(*observation.ModelVolatilityAssumption) || *observation.ModelVolatilityAssumption < 0.01 || *observation.ModelVolatilityAssumption > 5) {
			return ErrReplayFixtureInvalid
		}
	}
	if f.Positions != nil {
		seenPositions := make(map[string]struct{}, len(*f.Positions))
		for _, position := range *f.Positions {
			observation, exists := observations[position.ObservationID]
			if position.ID == "" || !exists || position.Quantity == nil || *position.Quantity == 0 || *position.Quantity < -10_000 || *position.Quantity > 10_000 ||
				position.EntryPremium == nil || !finite(*position.EntryPremium) || *position.EntryPremium < 0 || position.EntryAt == nil {
				return ErrReplayFixtureInvalid
			}
			if _, exists := seenPositions[position.ID]; exists {
				return ErrReplayFixtureInvalid
			}
			seenPositions[position.ID] = struct{}{}
			entryAt, valid := canonicalUTC(*position.EntryAt)
			if !valid || entryAt.After(asOf) || entryAt.After(expiration) || observation.Multiplier == nil {
				return ErrReplayFixtureInvalid
			}
		}
	}
	return nil
}

var rootPattern = regexp.MustCompile(`^[A-Z]{1,6}$`)

func symbolMatchesFixture(observation replayObservation, underlying string, expiration time.Time) bool {
	match := optionSymbolPattern.FindStringSubmatch(observation.Symbol)
	if match == nil || match[1] != underlying || match[3] != map[pricing.OptionType]string{pricing.Call: "C", pricing.Put: "P"}[observation.OptionType] {
		return false
	}
	expiry, err := time.Parse("20060102", "20"+match[2])
	strike, strikeErr := strconv.ParseInt(match[4], 10, 64)
	if err != nil || strikeErr != nil || match[4] == "00000000" || expiry.Format("2006-01-02") != expiration.Format("2006-01-02") {
		return false
	}
	return math.Abs(float64(strike)/1000-*observation.Strike) <= 1e-9
}

func canonicalUTC(raw string) (time.Time, bool) {
	parsed, err := time.Parse(time.RFC3339Nano, raw)
	return parsed, err == nil && strings.HasSuffix(raw, "Z") && parsed.UTC().Format(time.RFC3339Nano) == raw
}

func finite(value float64) bool { return !math.IsNaN(value) && !math.IsInf(value, 0) }

func readBoundedRegularFile(path string) (contents []byte, retErr error) {
	if !cleanAbsolutePath(path) {
		return nil, ErrReplayFixtureInvalid
	}
	file, err := openNoFollowRegularFile(path)
	if err != nil {
		return nil, ErrReplayFixtureInvalid
	}
	defer func() {
		if closeErr := file.Close(); closeErr != nil && retErr == nil {
			contents = nil
			retErr = ErrReplayFixtureInvalid
		}
	}()
	info, err := file.Stat()
	if err != nil || !info.Mode().IsRegular() || info.Size() < 0 {
		return nil, ErrReplayFixtureInvalid
	}
	if info.Size() > maxReplayFixtureBytes {
		return nil, ErrReplayFixtureTooLarge
	}
	data, err := io.ReadAll(io.LimitReader(file, maxReplayFixtureBytes+1))
	if err != nil {
		return nil, ErrReplayFixtureInvalid
	}
	if len(data) > maxReplayFixtureBytes {
		return nil, ErrReplayFixtureTooLarge
	}
	return data, nil
}

func pathHasSymlinkComponent(path string) bool {
	absolute, err := filepath.Abs(path)
	if err != nil {
		return true
	}
	volume := filepath.VolumeName(absolute)
	current := volume + string(os.PathSeparator)
	relative := strings.TrimPrefix(absolute, current)
	for _, component := range strings.Split(relative, string(os.PathSeparator)) {
		if component == "" {
			continue
		}
		current = filepath.Join(current, component)
		info, err := os.Lstat(current)
		if err != nil || info.Mode()&os.ModeSymlink != 0 {
			return true
		}
	}
	return false
}

func cleanAbsolutePath(path string) bool {
	return path != "" && filepath.IsAbs(path) && filepath.Clean(path) == path
}

func readSyntheticFixture(t *testing.T) replayFixture {
	t.Helper()
	data := readRepositoryFixture(t)
	fixture, err := parseReplayFixture(data)
	if err != nil {
		t.Fatal(err)
	}
	if fixture.Provenance.Kind != "representative_synthetic" || fixture.Provenance.RedistributionStatus != "not_applicable_constructed" {
		t.Fatal("committed regression data is not labeled as constructed synthetic input")
	}
	return fixture
}

func readRepositoryFixture(t *testing.T) []byte {
	t.Helper()
	data, err := os.ReadFile(representativeFixturePath)
	if err != nil {
		t.Fatal(err)
	}
	if len(data) > maxReplayFixtureBytes {
		t.Fatal(ErrReplayFixtureTooLarge)
	}
	return data
}

func observationByID(f replayFixture, id string) (replayObservation, bool) {
	for _, observation := range *f.Observations {
		if observation.ID == id {
			return observation, true
		}
	}
	return replayObservation{}, false
}

func completeQuote(f replayFixture, observation replayObservation) bool {
	return observation.Bid != nil && observation.Ask != nil && observation.QuoteAt != nil && *observation.QuoteAt == f.Market.AsOf
}

func yearsToExpiry(f replayFixture) float64 {
	asOf, _ := canonicalUTC(f.Market.AsOf)
	expiration, _ := canonicalUTC(f.Market.Expiration)
	return expiration.Sub(asOf).Hours() / (24 * 365)
}

func inputsForObservation(f replayFixture, observation replayObservation) pricing.Inputs {
	return pricing.Inputs{
		Option: observation.OptionType, Spot: *f.Market.Spot, Strike: *observation.Strike,
		Years: yearsToExpiry(f), Rate: *f.Market.Rate, DividendYield: *f.Market.DividendYield,
		Volatility: *observation.ModelVolatilityAssumption,
	}
}

func calculateFixtureModels(f replayFixture) map[string]pricing.Result {
	results := make(map[string]pricing.Result)
	for _, observation := range *f.Observations {
		if !completeQuote(f, observation) || observation.ModelVolatilityAssumption == nil {
			continue
		}
		result, err := pricing.Calculate(inputsForObservation(f, observation))
		if err != nil {
			continue
		}
		results[observation.ID] = result
	}
	return results
}

func backtestInput(f replayFixture, positions []replayPosition) backtest.OptionAnalyticsInput {
	expiration, _ := canonicalUTC(f.Market.Expiration)
	asOf, _ := canonicalUTC(f.Market.AsOf)
	observations := make(map[string]replayObservation, len(*f.Observations))
	for _, observation := range *f.Observations {
		observations[observation.ID] = observation
	}
	input := backtest.OptionAnalyticsInput{InitialEquity: *f.Market.CurrentEquity}
	for _, position := range positions {
		observation := observations[position.ObservationID]
		entryAt, _ := canonicalUTC(*position.EntryAt)
		input.Positions = append(input.Positions, backtest.OptionAnalyticsPosition{
			ID: position.ID,
			Contract: backtest.OptionAnalyticsContract{
				ID: observation.ID, Underlying: f.Market.Underlying, Type: observation.OptionType,
				Strike: *observation.Strike, Expiration: expiration, Multiplier: *observation.Multiplier,
			},
			Quantity: *position.Quantity, EntryPremium: *position.EntryPremium, EntryAt: entryAt,
		})
	}
	snapshot := backtest.OptionChainSnapshot{
		AsOf: asOf, UnderlyingSpot: *f.Market.Spot, Rate: *f.Market.Rate, DividendYield: *f.Market.DividendYield,
	}
	for _, observation := range *f.Observations {
		if !completeQuote(f, observation) {
			continue
		}
		snapshot.Quotes = append(snapshot.Quotes, backtest.OptionAnalyticsQuote{
			Contract: backtest.OptionAnalyticsContract{
				ID: observation.ID, Underlying: f.Market.Underlying, Type: observation.OptionType,
				Strike: *observation.Strike, Expiration: expiration, Multiplier: *observation.Multiplier,
			},
			Bid: *observation.Bid, Ask: *observation.Ask,
		})
	}
	input.Snapshots = []backtest.OptionChainSnapshot{snapshot}
	return input
}

func riskInput(f replayFixture, models map[string]pricing.Result, positions []replayPosition) risk.PortfolioRiskInput {
	observations := make(map[string]replayObservation, len(*f.Observations))
	for _, observation := range *f.Observations {
		observations[observation.ID] = observation
	}
	input := risk.PortfolioRiskInput{Positions: make([]risk.PortfolioRiskPosition, 0, len(positions))}
	if f.Market.CurrentEquity != nil {
		input.CurrentEquityUSD = f.Market.CurrentEquity
	}
	if f.Market.PeakEquity != nil {
		input.PeakEquityUSD = f.Market.PeakEquity
	}
	if f.Market.RiskLimits != nil {
		input.Limits = risk.PortfolioRiskLimits{
			MaxGrossOptionMarketValueUSD:           f.Market.RiskLimits.MaxGrossOptionMarketValueUSD,
			MaxGrossDeltaAdjustedExposureUSD:       f.Market.RiskLimits.MaxGrossDeltaAdjustedExposureUSD,
			MaxAbsoluteNetDeltaAdjustedExposureUSD: f.Market.RiskLimits.MaxAbsoluteNetDeltaAdjustedExposureUSD,
			MaxDrawdownPct:                         f.Market.RiskLimits.MaxDrawdownPct,
		}
	}
	for _, position := range positions {
		observation := observations[position.ObservationID]
		row := risk.PortfolioRiskPosition{
			ID: position.ID, Underlying: f.Market.Underlying, OptionType: observation.OptionType,
			Quantity: *position.Quantity, Multiplier: *observation.Multiplier,
		}
		model, hasModel := models[observation.ID]
		if completeQuote(f, observation) && hasModel {
			mark := (*observation.Bid + *observation.Ask) / 2
			spot := *f.Market.Spot
			delta, gamma, theta, vega := model.Delta, model.Gamma, model.Theta, model.Vega
			row.OptionMarkUSD, row.UnderlyingSpotUSD = &mark, &spot
			row.Delta, row.Gamma, row.Theta, row.Vega = &delta, &gamma, &theta, &vega
		}
		input.Positions = append(input.Positions, row)
	}
	return input
}

func floatEqual(left, right, tolerance float64) bool {
	return math.Abs(left-right) <= tolerance
}

func TestSyntheticOptionChainReplayPricingRiskAndPayoff(t *testing.T) {
	fixture := readSyntheticFixture(t)
	models := calculateFixtureModels(fixture)
	if len(models) != 3 {
		t.Fatalf("got %d complete model results; want 3", len(models))
	}
	for _, id := range []string{"call-500", "call-510", "put-500"} {
		observation, _ := observationByID(fixture, id)
		model, exists := models[id]
		priceCeiling := *fixture.Market.Spot
		if observation.OptionType == pricing.Put {
			priceCeiling = *observation.Strike
		}
		if !exists || !model.GreeksAvailable || !finite(model.Price) || model.Price <= 0 || model.Price > priceCeiling {
			t.Fatalf("%s did not produce a bounded model value: %+v", id, model)
		}
		if !finite(model.Delta) || !finite(model.Gamma) || !finite(model.Theta) || !finite(model.Vega) || !finite(model.Rho) || model.Gamma < 0 || model.Vega < 0 {
			t.Fatalf("%s produced invalid Greeks: %+v", id, model)
		}
		if observation.OptionType == pricing.Call && (model.Delta < 0 || model.Delta > 1 || model.Rho < 0) {
			t.Fatalf("call Greek bounds failed for %s: %+v", id, model)
		}
		if observation.OptionType == pricing.Put && (model.Delta < -1 || model.Delta > 0 || model.Rho > 0) {
			t.Fatalf("put Greek bounds failed for %s: %+v", id, model)
		}
		want := map[string]struct{ price, delta, gamma, vega float64 }{
			"call-500": {14.130709921657427, 0.5272241112295337, 0.011706302965903513, 56.28647042509772},
			"call-510": {11.375844692555916, 0.42454348735275554, 0.010245212191434748, 55.418878960175284},
			"put-500":  {12.931060653709636, -0.471974839918526, 0.011706302965903513, 56.28647042509772},
		}[id]
		if !floatEqual(model.Price, want.price, 1e-9) || !floatEqual(model.Delta, want.delta, 1e-9) ||
			!floatEqual(model.Gamma, want.gamma, 1e-9) || !floatEqual(model.Vega, want.vega, 1e-8) {
			t.Fatalf("%s pricing/Greek regression mismatch: got %+v, want price %.12g delta %.12g gamma %.12g vega %.12g", id, model, want.price, want.delta, want.gamma, want.vega)
		}
		ivInput := inputsForObservation(fixture, observation)
		implied, err := pricing.ImpliedVolatility(ivInput, model.Price)
		if err != nil || implied < 0.01 || implied > 5 || !floatEqual(implied, *observation.ModelVolatilityAssumption, 1e-8) {
			t.Fatalf("%s implied volatility %.12g, %v", id, implied, err)
		}
		quoteMid := (*observation.Bid + *observation.Ask) / 2
		if quoteMid <= 0 || *observation.Ask < *observation.Bid {
			t.Fatalf("%s quote midpoint is invalid", id)
		}
	}
	call, put := models["call-500"], models["put-500"]
	callObservation, _ := observationByID(fixture, "call-500")
	putObservation, _ := observationByID(fixture, "put-500")
	if *callObservation.Strike != *putObservation.Strike || *callObservation.ModelVolatilityAssumption != *putObservation.ModelVolatilityAssumption {
		t.Fatal("call/put parity fixture assumptions differ")
	}
	expectedParity := *fixture.Market.Spot*math.Exp(-*fixture.Market.DividendYield*yearsToExpiry(fixture)) -
		*callObservation.Strike*math.Exp(-*fixture.Market.Rate*yearsToExpiry(fixture))
	if !floatEqual(call.Price-put.Price, expectedParity, 1e-8) {
		t.Fatalf("put/call parity difference %.12g, want %.12g", call.Price-put.Price, expectedParity)
	}

	wide, _ := observationByID(fixture, "call-500")
	if (*wide.Ask - *wide.Bid) <= ((*wide.Ask+*wide.Bid)/2)*0.5 {
		t.Fatal("synthetic wide-spread sentinel no longer has a wide spread")
	}
	staleTradeAt, _ := canonicalUTC(*wide.TradeAt)
	asOf, _ := canonicalUTC(fixture.Market.AsOf)
	if asOf.Sub(staleTradeAt) <= syntheticStaleTradeThreshold {
		t.Fatal("stale-trade sentinel is no longer stale for this fixture")
	}

	input := backtestInput(fixture, *fixture.Positions)
	result, err := backtest.AnalyzeOptionPositions(input)
	if err != nil {
		t.Fatal(err)
	}
	if result.Summary.PositionCount != 2 || len(result.Marks) != 1 || len(result.Marks[0].Positions) != 2 || !floatEqual(result.Marks[0].Positions[0].MarketMidpoint, 14.13, 1e-12) {
		t.Fatalf("unexpected offline option replay result: %+v", result)
	}
	for _, mark := range result.Marks[0].Positions {
		if mark.ImpliedVol == nil || *mark.ImpliedVol < 0.01 || *mark.ImpliedVol > 5 || mark.ModelPrice == nil || !finite(*mark.ModelPrice) || !finite(mark.MarketMidpoint) {
			t.Fatalf("%s lacks bounded midpoint-derived pricing: %+v", mark.PositionID, mark)
		}
		if !floatEqual(*mark.ModelPrice, mark.MarketMidpoint, 1e-8) {
			t.Fatalf("%s model price %.12g differs from supplied quote midpoint %.12g", mark.PositionID, *mark.ModelPrice, mark.MarketMidpoint)
		}
	}
	staleMark := result.Marks[0].Positions[0]
	if staleMark.PositionID != "long-call-500" || staleMark.MarketMidpoint == *wide.TradePrice {
		t.Fatalf("stale synthetic trade was used as the mark: %+v", staleMark)
	}
	firstJSON, _ := json.Marshal(result)
	second, err := backtest.AnalyzeOptionPositions(input)
	if err != nil {
		t.Fatal(err)
	}
	secondJSON, _ := json.Marshal(second)
	if !bytes.Equal(firstJSON, secondJSON) {
		t.Fatal("same supplied snapshot produced different replay bytes")
	}

	riskReport, err := risk.AnalyzePortfolioRisk(riskInput(fixture, models, *fixture.Positions))
	if err != nil {
		t.Fatal(err)
	}
	if riskReport.DataBasis != "caller_supplied_unverified" || riskReport.PositionCount != 2 || riskReport.NetGreeks.Delta.Value == nil ||
		riskReport.Exposure.GrossOptionMarketValueUSD.Value == nil || riskReport.DrawdownPct.Value == nil {
		t.Fatalf("unexpected supplied-position risk summary: %+v", riskReport)
	}
	if riskReport.NetGreeks.Delta.Coverage.RequiredCount != 2 || riskReport.NetGreeks.Delta.Coverage.AvailableCount != 2 ||
		*riskReport.DrawdownPct.Value <= 0 {
		t.Fatalf("risk coverage or supplied equity summary is wrong: %+v", riskReport)
	}
	for _, evaluation := range riskReport.LimitEvaluations {
		if evaluation.Status != risk.PortfolioRiskLimitWithin {
			t.Fatalf("descriptive limit %s status=%s", evaluation.Metric, evaluation.Status)
		}
	}

	structure := backtest.OptionStructureAnalyticsInput{
		InitialEquity: input.InitialEquity,
		Positions:     input.Positions,
		Snapshots:     input.Snapshots,
		Structures: []backtest.OptionStructureDefinition{{
			ID: "synthetic-call-vertical", Kind: pricing.VerticalSpread,
			PositionIDs: []string{"long-call-500", "short-call-510"},
		}},
	}
	structureResult, err := backtest.AnalyzeOptionStructures(structure)
	if err != nil || len(structureResult.Structures) != 1 {
		t.Fatalf("AnalyzeOptionStructures: %+v %v", structureResult, err)
	}
	payoff := structureResult.Structures[0].ExpirationPayoff
	debit := (14.13 - 11.38) * 100
	maxProfit := (10 - (14.13 - 11.38)) * 100
	if payoff.MaxProfit.Unbounded || payoff.MaxLoss.Unbounded || !floatEqual(payoff.MaxProfit.Value, maxProfit, 1e-9) || !floatEqual(payoff.MaxLoss.Value, -debit, 1e-9) {
		t.Fatalf("vertical spread expiration bounds = %+v, want max=%g max-loss=%g", payoff, maxProfit, -debit)
	}
	for terminalSpot, want := range map[float64]float64{
		490:    -debit,
		500:    -debit,
		502.75: 0,
		510:    maxProfit,
		520:    maxProfit,
	} {
		got, err := pricing.PayoffAtExpiration(pricing.OptionStructure{Kind: pricing.VerticalSpread, Legs: []pricing.StructureLeg{
			{Option: pricing.Call, Strike: 500, Quantity: 1, Multiplier: 100, Premium: 14.13},
			{Option: pricing.Call, Strike: 510, Quantity: -1, Multiplier: 100, Premium: 11.38},
		}}, terminalSpot)
		if err != nil || !floatEqual(got, want, 1e-9) {
			t.Errorf("expiration payoff at %.2f = %.12g, %v; want %.12g", terminalSpot, got, err, want)
		}
	}
}

func TestSyntheticMissingObservationFailsClosedAndRepeatably(t *testing.T) {
	fixture := readSyntheticFixture(t)
	missing, ok := observationByID(fixture, "missing-call-520")
	if !ok || missing.Bid != nil || missing.Ask == nil || missing.TradePrice == nil || completeQuote(fixture, missing) {
		t.Fatal("missing-field sentinel no longer carries an incomplete quote and supplied trade")
	}
	if _, modeled := calculateFixtureModels(fixture)[missing.ID]; modeled {
		t.Fatal("incomplete quote received a model result")
	}
	positions := append([]replayPosition(nil), (*fixture.Positions)...)
	missingQuantity, missingEntry := int64(1), 5.5
	missingEntryAt := fixture.Market.AsOf
	positions = append(positions, replayPosition{ID: "missing-call-position", ObservationID: missing.ID,
		Quantity: &missingQuantity, EntryPremium: &missingEntry, EntryAt: &missingEntryAt})
	input := backtestInput(fixture, positions)
	first, firstErr := backtest.AnalyzeOptionPositions(input)
	second, secondErr := backtest.AnalyzeOptionPositions(input)
	if !errors.Is(firstErr, backtest.ErrMissingOptionAnalyticsQuote) || !errors.Is(secondErr, backtest.ErrMissingOptionAnalyticsQuote) || firstErr.Error() != secondErr.Error() {
		t.Fatalf("missing quote was not rejected deterministically: first=%v second=%v", firstErr, secondErr)
	}
	if !reflectZeroOptionAnalyticsResult(first) || !reflectZeroOptionAnalyticsResult(second) {
		t.Fatal("missing quote returned a partial replay report")
	}

	models := calculateFixtureModels(fixture)
	firstRisk, err := risk.AnalyzePortfolioRisk(riskInput(fixture, models, positions))
	if err != nil {
		t.Fatal(err)
	}
	secondRisk, err := risk.AnalyzePortfolioRisk(riskInput(fixture, models, positions))
	if err != nil {
		t.Fatal(err)
	}
	if firstRisk.NetGreeks.Delta.Value != nil || firstRisk.Exposure.GrossOptionMarketValueUSD.Value != nil ||
		firstRisk.Exposure.GrossDeltaAdjustedExposureUSD.Value != nil || firstRisk.DrawdownPct.Value == nil {
		t.Fatalf("missing position inputs were replaced instead of reported unavailable: %+v", firstRisk)
	}
	if !contains(firstRisk.NetGreeks.Delta.Coverage.MissingItems, "missing-call-position") ||
		firstRisk.LimitEvaluations[0].Status != risk.PortfolioRiskLimitUnavailable ||
		firstRisk.LimitEvaluations[1].Status != risk.PortfolioRiskLimitUnavailable ||
		firstRisk.LimitEvaluations[2].Status != risk.PortfolioRiskLimitUnavailable {
		t.Fatalf("missing position did not make affected report checks unavailable: %+v", firstRisk)
	}
	firstJSON, _ := json.Marshal(firstRisk)
	secondJSON, _ := json.Marshal(secondRisk)
	if !bytes.Equal(firstJSON, secondJSON) {
		t.Fatal("same partial supplied positions produced different risk report bytes")
	}
}

func TestReplayFixtureRejectsMalformedDuplicateUnknownAndOversizedInputs(t *testing.T) {
	data := readRepositoryFixture(t)
	for name, candidate := range map[string][]byte{
		"truncated":                      data[:len(data)/2],
		"duplicate key":                  []byte(strings.Replace(string(data), `"schema_version": 1,`, `"schema_version": 1, "schema_version": 1,`, 1)),
		"case-folded duplicate root key": []byte(strings.Replace(string(data), `"schema_version": 1,`, `"schema_version": 1, "SCHEMA_VERSION": 2,`, 1)),
		"alternate-case nested key":      []byte(strings.Replace(string(data), `"spot": 500.0,`, `"spot": 500.0, "Spot": 500.0,`, 1)),
		"unknown account field":          []byte(strings.Replace(string(data), `"schema_version": 1,`, `"schema_version": 1, "account_number": "private-canary",`, 1)),
		"missing required spot":          []byte(strings.Replace(string(data), `"spot": 500.0,`, "", 1)),
	} {
		t.Run(name, func(t *testing.T) {
			for run := 0; run < 3; run++ {
				if _, got := parseReplayFixture(candidate); !errors.Is(got, ErrReplayFixtureInvalid) {
					t.Fatalf("run %d got error %v", run+1, got)
				}
			}
		})
	}
	if _, err := parseReplayFixture(bytes.Repeat([]byte(" "), maxReplayFixtureBytes+1)); !errors.Is(err, ErrReplayFixtureTooLarge) {
		t.Fatalf("oversized fixture error = %v", err)
	}
}

func TestLocalCapturePathRejectsTraversalAndSymlinks(t *testing.T) {
	if cleanAbsolutePath("relative/capture.json") || cleanAbsolutePath("/tmp/../capture.json") {
		t.Fatal("relative or traversal path passed local capture path validation")
	}
	temporary := t.TempDir()
	regularPath := filepath.Join(temporary, "capture.json")
	if err := os.WriteFile(regularPath, []byte("{}"), 0o600); err != nil {
		t.Fatal(err)
	}
	linkPath := filepath.Join(temporary, "capture-link.json")
	if err := os.Symlink(regularPath, linkPath); err != nil {
		t.Skipf("symlinks unavailable in test environment: %v", err)
	}
	if !cleanAbsolutePath(regularPath) || pathHasSymlinkComponent(regularPath) {
		t.Fatal("regular clean local capture path was rejected")
	}
	if runtime.GOOS != "linux" {
		t.Skip("descriptor-relative no-follow open is enabled for Linux delivery")
	}
	regularData, err := readBoundedRegularFile(regularPath)
	if err != nil || string(regularData) != "{}" {
		t.Fatalf("regular local capture read = %q, %v", regularData, err)
	}
	if !pathHasSymlinkComponent(linkPath) {
		t.Fatal("symlinked local capture path was accepted")
	}
	if _, err := readBoundedRegularFile(linkPath); !errors.Is(err, ErrReplayFixtureInvalid) {
		t.Fatalf("symlink read error = %v", err)
	}
}

func TestLocalCaptureRejectsFIFOWithoutBlocking(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("Linux descriptor-relative file checks are enabled for delivery")
	}
	fifoPath := filepath.Join(t.TempDir(), "capture.fifo")
	if err := createReplayTestFIFO(fifoPath); err != nil {
		t.Skipf("FIFO creation unavailable: %v", err)
	}
	readResult := make(chan error, 1)
	go func() {
		_, err := readBoundedRegularFile(fifoPath)
		readResult <- err
	}()
	select {
	case err := <-readResult:
		if !errors.Is(err, ErrReplayFixtureInvalid) {
			t.Fatalf("FIFO read error = %v, want non-regular file rejection", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("FIFO rejection blocked instead of failing promptly")
	}
}

func TestLocalCaptureRejectsOversizedFile(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("Linux descriptor-relative file checks are enabled for delivery")
	}
	oversizedPath := filepath.Join(t.TempDir(), "oversized.json")
	if err := os.WriteFile(oversizedPath, nil, 0o600); err != nil {
		t.Fatalf("create oversized-file test input: %v", err)
	}
	if err := os.Truncate(oversizedPath, maxReplayFixtureBytes+1); err != nil {
		t.Fatalf("size oversized-file test input: %v", err)
	}
	if _, err := readBoundedRegularFile(oversizedPath); !errors.Is(err, ErrReplayFixtureTooLarge) {
		t.Fatalf("oversized local file error = %v", err)
	}
}

func TestOptionalLocalRecordedCapture(t *testing.T) {
	path := os.Getenv("GELT_LOCAL_SPY_OPTIONS_CAPTURE")
	if path == "" {
		t.Skip("set GELT_LOCAL_SPY_OPTIONS_CAPTURE to an explicit sanitized local capture")
	}
	if runtime.GOOS != "linux" {
		t.Skip("descriptor-relative no-follow open is enabled for Linux delivery")
	}
	if !cleanAbsolutePath(path) {
		t.Fatal("local capture path must be clean and absolute")
	}
	data, err := readBoundedRegularFile(path)
	if err != nil {
		t.Fatal("local capture file rejected")
	}
	fixture, err := parseReplayFixture(data)
	if err != nil || fixture.Provenance.Kind != "local_recorded_capture" || fixture.Provenance.RedistributionStatus != "local_only_not_reviewed" {
		t.Fatal("local capture must remain separately labeled and non-redistributable")
	}
}

func reflectZeroOptionAnalyticsResult(value backtest.OptionAnalyticsResult) bool {
	return value.Marks == nil && value.Summary == (backtest.OptionAnalyticsSummary{})
}

func contains(values []string, target string) bool {
	for _, value := range values {
		if value == target {
			return true
		}
	}
	return false
}

// Synthetic collect-options wire records, independent of adapter internals.
func TestRecordedVerticalShadow(t *testing.T) {
	for _, root := range []string{"SPY", "QQQ", "IBIT"} {
		t.Run(root, func(t *testing.T) {
			var records []options.Snapshot
			for i, day := range []string{"2025-02-04", "2025-02-05", "2025-02-06"} {
				at, err := time.Parse(time.RFC3339, day+"T15:00:00Z")
				if err != nil {
					t.Fatal(err)
				}
				bid := []string{"3", "3.5", "4"}[i]
				ask := []string{"3.15", "3.65", "4.15"}[i]
				raw := []byte(fmt.Sprintf(`{"utc_date":"%[1]s","feed":"indicative","quotes":[{"symbol":"%[2]s250221P00100000","bid":"1","ask":"1.25","timestamp":"%[1]sT14:59:00Z"},{"symbol":"%[2]s250221P00105000","bid":"%[3]s","ask":"%[4]s","timestamp":"%[1]sT15:00:00Z"}]}`, day, root, bid, ask))
				records = append(records, options.Snapshot{Name: fmt.Sprintf("%x.json", sha256.Sum256(raw)), Data: raw, At: at})
			}
			replay, err := options.ReplaySnapshots(records, root, money.Int(104), money.Int(250), money.MustParse("0.65"), 2)
			if err != nil || len(replay.Marks) != 3 {
				t.Fatal(err)
			}
			first, last := replay.Marks[0].Book, replay.Marks[2].Book
			if first.Long != root+"250221P00105000" || first.Short != root+"250221P00100000" || first.Debit != money.Int(215) ||
				replay.Marks[1].Book.Remaining != 1 || last.Remaining != 0 || last.Realized != money.MustParse("57.4") || last.Equity != money.MustParse("307.4") {
				t.Fatal(replay)
			}
			raw, err := json.Marshal(replay)
			if err != nil || !bytes.Contains(raw, []byte(`"tier3_locked":true,"route":"ROUTE_SHADOW_ONLY","options_live_unlock_usd":"2500.00"`)) {
				t.Fatal("missing shadow locks")
			}
		})
	}
}
