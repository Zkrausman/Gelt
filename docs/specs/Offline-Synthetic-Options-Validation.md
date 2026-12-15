---
type: Specification
title: Offline option fixtures, supplied quote evidence and protected put-credit checks
timestamp: 2026-12-14T07:23:24Z
status: offline-fixture-candidate
execution_enabled: false
---

## Scope and evidence

M9 extracts the fixture-local validation from [M4 #128](https://github.com/Zkrausman/Gelt/pull/128)
into the ordinary, reusable Go package `pkg/options/offlinefixture`.
The M9 structural fixtures accept only constructed inputs and fictional
bounds. [FLEET-459](FLEET-459.md) also uses the separate pure
`AdaptSuppliedOption` function to check observed indicative rows. The
caller checks the session and binds the receipt to the response page.
The synthetic analytics and payoff fixtures remain test-only.
The package does not connect, inspect accounts, choose strategies, assess
financial suitability, calculate margin/payoffs, marshal order payloads,
or make an admission, execution or promotion decision.

The original 18-case Library ZIP remains unavailable following the reported
HTTP 403. It was not downloaded or retried. The previously accepted local
25-case replacement matrix remains the M4 oracle; we do not claim
equivalence to the unavailable pack. M5's retained golden journal is
unchanged and remains bound to the existing M4 test outputs.

The supplied qualified R2 review identifies structural limitations in
published Trading API material. The following public sources were
independently checked December 5, 2026:

- [Versioned Trading API reference](https://docs.alpaca.markets/us/v1.1/reference/postorder):
  the documented list ceiling is four members, not a submission quota.
- [Options Level 3 documentation](https://docs.alpaca.markets/us/docs/options-level-3-trading):
  describes a common underlying and excludes equity legs in the documented
  combination restriction.
- [Paper Trading](https://docs.alpaca.markets/us/docs/paper-trading):
  simulation differs from live execution in market impact, liquidity and
  other execution assumptions.
- [Broker API options overview](https://docs.alpaca.markets/us/docs/options-trading-overview):
  its partner-facing error descriptions are a different API context.
  No Broker API code, message or rejection behavior is treated as a Trading
  API guarantee or mapped to these local diagnostics.

This local subset deliberately does not model other provider restrictions,
strategy coverage, ratio, order direction, price semantics or actual
account policy. Published restrictions and synthetic fixtures do not prove
runtime acceptance, actual entitlements, fills or comparable live results.

## M9 structural fixture checks

The structural validators return success or a fixed local `fixture-*`
error without supplied values. They use no time.Now, environment,
network, disk, database, broker or telemetry dependencies. There are no
implicit limits or account configuration defaults.

`ValidateInput` accepts a bounded unpadded ASCII fixture symbol (one to six
uppercase alphabetic root characters, six date digits, one C/P flag,
eight strike digits not all zero), explicit ISO as-of date in 2000–2099,
positive caller-supplied synthetic ceiling for quote cents and a positive
uint32 quantity ceiling. Expiry uses the same local century and must be
strictly later than the as-of calendar date. This narrow syntax/date rule
is not a complete OCC parser or a market-session/calendar policy.

Quotes use integral synthetic cents: nonnegative bid, positive ask, no
crossing, ask at or below the explicit ceiling. Quantity must be finite,
positive, whole and at or below the supplied limit. The float input exists
to exercise rejection of nonfinite and fractional fixture values; the
validator never truncates or converts malformed values to integers.
The uint32 bound is exactly representable in that input domain.

`ValidateGroup` checks two to four distinct option fixtures against the
same supplied per-member bounds and an explicit caller member cap of 2–4.
Each member must be of local kind `option` and have the declared common
ASCII root; equity or unknown kinds, mixed roots and duplicate symbols
fail. The declared as-of date is shared; each member independently passes
the single-fixture checks. This is shape validation only: no transaction
side, net quantity, ratio, position, capital, notional, fee or combined
exposure is inferred. A common root is a fictional identity convention,
not evidence that adjusted or real contracts share an underlying.

## M9 changed files and historical verification

- `pkg/options/offlinefixture/validation.go`: pure input/group checks.
- `pkg/options/offlinefixture/validation_test.go`: fictional boundary and
  deterministic-repeat tests, plus bounded fuzz execution.
- `pkg/shadow/offline_option_fixture_test.go`: reuses the ordinary pure
  package with the **unchanged** M4 fictional limits, diagnostic labels,
  record oracle and exact persisted golden fixture.
- This specification.

The added tests cover accepted endpoint values and caller-narrower bounds,
zero/negative/crossed quotes, numeric extremes, malformed symbols/dates,
nonfinite or fractional quantities, missing limits, two/four/five-member
boundaries, mixed kinds/roots, duplicate symbols and member-local errors.
Repeated validation produces the same diagnostic without mutating
constructed inputs. The M4 regression repeats the original case matrix
and matches the same journal bytes; M5's CLI fixture remains unchanged.

Go 1.26.1 Linux: 35 single-fixture and 23 group cases passed, including
three explicit deterministic repetitions per case; the retained M4 focused
regression passed three runs and preserved its golden bytes. The five-second
two-worker fuzz run passed (353,241 executions), as did the full Go race
suite, vet and compilation. Independent exact-head review and release gates
remain separate. No operational source wiring is added.

## Market Lane PR 1 — single-leg observation

`ObserveOption` evaluates one constructed `OptionSample` by value. The caller
supplies both timestamps, integral quote cents, analytics and fictional limits.
The result carries the exact UTC as-of and quote times, the start of the
five-minute UTC interval containing the as-of instant, and the first failure
reason or `usable`. Only `usable` makes `Usable()` true. The zero result fails
closed. No clock, provider, account, order or persistence path is involved.

Checks run in this order.

1. Require a nonzero as-of time, a maximum age greater than zero and at most
   24 hours, and a positive maximum spread in cents. Apply the existing fixture
   symbol rule and require expiry after the UTC as-of date.
2. Reject a missing, future or stale quote timestamp before examining prices.
   Age uses the exact instants across slot boundaries. An age equal to the
   limit passes. One nanosecond beyond it returns `stale_quote`.
3. Require both `BidPresent` and `AskPresent`. An absent side returns
   `missing_quote` even if its cents are positive. With both sides present,
   zero or negative cents return `invalid_quote`. Reject crossed and locked
   quotes, then reject a spread above the inclusive limit. The M9 structural
   checks still allow zero bids and locked quotes.
4. Require available Greeks and finite annualized decimal IV, model price,
   delta, gamma, vega, theta and rho. IV must be positive and model price
   nonnegative. The check does not compute or independently verify analytics.

### PR #254 completion evidence

The complete change against `aa54d4d61947cf54f64e275ef78678598ccb67ce` covers
four files.

- `pkg/options/offlinefixture/observation.go` implements the observation.
- `pkg/options/offlinefixture/observation_test.go` covers UTC rollover,
  time and spread boundaries, side presence, bad quotes and analytics.
- `pkg/options/offlinefixture/validation.go` shares the symbol and expiry
  check without changing the structural validators' acceptance rules.
- `docs/specs/Offline-Synthetic-Options-Validation.md` records this contract
  and separates the evidence below from the historical M9 results.

**Prior code revision.** Astra found that explicit zero cents and absent
sides produced the same reason on `95df1c551a9937f0076b40d7fec858763c141e23`.
The zero bid and ask regressions reproduced that failure. Both passed after
adding presence flags in `0707a81bdbec1dc24eaf80167875c2a88a373e78`. The
focused package tests and diff check passed. Independent and adversarial
read-only reviews found no blocker or high-severity issue on that revision.
[Gelt CI run 49192891089](https://github.com/Zkrausman/Gelt/actions/runs/49192891089)
passed on that prior head only.

**PR #254 with its specification.** On Linux with Go 1.26.8,
`GOTOOLCHAIN=local GOPROXY=off go test -p 1 -count=1 ./pkg/options/offlinefixture`
and `git diff --check aa54d4d61947cf54f64e275ef78678598ccb67ce` passed.
PyYAML 6.0.3 parsed the frontmatter and confirmed `execution_enabled: false`.
[PR #254](https://github.com/Zkrausman/Gelt/pull/254) landed as
`e115714e66abc1e7c981f6bf545a0b9176a3ff2e` and its
[master CI](https://github.com/Zkrausman/Gelt/actions/runs/49195588952) passed.

## Market Lane V — protected put-credit vertical fixture

This test-only observation checks one fictional pair. It leaves V inactive.
It adds no strategy registration, entry signal, provider, account or order
path. It does not change the existing debit-spread strategy. L, C and the
BTC/ETH five-minute bar checks remain open.

Both legs pass `ObserveOption` at the same explicit as-of instant with the
same fictional limits. Their quote times must represent the same instant.
The positive fixture uses two zone offsets for that instant. A one-nanosecond
difference fails even within one five-minute slot. The fixture reads the
root, expiry, put flag and strike from the validated symbols. The lower
strike must be long, the higher strike short, with the same root, expiry,
absolute quantity and positive multiplier.

| Synthetic leg | Signed quantity | Multiplier | Premium per unit |
| --- | ---: | ---: | ---: |
| `FICT260918P00090000` | +2 | 10 | $1 |
| `FICT260918P00095000` | −2 | 10 | $3 |

The premiums are separately supplied positive cents. Quotes and model
prices do not set them. The short premium must exceed the long premium.
For these 20 units the $2 credit gives a maximum expiration P&L of +$40.
Subtracting the $5 strike width from the credit gives a minimum of −$60
across the position. The sole break-even is $93. The test checks both
finite bounds and the break-even against `pricing.AnalyzeExpirationPayoff`.
These are constructed payoff checks only. No fills, costs, realized
performance, contract selection or strategy eligibility are established.

### V changed files and verification

Relative to `2a5822e67b567c57b3224bb6ced5c929e2479fd5`, only
`pkg/options/offlinefixture/put_credit_vertical_test.go` and
`docs/specs/Offline-Synthetic-Options-Validation.md` change.

On Linux with Go 1.26.8, `GOTOOLCHAIN=local GOPROXY=off go test -p 1 -count=1 ./pkg/options/offlinefixture -run '^TestSyntheticV' -v`
passed the positive fixture and 27 rejection cases. Each rejection requires
the expected reason and no payoff. Cases cover missing or reversed legs,
identity and size mismatches, invalid premiums, nonpositive credit, pricing
limits, quote timing, price quality and unavailable or nonfinite analytics.
The same package command without the test filter or verbose flag passed.
PyYAML parsed the frontmatter with execution disabled and
`git diff --check 2a5822e67b567c57b3224bb6ced5c929e2479fd5` passed.
Hosted CI and fresh review apply separately to the complete V change.

## Supplied option evidence adapter

`AdaptSuppliedOption` accepts an expected `OptionSelection`, a separately
supplied row and explicit observation limits by value. It performs no I/O.
The strongest result is `quote_only`. Every result sets `Rights`, `Calendar`
and `Analytics` to `unknown`. The adapter has no real-observation approval
state and supplies no quote size, IV, Greeks, fill or premium.

1. Validate the expected fixture symbol, expiry, as-of and limits. Source
   labels are exactly `synthetic`, `indicative` or `opra`. They describe
   caller declarations only. The row must repeat the symbol, source and
   exact as-of instant. Equal offsets are unnecessary. Matching five-minute
   slots alone is insufficient.
2. A selection mismatch, unreturned symbol or absent quote yields
   `selection_mismatch`, `missing_symbol` or `missing_quote`, respectively.
   None carries prices or timestamps from the rejected row.
3. Empty side strings denote absence. A supplied zero retains its spelling
   and fails the positive-price check. Nonempty strings must be JSON numbers
   of at most 48 bytes with exponents in [−32, 32]. Exact rational conversion
   must produce nonnegative whole cents fitting a signed 64-bit integer.
   Invalid syntax, overflow or fractional cents reject the pair as
   `invalid_price` without retaining either price. No rounding occurs.
4. For a bound, present quote, record the quote, optional trade and receipt
   times in UTC before parsing prices. For a parsed pair, preserve the price
   strings and cents, expected selection in UTC and UTC slot. Apply the same
   timestamp, presence, price and spread checks as `ObserveOption`. Retained
   values can accompany a rejection, so consumers must inspect the reason.
5. Only after the quote passes, require `QuoteAt <= ReceivedAt <= AsOf`.
   A missing receipt gives `missing_receipt`, a later-than-as-of receipt
   gives `future_receipt`, and a quote later than receipt gives
   `quote_after_receipt`. A zero `TradeAt` denotes no trade timestamp.
   A supplied trade later than receipt gives `trade_after_receipt`.
   Age is measured from the quote event alone. Neither a new trade nor
   a new receipt can refresh the quote. No independent trade age is required.

The synthetic V test adapts both requested puts independently. Quote values
alone fail `ObserveOption` with `missing_greeks`. Only the test supplies the
existing fictional IV and model values separately, then checks the original
V payoff bounds using its separate premiums. V remains inactive. No strategy,
provider client, journal or order path consumes these results.

### Historical adapter completion evidence for #261

Relative to `34a786ed946d0aa90ff8ad8bdcebb4f84f695370`, the changes are
confined to four files.

- `pkg/options/offlinefixture/supplied.go` defines the value contract and
  bounded exact conversion.
- `pkg/options/offlinefixture/observation.go` shares the existing selection
  context and quote checks while keeping the analytics checks separate.
- `pkg/options/offlinefixture/supplied_test.go` covers the V handoff, identity
  and time mismatches, missing versus zero, unverified source labels,
  malformed and oversized numbers, and adjacent cents at the integer limit.
- `docs/specs/Offline-Synthetic-Options-Validation.md` records this contract.

On Linux with Go 1.26.8, both focused commands passed.

```sh
GOTOOLCHAIN=local GOPROXY=off go test -p 1 -count=1 ./pkg/options/offlinefixture -run '^TestSuppliedOption' -v
GOTOOLCHAIN=local GOPROXY=off go test -p 1 -count=1 ./pkg/options/offlinefixture
```

The frontmatter parsed with execution disabled. The diff check against
the base above passed. Exact-source CI and review are separate gates.

### Snapshot timing completion report

Relative to `c2caabc10dcef076b55497f8442f5dcea3399bca`, the change covers
three files.

- `pkg/options/offlinefixture/supplied.go` adds required receipt and optional
  trade timestamps to the supplied quote contract and UTC evidence. Callers
  omitting receipt can no longer obtain `quote_only`. The selection source
  is the requested feed. An indicative row cannot satisfy an OPRA request,
  and even a matching OPRA declaration leaves rights unknown.
- `pkg/options/offlinefixture/supplied_test.go` reuses the synthetic V leg
  and tests receipt ordering, missing and stale quotes with a fresh trade,
  a timely quote with an old trade, and indicative substitution.
- `docs/specs/Offline-Synthetic-Options-Validation.md` records these limits.

With only the new fields and regression in place, invalid receipt ordering
still returned `quote_only`. After the checks were added, both commands
passed on Linux with Go 1.26.8.

```sh
GOTOOLCHAIN=local GOPROXY=off go test -p 1 -count=1 ./pkg/options/offlinefixture -run '^TestSuppliedOptionSnapshotTiming$' -v
GOTOOLCHAIN=local GOPROXY=off go test -p 1 -count=1 ./pkg/options/offlinefixture
```

PyYAML parsed the frontmatter with execution disabled. The base diff
passed `git diff --check`. These checks establish only the consistency of
injected times. They cannot verify provenance, detect replay across calls
or establish real feed access. Hosted CI and independent review are separate.

## Remaining gaps

The original pack's coverage remains unavailable. Actual contract identity,
adjusted symbology, exchange sessions, observed market quotes, freshness,
account mode, provider entitlement, real permissions and runtime behavior
remain unverified. This is not a production risk or admission gate. No
claim of operational acceptance, paper-account operation, actual trading
decision or live readiness is made.
