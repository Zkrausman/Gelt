package main

import (
	"encoding/json"
	"flag"
	"io"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"gelt/internal/money"
	"gelt/internal/quotes"
)

const quoteGuardOp = "audit-quotes"

func auditQuotes(args []string, out io.Writer) error {
	fs := flag.NewFlagSet(quoteGuardOp, flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	var path string
	fs.Func("fixture", "", func(v string) error {
		if path != "" || !forwardLedgerPath(v) || !strings.HasSuffix(v, ".json") {
			return errOperator
		}
		path = v
		return nil
	})
	if slices.Contains(args, "--") || fs.Parse(args) != nil || fs.NArg() != 0 || path == "" {
		return errOperator
	}
	root, err := etfPrivateRoot(filepath.Dir(path))
	if err != nil {
		return errSnapshot
	}
	defer func() { _ = root.Close() }()
	raw, err := readPrivate(root, filepath.Base(path), 1<<20)
	if err != nil {
		return errSnapshot
	}
	f, err := decodeQuoteFixture(raw)
	if err != nil {
		return err
	}
	report, auditErr := quotes.Audit(f)
	if len(report.Quotes) != 0 {
		if err := json.NewEncoder(out).Encode(report); err != nil {
			return err
		}
	}
	return auditErr
}

// time.Parse silently truncates fractions beyond nanoseconds. Check the
// spelling first so that a boundary violation cannot disappear in parsing.
var quoteUTC = regexp.MustCompile(`^[0-9]{4}-[0-9]{2}-[0-9]{2}T[0-9]{2}:[0-9]{2}:[0-9]{2}(\.[0-9]{1,9})?Z$`)

func quoteInstant(value any) time.Time {
	s, _ := value.(string)
	if !quoteUTC.MatchString(s) {
		return time.Time{}
	}
	t, err := time.Parse(time.RFC3339Nano, s)
	if err != nil {
		return time.Time{}
	}
	return t
}

func quoteDecimal(value any) (money.Decimal, error) {
	s, _ := value.(string)
	if n, ok := value.(json.Number); ok {
		s = n.String()
	}
	d, err := money.ParseWireDecimal(s)
	if err != nil {
		return money.Decimal{}, errSnapshot
	}
	return money.Parse(d.String())
}

func quoteMillis(value any) (int64, error) {
	n, ok := value.(json.Number)
	if !ok {
		return 0, errSnapshot
	}
	return n.Int64()
}

func decodeQuoteFixture(raw []byte) (quotes.Fixture, error) {
	// The token walk rejects duplicate keys at every level. Select exact key
	// names so encoding/json's case-folding cannot override the safety flags.
	obj, err := decodeChainPage(raw)
	if err != nil || len(obj) != 8 || obj["synthetic"] != true || obj["tier3_locked"] != true ||
		obj["quotes"] != json.Delim('[') {
		return quotes.Fixture{}, errSnapshot
	}
	locked, ok := obj["reject_locked"].(bool)
	age, ageErr := quoteMillis(obj["max_age_ms"])
	skew, skewErr := quoteMillis(obj["max_skew_ms"])
	spread, spreadErr := quoteDecimal(obj["max_spread_bps"])
	asOf := quoteInstant(obj["as_of"])
	if !ok || ageErr != nil || skewErr != nil || spreadErr != nil || asOf.IsZero() {
		return quotes.Fixture{}, errSnapshot
	}
	f := quotes.Fixture{
		Synthetic: true, Tier3Locked: true, AsOf: asOf, MaxAgeMS: age,
		MaxSkewMS: skew, MaxSpreadBPS: spread, RejectLocked: locked,
	}
	// decodeChainPage validates arrays but only retains their delimiter.
	var envelope struct {
		Quotes []json.RawMessage `json:"quotes"`
	}
	if json.Unmarshal(raw, &envelope) != nil {
		return quotes.Fixture{}, errSnapshot
	}
	for _, row := range envelope.Quotes {
		fields, err := decodeChainPage(row)
		if err != nil || len(fields) != 5 {
			return quotes.Fixture{}, errSnapshot
		}
		id, _ := fields["id"].(string)
		symbol, _ := fields["symbol"].(string)
		bid, bidErr := quoteDecimal(fields["bid_usd"])
		ask, askErr := quoteDecimal(fields["ask_usd"])
		if bidErr != nil || askErr != nil {
			return quotes.Fixture{}, errSnapshot
		}
		f.Quotes = append(f.Quotes, quotes.Observation{
			ID: id, Symbol: symbol, At: quoteInstant(fields["timestamp"]), Bid: bid, Ask: ask,
		})
	}
	return f, nil
}
