package main

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"strconv"
	"time"

	"gelt/pkg/broker"
	"gelt/pkg/shadow"
)

const shadowMarketHelp = `Usage: gelt shadow-market --paper-read options indicative ROOT YYYY-MM-DD LONG_PUT SHORT_PUT L_CALL C_SHORT_CALL C_LONG_CALL MAX_AGE MAX_SPREAD_CENTS [--l-cash-intent]
       gelt shadow-market --paper-read bars PAIR COUNT MAX_AGE

One explicit read-only observation on data.alpaca.markets. No orders or journal.
Options use the private project .env paper configuration during supported
US equity option sessions. Name exact unadjusted contracts at one expiry.
C reuses both V puts. Every option result is a skip. Basic indicative quotes
are modified and cannot establish OPRA access. There is no feed fallback.
The optional trailing --l-cash-intent records the caller's deliberate cash
choice for L only. L_CALL is still required. Its quote is checked as usual.
The flag leaves skip reasons, observation status and exit codes unchanged.
Bars use no credentials. PAIR is BTC/USD or ETH/USD. COUNT is 1..100 completed
five-minute intervals. MAX_AGE is a positive Go duration up to 24h measured
from the quote or final bar end. MAX_SPREAD_CENTS is a positive integer.
Both modes require a separate authorized read. At most three pages per run.
JSON exit codes: 0 observed bars, 2 indicative diagnostic, 3 incomplete.
Exit 1 means a command, transport, evidence or output error. Discard any prefix.
`

type shadowMarketIO struct {
	now   func() time.Time
	load  func() (optionsPaperConfig, error)
	chain func(context.Context, optionsPaperConfig, shadow.OptionWatch) (broker.IndicativeChain, error)
	bars  func(context.Context, string, int) (broker.CryptoWindow, error)
}

func runShadowMarket(args []string, stdout, stderr io.Writer) int {
	reads := shadowMarketIO{
		now: time.Now, load: readOptionsPaperEnv, bars: broker.ReadCryptoBars,
		chain: func(ctx context.Context, config optionsPaperConfig, watch shadow.OptionWatch) (broker.IndicativeChain, error) {
			r, err := broker.NewOptionsReader(config.base)
			if err != nil {
				return broker.IndicativeChain{}, err
			}
			return r.ReadIndicativeChain(ctx, config.key, config.secret, watch.Underlying, watch.Expiry, watch.Symbols())
		},
	}
	return reads.run(context.Background(), args, stdout, stderr)
}

func (reads shadowMarketIO) observe(ctx context.Context, args []string) (shadow.MarketObservation, error) {
	empty := shadow.MarketObservation{}
	if len(args) < 2 || args[0] != "--paper-read" {
		return empty, shadow.ErrMarketSelection
	}
	if ctx.Err() != nil {
		return empty, broker.ErrOptionsReadUnavailable
	}
	switch args[1] {
	case "bars":
		if len(args) != 5 || (args[2] != "BTC/USD" && args[2] != "ETH/USD") {
			return empty, shadow.ErrMarketSelection
		}
		count, countErr := strconv.Atoi(args[3])
		age, err := time.ParseDuration(args[4])
		if countErr != nil || count < 1 || count > 100 || err != nil || age <= 0 || age > 24*time.Hour {
			return empty, shadow.ErrMarketSelection
		}
		window, err := reads.bars(ctx, args[2], count)
		if err != nil {
			return empty, err
		}
		return shadow.ObserveCryptoBars(args[2], count, age, window)
	case "options":
		lCashIntent := len(args) == 13 && args[12] == "--l-cash-intent"
		if lCashIntent {
			args = args[:12]
		}
		if len(args) != 12 || args[2] != "indicative" {
			return empty, shadow.ErrMarketSelection
		}
		age, ageErr := time.ParseDuration(args[10])
		spread, err := strconv.ParseInt(args[11], 10, 64)
		if err != nil || ageErr != nil {
			return empty, shadow.ErrMarketSelection
		}
		watch := shadow.OptionWatch{Underlying: args[3], Expiry: args[4], LongPut: args[5], ShortPut: args[6],
			LCall: args[7], ShortCall: args[8], LongCall: args[9], MaxAge: age, MaxSpreadCents: spread,
			LCashIntent: lCashIntent}
		started := reads.now().UTC()
		closeAt, err := watch.Session(started)
		if err != nil {
			return empty, err
		}
		config, err := reads.load()
		if err != nil {
			return empty, errOptionsPaperEnv
		}
		now := reads.now().UTC()
		if now.Before(started) || !now.Before(closeAt) || ctx.Err() != nil {
			return empty, shadow.ErrMarketSession
		}
		ctx, cancel := context.WithTimeout(ctx, closeAt.Sub(now))
		defer cancel()
		chain, err := reads.chain(ctx, config, watch)
		if err != nil {
			return empty, err
		}
		if ctx.Err() != nil || chain.Started.Before(now) || !chain.AsOf.Before(closeAt) {
			return empty, shadow.ErrMarketEvidence
		}
		return shadow.ObserveIndicative(watch, chain)
	default:
		return empty, shadow.ErrMarketSelection
	}
}

func (reads shadowMarketIO) run(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	fail := func(code string) int {
		if stderr != nil {
			_, _ = io.WriteString(stderr, "shadow-market: "+code+"\n")
		}
		return 1
	}
	if stdout == nil {
		return fail("output_error")
	}
	result, err := reads.observe(ctx, args)
	if err != nil {
		switch {
		case errors.Is(err, shadow.ErrMarketSelection):
			return fail("invalid_arguments")
		case errors.Is(err, shadow.ErrMarketSession):
			return fail("unsupported_session")
		case errors.Is(err, errOptionsPaperEnv), errors.Is(err, broker.ErrOptionsReadConfig):
			return fail("invalid_configuration")
		case errors.Is(err, broker.ErrMarketAuthentication):
			return fail("authentication_failed")
		case errors.Is(err, broker.ErrMarketForbidden):
			return fail("access_denied")
		case errors.Is(err, broker.ErrMarketThrottled):
			return fail("rate_limited")
		case errors.Is(err, broker.ErrOptionsReadPageLimit):
			return fail("page_limit")
		case errors.Is(err, broker.ErrOptionsReadResponse), errors.Is(err, shadow.ErrMarketEvidence):
			return fail("invalid_evidence")
		default:
			return fail("read_unavailable")
		}
	}
	if ctx.Err() != nil {
		return fail("read_unavailable")
	}
	code := 0
	switch result.Status {
	case "observed":
	case "diagnostic_only":
		code = 2
	case "incomplete":
		code = 3
	default:
		return fail("invalid_evidence")
	}
	body, err := json.Marshal(result)
	if err != nil {
		return fail("output_error")
	}
	body = append(body, '\n')
	if n, err := stdout.Write(body); err != nil || n != len(body) {
		return fail("output_error")
	}
	return code
}
