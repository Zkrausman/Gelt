---
type: Specification
title: Pure offline synthetic option fixture validation
timestamp: 2026-12-05T00:00:00Z
status: offline-fixture-candidate
execution_enabled: false
---

## Scope and evidence

M9 extracts the fixture-local validation from [M4 #128](https://github.com/Zkrausman/Gelt/pull/128)
into the ordinary, reusable Go package `pkg/options/offlinefixture`.
It accepts only caller-supplied constructed inputs and fictional bounds.
It has no runtime consumer; only the package tests and the shadow fixture
harness call it.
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

## Implemented pure fixture checks

All validators return only success or a fixed local `fixture-*` error;
the error contains no supplied value. They use no time.Now, environment,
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

## Changed files and verification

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

## Remaining gaps

The original pack's coverage remains unavailable. Actual contract identity,
adjusted symbology, exchange sessions, observed market quotes, freshness,
account mode, provider entitlement, real permissions and runtime behavior
remain unverified. This is not a production risk or admission gate. No
claim of operational acceptance, paper-account operation, actual trading
decision or live readiness is made.
