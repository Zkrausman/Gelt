---
type: Specification
title: FLEET-459 read-only Alpaca market observations
created: 2026-12-15
status: implementation-candidate
execution_enabled: false
---

# FLEET-459 read-only Alpaca market observations

## Purpose

`gelt shadow-market` makes one bounded observation for the paper research
path. It emits a local JSON receipt and exits. The V, L and C research
candidates stay inactive. There is no scheduler, selector, account read,
order, strategy signal, journal write, model dispatch or provider fallback.
The [independent runtime gates](Offline-OpenAI-Advisory-Budget-Boundary.md#independent-runtime-acceptance-gates)
still apply. No success here authorizes unattended operation.

## Inputs and exits

```text
gelt help shadow-market
gelt shadow-market --paper-read options indicative ROOT YYYY-MM-DD LONG_PUT SHORT_PUT L_CALL C_SHORT_CALL C_LONG_CALL MAX_AGE MAX_SPREAD_CENTS [--l-cash-intent]
gelt shadow-market --paper-read bars PAIR COUNT MAX_AGE
```

Only an explicit read invokes a data client. Use the contracts and limits
approved for the observation. Age is a positive Go duration through 24 hours,
inclusive. The spread limit is a positive integer in cents. These arguments
describe a diagnostic test. They cannot configure trading risk limits.

| Exit | Meaning |
| --- | --- |
| 0 | Help, or a complete validated window of historical bars. |
| 1 | Invalid request, unsupported session, read or evidence failure, or output failure. Discard any output prefix. |
| 2 | All requested option inputs passed the local checks. All three candidates still skip on the indicative feed. |
| 3 | An incomplete observation. Inspect the separate candidate and leg reasons, or the bar-window reason. |

Transport errors return fixed diagnostics. HTTP 401, 403 and 429 are
distinguished without copying error text. A denial alone cannot identify
the plan or establish why the account lacks access.

## Source and authorization

Alpaca [uses the same market-data host](https://docs.alpaca.markets/us/docs/authentication)
for paper and live accounts. The option path reuses the [private M12
loader](Alpaca-Options-Chain-Lookup-CLI.md). It accepts the project-local
`.env` and validates the exact HTTPS paper base with optional `/v2` and
trailing slash. Only the paper key ID and secret headers go to the fixed
option-chain GET. The entered base, key prefix and a successful data
response cannot establish the provenance of a credential.

Before an authenticated run the coordinator must verify owner authorization
for the specific paper credential source, GET, observation window and
contracts. Never paste a secret into the command, output or review.
The [Basic plan](https://docs.alpaca.markets/us/docs/about-market-data-api)
includes indicative option pricing. Alpaca's [chain reference](https://docs.alpaca.markets/us/reference/optionchain)
describes modified quotes and delayed trades. This command requests only
`indicative`. Real-time OPRA acceptance requires independent evidence of
the applicable subscription and agreement, a separately approved feed
path, and qualifying in-session observations. No upgrade is part of this work.

The [historical crypto exception](https://docs.alpaca.markets/us/docs/about-market-data-api#authentication)
allows a public read. The bar path never opens a credential file or sends
authentication. Check authorization for the public endpoint independently.
A public response supplies no account, license or OPRA evidence.

## Receipt rules

Both routes use the existing direct HTTPS client, with no environment proxy,
redirect, retries or reusable connection. A read allows up to three pages,
20 seconds overall, 10 seconds per HTTP request and 2 MiB per body. A
nonterminal page requires progress and a new bounded cursor. Require the
explicit null terminal token. A failed subsequent page discards earlier
data. Never output a cursor or a raw response.

Record UTC start, each complete body receipt before closing or decoding,
and a final as-of time after checking the terminal page. Reject clock
reversal and events beyond their own page's receipt. A later page cannot
refresh a quote or make earlier data available retroactively. The local
clock and time zone database must be trustworthy.

### Options

Read `GET https://data.alpaca.markets/v1beta1/options/snapshots/{root}` with
one exact root and expiry and up to 1,000 contracts per page. Require
unadjusted symbols in the supported local format and a future expiration.
The [Cboe schedule](https://www.cboe.com/about/hours/us-options/) supplies
the 2026 and 2027 regular-session dates and holiday exceptions. Use the
conservative interval from 09:30 through just before 16:00 Eastern, ending
at 13:00 on early closes. Exclude weekends, holidays and unsupported years.
An eligible schedule cannot prove instrument listing or the absence of a halt.

- V binds the lower long put and higher short put.
- L requires the named long call. [FLEET-465](FLEET-465.md) adds the
  optional trailing `--l-cash-intent` declaration. Only an explicit
  declaration adds `diagnostic_intent` to L. The quote checks and skip
  reason remain independent. An absent call remains missing.
- C reuses V's actual two leg receipts, then the higher short call and
  still higher long call. No other protective put can substitute.

Bind by exact symbol across all pages. Reject duplicate contracts and
contradictory identity fields. Check optional root, underlying, expiration,
right and exact strike against the symbol on the snapshot and selected
events. Withhold both event times and prices if either event misses its
page cutoff, even when the quote is absent or invalid.
[Supplied quote checks](Offline-Synthetic-Options-Validation.md#supplied-option-evidence-adapter)
preserve whole cents and check the quote event against the final as-of
instant, bid, ask, spread and page cutoff. A recent trade cannot replace
a missing or stale quote. Require quote times in the same session.
Different event instants on one structure produce `quote_skew` even
within the same five-minute slot. Preserve each valid leg's page number,
prices and event times. Each candidate records its own skip reason.

### Crypto

Read [US historical bars](https://docs.alpaca.markets/us/reference/cryptobars-1)
with `GET https://data.alpaca.markets/v1beta3/crypto/us/bars`, one
`BTC/USD` or `ETH/USD` pair per invocation, `5Min`, ascending and 1–100
bars. Freeze the requested window at start. The inclusive query ends
one nanosecond before the current interval. Require exact continuous UTC
starts, bar end by page receipt, and the most recent completed interval
at final as-of. Measure freshness from that end. A boundary change,
gap, duplicate, missing value or invalid decimal OHLCV prevents a complete
receipt. Incomplete windows withhold the bars. Alpaca [describes quote
midpoints and late updates](https://docs.alpaca.markets/us/docs/real-time-crypto-pricing-data).
Zero volume is possible. The receipt covers values observed at read time
and offers no guarantee against later revisions.

## Change inventory and local evidence

- `cmd/gelt/main.go`, `cmd/gelt/offline_help.go` and
  `cmd/gelt/shadow_market.go` provide opt-in dispatch, help and output.
- `pkg/broker/alpaca_options_reader.go` shares the bounded body reader.
  `pkg/broker/alpaca_market_observation.go` implements both fixed reads.
- `pkg/shadow/market_observation.go` validates the session, matches
  contracts and checks completed bars.
- `cmd/gelt/shadow_market_test.go`, `pkg/broker/alpaca_market_observation_test.go`
  and `pkg/shadow/market_observation_test.go` cover the production paths
  with synthetic responses and local HTTPS.
- This specification and the two linked Gelt boundary and validation
  specifications describe the scope and evidence limits.

Initial Linux Go 1.26.12 focused tests passed 93 named cases, including
subtests. Regression tests first exposed contradictory embedded identities,
location and interval fields, and caller buffer reuse changing a receipt.
The corrected checks reject contradictions and retain independent snapshots.
The real-data acceptance row remains open. No credentials, market-data
response, account, strategy return or real-time entitlement was verified.

## Local review and verification

Two independent reviewers checked the initial patch at tree
`0cdf805e6f7f7f881ba75c2717019873d6129f8d`. Neither found a
blocker or high-severity issue. They identified two medium issues.
Eight cases reproduced contradictory contract details on the second
page. Four reproduced a late event that escaped the timing check when
the quote was absent or invalid. Both groups passed after correction.
Fresh functional and adversarial reviews of
`39ab39987b25dbef6aaf8bf12e5cbbda10200471` confirmed both fixes
and found no blocker or high-severity issue.

The regression now checks that **both** timestamps are absent when
either misses its cutoff. This was the only code or test change after
the correction review. Fresh functional and adversarial reviews
of tree `20115692021bce9a6b937cd98085892569a70be1` found no blocker
or high-severity issue. This section records the evidence available
before the final review of the full candidate.

| Linux check on the strengthened tree | Result |
| --- | --- |
| Focused race tests in broker, shadow and CLI | 106 named cases, including subtests, passed. |
| `go test -race -p 2 -count=1 ./...` | All 39 packages passed. |
| `go vet -p 2 ./...` and patch lint against `272d6803077e` | Both exited 0. No new lint findings. |
| Formatting, spec frontmatter and `git diff --check` | Passed for the 12 changed files. |
| Compiled CLI help and denied requests | Five traced cases had no socket or credential-file access. |
| Isolated two-page HTTPS exercise | BTC and ETH each exited 0. Indicative skip exited 2. Missing L exited 3. A second-page 403 exited 1 with no partial output. |

The HTTPS exercise used a temporary Go overlay for the clock and
loopback dial target, a local test certificate and synthetic inputs.
The help and denial traces used the unmodified build. These checks ran
with external networking disabled. They cannot prove broker access,
feed entitlement or observed market freshness. Real-data acceptance,
designated Astra review and hosted CI need separate receipts.
