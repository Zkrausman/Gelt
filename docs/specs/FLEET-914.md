---
ticket: FLEET-914
issue: https://github.com/Zkrausman/Gelt/issues/826
base: eb4fafe4d5abfb9c04db82957834e80de3c499f8
scope: Tier 1 offline M6-B sector rotation
batch_width: 4
status: NOT_QUALIFIED
route: ROUTE_SHADOW_ONLY
tier3_locked: true
holdout_materialized: false
---

# Batch 52 · Sector rotation at a $100 entry floor

## Fixed inputs

Run `gelt-qualify -gics11-rotation-screen` for JSON. Add `-markdown` for
the table. Only the first argument selects this screen. No path, ticker,
parameter or network overrides. Invalid inputs, replay failures and
write errors exit 2. An unverified universe fails with
`SURVIVORSHIP_BIAS_UNPROVEN`.

Use exactly two private children of the owner's Gelt lake. Authenticate
both complete envelopes, nested manifests and the identical 1,288-session
calendar before opening any bars. Check each original payload digest
before decoding. Both feeds use adjusted daily total returns
(`timeframe=1d`, `adjustment=all`). No data at or beyond 1757548800 UTC.

| Directory | Feed | Nested manifest SHA-256 |
|---|---|---|
| trainval-gics11-etf-16-1d | SIP | `11457ee4b93b5847d386daaee65e8aee97683c51f8750cb0d6a9e4a68ee9eedb` |
| trainval-macro-etf-6-1d | IEX | `165c03412c7f95dc1b7c49aee76907492cfc0f7030984a6d7539fee3d8d5b5cf` |

The [normalized panel](FLEET-912.md) hashes compact JSON. The [macro
producer](FLEET-809.md) includes one trailing LF. Its larger calendar
metadata describes the source. Only the 1,288 pinned Train+Val dates
and corresponding payloads enter. The different feeds limit attribution.

## Four hypotheses

1. `macro6_control` uses the frozen capped core on SPY, QQQ, SMH, GLD,
   TLT and XLE. SPY gates QQQ, SMH and XLE after ranking the five
   candidates by positive 120-session gain squared over variance.
   No winner or veto leaves cash.
2. `gics11_def_top1_lowvol_spy200` ranks XLB, XLC, XLE, XLF, XLI, XLK,
   XLP, XLRE, XLU, XLV, XLY, GLD, IEF and TLT by positive 120-session
   gain divided by variance of the last 20 simple returns. Exclude zero
   variance. Alphabetical ties. Buy the leader or hold cash when empty.
   SPY at or below its 200-close SMA overrides the ranking with BIL.
3. `gics11_def_top2_invvol_spy200` uses the first two eligible names.
   Split the fee-funded gross inversely to volatility by comparing
   squared exposures times variance. Floor the smaller allocation to
   cents and give the other the exact residual. If either leg would be
   below $100, buy only the leader. Stay in cash below the single floor.
4. `gics11_def_top2_hysteresis_10d` delays non-defensive basket changes
   until ten ETF sessions after entry. A veto, empty signal, breaker
   or terminal exit overrides the hold. BIL can exit on recovery.

Use only completed closes for each open. Preserve lots across weight
drift or rank swaps within the same holdings. On a membership change,
sell the entire old basket and fund the new basket at that open. Charge
both sides on any overlapping name. This conservative turnover assumption
and same-open reinvestment describe an offline model.

## Accounting

Start each rule, window and cost tier at $500. Cap the ETF sleeve's
entry budget including fees at $225. The remaining $225 stays idle
alongside the $50 reserve. No coin series. Charge 5, 10 or 15 bp per
side. Keep the $10 sale minimum and exact decimal quantities. Liquidate
at the last open. Follow [Batch 51](FLEET-913.md) for the $425 or 85%
of peak latch. The control latches on its post-cost mark and exits next
open. The three new arms check opening and projected post-fee marks,
discard a breaching proposal and exit immediately. No reentry.

Score 251 opens during 2022. Restart on 2023-03-05 and score all 921
UTC days through 2025-09-10, carrying the last mark between the 632
opens. Earlier history supplies indicators only. Idle percentage uses
summed free cash including reserve over summed post-cost account marks.
Report drawdown as positive depth, Calmar over one year or 921/365
years (null at zero drawdown), and the three most-held names by ETF
sessions with alphabetical ties. Display 18 places in JSON and six in
Markdown. Cumulative DSR remains unknown.

## Files and evidence

- `internal/barbell500/gics11_rotation.go` and its test cover input
  authentication, signal timing, sizing, accounting and breaker behavior.
- `cmd/gelt-qualify/main.go`, `main_test.go`, `gics11_rotation_cmd.go`
  and `gics11_rotation_cmd_test.go` cover direct dispatch, output,
  refusal codes and existing dossier compatibility.
- This spec, [table](../research/batch52-gics11-rotation.md),
  [receipt](../research/batch52-gics11-rotation.json) and
  [ledger](../research/HYPOTHESIS_LEDGER.md) record the results.

Preflight verified both nested digests, all 22 content hashes, symbol
identities, provenance and all session timestamps. Both calendars hash
to `e23a50e1dacba71c99d59689fa6a3b4a2072da4dc29ab6d1eddeba37f3a15bbd`
under the macro encoding. The last timestamp is 1757462400.

Commit `b771869ca744017243785e25042f649a525c6fcc` froze all four rules,
tests and CLI before replay. The focused synthetic engine and CLI checks
passed in 0.316 and 0.779 seconds respectively, including the dossier
regression in the latter. The compiled CLI emitted 24 accounts. The
9,099-byte corrected JSON receipt including LF has SHA-256
`b1c5083cc95e799fe8743e5977883f424e96f2d657bf10fd9dc4804c240d2a8d`.
Each Markdown row matched the JSON. Decimal annualization at precision
100 reproduced every Calmar within 2e-18 using the displayed inputs.

The variance-drift regression reproduced three XLC sides and two XLU
sides on `feb87aec` when only XLU variance quadrupled. With the same
two funds selected, `f6c7f826` preserves one side apiece in either rank
order. A fresh entry or changed basket still applies the $100 floor.
Nine top-two rows changed. All six control and six top-one rows matched
the prior receipt exactly.

All three 2022 controls matched Batch 51 on net, maximum drawdown,
Calmar, breaker count and idle cash to the reported precision. Train+Val
uses the ETF sleeve alone and cannot be compared directly with the
two-asset Batch 51 accounts. The six-fund control led on net in all
six comparisons of window and cost. No breaker tripped and no rule
was promoted. No credentials, orders, paid calls or holdout data.
