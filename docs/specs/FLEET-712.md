---
title: "FLEET-712 — Barbell metamorphic properties and shadow wire contracts"
status: implemented
scope: Linux offline synthetic tests
base: 600372dcdb80cf2d52e823538042af10d69e9b58
---

## Scope and files

- `test/proptest/barbell_metamorphic_test.go` exercises the existing default,
  volatility-capped and macro6_lowvol_60 replays.
- `test/shadow_e2e/wire_contract_matrix_test.go` drives the compiled shadow
  operator and the Cobalt state handler with private synthetic fixtures.
- `docs/specs/FLEET-712.md` records the contracts and checks.

All market inputs are invented. The latest synthetic bar is 2025-09-10.
No external dataset, broker, listener, credentials or service is required.
The change adds no production path, dependency or trading permission.

## Replay properties

One tape gives GLD and BTC simultaneous entries at 100. Both mark at 80 on
May 9, 2023 and recover to 160 at the next open. Each fee tier must breach
both thresholds exactly once and flatten both sleeves on May 10 under
enforcement. August supplies a fresh ETH breakout. Audit executes the second
crypto round trip, proving that an enforced replay which stays flat through
recovery had a genuine opportunity to re-enter.

For each $225 sleeve the independent rational calculation buys
`225 × 10000 / ((10000 + entry_bps) × open)` units. The oracle adds the
$50 reserve to both marked positions, reconciles the resulting maximum
drawdown, and checks both fee totals and final cash after liquidation.
At 1×, 2× and 3× cost, final equity must be nonincreasing with zero dust.
Repeating the enforced replay and multiplying every open and close by
seven must each preserve every serialized result byte.

The public barbell result exposes aggregate outcomes. The tests reconstruct
the positions and check those outcomes without accessing private sleeve
state. The ETF decisions and options books expose actual cash and quantity,
so the matrix checks cash plus marked holdings directly in all six ETF books
and at every options observation.

## Serialization boundaries

Each of the three operators runs twice. Both SHA-256 receipts must identify
the exact bytes in independent private destinations. The bench exercises
`-enforce-breaker` on the pinned low-volatility candidate. The ETF journal
contains a deliberately recurring GLD position. Consistent with FLEET-670
and FLEET-704, exact accounting publications preserve precision. The tests
check their canonical bytes, tier lock, shadow route and balances. The
bench has no separate money display in its digest-only stdout.

The options receipt is itself a display surface. Ten observed February
sessions include a holiday weekend, the 15 DTE entry, 8 DTE mark, 2 DTE
exit and a 1 DTE observation that must leave the closed book unchanged.
The receipt must say `indicative`, retain the `2500.00` unlock reference,
and reconcile $247.40 debit, $290 credit, $2.60 fees and $40 realized.

The production Cobalt handler consumes the private ETF publication via
an in-process GET to `/api/state`. Its stale historical ETF mark must match
the two-place display of the exact equity. The scanner examines every JSON
token on stdout and in the HTTP response before typed decoding, including
escaped slashes, nested fields and duplicate keys. Controls reject raw
`50/3` and exponent notation and verify the display codec yields `16.67`.

## Verification

Linux, Go 1.26.12, GOMAXPROCS=2, GOFLAGS=-buildvcs=false and -p 2.

```sh
go test -p 2 -count=1 -v -run '^Test(DisplayContractControls|WireContractMatrix|BarbellMetamorphic)$' ./test/shadow_e2e ./test/proptest
go test -race -p 2 ./test/proptest/... ./test/shadow_e2e/... ./test/archcheck/...
```

The uncached standard run took 2.38 s for the properties and 455 ms for
the compiled matrix. The matrix enforces a single five-second deadline
including fixture creation, six executions, file checks and HTTP decoding.
Building the command is setup. The standard matrix took 1.75 s including
that build. Race instrumentation is a separate correctness check.

Both commands passed. The race package times were 23.375 s for proptest,
16.076 s for shadow_e2e and 2.765 s for archcheck. Full standard and race
suites also passed with `-exec 'env -u GOTMPDIR'` to keep test-process
scratch outside the checkout while Go builds used disk scratch. Vet, build,
new-issue lint against the pinned base and text-mode govulncheck passed.
