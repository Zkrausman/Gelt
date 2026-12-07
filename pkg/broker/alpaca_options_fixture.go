package broker

import "fmt"

const (
	OptionsChainFixtureMaxPages     = optionsPageCap
	OptionsChainFixtureMaxPageBytes = optionsFixtureBodyLimit
)

// ReplayOptionsChainFixture validates explicitly supplied page bodies in their
// declared order. It shares the reader's parser and display rules, but never
// constructs a client, reads credentials, or follows a token over the network.
// Tokens establish local continuation shape only, not provenance or linkage to
// an actual provider request. No partial report is returned on failure.
func ReplayOptionsChainFixture(underlying, expiry, feed string, pages [][]byte) (OptionsReadReport, error) {
	if !optionsRoot.MatchString(underlying) || !validOptionsDate(expiry) || !validOptionsFeed(feed) || len(pages) == 0 {
		return OptionsReadReport{}, ErrOptionsReadConfig
	}
	if len(pages) > optionsPageCap {
		return OptionsReadReport{}, ErrOptionsReadPageLimit
	}
	rows := make(map[string]string)
	seenTokens := make(map[string]bool)
	for i, body := range pages {
		if len(body) > optionsFixtureBodyLimit {
			return OptionsReadReport{}, ErrOptionsReadResponse
		}
		obj, err := decodeOptionsObject(body)
		if err != nil {
			return OptionsReadReport{}, err
		}
		pageRows, err := snapshotDisplayRows(obj, func(symbol string) bool {
			id, ok := parseOptionIdentity(symbol)
			return ok && id.root == underlying && id.date == expiry
		}, optionsPageSize)
		if err != nil {
			return OptionsReadReport{}, err
		}
		for _, row := range pageRows {
			if _, exists := rows[row.symbol]; exists {
				return OptionsReadReport{}, ErrOptionsReadResponse
			}
			rows[row.symbol] = row.text
		}
		token, present := obj["next_page_token"]
		if !present {
			return OptionsReadReport{}, ErrOptionsReadResponse
		}
		if token == nil {
			if i != len(pages)-1 {
				return OptionsReadReport{}, ErrOptionsReadResponse
			}
			heading := fmt.Sprintf("Supplied fixture option chain — declared underlying=%s expiry=%s", underlying, expiry)
			report := renderOptionsReport(heading, feed, rows, nil, len(pages))
			report.Text = "OFFLINE FIXTURE ONLY — live lookup, source and page linkage unverified\n" + report.Text
			return report, nil
		}
		next, ok := token.(string)
		if !ok || !validOptionsCursorShape(next) || seenTokens[next] || len(pageRows) == 0 {
			return OptionsReadReport{}, ErrOptionsReadResponse
		}
		if i == optionsPageCap-1 {
			return OptionsReadReport{}, ErrOptionsReadPageLimit
		}
		seenTokens[next] = true
	}
	return OptionsReadReport{}, ErrOptionsReadResponse // missing terminal page
}
