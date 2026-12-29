---
ticket: FLEET-832
issue: 674
scope: Offline synthetic execution drag for a $500 ETF and BTC barbell
tier3_locked: true
files:
  - internal/execsim/barbell_drag.go
  - internal/execsim/barbell_drag_test.go
  - cmd/gelt-execsim/barbell_drag_cmd.go
  - cmd/gelt-execsim/barbell_drag_cmd_test.go
  - cmd/gelt-execsim/main.go
  - docs/specs/FLEET-832.md
---

# Barbell execution drag

Run `gelt-execsim -barbell-drag-sim tape.json` for deterministic JSON.
Append `--markdown` for a summary. Both replay only the supplied synthetic
bars, with no account reads, credentials, orders, network or activation.

## Fixture

Use a local UTF-8 regular file of 1 byte to 4 MiB. The shared
`readFloorReport` reader opens read-only with `O_NOFOLLOW | O_NONBLOCK`,
checks the opened descriptor and verifies the bounded read against its size.
`driftObject` and `collarObject` reject unknown, duplicate, missing and null
fields at every level. All fields in this example are required.

```json
{
 "schema":"gelt.synthetic.barbell_drag.v1","tier3_locked":true,"collar_bps":"30",
 "bars":[
  {"ts_utc":"2025-07-02T14:00:00Z",
   "etf":{"mid_usd":"100","spread_bps":"10","size":"2","target_usd":"100","fee_bps":"5"},
   "crypto":{"mid_usd":"100000","spread_bps":"20","size":"0.0005","target_usd":"100","fee_bps":"0"}},
  {"ts_utc":"2025-07-02T14:01:00Z",
   "etf":{"mid_usd":"100","spread_bps":"10","size":"2","target_usd":"0","fee_bps":"5"},
   "crypto":{"mid_usd":"100000","spread_bps":"20","size":"1","target_usd":"0","fee_bps":"0"}}
 ]}
```

Supply 2–512 increasing whole-second UTC timestamps ending in `Z`.
The pinned `etfshadow.Sessions` calendar covers 2025–2027 in New York.
ETF trades run from 09:30 inclusive to 16:00 exclusive, or 13:00 on early
closes. BTC trades every day, including outside ETF hours.

Use nonnegative exact decimal strings or JSON numbers with at most 40
characters after normalization. Midpoint USD per unit ranges from 0.000000001
to 10¹². Size is executable units at the opposite touch, at most 10¹² with
up to nine decimal places. Targets range from $0 to $225. Full spread at
3× and the collar must each be below 20,000 bps. Fees must be below 10,000 bps.

## Execution and accounting

Each tier starts with $225 cash per sleeve plus $50 segregated cash.
Each bar replaces both targets at the supplied midpoint. The simulator
attempts each sleeve once, ETF then BTC. It truncates quantities to nine
places. A buy including fees may spend at most the lesser of sleeve cash
and $225 less current marked holdings. Appreciation can leave exposure
above target until a sale executes. The sleeves cannot fund each other.

- Bid and ask sit half the stressed spread on either side of the midpoint.
  `EvaluateCollar` uses the collar as both maximum spread and limit offset.
  Routine orders cross at the opposite touch up to that spread inclusive.
  Only the spread scales. The first fee tier charges gross × fee bps / 10,000
  in USD. Buys debit gross plus fee and sells credit gross less fee.
- A depth clip counts as one partial fill. Zero depth, closed sessions,
  insufficient cash or precision, wide spreads and dust defer the action.
  Both midpoint and executed BTC notionals must reach $10 after clipping,
  even on exits. Unfilled quantities are reconsidered against the next target.
- At bar open and after each trade, cash plus midpoint holdings at or below
  $425 latches one trip. All remaining decisions target zero, bypassing the
  collar while respecting depth, sessions and dust. A sleeve already attempted
  can next trade on the following bar. Residual units stay marked.
  Reported BTC inventory adds 0.000207247 BTC to strategy units. That owner
  floor never participates in sizing, sales or breaker equity.

## Reading the report

`gelt.execsim.barbell_drag.v1` includes each tier's fills, deferrals,
partials, trips, spread cost, fees, total drag and per-bar ledger. For each
executed slice, ideal USD equals filled units × midpoint. Drag is the
absolute difference between gross and ideal plus fees. Drift in bps is
10,000 × drag / ideal. There is no charge for missed executions.

Each fill has equal weight. `floorMedian` sorts the exact observations and
averages the central pair for even counts. The p95 uses nearest rank.
`within_10bps_kpi` requires a nonempty sample and median ≤ 10 bps.
No fills yields null statistics, `n/a` in Markdown and a false KPI.
The sample's BTC buy exceeds the 30 bps collar at 2× and 3×, leaving only
ETF fills in those tiers.

```text
# Synthetic barbell drag

| Spread | Fills | Median bps | p95 bps | Max bps | Drag USD | Deferred | Partial | Trips | Within 10 bps |
|---|---:|---:|---:|---:|---:|---:|---:|---:|---|
| 1x | 4 | 10 | 10.0025 | 10.0025 | 0.3 | 0 | 1 | 0 | true |
| 2x | 2 | 15 | 15.005 | 15.005 | 0.3 | 1 | 0 | 0 | false |
| 3x | 2 | 20 | 20.0075 | 20.0075 | 0.4 | 1 | 0 | 0 | false |

Tier 3 locked true · Owner floor 0.000207247 BTC · $50 reserve
```

## Local evidence

Race tests passed for `./internal/execsim`, `./cmd/gelt-execsim` and
`./test/archcheck`. Vet passed for both changed packages and repository
lint found no new issues. The compiled CLI returned this Markdown and
byte-identical JSON twice. The example's final cash plus drag equals $500
in all three tiers. Symlink, FIFO and directory inputs failed with empty
stdout. These synthetic results confer no trading authority.
