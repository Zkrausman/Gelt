---
ticket: FLEET-851
issue: 715
scope: Tier 1 offline crypto turnover screen
batch_width: 4
status: NOT_QUALIFIED
route: ROUTE_SHADOW_ONLY
tier3_locked: true
holdout_materialized: false
---

# Batch 49 preregistration

Freeze four rules before accessing any prices. Change only voluntary spot
turnover in the [Batch 48 capped-core control](FLEET-845.md). Batch 39
tested ETF rotation, Batch 42 changed crypto signals and Batch 44 changed
entry size. This screen changes neither signals nor desired budgets.

| Rule | Voluntary crypto action |
|---|---|
| control_capped_core | Execute the frozen strategy. |
| min_hold_5d | Defer changes until five UTC calendar days after acquisition. |
| min_hold_10d | Defer changes until ten UTC calendar days after acquisition. |
| deadband_25pct | Require a relative position-weight change of at least 25%. |

Start the clock at actual acquisition. A resize never resets it. Permit
entries from cash immediately. Count an asset replacement as a complete
exit of the incumbent weight, but never generate an extra challenger.
The frozen breakout retains the held coin until a defensive exit, so
direct rotations may be absent. For a same-coin resize compare absolute
change in funded units with one quarter of current units. Both weights
use the same opening price and pre-trade account equity, which cancel.
Apply this test after the existing dollar bands, entry floors, transfers
and fees determine the executable size. A blocked trade leaves the coin
units unchanged. Recompute from current evidence at the next open.

Exit immediately on a failed signed-variance gate, breakout exit, or
terminal open. Latch at equity at or below $425 or 85% of peak, testing
both opening marks and projected post-fee equity before committing.
Flatten each sleeve at its first available open and prohibit reentry.
Retain the $50 reserve, $225 starting sleeves, ETF ceiling, SPY defense,
20-session InvVol sizing reference, signed variance 28 and VolCap 55/20.
Use 5 bp per ETF side and 25 bp per crypto side times 1, 2 and 3.
Require exact parity with the existing control at every venue and cost.

Use only the [Batch 39 pinned inputs](FLEET-809.md#reproduction-and-verification).
Check all headers before payloads and reject any timestamp at or beyond
1757548800 UTC. Both crypto calendars begin 2023-03-05. Report 2022
crypto stress as unavailable. Show only the frozen ETF reference for
calendar 2022 with $275 idle, separately from the six matched comparisons
per challenger over 921 daily opens through 2025-09-10. Reset each account
to $500. Never infer a crypto result from an idle sleeve.

Report exact account net and peak drawdown percentages, annualized
Calmar under Batch 48 conventions, crypto switches including cash,
same-coin resizes, crypto and total fee dollars, breaker latches and
differences against the matched control. Compare signs of net and DD
deltas across venues at each stress, with ties matching only ties.
Require fewer crypto trades, lower crypto fees, higher net, no deeper
DD and no trips on all six comparisons for consistent improvement.
Record ties and tradeoffs. No optimization, qualification or promotion.

## Scope

- `internal/barbell500/crypto_deadband.go` and `crypto_deadband_test.go`
  implement and test the fixed four-rule comparison.
- `cmd/gelt-qualify/main.go`, `batch49_cmd.go` and `batch49_cmd_test.go`
  isolate invocation, refusal and rendering.
- `docs/research/batch49-crypto-deadband.{json,md}` and
  `docs/research/HYPOTHESIS_LEDGER.md` record results and evidence limits.
- `docs/specs/FLEET-851.md` records the protocol and verification.

## Reproduction

The original protocol commit was `460a0646fd1532595d9285e4324601911ba236d5`.
The implementation, CLI, tests and output templates were frozen at
`2921c75adbd628829d5e5768c43821f12c1963fe` before staging any data.

Follow [Batch 39 staging](FLEET-809.md#reproduction-and-verification).
Use Batch 11 `inputs()` on only the three listed private child directories.
Check the manifest, canonical export and calendar-first SHA-256 values
against that spec. Create a private `work` directory with umask 077.
The CLI authenticates the complete set of names, sizes, permissions,
prefixes and calendars before reading the bar payloads. It verifies
each full digest before decoding. The engine separately rejects timestamps
at or above the exclusive cutoff. The pinned macro tape has 1,288
sessions including 251 in 2022. All three calendars end at 1757462400.
No venue discovery, raw archive, calendar extension or price imputation.

Run each command under the shared heavy-test lock with GOMAXPROCS=2,
GOFLAGS=-buildvcs=false and disk GOTMPDIR. Use the three files in the
same staging directory. Keep all price files outside version control.

```sh
go build -p 2 -o "$work/qualify" ./cmd/gelt-qualify
set -- -batch49-crypto-deadband \
  -etf-tape "$work/macro-c2a4cba65ab0550b518ba29826e198e04419bd91fa3ef62da296d7cd28ceb889.json" \
  -coinbase-crypto-tape "$work/coinbase-4bf955cc65c3ad0cd3c8f3d3f793f33055357cf914f803e8d0eac7d2420954e1.json" \
  -alpaca-crypto-tape "$work/alpaca-903f12c98274ac1027fcbd6c9f302bf6fff476e11753ef80577f881718dd61ed.json"
"$work/qualify" "$@" > "$work/report.json"
"$work/qualify" "$@" -markdown > "$work/report.md"
cmp "$work/report.json" docs/research/batch49-crypto-deadband.json
cmp "$work/report.md" docs/research/batch49-crypto-deadband.md
```

The [JSON](../research/batch49-crypto-deadband.json) retains exact
ratio strings. Calmar uses the existing 365-day annualization with the
growth factor floored at 30 decimal places and a null result at zero DD.
The [table](../research/batch49-crypto-deadband.md) rounds to six
decimal places. The three 2022 rows are reference observations only.
A switch counts each symbol change including cash. A rotation requires
two spot sides and a resize one. A trip counts a latched account once.

## Findings

Reject the fee-saving hypothesis. No challenger met all criteria in
even one of the six matched comparisons. The five-day hold never blocked
a trade and tied control exactly. Every rule made 16 switches through
cash and zero direct replacements. Control resized nine times except on
Coinbase at 3×, where it resized eight times. No breaker tripped.

| Rule | Deferred per run | Change in executed resizes | Net change (pp) | Change in spot fees (USD) |
|---|---:|---:|---:|---:|
| Five days | 0 | 0 | 0 | 0 |
| Ten days | 3 | −1 | +2.693886 to +2.806302 | +0.034610 to +0.102499 |
| 25% band | 1 | −1 | +1.206869 to +1.278192 | +0.015594 to +0.046811 |

Both active constraints improved net and Calmar in all six cases but
increased traded notional at the same per-side fee rate. A deferred
resize can execute later. Fewer executions did not translate into lower
costs. Each reduced DD in three cases and tied in three. Net directions
agreed across venues in 9/9 pairs. DD directions agreed in 7/9. At 2×
both active rules tied DD on Coinbase and reduced it on Alpaca.

The 2022 ETF reference cannot test a crypto turnover rule. Shared dates,
signals and ETF returns limit independence. No new signal, parameter
search, selection, crisis-correlation claim or qualification follows.

## Verification

Focused Go tests cover threshold equality, fractional deltas, signed
variance and breakout exits, terminal liquidation, the $425 and peak
latches, a projected fee breach, parity refusal, locked inputs and late
timestamps in each tape. Both research test modules passed (30 tests).
Independent Fraction checks matched all nine Batch 48 controls including
spot fees by subtraction, every matched delta and all nine venue pairs.
The two CLI invocations produced the following SHA-256 digests.

- JSON `444930081427bcfa0a3522ea268d413d8072de9d94ec524ef3c91d50ab8cefff`
- Markdown `a3b3ad48cf2059c503497ed5702a176f46f071a6fbbd19ee836f75684bcc6eab`

The PR records the final source, integration, test and independent review
receipts. This offline analysis grants no trading or spending authority.
