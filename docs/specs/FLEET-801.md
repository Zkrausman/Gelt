---
ticket: FLEET-801
issue: https://github.com/Zkrausman/Gelt/issues/613
base: 44eeb6c11ae8f72a886ed1637b44daf677268131
scope: Offline Small500 multi-sleeve allocation and isolated closes
tier3_locked: true
route: ROUTE_SHADOW_ONLY
synthetic_only: true
---

# Small500 multi-sleeve routing

Run `gelt-lifecycle -route-multi-sleeve fixture.json` alone. The only
input is a local regular file up to 64 KiB. A successful run prints one
canonical JSON report with a trailing newline. The command writes no
state and never submits orders. Each invocation replays from funding.
No market data, credentials, eligibility changes or execution grants
participate. The lead remains frozen and unqualified. Qualification
fields describe synthetic test cases and provide no external attestation.

## Example

```json
{
  "schema": "gelt.synthetic.multi_sleeve.v1",
  "tier3_locked": true,
  "route": "ROUTE_SHADOW_ONLY",
  "lead": "barbell500-lowvol-capped-core-invvol",
  "lead_stage": "shadow_active",
  "benches": [{"id":"orthogonal_bench","qualification_status":"QUALIFIED","crisis_dd_corr":"0.3","stage":"shadow_active"}],
  "bars": [{"etf_usd":"100","btc_usd":"56250.00025"},{"etf_usd":"100","btc_usd":"56250"}]
}
```

Use the exact field names and order above. Insignificant whitespace is
allowed. Use shortest fixed-point decimal strings up to 64 characters,
with positive marks. No exponent, redundant zeros, negative zero,
fractions or unquoted values. Both arrays are required and can be empty.
Each bar can append `lead_reason` then `bench_reason`. Omit absent reasons.
Bench reasons require an admitted bench. Valid reasons are `ALPHA_DECAY`,
`FAST_BREAK`, `DRAWDOWN_BREACH` and `SLIPPAGE_DRIFT`.

The lead accepts `shadow_active` or `paper_allocated` as synthetic labels.
A bench needs `QUALIFIED`, a stage of `qualified`, `shadow_active` or
`paper_allocated`, and signed crisis drawdown correlation in [-1, 0.35).
The stages `proposed`, `compiled`, `demoted`, `paused` and `retired` leave
the bench unfunded, as do `NOT_QUALIFIED` and valid correlation at least
0.35. The report gives the reason. Omission uses `"benches":[]`.
Unknown stages, malformed evidence, missing status and correlations
outside [-1, 1] invalidate the replay. An unlocked request, a live stage
or multiple benches fails closed with the Tier 3 gate. An invalid bar
returns no partial allocation or earlier closes.

## Accounting

The strategy IDs govern admission and exits. TLT and BTC are invented
position proxies for testing the lead's ETF and crypto budgets. The
bench deliberately shares BTC. This fixture does not run a signal model.
Funding marks are $100 per TLT and $75,000 per BTC. Those prices allow
exact fee-free fills at the existing nine-place quantity precision.

| Funded strategies | Lead ETF | Lead BTC | Bench BTC | Reserve |
| --- | ---: | ---: | ---: | ---: |
| Lead alone | $225 | $225 | $0 | $50 |
| Lead and bench | $150 | $150 | $150 | $50 |

Equal division of the $450 investable budget across funded legs keeps
the lead intact as one strategy. Each entry clears the $100 ETF or $150
crypto floor. The lead's legs share one exit. A breach closes only the
affected strategy on that bar. All later bars keep its proceeds idle.
There is no resizing or re-entry. A simultaneous breach can close both.

Each close marks all holdings before exits. Equity excludes the separate
0.000207247 BTC owner balance. Equity at or below $425 latches the account
halt and takes priority over individual reasons. Every remaining sleeve
records one `FLATTEN_TO_ZERO` action and ends that bar with zero units.
Under-minimum exits ($10 crypto, $1 ETF) clear only simulated attribution
at the mark and appear in `attribution_only`. They generate no fictitious
venue fills. The cash field includes marked proceeds and the $50 reserve.

The report includes an opening and an ordered array of closes. Allocations
show remaining funded dollars with two places. Cash, equity, units and
inventory are exact decimal strings. Total BTC equals the owner floor
plus both remaining claims. The example produces $425.000001 without a
halt, followed by $425 with both strategies flat and the owner floor intact.

## Changes and verification

- `internal/router/barbell_multisleeve.go` and its `_test.go` file implement
  the locked replay using Small500, PaperBook risk and settlement primitives.
- `cmd/gelt-lifecycle/main.go`, `route_multi.go` and `route_multi_test.go`
  wire the standalone operation and test the command and refusal paths.
- `docs/specs/FLEET-801.md` records the schema and evidence.

Normal and race tests passed for `./internal/router`, `./cmd/gelt-lifecycle`
and `./test/archcheck`. Scoped vet and lint passed. Reachability stayed
50/51 with zero new islands, zero layer inversions and M2=0.
The compiled command matched an independent exact fraction ledger on 34
two-bar paths. The example's repeated stdout SHA-256 was
`84acb60ae802261318ee69848c6fc76826f0ecc73cf86e79fdeccb35c275c783`.
Linux strace recorded zero network calls on the example.
