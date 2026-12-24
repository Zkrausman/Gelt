---
title: "FLEET-723 — Barbell replay invariants and v1 wire vectors"
status: implemented
pillar: B
risk: high
scope: synthetic tests and golden fixtures
tier3_locked: true
route: ROUTE_SHADOW_ONLY
qualification: NOT_QUALIFIED
activation: false
---

## Replay contract

`test/proptest/barbell_volcap_lowvol_proptest_test.go` supplies full synthetic
calendars to `ReplayWithLowVol` and `ReplayWithSPYScale`. The SPY fixture has
one earlier isolated spike. Its 21 affected variance windows leave the May
shock above p90 and below p99. Removing that spike puts the shock above
both thresholds. The three expected ETF budgets are as follows.

| Case | Target with fees | Funded | BTC with fees |
| --- | ---: | ---: | ---: |
| Low-vol | $225 | $225 | $225 |
| SPY half | $112.50 | $112.50 | $225 |
| SPY quarter | $56.25 | $0 | $225 |

The quarter target fails the $100 entry minimum. Unused funds stay in
the ETF sleeve. The $50 reserve never trades. At each of 1×, 2× and 3×
cost, the oracle calculates the gross purchase from the fee-inclusive
budget, the open mark at 75% of entry, and the sale at 160% of entry.
It reconciles both fees, remaining cash, peak loss and final equity without
rounding. At identical targets the fee-bearing trades require strictly
decreasing final equity. Multiplying every open and close by 37 must leave
the full receipt unchanged for both strategies.

The May 8 sizing regression changes only that day's SPY close to 100.
Friday's completed 105 close still requires a half budget. In a paired
control, moving Friday's close to 100 removes the last shock and restores
the full budget. This distinguishes a same-session substitution that
the original pair of 105 closes could mask.

The API publishes aggregate runs and dated breaker events. It requires
complete calendars. To isolate a prefix, the first two cases breach on
May 9 and finish liquidation at T, May 10, 2023. Changes starting at the
next open must leave every field and serialized byte unchanged. Without
enforcement, the altered suffix must fund QQQ and ETH entries. The Saturday
crypto loss triggers a new peak breach and the Monday ETF loss trips the
hard floor. This checks the observable prefix and the permanent latch.
The API exposes no intermediate position journal.

## Gap and liquidation

`test/chaos_soak/barbell500_spyscale_chaos_test.go` opens GLD and BTC at
100. Both close at 105. BTC opens at 63 (−40%) and GLD at 42 (−60%).
The combined mark trips both the $425 floor and the 15% peak breaker.
Both signals remain eligible, so the next open tests forced exits.

At 40 and 62 the sellable values remain above $10 and below the $100
and $150 entry floors. The test checks exact sale proceeds, fees, zero
dust, exit symbols and dates, and the absence of subsequent purchases.
An intervening audit trades through recovery and a later ETH breakout.
Repeating enforcement on fresh tapes must reproduce the original bytes.

## Journal and display contracts

`testdata/wire_contracts.json` adds two synthetic vectors.
`test/shadow_e2e/wire_contract_matrix_test.go` exercises their consumers.

* `gelt.etf.lowvol.forward.v1` binds the compiled `simulate-etf-shadow
  -lowvol` receipt to two private 0600 files. The exact journal retains
  recurring quotients. All six books must reconcile to the GLD purchase.
  The compiled `daily-digest` projection must serialize the selected
  $225, 5 bp book as the quoted decimal `"259.82"`.
* `gelt.cobalt.bench.v1` passes through the real in-process Cobalt
  `GET /api/state` handler. Its four rows exercise positive and negative
  rounding, zero and carry into the next integer. The owner floor remains
  `"0.000207247"`. Unquoted or exponential values, attempted promotion,
  unlocked Tier 3 or a different route must yield `UNAVAILABLE` without
  metrics. The historical outcome label is a required schema constant.

Both displays reject exponent notation and leaked fractions. Both paths
require the shadow route and lock. The journal, digest qualification and
accepted benchmark require `NOT_QUALIFIED`.

Only the digest literal on line 71 of
`test/shadow_e2e/wire_replay_test.go` changed. The new corpus SHA-256 is
`a74e1bf2d57b7d79ba7adaf823b8852fda52305f3760efecaac82afb832fd946`.
A comparison against master at `1e5d6b721437e29e0dc01af8d98587102d791736`
verified the original corpus bytes around the insertion, every legacy
value, the pre-existing matrix and the rest of the digest guard.

## Linux verification

```sh
go test -p 2 ./test/proptest ./test/chaos_soak ./test/shadow_e2e -run '723$' -count=1
go test -race -p 2 ./test/proptest/... ./test/chaos_soak/... ./test/shadow_e2e/... ./test/archcheck/...
```

On Go 1.26.12 with two processors the focused tests passed in 2.480 s
for properties, 1.178 s for chaos and 1.115 s for the wire package.
The already-built CLI and handler checks took 26 ms. These timings cover
the new cases without race instrumentation. The race build is slower. The
metamorphic case alone took 8.304 s including race runtime overhead. Patch lint found no new issues.

This change touches tests, the shared corpus and this specification only.
It uses no market data, Holdout observations, broker requests or orders.
It grants no permission to trade, promote a candidate or change services.
