package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"slices"
	"strings"
	"testing"
	"time"

	"gelt/pkg/broker"
	"gelt/pkg/shadow"
)

func marketArgs() []string {
	return []string{"--paper-read", "options", "indicative", "DEMO", "2027-01-15", "DEMO270115P00090000", "DEMO270115P00095000",
		"DEMO270115C00100000", "DEMO270115C00105000", "DEMO270115C00110000", "5s", "5"}
}

func TestShadowMarketOptionPath(t *testing.T) {
	at := time.Date(2026, 12, 15, 16, 0, 0, 0, time.UTC)
	for _, tc := range []struct {
		name   string
		code   int
		reason string
	}{
		{"complete", 2, "indicative_only"}, {"L missing", 3, "missing_symbol"}, {"L no quote", 3, "missing_quote"},
		{"L stale", 3, "stale_quote"}, {"L no bid", 3, "missing_quote"}, {"L wide", 3, "wide_spread"},
		{"L after page", 3, "quote_after_receipt"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			args := marketArgs()
			loads, calls := 0, 0
			reads := shadowMarketIO{now: func() time.Time { return at }, load: func() (optionsPaperConfig, error) {
				loads++
				return parseOptionsPaperEnv(mockOptionsEnv)
			}, chain: func(ctx context.Context, config optionsPaperConfig, w shadow.OptionWatch) (broker.IndicativeChain, error) {
				calls++
				if config.base != "https://paper-api.alpaca.markets" || config.key != "synthetic-key" || config.secret != "synthetic-secret" ||
					w.Underlying != args[3] || w.Expiry != args[4] || !slices.Equal(w.Symbols(), args[5:10]) || w.MaxAge != 5*time.Second || w.MaxSpreadCents != 5 {
					t.Fatal("paper scope or watch selection mismatch")
				}
				if _, ok := ctx.Deadline(); !ok {
					t.Fatal("missing session deadline")
				}
				read := broker.MarketRead{Started: at, Receipts: []time.Time{at, at.Add(time.Millisecond)}, AsOf: at.Add(2 * time.Millisecond)}
				data := broker.IndicativeChain{MarketRead: read, Underlying: w.Underlying, Expiry: w.Expiry, Feed: "indicative", Rows: map[string]broker.ChainQuote{}}
				for i, symbol := range w.Symbols() {
					q := broker.ChainQuote{Symbol: symbol, Page: 1 + i%2, QuotePresent: true, QuoteAt: at, Bid: "1.03", Ask: "1.05"}
					if symbol == w.LCall {
						switch tc.name {
						case "L missing":
							continue
						case "L no quote":
							q.QuotePresent = false
						case "L stale":
							q.QuoteAt = at.Add(-5 * time.Second)
						case "L no bid":
							q.Bid = ""
						case "L wide":
							q.Ask = "1.09"
						case "L after page":
							q.QuoteAt = read.Receipts[q.Page-1].Add(time.Nanosecond)
						}
					}
					data.Rows[symbol] = q
				}
				return data, nil
			}}
			var out, diag bytes.Buffer
			code := reads.run(t.Context(), args, &out, &diag)
			var receipt shadow.MarketObservation
			if loads != 1 || calls != 1 || code != tc.code || diag.Len() != 0 || strings.Contains(out.String(), "synthetic-") ||
				json.Unmarshal(out.Bytes(), &receipt) != nil || len(receipt.Candidates) != 3 || receipt.Candidates[1].Candidate != "L" ||
				receipt.Candidates[1].Reason != tc.reason || receipt.Candidates[1].Action != "skip" || receipt.Candidates[2].Reason != "indicative_only" ||
				receipt.Candidates[0].Legs[0] != receipt.Candidates[2].Legs[0] || receipt.Candidates[0].Legs[1] != receipt.Candidates[2].Legs[1] {
				t.Fatalf("bad receipt: loads=%d calls=%d code=%d bytes=%d error=%q", loads, calls, code, out.Len(), diag.String())
			}
			if bytes.Contains(out.Bytes(), []byte(`"diagnostic_intent"`)) {
				t.Fatal("cash intent appeared without an explicit request")
			}

			// Identical read, with an independent caller declaration. Every
			// existing field, including the call evidence and skips, must agree.
			var cash, cashDiag bytes.Buffer
			cashCode := reads.run(t.Context(), append(args, "--l-cash-intent"), &cash, &cashDiag)
			if cashCode != code || loads != 2 || calls != 2 || cashDiag.Len() != 0 {
				t.Fatalf("cash changed the read: loads=%d calls=%d code=%d error=%q", loads, calls, cashCode, cashDiag.String())
			}
			receipt.Candidates[1].DiagnosticIntent = "deliberate_cash"
			want, err := json.Marshal(receipt)
			if err != nil || !bytes.Contains(cash.Bytes(), []byte(`"diagnostic_intent":"deliberate_cash"`)) ||
				!bytes.Equal(cash.Bytes(), append(want, '\n')) {
				t.Fatal("expected only L's diagnostic_intent to change")
			}
		})
	}
}

func TestShadowMarketCashIntentRecordedTiming(t *testing.T) {
	// #281's sanitized single-page receipt supplies timing and spreads.
	// Symbols and price levels are fictional. The original read had no intent.
	start := time.Date(2026, 12, 15, 15, 24, 45, 399174353, time.UTC)
	read := broker.MarketRead{Started: start, Receipts: []time.Time{start.Add(329869679 * time.Nanosecond)},
		AsOf: start.Add(363898292 * time.Nanosecond)}
	ages := [...]time.Duration{644699709, 480290087, 519399981, 866184397, 1079839017} // nanoseconds
	asks := [...]string{"1.10", "1.10", "1.05", "1.10", "1.07"}
	reads := shadowMarketIO{
		now:  func() time.Time { return start },
		load: func() (optionsPaperConfig, error) { return parseOptionsPaperEnv(mockOptionsEnv) },
		chain: func(_ context.Context, _ optionsPaperConfig, w shadow.OptionWatch) (broker.IndicativeChain, error) {
			rows := make(map[string]broker.ChainQuote)
			for i, symbol := range w.Symbols() {
				rows[symbol] = broker.ChainQuote{Symbol: symbol, Page: 1, QuotePresent: true,
					QuoteAt: read.AsOf.Add(-ages[i]), Bid: "1.00", Ask: asks[i]}
			}
			return broker.IndicativeChain{MarketRead: read, Underlying: w.Underlying, Expiry: w.Expiry, Feed: "indicative", Rows: rows}, nil
		},
	}
	args := marketArgs()
	args[10], args[11] = "2m", "30"
	for _, intent := range []string{"", "deliberate_cash"} {
		input := args
		if intent != "" {
			input = append(input, "--l-cash-intent")
		}
		var out, diag bytes.Buffer
		var got shadow.MarketObservation
		if reads.run(t.Context(), input, &out, &diag) != 3 || diag.Len() != 0 || json.Unmarshal(out.Bytes(), &got) != nil ||
			got.Status != "incomplete" || len(got.Candidates) != 3 {
			t.Fatal("expected the recorded incomplete observation")
		}
		v, call, c := got.Candidates[0], got.Candidates[1], got.Candidates[2]
		if v.Reason != "quote_skew" || c.Reason != "quote_skew" || v.DiagnosticIntent != "" || c.DiagnosticIntent != "" ||
			call.Candidate != "L" || call.Action != "skip" || call.Reason != "indicative_only" || call.DiagnosticIntent != intent ||
			len(call.Legs) != 1 || call.Legs[0].Symbol != args[7] || call.Legs[0].Reason != "quote_only" ||
			got.AsOf.Sub(call.Legs[0].QuoteAt) != ages[2] || call.Legs[0].AskCents-call.Legs[0].BidCents != 5 {
			t.Fatal("diagnostic intent and observed quote evidence diverged")
		}
	}
}

func TestShadowMarketBarsDoNotLoadCredentials(t *testing.T) {
	for _, pair := range []string{"BTC/USD", "ETH/USD"} {
		t.Run(pair, func(t *testing.T) {
			calls := 0
			reads := shadowMarketIO{bars: func(_ context.Context, asked string, count int) (broker.CryptoWindow, error) {
				calls++
				if asked != pair || count != 1 {
					t.Fatal("pair or count changed")
				}
				end := time.Date(2026, 12, 15, 0, 0, 0, 0, time.UTC)
				return broker.CryptoWindow{Pair: pair,
					MarketRead: broker.MarketRead{Started: end, Receipts: []time.Time{end.Add(time.Second)}, AsOf: end.Add(time.Second)},
					Bars:       []broker.CryptoBar{{Page: 1, Start: end.Add(-5 * time.Minute), Open: "9", Low: "9", High: "10", Close: "10", Volume: "0"}}}, nil
			}}
			for _, tc := range []struct {
				age    string
				code   int
				status string
			}{{"1s", 0, "observed"}, {"999ms", 3, "incomplete"}} {
				var out, diag bytes.Buffer
				args := []string{"--paper-read", "bars", pair, "1", tc.age}
				code := reads.run(t.Context(), args, &out, &diag)
				var receipt shadow.MarketObservation
				if code != tc.code || diag.Len() != 0 || json.Unmarshal(out.Bytes(), &receipt) != nil || receipt.Status != tc.status ||
					receipt.Pair != pair || receipt.Rights != "unverified" || (code == 0) != (len(receipt.Bars) == 1) {
					t.Fatalf("bar receipt failure: code=%d bytes=%d", code, out.Len())
				}
			}
			if calls != 2 {
				t.Fatal("unexpected retry")
			}
		})
	}
}

func TestShadowMarketDeniedBeforeIO(t *testing.T) {
	now := time.Date(2026, 12, 15, 16, 0, 0, 0, time.UTC)
	reads := shadowMarketIO{now: func() time.Time { return now }}
	for _, args := range [][]string{
		append(marketArgs(), "--l-cash-intent", "--l-cash-intent"),
		append(marketArgs(), "--l-cash-intent=true"),
		append(marketArgs(), "--l-cash-intent", "--force"),
		append(marketArgs()[:11], "--l-cash-intent"),
		{"--paper-read", "bars", "BTC/USD", "1", "5m", "--l-cash-intent"},
	} {
		assertMarketDenial(t, reads, t.Context(), args, "invalid_arguments")
	}
	for _, symbol := range []string{"", "cash", "--l-cash-intent", "DEMO270115P00100000", "OTHER270115C00100000"} {
		args := append(marketArgs(), "--l-cash-intent")
		args[7] = symbol
		assertMarketDenial(t, reads, t.Context(), args, "invalid_arguments")
	}
	for _, args := range [][]string{{}, {"options"}, marketArgs()[:11], append(marketArgs(), "--force"),
		{"--paper-read", "bars", "BTC/USD", "1", "-5s"}, {"--paper-read", "bars", "ETH/USD", "101", "5s"},
		{"--paper-read", "bars", "BTC/USDT", "1", "5s"}, {"--paper-read", "bars", "ETH/USD", "0", "1m"},
		{"--paper-read", "bars", "BTC/USD", "1", "1m", "--key=synthetic-private"}} {
		assertMarketDenial(t, reads, t.Context(), args, "invalid_arguments")
	}
	for _, tc := range []struct {
		i     int
		value string
	}{
		{0, "--live"}, {1, "account"}, {2, "opra"}, {3, "DEMO/"}, {4, "2026-12-15"}, {5, "DEMO270115P00096000"},
		{6, "DEMO270115C00095000"}, {7, "DEMO270115P00100000"}, {7, "OTHER270115C00100000"},
		{7, "DEMO270122C00100000"}, {7, "DEMO270115C00000000"}, {7, "DEMO270115C+0100000"},
		{8, "DEMO270115C00095000"}, {9, "DEMO270115C00105000"}, {10, "25h"}, {11, "0"},
	} {
		args := marketArgs()
		args[tc.i] = tc.value
		assertMarketDenial(t, reads, t.Context(), args, "invalid_arguments")
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	assertMarketDenial(t, reads, ctx, marketArgs(), "read_unavailable")
	assertMarketDenial(t, reads, ctx, []string{"--paper-read", "bars", "BTC/USD", "1", "1m"}, "read_unavailable")
	now = time.Date(2026, 12, 24, 18, 0, 0, 0, time.UTC)
	assertMarketDenial(t, reads, t.Context(), marketArgs(), "unsupported_session")
	now = now.Add(-time.Second)
	reads.load = func() (optionsPaperConfig, error) {
		now = now.Add(time.Second)
		return parseOptionsPaperEnv(mockOptionsEnv)
	}
	assertMarketDenial(t, reads, t.Context(), marketArgs(), "unsupported_session")
}

func TestShadowMarketErrorsAreSanitized(t *testing.T) {
	reads := shadowMarketIO{now: func() time.Time { return time.Date(2026, 12, 15, 16, 0, 0, 0, time.UTC) },
		load: func() (optionsPaperConfig, error) { return optionsPaperConfig{}, errors.New("synthetic-private") }}
	assertMarketDenial(t, reads, t.Context(), marketArgs(), "invalid_configuration")
	cashArgs := append(marketArgs(), "--l-cash-intent")
	assertMarketDenial(t, reads, t.Context(), cashArgs, "invalid_configuration")
	reads.load = func() (optionsPaperConfig, error) { return parseOptionsPaperEnv(mockOptionsEnv) }
	reads.chain = func(context.Context, optionsPaperConfig, shadow.OptionWatch) (broker.IndicativeChain, error) {
		return broker.IndicativeChain{}, broker.ErrOptionsReadUnavailable
	}
	assertMarketDenial(t, reads, t.Context(), cashArgs, "read_unavailable")
	for _, tc := range []struct {
		err  error
		code string
	}{
		{broker.ErrMarketForbidden, "access_denied"}, {broker.ErrMarketAuthentication, "authentication_failed"},
		{broker.ErrMarketThrottled, "rate_limited"}, {broker.ErrOptionsReadPageLimit, "page_limit"},
		{broker.ErrOptionsReadResponse, "invalid_evidence"}, {errors.New("synthetic-private"), "read_unavailable"},
	} {
		reads.bars = func(context.Context, string, int) (broker.CryptoWindow, error) { return broker.CryptoWindow{}, tc.err }
		assertMarketDenial(t, reads, t.Context(), []string{"--paper-read", "bars", "ETH/USD", "1", "1m"}, tc.code)
	}
	if code := reads.run(t.Context(), marketArgs(), nil, io.Discard); code != 1 {
		t.Fatalf("nil output exit %d", code)
	}
}

func assertMarketDenial(t *testing.T, reads shadowMarketIO, ctx context.Context, args []string, reason string) {
	t.Helper()
	var out, diag bytes.Buffer
	if code := reads.run(ctx, args, &out, &diag); code != 1 || out.Len() != 0 || diag.String() != "shadow-market: "+reason+"\n" {
		t.Fatalf("bad denial: code=%d bytes=%d reason=%q", code, out.Len(), diag.String())
	}
}

func TestShadowMarketHelp(t *testing.T) {
	if !strings.Contains(shadowMarketHelp, "--l-cash-intent") {
		t.Fatal("missing diagnostic cash option in help")
	}
	for _, args := range [][]string{{"help", "shadow-market"}, {"shadow-market", "--help"}, {"shadow-market", "-h"}} {
		var out, diag bytes.Buffer
		if handled, code := runOfflineHelp(args, &out, &diag); !handled || code != 0 || out.String() != shadowMarketHelp || diag.Len() != 0 {
			t.Fatalf("help failed for %v", args)
		}
	}
	if !strings.Contains(globalHelp(Version), "shadow-market") || strings.Contains(offlineChooserHelp, "shadow-market") {
		t.Fatal("network command needs separate help")
	}
}
