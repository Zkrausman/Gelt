package broker

import "sort"

// SuppliedOptionQuote contains exact observed JSON number lexemes, not a
// modeled fill or a statement of actual market provenance.
type SuppliedOptionQuote struct {
	Bid, Ask, Timestamp string
}

// SuppliedOptionObservation distinguishes a missing requested symbol from a
// returned snapshot with no quote, and both from a present zero-valued bid.
type SuppliedOptionObservation struct {
	Symbol   string
	Returned bool
	Quote    *SuppliedOptionQuote
}

// SuppliedOptionsPage is a read-only decoded page; source, entitlement and
// freshness are unverified. It carries no authority to journal or trade.
type SuppliedOptionsPage struct {
	Report       OptionsReadReport
	Observations []SuppliedOptionObservation
}

// DecodeSuppliedOptionSnapshots uses the same selection and response parser
// as ReadSnapshots. It accepts only a complete supplied terminal page: no
// provider calls, credentials, cursor following, file I/O or implicit values.
func DecodeSuppliedOptionSnapshots(raw []byte, symbols []string, declaredFeed string) (SuppliedOptionsPage, error) {
	selected, err := selectedOptionsSymbols(symbols, declaredFeed)
	if err != nil {
		return SuppliedOptionsPage{}, err
	}
	if len(raw) > optionsFixtureBodyLimit {
		return SuppliedOptionsPage{}, ErrOptionsReadResponse
	}
	obj, err := decodeOptionsObject(raw)
	if err != nil {
		return SuppliedOptionsPage{}, err
	}
	token, present := obj["next_page_token"]
	if !present || token != nil {
		return SuppliedOptionsPage{}, ErrOptionsReadResponse
	}
	rows, err := snapshotDisplayRows(obj, func(symbol string) bool { return selected[symbol] }, optionsPageSize)
	if err != nil {
		return SuppliedOptionsPage{}, err
	}
	bySymbol := make(map[string]optionDisplayRow, len(rows))
	display := make(map[string]string, len(rows))
	for _, row := range rows {
		bySymbol[row.symbol] = row
		display[row.symbol] = row.text
	}
	ordered := make([]string, 0, len(selected))
	for symbol := range selected {
		ordered = append(ordered, symbol)
	}
	sort.Strings(ordered)
	observations := make([]SuppliedOptionObservation, 0, len(ordered))
	for _, symbol := range ordered {
		row, returned := bySymbol[symbol]
		observations = append(observations, SuppliedOptionObservation{
			Symbol: symbol, Returned: returned, Quote: row.quote,
		})
	}
	return SuppliedOptionsPage{
		Report:       renderOptionsReport("Supplied option snapshots (source unverified)", declaredFeed, display, selected, 1),
		Observations: observations,
	}, nil
}
