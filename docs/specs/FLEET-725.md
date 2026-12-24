---
ticket: FLEET-725
title: Verify standard terms and entry liquidity before allocating options capital
pillar: C
risk: high
evidence: synthetic
status: NOT_QUALIFIED
tier3_locked: true
route: ROUTE_SHADOW_ONLY
options_live_unlock_usd: "2500.00"
---

## Offline portfolio replay

```bash
env -i "$bin" -op replay-options-portfolio \
  -dir "$private/series" -observed-at-file "$private/observed.txt" \
  -roots SPY,IBIT,QQQ -spots SPY=101,QQQ=101,IBIT=101 \
  -cash 5000 -fee 0.65 -close-dte 2 -filter-spreads \
  -contract-terms-file "$private/terms.json" \
  -max-spread-pct 25 -max-spread-width 0.50
```

Omitting the filter or specifying `-filter-spreads=false` preserves the
[FLEET-719](FLEET-719.md) receipt. Only filtered portfolio replay accepts
the terms file and the two optional overrides together. The existing
single-root watch operation retains its own percentage flag.

Supply one offline attestation for the entire replay period. Use an absolute
clean path outside Git and the capture directory, a private 0700 parent
and an owned single-link 0600 regular file of at most 8 MiB. For example,
one verified synthetic pair has the following terms.

```json
{
  "SPY250221C00100000": {"multiplier":"100","deliverable_shares":"100","adjusted":false},
  "SPY250221C00105000": {"multiplier":"100","deliverable_shares":"100","adjusted":false}
}
```

The operator supplying the file attests to standard unadjusted delivery of
100 underlying shares with a 100× multiplier for each listed OCC symbol.
Quotes and OCC syntax cannot verify that assumption. No provider is queried.
Duplicate keys or invalid JSON invalidate the file. Missing, incomplete,
adjusted or otherwise nonstandard terms veto the adjacent pair before
pricing and produce `nonstandard_contract` in that root's `rejections`.
The seven-argument Go function has no terms input and grants no coverage.
For funded replay, call `ParseContractTerms` and then the returned value's
`ReplayPortfolioFiltered` method. No process-wide defaults are used.

The first session uses [FLEET-715](FLEET-715.md) entry rules. Original
neighbors stay adjacent, including refused rows. Each leg must have a
positive uncrossed market no more than 15 minutes old. Default width is
at most 25% of ask and $0.50 per share. In lexical root order, fund the
first eligible pair at its natural debit plus four fees from the lesser
of cash and $250. No later entries or recycling. If all candidates fail,
return diagnostics, zero commitment and empty marks after checking the series.

Open books require both original symbols and continued coverage at every
mark, including the closing session. Watched quotes at 1–45 DTE may exceed
entry widths. Missing coverage or invalid held evidence fails the entire
replay without a partial receipt. The CLI reads a fixed map once. The unit
test varies coverage at the next observation to simulate losing either leg.
Tier 3 stays locked. Indicative results cannot authorize execution, release
reserved BTC or establish qualification.

## Changed files and evidence

- `internal/options/portfolio_filter.go` and `portfolio_filter_test.go` cover
  contract checks, shared capital, spread refusals and watched exits.
- `cmd/gelt-shadow-fleet/options_replay.go` and `options_replay_test.go`
  cover dispatch, exact decimal flags, legacy parity and private input.
- `test/shadow_e2e/options_portfolio_filter_e2e_test.go` exercises the
  compiled operator twice with shuffled roots and synthetic observations.
- `docs/specs/FLEET-725.md` records the input contract and evidence.

The Linux binary refused three IBIT pairs for excessive width, staleness
and a 75-share deliverable despite a 100× multiplier. QQQ and SPY each
committed $125 including fees. At 11 DTE both closed with $4,930 cash,
$5.20 total fees and zero open risk. Both root permutations produced
identical bytes.

```bash
go test -race -p 2 ./internal/options/... ./cmd/gelt-shadow-fleet/... ./test/shadow_e2e/... ./test/archcheck/...
```

The focused race suite passed on Linux with Go 1.26.12. The standalone
compiled-binary test took 0.93 seconds with a warm build cache. The
online vulnerability database check belongs to hosted CI.
