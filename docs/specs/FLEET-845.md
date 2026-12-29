---
ticket: FLEET-845
issue: 702
base: d58dff9250b4263514c7fdcc3f0bf6a1814ea110
scope: Tier 1 offline ETF turnover screen
batch_width: 4
status: NOT_QUALIFIED
route: ROUTE_SHADOW_ONLY
tier3_locked: true
holdout_materialized: false
---

# Batch 48 preregistration

Freeze four rules before reading inputs. Change only the daily ETF
decision of the [capped core](FLEET-840.md). No ER gate, drawdown scaling,
parameter search, order access, spend or qualification.

| Rule | Decision at an ETF open |
|---|---|
| control_capped_core | Take the frozen 120-session LowVol leader. |
| hold_top2 | Retain the actual holding at rank 1 or 2. Otherwise take the leader. |
| hold_top3 | Retain the actual holding at rank 1 through 3. Otherwise take the leader. |
| consensus_60_120 | Enter or rotate only on matching leaders. On disagreement keep the actual holding, including cash. |

The historical name `macro6_lowvol_60` uses a 120-session gain. Rank
GLD, QQQ, SMH, TLT and XLE by positive gain squared divided by positive
population variance of the last 20 daily simple returns. Use completed
closes i−121 to i−1 or i−61 to i−1 for gain. Resolve exact ties
alphabetically. Rank eligible symbols before defense. Preserve immediate
cash exits for an empty or SPY-vetoed frozen winner. Never retain a
vetoed incumbent, including during disagreement. QQQ, SMH and XLE
require the last SPY close strictly above the prior 200-close mean
including that close. GLD and TLT have no SPY condition.

Use only the three [Batch 39 pinned exports](FLEET-809.md#reproduction-and-verification).
Verify all private Batch 11 headers before payloads, then canonical
and staged hashes. Authenticate all three staged calendars before
decoding prices. Reject any timestamp at or beyond 1757548800 UTC.
Earlier ETF closes only warm up each window. Score calendar 2022
ETF-only with $275 idle. Crypto histories begin 2023-03-05, so reset
separately for Coinbase and Alpaca through 2025-09-10 inclusive.

Reserve $50 of each $500 account. Start each sleeve at $225. Keep
InvVol 20 with ETF budget capped at $225, signed variance 28, VolCap
55/20, funding floors and fees of 5/25 bp per ETF/crypto side times
1, 2 and 3. Apply the same ETF decision to the sizing reference. Latch
at $425 or 15% peak loss including projected fees. Flatten on the first
available open and stay out. End flat. Require exact control parity
with frozen bear and combined accounts including trades, fees and halts.

Use [Batch 45](FLEET-836.md) account net, maximum drawdown and annualized
Calmar conventions. Count ETF switches including cash, direct rotations
separately, and ETF and total fees including resizes. Compare exact
deltas against each matched control. Compare venue signs for net and
maximum DD by rule and cost, tying only with ties. A consistent
improvement requires fewer rotations, lower ETF fees, higher net,
no deeper drawdown and no trips across all nine comparisons. Report
tradeoffs and ties regardless. One shared ETF history and repeated
cost stresses provide descriptive evidence only.
