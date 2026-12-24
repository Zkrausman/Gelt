---
ticket: FLEET-715
title: Entry liquidity checks for indicative vertical watches
status: implemented
tier3_locked: true
route: ROUTE_SHADOW_ONLY
evidence: synthetic
base: 181f7d1b159e834f6c056ad3d847f09f40cb9372
---

## Offline watch contract

Run the compiled operator on private, synthetic FLEET-710 inputs.

```bash
/usr/bin/env -i "$bin" -op sync-options-watch \
    -dir "$private/series" -observed-at-file "$private/observed.txt" \
    -watch-out "$private/output/watch.txt" -root SPY -spot 101 \
    -cash 250 -fee 0.65 -close-dte 2 -max-spread-pct 25
```

Only this operation accepts `-max-spread-pct`. Use plain decimal percentage
points greater than zero and at most 100. Omitting it selects 25. The
independent absolute limit defaults to $0.50 per share on each leg.
The pure Go API permits a different positive dollar limit. Keep all
entry settings and the complete history stable across synchronizations.

The first capture is authenticated against its original name, canonical
collector bytes, UTC date, ordered OCC symbols and trusted observation.
For the requested SPY, QQQ or IBIT root, consider only original neighbors
with the same expiry and right. Reverse puts into trade order. Reject
entries outside 14–45 DTE or already due for closure. Each leg needs
positive uncrossed prices and its own quote no later than the observation
and at most 15 minutes old. A rejected row cannot bridge two strikes.
Structural errors, including missing timestamps and malformed prices,
invalidate the capture.

All comparisons use exact `money.Decimal` values. Both limits are inclusive.
With positive ask, compare `100 × (ask − bid)` to `ask × max_spread_pct`.
For one vertical let D be `100 × (long ask − short bid)` and W be
`100 × absolute strike difference`. Require positive D, all-in risk
`D + 4 × fee ≤ min(cash, 250)` and net maximum payoff `W − D > D + 4 × fee`.
The existing replay engine checks the natural mark and owns accounting.

## Refusals and exit monitoring

The first passing candidate wins without inspecting later quotes. Each
rejected pair contributes its long and short OCC identities, the first
failing reason and, for quote failures, the offending leg to `rejections`.
Reasons include `zero_bid`, `zero_ask`, `inverted_quote`, `stale_quote`,
`future_quote`, `relative_spread`, `absolute_spread`, `entry_dte`,
`invalid_vertical`, `nonpositive_debit`, `unfunded`, `insufficient_payoff`
and `invalid_mark`. The field is omitted when there are no refusals.

With no qualifying entry, an unused or empty destination receives one LF,
`active_watch_count: 0` and an empty marks array. A nonempty destination
must match the reconstructed entry pair before replacement or retirement.
A mismatch fails without publishing. The file never supplies a position.
The receipt retains `NOT_QUALIFIED`, the indicative feed, Tier 3 lock,
shadow route and `2500.00` unlock reference. Indicative data is not OPRA.

Subsequent observations use the unchanged strict snapshot decoder,
including 1–13 DTE watched quotes. Wider markets never remove an existing
watch. Missing, stale, future or invalid held quotes fail the sync with
no receipt or watch update. The first observed session due for exit closes
at natural prices. No gaps supply fills and no later capture reopens the book.
Historical `replay-options-snapshots` behavior is unchanged.

## Files and verification

- `internal/options/spread_filter.go` implements the pure filter and
  forward replay. `internal/options/spread_filter_test.go` checks exact
  boundaries, puts, authentication and parity on unfiltered exits.
- `cmd/gelt-shadow-fleet/options_watch.go` wires the option, receipt and
  identity check. `cmd/gelt-shadow-fleet/options_watch_test.go` checks flag
  isolation, fractional limits and preservation of existing watches.
- `test/shadow_e2e/options_filter_e2e_test.go` drives the compiled CLI with
  an invented nine-strike chain. At 9 percent it returns no entry. At the
  default it watches the 120/125 calls, rejects seven other pairs, retains
  the same legs through wide quotes and closes at 2 DTE for $187.40
  realized after $2.60 fees. Four invalid follow-ups leave the watch intact.
  The compiled sequence took 60 ms against a five-second deadline,
  excluding build time.

```bash
go test -race -p 2 ./internal/options/... ./cmd/gelt-shadow-fleet/... ./test/shadow_e2e/... ./test/archcheck/...
```

The four race packages passed on Linux with Go 1.26.12, including the
architecture checks. Full standard and race suites passed with
`-p 2 -exec 'env -u GOTMPDIR'` for test processes and disk compiler scratch.
Vet, build, new-issue lint and text-mode govulncheck passed. No real
snapshots, services, broker access or credential files were needed.
