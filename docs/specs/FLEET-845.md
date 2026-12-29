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
alphabetically. Rank eligible symbols before defense. Exit on an empty
ranking or a vetoed selected target. Never retain a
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

## Files and reproduction

- `internal/barbell500/rank_buffer.go` and `rank_buffer_test.go` implement
  and test the scores, holdings, defense, replay and exact comparisons.
- `cmd/gelt-qualify/main.go`, `batch48_cmd.go` and `batch48_cmd_test.go`
  isolate dispatch, reject extra flags and test refusal and rendering.
- `docs/research/batch48-rank-buffer.{json,md}` record the results.
  `docs/research/HYPOTHESIS_LEDGER.md` indexes Batches 46 and 48.
  This protocol and evidence live in `docs/specs/FLEET-845.md`.

Commit `71f2cec9bd0770c33bc52386936978bd3fc1e131` froze the protocol.
Commit `e6a13dafcac13785b2b97b3acefd142ef1d3b3ea` fixed the implementation
and six passing synthetic tests before input access. The tests include
the cutoff and a later timestamp on every tape, a weekend parity failure
with empty stdout, rank ties, both boundaries, SPY equality on challenger
and incumbent, cash reentry, breaker priority and exact output.

Follow Batch 39 staging above. The three [manifest pins](FLEET-836.md#evidence)
and both sets of export hashes matched. Maximum timestamp on each tape
was 1757462400 UTC. From the checkout root under the shared test lock,
run the compiled command with the three SHA-named files. Append
`-markdown` to the same invocation for the summary.

```sh
go build -p 2 -o "$work/qualify" ./cmd/gelt-qualify
"$work/qualify" -batch48-rank-buffer -etf-tape "$macro" \
  -coinbase-crypto-tape "$coinbase" -alpaca-crypto-tape "$alpaca"
```

## Verdict

Reject all three alternatives. Every one of 27 comparisons saved ETF
fees but lost net and Calmar and deepened maximum drawdown. No breaker
trips in 36 accounts. All nine paired changes agreed in direction for
both net and drawdown. The 2022 buffers tied each other at every cost.
Both held SMH through the January 4 rotation into XLE until the January
24 cash exit. Consensus rotated on January 19. At 2× the buffers lost
10.386898 net points versus control and consensus lost 8.447633.

Both venues saw direct ETF rotations fall from 50 to 16, 7 and 17
for Top-2, Top-3 and consensus respectively. Even at 3× Top-3 lost
0.492843 and 0.495031 net points on Coinbase and Alpaca while raising
DD by 1.467472 and 1.240274 points. Keep the frozen control. No
independent validation or promotion.

An independent Python Fraction reconstruction matched switch and
rotation counts across 251 bear and 632 Train+Val ETF opens and all
12 bear accounts' net, DD and fees. All nine common control vectors
matched [Batch 46](../research/batch46-dd-scale.json) exactly.
Exact subtraction reproduced 288 deltas and all 18 venue signs.
A 100-digit Decimal check reproduced 36 Calmars within 1e−26.
All 504 Markdown account cells matched the JSON.

| Output | SHA-256 including LF |
|---|---|
| [JSON](../research/batch48-rank-buffer.json) | `f9e345cd7ad9bf0faaddafbb0d617cf7f3891679a1deccf13b7755767863cc18` |
| [Markdown](../research/batch48-rank-buffer.md) | `c719197b461d5c38cd3e7b210cf0cba8fe2c5d0b0b7423bad585146e87d460c9` |

## Independent review correction

Review of `5582331b76d8cebd9c1a17002a389e120b0a0a98` identified that
a veto on the raw leader could evict an eligible defensive holding.
At SPY equality with QQQ first, GLD second, GLD held and GLD leading
at 60 sessions, the new regression reproduced cash for all three
alternatives. They must keep GLD. The control still goes to cash.
Apply SPY to the selected target and disallow a vetoed incumbent from
using the rank buffer. Preserve all other rules and inputs.

The regression failed on all three alternatives before the correction.
All seven focused tests passed after it. An independent reconstruction
found no open in either window where this case changed the holding.
