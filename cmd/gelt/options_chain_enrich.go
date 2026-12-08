package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"gelt/pkg/pricing"
)

const (
	optionsChainEnrichMaxInputBytes  = 4 << 20
	optionsChainEnrichMaxOutputBytes = 8 << 20
)

const optionsChainEnrichHelp = `Usage: gelt options-chain --enrich INPUT.json --spot PRICE --rate RATE --as-of RFC3339 [--max-quote-age DURATION]

Enriches one explicitly supplied terminal option-chain JSON page (maximum 4 MiB)
with midpoint implied volatility and European Black-Scholes Greeks. Spot, rate,
as-of time and quote-age limit are caller supplied. Dividend yield is assumed to
be zero and option expiration is modeled at 16:00 America/New_York on its OCC
expiration date. Output retains the supplied JSON and marks source provenance as
caller-supplied and unverified. Missing, crossed, stale or illiquid quotes never
receive modeled values. Default maximum quote age is 15m; valid range is 0s..24h.
This is offline descriptive analysis only: no configuration, credentials,
provider, network, recommendation, order, or execution is used. Use -- before a
path beginning with a dash. --help and -h show this text.
`

type chainEnrichArgs struct {
	path, asOf string
	spot, rate float64
	maxAge     time.Duration
}

type chainEnrichReport struct {
	Analysis chainEnrichAnalysis `json:"analysis"`
	Input    json.RawMessage     `json:"input"`
}

type chainEnrichAnalysis struct {
	DataBasis      string              `json:"data_basis"`
	Model          string              `json:"model"`
	AsOf           time.Time           `json:"as_of"`
	Spot           float64             `json:"spot"`
	Rate           float64             `json:"risk_free_rate"`
	DividendYield  float64             `json:"dividend_yield"`
	MaxQuoteAge    string              `json:"max_quote_age"`
	ExpirationRule string              `json:"expiration_time_convention"`
	Options        []chainEnrichOption `json:"options"`
}

type chainEnrichOption struct {
	Symbol     string     `json:"symbol"`
	Expiration string     `json:"expiration"`
	Type       string     `json:"type"`
	Strike     float64    `json:"strike"`
	Bid        *float64   `json:"bid"`
	Ask        *float64   `json:"ask"`
	Midpoint   *float64   `json:"midpoint"`
	QuoteAt    *time.Time `json:"quote_at"`
	Flags      []string   `json:"flags"`
	ImpliedVol *float64   `json:"implied_volatility"`
	Delta      *float64   `json:"delta"`
	Gamma      *float64   `json:"gamma"`
	Vega       *float64   `json:"vega"`
	Theta      *float64   `json:"theta"`
	Rho        *float64   `json:"rho"`
}

func parseChainEnrichArgs(args []string) (chainEnrichArgs, error) {
	out := chainEnrichArgs{maxAge: 15 * time.Minute}
	seen := map[string]bool{}
	positionals := []string{}
	values := map[string]string{}
	expecting := ""
	positionalOnly := false
	for _, arg := range args {
		if expecting != "" {
			if arg == "--" || strings.HasPrefix(arg, "--") || arg == "" {
				return chainEnrichArgs{}, fmt.Errorf("arguments")
			}
			values[expecting] = arg
			expecting = ""
			continue
		}
		if positionalOnly {
			positionals = append(positionals, arg)
			continue
		}
		if arg == "--" {
			positionalOnly = true
			continue
		}
		if !strings.HasPrefix(arg, "--") {
			if strings.HasPrefix(arg, "-") {
				return chainEnrichArgs{}, fmt.Errorf("arguments")
			}
			positionals = append(positionals, arg)
			continue
		}
		name, value, hasValue := strings.Cut(strings.TrimPrefix(arg, "--"), "=")
		if name == "help" || name == "h" || seen[name] {
			return chainEnrichArgs{}, fmt.Errorf("arguments")
		}
		seen[name] = true
		if name != "spot" && name != "rate" && name != "as-of" && name != "max-quote-age" {
			return chainEnrichArgs{}, fmt.Errorf("arguments")
		}
		if !hasValue {
			expecting = name
			continue
		}
		if value == "" {
			return chainEnrichArgs{}, fmt.Errorf("arguments")
		}
		values[name] = value
	}
	if expecting != "" || len(positionals) != 1 || values["spot"] == "" || values["rate"] == "" || values["as-of"] == "" {
		return chainEnrichArgs{}, fmt.Errorf("arguments")
	}
	spot, e1 := strconv.ParseFloat(values["spot"], 64)
	rate, e2 := strconv.ParseFloat(values["rate"], 64)
	asOf, e3 := time.Parse(time.RFC3339Nano, values["as-of"])
	if e1 != nil || e2 != nil || e3 != nil || math.IsNaN(spot) || math.IsInf(spot, 0) || math.IsNaN(rate) || math.IsInf(rate, 0) || spot < .01 || spot > 1e6 || rate < -1 || rate > 1 {
		return chainEnrichArgs{}, fmt.Errorf("arguments")
	}
	if raw := values["max-quote-age"]; raw != "" {
		age, err := time.ParseDuration(raw)
		if err != nil || age < 0 || age > 24*time.Hour {
			return chainEnrichArgs{}, fmt.Errorf("arguments")
		}
		out.maxAge = age
	}
	out.path, out.spot, out.rate, out.asOf = positionals[0], spot, rate, asOf.UTC().Truncate(time.Nanosecond).Format(time.RFC3339Nano)
	return out, nil
}

func runOptionsChainEnrich(args []string, stdout, stderr io.Writer) int {
	fail := func(code string) int {
		if stderr != nil {
			_, _ = fmt.Fprintln(stderr, "options-chain: "+code)
		}
		return 1
	}
	if len(args) == 1 && (args[0] == "--help" || args[0] == "-h") {
		if stdout == nil {
			return fail("output_error")
		}
		if n, err := io.WriteString(stdout, optionsChainEnrichHelp); err != nil || n != len(optionsChainEnrichHelp) {
			return fail("output_error")
		}
		return 0
	}
	selection, err := parseChainEnrichArgs(args)
	if err != nil {
		return fail("invalid_arguments")
	}
	if stdout == nil {
		return fail("output_error")
	}
	f, err := openOfflineCSV(selection.path)
	if err != nil {
		return fail("input_file")
	}
	raw, readErr := io.ReadAll(io.LimitReader(f, optionsChainEnrichMaxInputBytes+1))
	closeErr := f.Close()
	if readErr != nil || closeErr != nil {
		return fail("input_file")
	}
	if len(raw) > optionsChainEnrichMaxInputBytes {
		return fail("resource_limit")
	}
	if !validChainEnrichJSON(raw) {
		return fail("invalid_input")
	}
	options, err := enrichOptionChain(raw, selection)
	if err != nil {
		return fail("invalid_input")
	}
	asOf, _ := time.Parse(time.RFC3339Nano, selection.asOf)
	report := chainEnrichReport{Input: append(json.RawMessage(nil), raw...), Analysis: chainEnrichAnalysis{
		DataBasis: "caller_supplied_unverified", Model: "European Black-Scholes; descriptive only",
		AsOf: asOf, Spot: selection.spot, Rate: selection.rate, DividendYield: 0,
		MaxQuoteAge: selection.maxAge.String(), ExpirationRule: "16:00 America/New_York on OCC expiration date",
		Options: options,
	}}
	body, err := json.MarshalIndent(report, "", "  ")
	if err != nil {
		return fail("report_error")
	}
	body = append(body, '\n')
	if len(body) > optionsChainEnrichMaxOutputBytes {
		return fail("report_too_large")
	}
	if n, err := stdout.Write(body); err != nil || n != len(body) {
		return fail("output_error")
	}
	return 0
}

func enrichOptionChain(raw []byte, selection chainEnrichArgs) ([]chainEnrichOption, error) {
	var root map[string]json.RawMessage
	if err := json.Unmarshal(raw, &root); err != nil {
		return nil, err
	}
	if b, ok := root["next_page_token"]; !ok || string(bytes.TrimSpace(b)) != "null" {
		return nil, fmt.Errorf("page")
	}
	snapshotObject := bytes.TrimSpace(root["snapshots"])
	if len(snapshotObject) == 0 || snapshotObject[0] != '{' {
		return nil, fmt.Errorf("snapshots")
	}
	var snapshots map[string]json.RawMessage
	if err := json.Unmarshal(root["snapshots"], &snapshots); err != nil || len(snapshots) > 2000 {
		return nil, fmt.Errorf("snapshots")
	}
	keys := make([]string, 0, len(snapshots))
	for key := range snapshots {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	result := make([]chainEnrichOption, 0, len(keys))
	asOf, _ := time.Parse(time.RFC3339Nano, selection.asOf)
	zone, err := time.LoadLocation("America/New_York")
	if err != nil {
		return nil, err
	}
	for _, symbol := range keys {
		identity, ok := parseEnrichOCC(symbol)
		if !ok {
			return nil, fmt.Errorf("symbol")
		}
		row := chainEnrichOption{Symbol: symbol, Expiration: identity.expiry, Type: identity.optionType, Strike: identity.strike, Flags: []string{}}
		var snapshot map[string]json.RawMessage
		if err := json.Unmarshal(snapshots[symbol], &snapshot); err != nil {
			return nil, err
		}
		if snapshot == nil {
			return nil, fmt.Errorf("snapshot")
		}
		quoteRaw, exists := snapshot["latestQuote"]
		if !exists || string(bytes.TrimSpace(quoteRaw)) == "null" {
			row.Flags = append(row.Flags, "missing_quote")
			result = append(result, row)
			continue
		}
		var quote map[string]json.RawMessage
		if err := json.Unmarshal(quoteRaw, &quote); err != nil {
			return nil, err
		}
		bid, bidOK := jsonFiniteNumber(quote["bp"])
		ask, askOK := jsonFiniteNumber(quote["ap"])
		bidSize, bidSizeOK := jsonFiniteInteger(quote["bs"])
		askSize, askSizeOK := jsonFiniteInteger(quote["as"])
		if bidOK {
			row.Bid = &bid
		}
		if askOK {
			row.Ask = &ask
		}
		if !bidOK || !askOK {
			row.Flags = append(row.Flags, "missing_quote")
		}
		var quotedAt time.Time
		var ts string
		tsErr := json.Unmarshal(quote["t"], &ts)
		if tsErr == nil {
			quotedAt, tsErr = time.Parse(time.RFC3339Nano, ts)
		}
		if tsErr != nil || quotedAt.IsZero() {
			row.Flags = append(row.Flags, "missing_quote_timestamp")
		} else {
			quotedAt = quotedAt.UTC()
			row.QuoteAt = &quotedAt
			if quotedAt.After(asOf) || asOf.Sub(quotedAt) > selection.maxAge {
				row.Flags = append(row.Flags, "stale_quote")
			}
		}
		if bidOK && askOK && ask < bid {
			row.Flags = append(row.Flags, "crossed_market")
		}
		if bidOK && askOK && ask == bid {
			row.Flags = append(row.Flags, "locked_market")
		}
		if bidOK && askOK && (bid <= 0 || !bidSizeOK || !askSizeOK || bidSize <= 0 || askSize <= 0) {
			row.Flags = append(row.Flags, "illiquid")
		}
		if bidOK && askOK && ask >= bid {
			mid := bid + (ask-bid)/2
			row.Midpoint = &mid
		}
		if row.Midpoint == nil || hasAnyFlag(row.Flags, "missing_quote", "missing_quote_timestamp", "crossed_market", "locked_market", "illiquid", "stale_quote") {
			result = append(result, row)
			continue
		}
		expiryTime := time.Date(identity.date.Year(), identity.date.Month(), identity.date.Day(), 16, 0, 0, 0, zone).UTC()
		years := expiryTime.Sub(asOf).Hours() / (24 * 365)
		if years <= 0 {
			row.Flags = append(row.Flags, "expired_or_at_expiration")
			result = append(result, row)
			continue
		}
		inputs := pricing.Inputs{Option: pricing.OptionType(identity.optionType), Spot: selection.spot, Strike: identity.strike, Years: years, Rate: selection.rate, DividendYield: 0, Volatility: .2}
		iv, err := pricing.ImpliedVolatility(inputs, *row.Midpoint)
		if err != nil {
			row.Flags = append(row.Flags, "iv_unavailable")
			result = append(result, row)
			continue
		}
		inputs.Volatility = iv
		model, err := pricing.Calculate(inputs)
		if err != nil || !model.GreeksAvailable {
			row.Flags = append(row.Flags, "greeks_unavailable")
			result = append(result, row)
			continue
		}
		row.ImpliedVol = &iv
		row.Delta, row.Gamma, row.Vega, row.Theta, row.Rho = &model.Delta, &model.Gamma, &model.Vega, &model.Theta, &model.Rho
		result = append(result, row)
	}
	return result, nil
}

type enrichOCCIdentity struct {
	date       time.Time
	expiry     string
	optionType string
	strike     float64
}

func parseEnrichOCC(symbol string) (enrichOCCIdentity, bool) {
	if len(symbol) < 16 || len(symbol) > 21 {
		return enrichOCCIdentity{}, false
	}
	i := len(symbol) - 15
	root, datePart, right, strikePart := symbol[:i], symbol[i:i+6], symbol[i+6:i+7], symbol[i+7:]
	if len(root) < 1 || len(root) > 6 || !isUpperAlpha(root) || (right != "C" && right != "P") || len(strikePart) != 8 {
		return enrichOCCIdentity{}, false
	}
	for _, r := range datePart + strikePart {
		if r < '0' || r > '9' {
			return enrichOCCIdentity{}, false
		}
	}
	date, err := time.Parse("20060102", "20"+datePart)
	strikeInt, strikeErr := strconv.ParseInt(strikePart, 10, 64)
	if err != nil || strikeErr != nil || strikeInt == 0 {
		return enrichOCCIdentity{}, false
	}
	return enrichOCCIdentity{date: date, expiry: date.Format("2006-01-02"), optionType: map[string]string{"C": "call", "P": "put"}[right], strike: float64(strikeInt) / 1000}, true
}

func isUpperAlpha(s string) bool {
	for _, r := range s {
		if r < 'A' || r > 'Z' {
			return false
		}
	}
	return s != ""
}

func jsonFiniteNumber(raw json.RawMessage) (float64, bool) {
	var n json.Number
	if json.Unmarshal(raw, &n) != nil {
		return 0, false
	}
	v, err := strconv.ParseFloat(string(n), 64)
	return v, err == nil && !math.IsNaN(v) && !math.IsInf(v, 0) && v >= 0
}

func jsonFiniteInteger(raw json.RawMessage) (float64, bool) {
	v, ok := jsonFiniteNumber(raw)
	return v, ok && math.Trunc(v) == v
}

func hasAnyFlag(flags []string, wanted ...string) bool {
	for _, f := range flags {
		for _, w := range wanted {
			if f == w {
				return true
			}
		}
	}
	return false
}

// validChainEnrichJSON rejects invalid UTF-8, duplicate object keys at every
// depth, malformed JSON and trailing values while leaving source fields open.
func validChainEnrichJSON(data []byte) bool {
	if len(data) == 0 || !utf8.Valid(data) {
		return false
	}
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.UseNumber()
	var value func() error
	value = func() error {
		tok, err := decoder.Token()
		if err != nil {
			return err
		}
		delim, ok := tok.(json.Delim)
		if !ok {
			return nil
		}
		switch delim {
		case '{':
			seen := map[string]struct{}{}
			for decoder.More() {
				keyToken, err := decoder.Token()
				if err != nil {
					return err
				}
				key, ok := keyToken.(string)
				if !ok {
					return fmt.Errorf("key")
				}
				if _, exists := seen[key]; exists {
					return fmt.Errorf("duplicate")
				}
				seen[key] = struct{}{}
				if err := value(); err != nil {
					return err
				}
			}
			_, err = decoder.Token()
			return err
		case '[':
			for decoder.More() {
				if err := value(); err != nil {
					return err
				}
			}
			_, err = decoder.Token()
			return err
		default:
			return fmt.Errorf("delimiter")
		}
	}
	if err := value(); err != nil {
		return false
	}
	_, err := decoder.Token()
	return err == io.EOF
}
